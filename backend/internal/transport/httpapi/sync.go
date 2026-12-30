package httpapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	syncer "github.com/fufh28ncf29/openlist_drive_new/backend/internal/sync"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type scheduler struct {
	lock sync.Mutex
	done chan struct{}
	stop chan struct{}
}

func syncMethods(p []string) string {
	if len(p) == 1 && p[0] == "favorites" {
		return "GET"
	}
	if len(p) == 2 && p[0] == "favorites" && p[1] != "" {
		return "PUT, DELETE"
	}
	if len(p) < 2 || p[0] != "sync" {
		return ""
	}
	switch p[1] {
	case "rules":
		if len(p) == 2 {
			return "GET, POST"
		}
		if len(p) == 3 {
			return "GET, PUT, DELETE"
		}
		if len(p) == 4 && p[3] == "runs" {
			return "POST"
		}
	case "metadata":
		if len(p) == 2 {
			return "GET, PUT"
		}
		if len(p) == 3 && p[2] == "runs" {
			return "POST"
		}
	case "conflicts":
		if len(p) == 2 {
			return "GET"
		}
		if len(p) == 4 && p[3] == "resolve" {
			return "POST"
		}
	case "peers":
		if len(p) == 2 {
			return "GET"
		}
	}
	return ""
}
func precondition(w response, r *http.Request, rev string) bool {
	header := "If-Match"
	want := strconv.Quote(rev)
	if rev == "0" {
		header = "If-None-Match"
		want = "*"
	}
	if rev != "0" && r.Header.Get("If-None-Match") == "*" {
		w.fail(412, "revision_mismatch")
		return false
	}
	if r.Header.Get(header) == "" {
		w.fail(428, "precondition_required")
		return false
	}
	if len(r.Header.Values(header)) != 1 || r.Header.Get(header) != want {
		w.fail(412, "revision_mismatch")
		return false
	}
	return true
}
func (s *server) syncRequest(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if p[0] == "favorites" {
		s.favorites(w, r, p)
		return
	}
	if r.Method == "GET" {
		switch p[1] {
		case "rules":
			if len(p) == 3 {
				var b syncer.Binding
				if err := s.Store.Load(ctx, "rules", p[2], &b); err != nil {
					workError(w, err)
					return
				}
				w.Header().Set("ETag", strconv.Quote(b.Rule.Rev))
				w.send(200, "data", b.Rule)
				return
			}
			list, err := store.All[syncer.Binding](ctx, s.Store, "rules")
			if err != nil {
				workError(w, err)
				return
			}
			out := []syncer.Rule{}
			for _, b := range list {
				out = append(out, b.Rule)
			}
			pageOf(w, r, out)
		case "conflicts":
			list, err := store.All[syncer.Conflict](ctx, s.Store, "conflicts")
			if err != nil {
				workError(w, err)
				return
			}
			out := []syncer.Conflict{}
			for _, f := range list {
				if q := r.URL.Query().Get("ruleId"); q == "" || q == f.RuleID {
					out = append(out, f)
				}
			}
			pageOf(w, r, out)
		case "metadata", "peers":
			cfg, err := s.Store.ReplicaSettings(ctx)
			if err != nil {
				workError(w, err)
				return
			}
			if p[1] == "metadata" {
				w.Header().Set("ETag", strconv.Quote(cfg.Public.Rev))
				w.send(200, "data", cfg.Public)
			} else {
				peers, err := store.All[store.Peer](ctx, s.Store, "peers:"+cfg.Space)
				if err != nil {
					workError(w, err)
					return
				}
				w.send(200, "data", peers)
			}
		}
		return
	}
	raw, ok := read(w, r)
	if !ok {
		return
	}
	if r.Method == "POST" && len(p) > 2 {
		if len(raw) == 0 && p[1] == "metadata" {
			raw = []byte("{}")
		}
		job, err := s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) { return s.syncTask(ctx, p, raw) })
		if err != nil {
			workError(w, err)
			return
		}
		w.send(202, "data", job)
		return
	}
	if !s.clock.lock.TryLock() {
		w.fail(409, "conflict")
		return
	}
	defer s.clock.lock.Unlock()
	if p[1] == "metadata" {
		s.configureReplica(ctx, w, r, raw)
		return
	}
	var b syncer.Binding
	var changes []store.Change
	remove := r.Method == "DELETE"
	status := 200
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	if len(p) == 2 {
		status = 201
		var m memo
		err := s.Store.Load(ctx, "writes", key, &m)
		if err == nil && time.Since(m.At) < 24*time.Hour {
			if m.Hash != hash {
				w.fail(409, "conflict")
				return
			}
			w.send(201, "data", m.Value)
			return
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			workError(w, err)
			return
		}
		b.Rule.ID = events.ID()
	} else {
		if err := s.Store.Load(ctx, "rules", p[2], &b); err != nil {
			workError(w, err)
			return
		}
		if !precondition(w, r, b.Rule.Rev) {
			return
		}
	}
	if !remove {
		var v syncer.RuleInput
		if wire.Object(raw, &v) != nil || !v.Valid() {
			w.fail(422, "validation_failed")
			return
		}
		root, ok := s.work.roots[v.Local.Root]
		if !ok || !root.Writable && v.Direction != "upload" {
			w.fail(403, "forbidden")
			return
		}
		if v.Direction != "download" {
			if err := s.writable(ctx, v.Remote.Site, v.Remote.Path); err != nil {
				workError(w, err)
				return
			}
		}
		owners, err := s.owners(ctx, []string{v.Remote.Site})
		if err != nil {
			workError(w, err)
			return
		}
		b.Rule.RuleInput = v
		b.Owner = owners[v.Remote.Site]
		b.Root = root.Path
		b.Rule.Rev = events.ID()
	}
	op := "upsert"
	if remove || len(p) == 3 {
		if remove || b.Rule.Anchor != nil {
			var old syncer.Binding
			if err := s.Store.Load(ctx, "rules", b.Rule.ID, &old); err != nil {
				workError(w, err)
				return
			}
			if remove || old.Rule.Local != b.Rule.Local || old.Rule.Remote != b.Rule.Remote || old.Owner != b.Owner || old.Root != b.Root {
				b.Rule.Anchor = nil
				b.Rule.Last = nil
				changes = append(changes, store.Change{Bucket: "anchors", ID: b.Rule.ID})
				list, err := store.All[syncer.Conflict](ctx, s.Store, "conflicts")
				if err != nil {
					workError(w, err)
					return
				}
				for _, v := range list {
					if v.RuleID == b.Rule.ID {
						changes = append(changes, store.Change{Bucket: "conflicts", ID: v.ID})
					}
				}
			}
		}
	}
	change := store.Change{Bucket: "rules", ID: b.Rule.ID, Value: b}
	if remove {
		change.Value = nil
		op = "delete"
	}
	if status == 201 {
		v, _ := json.Marshal(b.Rule)
		changes = append(changes, store.Change{Bucket: "writes", ID: key, Value: memo{hash, v, time.Now()}})
	}
	if err := s.Store.Batch(ctx, append(changes, change)...); err != nil {
		workError(w, err)
		return
	}
	s.refreshWatcher()
	_ = s.Bus.Publish("sync.rule.changed", w.id, map[string]string{"id": b.Rule.ID, "op": op, "rev": b.Rule.Rev})
	if remove {
		w.send(200, "data", map[string]bool{"ok": true})
		return
	}
	w.Header().Set("ETag", strconv.Quote(b.Rule.Rev))
	w.send(status, "data", b.Rule)
}

