// Package jobs serializes writes and stores intents before dispatch. A process
// restart never silently retries an interrupted, potentially destructive write.
package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
)

var Conflict = errors.New("conflict")
var Offline = errors.New("offline")

type Progress struct {
	Done  string  `json:"done"`
	Total *string `json:"total"`
	Unit  string  `json:"unit"`
}
type Problem struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// Only explicitly classified failures may cross the API boundary. Never
// serialize a driver error, which can contain a private path or URL.
func (p *Problem) Error() string { return p.Code }

type Result struct {
	Before  string   `json:"before,omitempty"`
	After   string   `json:"after,omitempty"`
	File    string   `json:"fileId,omitempty"`
	ID      string   `json:"itemId"`
	Label   string   `json:"label"`
	Outcome string   `json:"outcome"`
	Problem *Problem `json:"problem,omitempty"`
}
type Artifact struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Mime    string    `json:"mime"`
	Size    string    `json:"size"`
	Expires time.Time `json:"expiresAt"`
}
type PlanRef struct {
	ID  string `json:"planId"`
	Rev string `json:"rev"`
}
type Job struct {
	Folder   string    `json:"folder,omitempty"`
	Library  string    `json:"libraryId,omitempty"`
	Plan     *PlanRef  `json:"plan,omitempty"`
	Artifact *Artifact `json:"artifact,omitempty"`
	ID       string    `json:"id"`
	Rev      string    `json:"rev"`
	Site     string    `json:"siteId,omitempty"`
	Parent   string    `json:"parentId,omitempty"`
	Kind     string    `json:"kind"`
	State    string    `json:"state"`
	Phase    string    `json:"phase"`
	Progress Progress  `json:"progress"`
	Created  time.Time `json:"createdAt"`
	Updated  time.Time `json:"updatedAt"`
	Actions  []string  `json:"actions"`
	Problem  *Problem  `json:"problem,omitempty"`
}
type Task struct {
	commit  []store.Change
	Job     Job
	Input   json.RawMessage
	Owners  map[string]string
	Results []Result
}
type Receipt struct {
	Hash string
	Job  Job
	At   time.Time
}
type Report func(phase string, done, total int64, unit string, result *Result) error
type Runner func(context.Context, Task, Report) error

type Engine struct {
	db       *store.Store
	bus      *events.Bus
	run      Runner
	onCancel func(Task)
	mu       sync.Mutex
	active   map[string]context.CancelFunc
	wake     chan struct{}
	ctx      context.Context
	stop     context.CancelFunc
	wg       sync.WaitGroup
}

func (e *Engine) OnCancel(fn func(Task)) {
	e.mu.Lock()
	e.onCancel = fn
	e.mu.Unlock()
}

func New(db *store.Store, bus *events.Bus, run Runner) (*Engine, error) {
	ctx, stop := context.WithCancel(context.Background())
	e := &Engine{db: db, bus: bus, run: run, active: make(map[string]context.CancelFunc), wake: make(chan struct{}, 1), ctx: ctx, stop: stop}
	pending, err := store.All[Task](ctx, db, "tasks")
	if err != nil {
		stop()
		return nil, err
	}
	for _, t := range pending {
		switch t.Job.State {
		case "running", "cancelling":
			t.Job.Problem = &Problem{"interrupted", "Interrupted before confirmation. Check destination before retry.", true}
			if err := e.save(&t, "failed"); err != nil {
				stop()
				return nil, err
			}
		}
	}
	e.wg.Add(1)
	go e.loop()
	e.Wake()
	return e, nil
}
func (e *Engine) Close() { e.stop(); e.wg.Wait() }
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}
func (e *Engine) Get(id string) (t Task, err error) {
	err = e.db.Load(context.Background(), "tasks", id, &t)
	return
}
func (e *Engine) List() ([]Task, error) {
	a, err := store.All[Task](context.Background(), e.db, "tasks")
	sort.Slice(a, func(i, j int) bool { return a[i].Job.Created.Before(a[j].Job.Created) })
	return a, err
}

