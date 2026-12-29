package syncer

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/events"
	"golang.org/x/text/unicode/norm"
)

func Execute(ctx context.Context, db *store.Store, bus *events.Bus, env transfer.Env, run Run, report jobs.Report) error {
	var binding Binding
	if err := db.Load(ctx, "rules", run.ID, &binding); err != nil {
		return err
	}
	r := binding.Rule
	if r.Rev != run.Rev || !r.Enabled || env.Roots[r.Local.Root].Path != binding.Root {
		return store.ErrRevision
	}
	root, err := env.Open(r.Local, r.Direction != "upload" && !run.Dry)
	if err != nil {
		return err
	}
	defer root.Close()
	x := Runner{db, bus, env, r, env.Clients[r.Remote.Site], root}
	old := baseline{}
	if r.Anchor != nil {
		if err = db.Load(ctx, "anchors", r.ID, &old); err != nil {
			return err
		}
	}
	now, err := x.snapshot(ctx, old)
	if err != nil {
		return err
	}
	keys := map[string]bool{}
	for k := range now {
		keys[k] = true
	}
	for k := range old {
		keys[k] = true
	}
	conflicts, err := store.All[Conflict](ctx, db, "conflicts")
	if err != nil {
		return err
	}
	pending := map[string]Conflict{}
	for _, v := range conflicts {
		if v.RuleID == r.ID {
			pending[v.Relative] = v
			keys[v.Relative] = true
		}
	}
	if run.Resolve != nil {
		f := run.Resolve
		p := now[f.Relative]
		if pending[f.Relative].Rev != f.Rev || p.L.Hash != str(f.Local) || p.R.Hash != str(f.Remote) {
			return store.ErrRevision
		}
		keys = map[string]bool{f.Relative: true}
	}
	ordered := make([]string, 0, len(keys))
	folded := map[string]string{}
	for k := range keys {
		name := strings.ToLower(norm.NFC.String(k))
		if prev, ok := folded[name]; ok && prev != k {
			return jobs.Conflict
		}
		folded[name] = k
		ordered = append(ordered, k)
	}
	sort.Strings(ordered)
	guard := unsafeDeletes(r, old, now)
	var changes []store.Change
	modified := map[string]pair{}
	eventsToSend := []map[string]string{}
	for i, k := range ordered {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := now[k]
		action := decide(r, old[k], p)
		reason := "both_changed"
		if run.Resolve != nil {
			action = run.Choice
			if removal(action, p) && (r.Delete != "trash" || action == "local" && r.Direction == "download" || action == "remote" && r.Direction == "upload") {
				return jobs.Conflict
			}
		} else if removal(action, p) && (guard || r.Delete != "trash" || pending[k].Reason == "delete_review") {
			action = "ask"
			reason = "delete_review"
		}
		tag := conflictKey(r.ID, k)
		if action == "ask" {
			if !run.Dry {
				conflict := Conflict{tag, events.ID(), r.ID, k, ptr(p.L.Hash), ptr(p.R.Hash), reason}
				changes = append(changes, store.Change{Bucket: "conflicts", ID: tag, Value: conflict})
				eventsToSend = append(eventsToSend, map[string]string{"id": tag, "op": "upsert", "rev": conflict.Rev})
			}
		} else if !run.Dry {
			if err = x.apply(ctx, k, action, p); err != nil {
				return err
			}
			if _, exists := pending[k]; exists {
				changes = append(changes, store.Change{Bucket: "conflicts", ID: tag})
				eventsToSend = append(eventsToSend, map[string]string{"id": tag, "op": "delete", "rev": events.ID()})
			}
			switch action {
			case "skip", "equal":
				old[k] = p
			default:
				modified[k] = p
			}
		}
		outcome := "ok"
		if action == "ask" || action == "skip" || run.Dry {
			outcome = "skipped"
		}
		var result *jobs.Result
		if action != "equal" {
			result = &jobs.Result{ID: tag, Label: action + " " + k, Outcome: outcome}
		}
		if err = report(action, int64(i+1), int64(len(ordered)), "items", result); err != nil {
			return err
		}
	}
	if run.Dry {
		return nil
	}
	if len(modified) > 0 {
		final, err := x.snapshot(ctx, now)
		if err != nil {
			return err
		}
		for k := range modified {
			p := final[k]
			if p.L.Hash != p.R.Hash {
				return jobs.Conflict
			}
			old[k] = p
		}
	}
	for k, p := range old {
		if p.L.Hash == "" && p.R.Hash == "" {
			delete(old, k)
		}
	}
	at := time.Now().UTC()
	anchor := events.ID()
	binding.Rule.Anchor = &anchor
	binding.Rule.Last = &at
	changes = append(changes, store.Change{Bucket: "rules", ID: r.ID, Value: binding}, store.Change{Bucket: "anchors", ID: r.ID, Value: old})
	if err = db.Batch(ctx, changes...); err != nil {
		return err
	}
	for _, v := range eventsToSend {
		_ = bus.Publish("sync.conflict.changed", "", v)
	}
	_ = bus.Publish("sync.rule.changed", "", map[string]string{"id": r.ID, "rev": r.Rev, "op": "upsert"})
	return nil
}

func removal(action string, p pair) bool {
	return One(action, "trashLocal", "trashRemote") || action == "local" && p.L.Hash == "" || action == "remote" && p.R.Hash == ""
}

// Treat empty sources and large batches as suspicious even after a successful
// listing. Keep each pending deletion under review across subsequent runs.
func unsafeDeletes(r Rule, old, now baseline) bool {
	left, right, moves := 0, 0, 0
	for k, p := range now {
		if !One(p.L.Hash, "", "dir") {
			left++
		}
		if !One(p.R.Hash, "", "dir") {
			right++
		}
		if removal(decide(r, old[k], p), p) {
			moves++
		}
	}
	return moves >= 10 || moves > 0 && (left == 0 || right == 0)
}
