// Package diagnostics projects only safe, structured fields. Never export
// job inputs/results, account data, raw errors, paths or upstream headers.
package diagnostics

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type Export struct {
	Since *time.Time `json:"since"`
	Logs  *bool      `json:"includeLogs"`
	Audit *bool      `json:"includeAudit"`
}
type Log struct {
	At      time.Time `json:"at"`
	Level   string    `json:"level"`
	Module  string    `json:"module"`
	Message string    `json:"message"`
	Request string    `json:"requestId,omitempty"`
}
type Audit struct {
	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	Resource string    `json:"resourceId,omitempty"`
	Outcome  string    `json:"outcome"`
	Request  string    `json:"requestId"`
}
type Snapshot struct {
	Logs  []Log
	Audit []Audit
}

func Read(ctx context.Context, db *store.Store, since *time.Time, job, level string) (Snapshot, error) {
	out := Snapshot{[]Log{}, []Audit{}}
	if job == "" && (level == "" || level == "info") {
		rows, err := store.All[Log](ctx, db, "runtime-log")
		if err != nil {
			return out, err
		}
		for _, row := range rows {
			if since == nil || !row.At.Before(*since) {
				out.Logs = append(out.Logs, row)
			}
		}
	}
	direct, err := store.All[Audit](ctx, db, "audit")
	if err != nil {
		return out, err
	}
	if job == "" {
		for _, a := range direct {
			if since == nil || !a.At.Before(*since) {
				out.Audit = append(out.Audit, a)
			}
		}
	}
	list, err := store.All[jobs.Task](ctx, db, "tasks")
	if err != nil {
		return out, err
	}
	for _, t := range list {
		j := t.Job
		if job != "" && job != j.ID || since != nil && j.Updated.Before(*since) {
			continue
		}
		severity := "info"
		if j.State == "failed" || j.State == "partial" {
			severity = "error"
		} else if j.State == "cancelled" || j.State == "waiting" {
			severity = "warn"
		}
		if level == "" || level == severity {
			out.Logs = append(out.Logs, Log{j.Updated, severity, j.Kind, j.State, j.ID})
		}
		out.Audit = append(out.Audit, Audit{j.Updated, j.Kind, j.ID, j.State, j.ID})
	}
	sort.SliceStable(out.Logs, func(i, j int) bool { return out.Logs[i].At.After(out.Logs[j].At) })
	sort.SliceStable(out.Audit, func(i, j int) bool { return out.Audit[i].At.After(out.Audit[j].At) })
	return out, nil
}
func Write(ctx context.Context, db *store.Store, dir, id string, v Export) error {
	snapshot, err := Read(ctx, db, v.Since, "", "")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "artifact-"+id)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		file.Close()
		if !committed {
			os.Remove(path)
		}
	}()
	z := zip.NewWriter(file)
	put := func(name string, data any) error {
		w, e := z.Create(name)
		if e != nil {
			return e
		}
		return json.NewEncoder(w).Encode(data)
	}
	if *v.Logs {
		if err = put("logs.json", snapshot.Logs); err != nil {
			return err
		}
	}
	if *v.Audit {
		if err = put("audit.json", snapshot.Audit); err != nil {
			return err
		}
	}
	if err = z.Close(); err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	a := jobs.Artifact{ID: id, Name: "diagnostics.zip", Mime: "application/zip", Size: strconv.FormatInt(info.Size(), 10), Expires: time.Now().UTC().Add(24 * time.Hour)}
	err = db.Batch(ctx, store.Change{Bucket: "artifacts", ID: id, Value: a})
	committed = err == nil
	return err
}