func (s *server) configureReplica(ctx context.Context, w response, r *http.Request, raw []byte) {
	cfg, err := s.Store.ReplicaSettings(ctx)
	if err != nil {
		workError(w, err)
		return
	}
	if !precondition(w, r, cfg.Public.Rev) {
		return
	}
	var in store.ReplicaInput
	if wire.Object(raw, &in) != nil || !syncer.ValidReplica(in) {
		w.fail(422, "validation_failed")
		return
	}
	if err := s.writable(ctx, in.Root.Site, in.Root.Path); err != nil {
		workError(w, err)
		return
	}
	owners, err := s.owners(ctx, []string{in.Root.Site})
	if err != nil {
		workError(w, err)
		return
	}
	owner := owners[in.Root.Site]
	space := fmt.Sprintf("%x", sha256.Sum256([]byte(owner+"\x00"+in.Root.Path)))
	if cfg.Public.Pending != "0" {
		if space != cfg.Space || cfg.Public.Device != in.Device {
			w.fail(409, "conflict")
			return
		}
		pending, err := store.All[store.Delta](ctx, s.Store, "out:"+cfg.Space)
		if err != nil {
			workError(w, err)
			return
		}
		for _, d := range pending {
			if !syncer.One(d.Scope, in.Scopes...) {
				w.fail(409, "conflict")
				return
			}
		}
	}
	if space != cfg.Space {
		cfg.Public.Last = nil
	}
	cfg.Public.ReplicaInput = in
	cfg.Public.Rev = events.ID()
	cfg.Owner, cfg.Space = owner, space
	if err = s.Store.Batch(ctx, store.Change{Bucket: "replica", ID: "config", Value: cfg}); err != nil {
		workError(w, err)
		return
	}
	w.Header().Set("ETag", strconv.Quote(cfg.Public.Rev))
	_ = s.Bus.Publish("sync.metadata.changed", w.id, cfg.Public)
	w.send(200, "data", cfg.Public)
}