func (e *Engine) save(t *Task, state string, extra ...store.Change) error {
	extra = append(extra, t.commit...)
	j := &t.Job
	n, _ := strconv.Atoi(j.Rev)
	j.Rev = strconv.Itoa(n + 1)
	j.Updated = time.Now().UTC()
	if j.State != state {
		j.Phase = state
	}
	j.State = state
	switch state {
	case "queued", "running", "waiting":
		j.Actions = []string{"pause", "cancel"}
	case "paused":
		j.Actions = []string{"resume", "cancel"}
	case "failed", "partial", "cancelled":
		j.Actions = []string{"retry"}
	default:
		j.Actions = []string{}
	}
	if j.Kind == "cinema.apply" || j.Kind == "cinema.writeback" {
		j.Actions = []string{}
		if state == "queued" || state == "waiting" || state == "running" {
			j.Actions = []string{"cancel"}
		}
	}
	// Replaying a non-idempotent remote write could issue it twice.
	if j.Kind == "cloud.copy" || j.Kind == "download.add" || j.Kind == "download.action" || j.Kind == "nas.container" {
		j.Actions = []string{}
		if j.Problem != nil {
			j.Problem.Retryable = false
		}
	}
	for i := range extra {
		if receipt, ok := extra[i].Value.(Receipt); ok {
			receipt.Job = *j
			extra[i].Value = receipt
		}
	}
	if err := e.db.Batch(context.Background(), append(extra, store.Change{Bucket: "tasks", ID: j.ID, Value: t})...); err != nil {
		return err
	}
	_ = e.bus.Publish("job.changed", "", *j)
	return nil
}

