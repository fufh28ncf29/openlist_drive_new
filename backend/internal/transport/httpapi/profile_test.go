package httpapi

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
)

func TestSealedProfile(t *testing.T) {
	a := archive{Mounts: []openlist.BackupMount{{Addition: "sample-only-private"}}}
	e, err := sealArchive(a, "test-only-password")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(e)
	if bytes.Contains(raw, []byte("sample-only-private")) {
		t.Fatal("unsealed")
	}
	if _, err = unseal(raw, "other-password"); err == nil {
		t.Fatal("accepted wrong password")
	}
	out, err := unseal(raw, "test-only-password")
	if err != nil || len(out.Mounts) != 1 || out.Mounts[0].Addition != a.Mounts[0].Addition {
		t.Fatal("round trip", err)
	}
	e.Body[0] ^= 1
	raw, _ = json.Marshal(e)
	if _, err = unseal(raw, "test-only-password"); err == nil {
		t.Fatal("accepted damage")
	}
	if _, err = unseal([]byte(`{"format":"glass-profile-v1","profile":{"entries":[]},"mounts":[]}`), ""); err == nil {
		t.Fatal("accepted plaintext mounts")
	}
}