func (s *server) syncTask(ctx context.Context, p []string, raw []byte) (jobs.Task, string, error) {
	bad := func(err error) (jobs.Task, string, error) { return jobs.Task{}, "", err }
	if p[1] == "metadata" {
		if wire.Object(raw, &struct{}{}) != nil {
			return bad(os.ErrInvalid)
		}
		cfg, err := s.Store.ReplicaSettings(ctx)
		if err != nil {
			return bad(err)
		}
		if !cfg.Public.Enabled {
			return bad(jobs.Conflict)
		}
		site := cfg.Public.Root.Site
		return jobs.Create("sync.metadata", site, cfg.Public.Rev, map[string]string{site: cfg.Owner})
	}
	run := syncer.Run{ID: p[2]}
	if p[1] == "conflicts" {
		var c syncer.Conflict
		var in struct {
			Rev    string `json:"rev"`
			Choice string `json:"choice"`
		}
		if wire.Object(raw, &in) != nil || !syncer.One(in.Choice, "local", "remote", "skip", "keepBoth") {
			return bad(os.ErrInvalid)
		}
		if err := s.Store.Load(ctx, "conflicts", p[2], &c); err != nil {
			return bad(err)
		}
		if c.Rev != in.Rev {
			return bad(store.ErrRevision)
		}
		run.ID, run.Choice, run.Resolve = c.RuleID, in.Choice, &c
	} else {
		var in struct {
			Dry *bool `json:"dryRun"`
		}
		if wire.Object(raw, &in) != nil || in.Dry == nil {
			return bad(os.ErrInvalid)
		}
		run.Dry = *in.Dry
	}
	var b syncer.Binding
	if err := s.Store.Load(ctx, "rules", run.ID, &b); err != nil {
		return bad(err)
	}
	if !b.Rule.Enabled {
		return bad(jobs.Conflict)
	}
	run.Rev = b.Rule.Rev
	site := b.Rule.Remote.Site
	return jobs.Create("sync.folder", site, run, map[string]string{site: b.Owner})
}

func (s *server) executeSync(ctx context.Context, env transfer.Env, t jobs.Task, report jobs.Report) error {
	s.clock.lock.Lock()
	defer s.clock.lock.Unlock()
	if t.Job.Kind == "sync.metadata" {
		var rev string
		cfg, err := s.Store.ReplicaSettings(ctx)
		if err != nil {
			return err
		}
		if json.Unmarshal(t.Input, &rev) != nil || rev != cfg.Public.Rev || !cfg.Public.Enabled {
			return store.ErrRevision
		}
		return syncer.Replicate(ctx, s.Store, s.Bus, env.Clients[t.Job.Site], cfg, report)
	}
	var run syncer.Run
	if err := json.Unmarshal(t.Input, &run); err != nil {
		return err
	}
	if err := syncer.Execute(ctx, s.Store, s.Bus, env, run, report); err != nil {
		return err
	}
	if !run.Dry {
		var b syncer.Binding
		if s.Store.Load(ctx, "rules", run.ID, &b) == nil {
			_ = s.refresh(ctx, env.Clients[t.Job.Site], t.Job.Site, b.Rule.Remote.Path, t.Job.ID)
			_ = s.Bus.Publish("files.changed", t.Job.ID, map[string]string{"siteId": t.Job.Site})
		}
	}
	return nil
}