// Apply atomically persists the receipt with the task, including retry children.
func (e *Engine) Apply(key string, raw []byte, fn func() (Task, string, error)) (Job, error) {
	var cancelled *Task
	var onCancel func(Task)
	defer func() {
		if cancelled != nil && onCancel != nil {
			onCancel(*cancelled)
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	var old Receipt
	err := e.db.Load(context.Background(), "receipts", id, &old)
	if err == nil && time.Since(old.At) < 24*time.Hour {
		if old.Hash != hash {
			return Job{}, Conflict
		}
		return old.Job, nil
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Job{}, err
	}
	t, state, err := fn()
	if err != nil {
		return Job{}, err
	}
	if err = e.save(&t, state, store.Change{Bucket: "receipts", ID: id, Value: Receipt{Hash: hash, At: time.Now()}}); err != nil {
		return Job{}, err
	}
	if state == "cancelled" {
		cp := t
		cancelled = &cp
		onCancel = e.onCancel
	}
	if cancel := e.active[t.Job.ID]; cancel != nil && (state == "paused" || state == "cancelling") {
		cancel()
	}
	e.Wake()
	return t.Job, nil
}

// CommitWith ties input ownership to admission without a crash window.
func (t *Task) CommitWith(change store.Change) {
	t.commit = append(t.commit, change)
}
func Create(kind, site string, input any, owners map[string]string) (Task, string, error) {
	b, err := json.Marshal(input)
	return Task{Job: Job{ID: events.ID(), Kind: kind, Site: site, Created: time.Now().UTC(), Progress: Progress{Done: "0", Unit: "items"}}, Owners: owners, Input: b, Results: []Result{}}, "queued", err
}

func (e *Engine) Action(id, rev, action string) (Task, string, error) {
	t, err := e.Get(id)
	if err != nil {
		return t, "", err
	}
	if t.Job.Rev != rev {
		return t, "", store.ErrRevision
	}
	for _, a := range t.Job.Actions {
		if a != action {
			continue
		}
		switch action {
		case "pause":
			return t, "paused", nil
		case "resume":
			return t, "queued", nil
		case "cancel":
			if e.active[id] != nil {
				return t, "cancelling", nil
			}
			return t, "cancelled", nil
		case "retry":
			child, state, err := Create(t.Job.Kind, t.Job.Site, t.Input, t.Owners)
			child.Job.Library = t.Job.Library
			child.Job.Folder = t.Job.Folder
			child.Job.Parent = id
			for _, r := range t.Results {
				if r.Outcome == "ok" {
					child.Results = append(child.Results, r)
				}
			}
			return child, state, err
		}
	}
	return t, "", Conflict
}

// Only independent catalog scans run in parallel. Mutations still have a
// single ordered queue. Older collection tasks have no Center field.
func lane(t Task) int {
	switch t.Job.Kind {
	case "library.scan":
		return 1
	case "cinema.scan":
		return 2
	case "collection.scan":
		var in struct{ Center string }
		if json.Unmarshal(t.Input, &in) == nil && in.Center == "books" {
			return 4
		}
		return 3
	}
	return 0
}

func (e *Engine) loop() {
	defer e.wg.Done()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	var queues [5][]string
	var running [5]string
	done := make(chan int, len(queues))
	for {
		select {
		case <-e.ctx.Done():
			return
		case i := <-done:
			running[i] = ""
		case <-tick.C:
			e.Wake()
			continue
		case <-e.wake:
			list, err := e.List()
			if err != nil {
				continue
			}
			for i := range queues {
				queues[i] = queues[i][:0]
			}
			for _, t := range list {
				if t.Job.State == "queued" || t.Job.State == "waiting" {
					i := lane(t)
					queues[i] = append(queues[i], t.Job.ID)
				}
			}
		}
		for i, q := range queues {
			if running[i] != "" || len(q) == 0 || e.ctx.Err() != nil {
				continue
			}
			id := q[0]
			running[i], queues[i] = id, q[1:]
			e.wg.Add(1)
			go func() {
				defer e.wg.Done()
				e.execute(id)
				done <- i
			}()
		}
	}
}

func (e *Engine) execute(id string) {
	e.mu.Lock()
	t, err := e.Get(id)
	if err != nil || (t.Job.State != "queued" && t.Job.State != "waiting") || e.save(&t, "running") != nil {
		e.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(e.ctx)
	e.active[id] = cancel
	e.mu.Unlock()
	defer cancel()
	var last time.Time
	report := func(phase string, done, total int64, unit string, result *Result) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if result == nil && done != total && time.Since(last) < 250*time.Millisecond {
			return nil
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		current, err := e.Get(id)
		if err != nil {
			return err
		}
		j := &current.Job
		if j.State != "running" {
			return context.Canceled
		}
		j.Phase = phase
		j.Progress = Progress{Done: strconv.FormatInt(done, 10), Unit: unit}
		if total >= 0 {
			n := strconv.FormatInt(total, 10)
			j.Progress.Total = &n
		}
		if result != nil {
			current.Results = append(current.Results, *result)
		}
		j.Updated = time.Now().UTC()
		if err = e.db.Batch(ctx, store.Change{Bucket: "tasks", ID: id, Value: current}); err != nil {
			return err
		}
		if time.Since(last) >= 250*time.Millisecond {
			last = time.Now()
			_ = e.bus.Publish("job.progress", "", map[string]any{"id": id, "rev": j.Rev, "phase": phase, "progress": j.Progress})
		}
		return nil
	}
	err = e.run(ctx, t, report)
	var cancelled *Task
	var onCancel func(Task)
	defer func() {
		if cancelled != nil && onCancel != nil {
			onCancel(*cancelled)
		}
	}()
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.active, id)
	current, loadErr := e.Get(id)
	if loadErr != nil {
		return
	}
	switch current.Job.State {
	case "cancelling":
		_ = e.save(&current, "cancelled")
		cp := current
		cancelled = &cp
		onCancel = e.onCancel
		return
	case "paused", "queued":
		return
	}
	state := "succeeded"
	if err == nil && current.Job.Kind == "cinema.plan" {
		var ref struct{ ID, Rev string }
		if err = e.db.Load(ctx, "cinema-plans", id, &ref); err == nil {
			current.Job.Plan = &PlanRef{ref.ID, ref.Rev}
		}
	}
	if err == nil && (current.Job.Kind == "tools.media" || current.Job.Kind == "diagnostics.export") {
		var artifact Artifact
		err = e.db.Load(ctx, "artifacts", id, &artifact)
		if err == nil {
			current.Job.Artifact = &artifact
		}
	}
	if errors.Is(err, Offline) {
		state = "waiting"
	} else if err != nil {
		state = "failed"
		current.Job.Problem = &Problem{"operation_failed", "Operation failed. Inspect results before retry.", true}
		var problem *Problem
		if errors.As(err, &problem) {
			current.Job.Problem = problem
		}
		for _, r := range current.Results {
			if r.Outcome == "ok" {
				state = "partial"
				break
			}
		}
	}
	_ = e.save(&current, state)
}
