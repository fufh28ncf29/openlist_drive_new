package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/diagnostics"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transfer"
)

func audit(request, action, outcome string) store.Change {
	return save("audit", request, diagnostics.Audit{At: time.Now().UTC(), Request: request, Action: action, Outcome: outcome})
}
func (s *server) diagnostics(w response, r *http.Request, p []string, key string) {
	ctx := r.Context()
	if r.Method == "POST" {
		var clear diagnostics.Clear
		var export diagnostics.Export
		kind := "diagnostics.export"
		var dst any = &export
		if p[0] == "cache" {
			dst = &clear
			kind = "cache.clear"
		}
		raw, ok := decodeBody(w, r, dst)
		if !ok {
			return
		}
		if kind == "cache.clear" && !clear.Valid() || kind == "diagnostics.export" && (export.Logs == nil || export.Audit == nil || !*export.Logs && !*export.Audit) {
			workError(w, os.ErrInvalid)
			return
		}
		j, err := s.work.engine.Apply(key, raw, func() (jobs.Task, string, error) { return jobs.Create(kind, "", dst, nil) })
		if err != nil {
			workError(w, err)
			return
		}
		w.send(202, "data", j)
		return
	}
	q := r.URL.Query()
	if p[0] == "cache" {
		if len(q) != 0 {
			w.fail(400, "invalid_request")
			return
		}
		c, err := diagnostics.Inspect(ctx, s.Store, s.work.temp, diagnostics.Clear{})
		if err != nil {
			workError(w, err)
			return
		}
		w.send(200, "data", c)
		return
	}
	fields := "limit, cursor"
	if p[1] == "logs" {
		fields += ", level, since, jobId"
	}
	if !queryOK(q, fields) || q.Has("level") && !allowed("info, warn, error", q.Get("level")) {
		w.fail(400, "invalid_request")
		return
	}
	var since *time.Time
	if q.Has("since") {
		t, err := time.Parse(time.RFC3339Nano, q.Get("since"))
		if err != nil {
			workError(w, os.ErrInvalid)
			return
		}
		since = &t
	}
	data, err := diagnostics.Read(ctx, s.Store, since, q.Get("jobId"), q.Get("level"))
	if err != nil {
		workError(w, err)
		return
	}
	if p[1] == "logs" {
		pageOf(w, r, data.Logs)
	} else {
		pageOf(w, r, data.Audit)
	}
}
func (s *server) runDiagnostics(ctx context.Context, env transfer.Env, t jobs.Task) error {
	if t.Job.Kind == "cache.clear" {
		var v diagnostics.Clear
		if json.Unmarshal(t.Input, &v) != nil || !v.Valid() {
			return os.ErrInvalid
		}
		_, err := diagnostics.Inspect(ctx, s.Store, env.Temp, v)
		return err
	}
	var v diagnostics.Export
	if json.Unmarshal(t.Input, &v) != nil || v.Logs == nil || v.Audit == nil {
		return os.ErrInvalid
	}
	return diagnostics.Write(ctx, s.Store, env.Temp, t.Job.ID, v)
}