func (s *server) schedule() {
	defer close(s.clock.done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	next := map[string]time.Time{}
	var cleanup time.Time
	for {
		select {
		case <-s.clock.stop:
			return
		case now := <-tick.C:
			if s.Suspended != nil && s.Suspended() {
				continue
			}
			if !now.Before(cleanup) {
				s.expireArtifacts(now)
				cleanup = now.Add(time.Hour)
			}
			rules, err := store.All[syncer.Binding](context.Background(), s.Store, "rules")
			if err != nil {
				continue
			}
			for _, b := range rules {
				r := b.Rule
				if !r.Enabled || r.Interval == 0 || now.Before(next[r.Rev]) {
					continue
				}
				delay := time.Duration(r.Interval) * time.Second
				if r.Last != nil && now.Before(r.Last.Add(delay)) {
					continue
				}
				next[r.Rev] = now.Add(delay)
				if _, a, err := s.lookup(context.Background(), r.Remote.Site); err != nil || a == nil {
					continue
				}
				busy := false
				list, err := s.work.engine.List()
				if err != nil {
					continue
				}
				for _, t := range list {
					if t.Job.Kind != "sync.folder" || !syncer.One(t.Job.State, "running", "queued", "paused", "waiting") {
						continue
					}
					var v syncer.Run
					if json.Unmarshal(t.Input, &v) == nil && v.ID == r.ID {
						busy = true
						break
					}
				}
				if busy {
					continue
				}
				key := fmt.Sprintf("schedule:%s:%d", r.Rev, now.Unix()/int64(r.Interval))
				raw := []byte(`{"dryRun":false}`)
				_, _ = s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) {
					return s.syncTask(context.Background(), []string{"sync", "rules", r.ID, "runs"}, raw)
				})
			}
		}
	}
}

func (s *server) refreshWatcher() {
	if s.work.syncWatcher == nil {
		return
	}
	rules, err := store.All[syncer.Binding](context.Background(), s.Store, "rules")
	if err != nil {
		return
	}
	dirs := map[string]string{}
	for _, b := range rules {
		r := b.Rule
		if !r.Enabled || r.Direction == "download" || b.Root == "" {
			continue
		}
		target := b.Root
		if r.Local.Relative != "" && r.Local.Relative != "." {
			target = target + string(os.PathSeparator) + r.Local.Relative
		}
		dirs[r.ID] = target
	}
	s.work.syncWatcher.SetRules(dirs)
}

func (s *server) triggerWatchedRule(ruleID string) {
	if s.Suspended != nil && s.Suspended() {
		return
	}
	ctx := context.Background()
	var b syncer.Binding
	if err := s.Store.Load(ctx, "rules", ruleID, &b); err != nil || !b.Rule.Enabled || b.Rule.Direction == "download" {
		return
	}
	if _, a, err := s.lookup(ctx, b.Rule.Remote.Site); err != nil || a == nil {
		return
	}
	list, err := s.work.engine.List()
	if err != nil {
		return
	}
	for _, t := range list {
		if t.Job.Kind != "sync.folder" || !syncer.One(t.Job.State, "running", "queued", "paused", "waiting") {
			continue
		}
		var v syncer.Run
		if json.Unmarshal(t.Input, &v) == nil && v.ID == ruleID {
			return
		}
	}
	key := fmt.Sprintf("fsnotify:%s:%d", b.Rule.Rev, time.Now().UnixMilli())
	raw := []byte(`{"dryRun":false}`)
	_, _ = s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) {
		return s.syncTask(ctx, []string{"sync", "rules", ruleID, "runs"}, raw)
	})
}

func (s *server) favorites(w response, r *http.Request, p []string) {
	ctx := r.Context()
	site := r.URL.Query().Get("siteId")
	var f store.File
	var err error
	if len(p) == 2 {
		f, err = s.Store.File(ctx, p[1])
		if err != nil {
			workError(w, err)
			return
		}
		site = f.Site
	}
	_, a, err := s.lookup(ctx, site)
	if err != nil {
		workError(w, err)
		return
	}
	if a == nil {
		w.fail(403, "forbidden")
		return
	}
	if len(p) == 1 {
		names, err := store.All[string](ctx, s.Store, "data:"+site+":favorites")
		if err != nil {
			workError(w, err)
			return
		}
		out := []store.File{}
		for _, name := range names {
			item, err := s.Store.ByPath(ctx, site, name)
			if err == nil {
				files.Describe(&item)
				item.Favorite = true
				out = append(out, item)
			}
		}
		pageOf(w, r, out)
		return
	}
	deleted := r.Method == "DELETE"
	if err = s.Store.RecordMetadata(ctx, site, "favorites", f.Path, f.Path, deleted); err != nil {
		workError(w, err)
		return
	}
	_ = s.Bus.Publish("files.changed", w.id, map[string]any{"siteId": site, "fileIds": []string{f.ID}})
	w.send(200, "data", map[string]bool{"ok": true})
}
