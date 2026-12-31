package httpapi

import (
	"errors"
	"strings"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/cloudfiles"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/jobs"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

func TestCloudRootScope(t *testing.T) {
	m := cloudMount{ID: cloudID("site", "account", "/docs"), Path: "/docs", Site: "site"}
	f := store.File{ID: "id", Site: "site", Path: "/docs/a.txt", Rev: "1"}
	if !m.contains(f) || m.relative(f) != "a.txt" || len(m.ID) != 64 {
		t.Fatal("root mismatch")
	}
	token := m.token(f)
	other := m
	other.ID = cloudID("site", "another-account", m.Path)
	if other.token(f) == token {
		t.Fatal("account change retained previous identity")
	}
	f.Rev = "2"
	if m.token(f) == token {
		t.Fatal("stale revision accepted")
	}
	f.Rev = "1"
	f.Path = "/docs-old/a.txt"
	if m.contains(f) || m.token(f) == token {
		t.Fatal("matched a different directory")
	}
	f.Path, f.Site = "/docs/a.txt", "other"
	if m.contains(f) || m.token(f) == token {
		t.Fatal("site crossover")
	}
	for _, raw := range []string{"-1", "9223372036854775808", ""} {
		f.Size = &raw
		if _, err := cloudSize(f); !errors.Is(err, jobs.Conflict) {
			t.Fatal("invalid size accepted")
		}
	}
}

func TestCloudProblemRedactsDriverDetails(t *testing.T) {
	if cloudProblem(nil) != nil || !errors.Is(cloudProblem(jobs.Offline), jobs.Offline) {
		t.Fatal("lost waiting state")
	}
	for cause, code := range map[error]string{
		cloudfiles.ErrDirty:       "cloud_dirty",
		cloudfiles.ErrConflict:    "cloud_conflict",
		cloudfiles.ErrUnconfirmed: "cloud_unconfirmed",
		errors.New("private"):     "cloud_failed",
	} {
		var problem *jobs.Problem
		if !errors.As(cloudProblem(cause), &problem) || problem.Code != code || strings.Contains(problem.Message, "private") {
			t.Fatal("missing or unsafe job problem")
		}
	}
}
