package httpapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

const sealedV1 = "openlist-drive-sealed-v1"

type archive struct {
	Profile store.Profile          `json:"profile"`
	Mounts  []openlist.BackupMount `json:"mounts"`
}

type envelope struct {
	Format string `json:"format"`
	Salt   []byte `json:"salt"`
	Nonce  []byte `json:"nonce"`
	Body   []byte `json:"body"`
}

func backupCipher(password string, salt []byte) (cipher.AEAD, error) {
	if len(password) < 10 || len(password) > 1024 || len(salt) != 16 {
		return nil, store.ErrRevision
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func sealArchive(a archive, password string) (envelope, error) {
	e := envelope{Format: sealedV1, Salt: make([]byte, 16)}
	rand.Read(e.Salt)
	g, err := backupCipher(password, e.Salt)
	if err != nil {
		return e, err
	}
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > 11<<20 {
		return e, store.ErrRevision
	}
	defer clear(raw)
	e.Nonce = make([]byte, g.NonceSize())
	rand.Read(e.Nonce)
	e.Body = g.Seal(nil, e.Nonce, raw, []byte(sealedV1))
	return e, nil
}

func unseal(raw []byte, password string) (archive, error) {
	var a archive
	var e envelope
	if json.Unmarshal(raw, &e) != nil {
		return a, store.ErrRevision
	}
	if e.Format == "glass-profile-v1" {
		var glass struct {
			Format  string        `json:"format"`
			Profile store.Profile `json:"profile"`
		}
		if wire.Object(raw, &glass) != nil || glass.Profile.Prefs != nil {
			return a, store.ErrRevision
		}
		a.Profile = glass.Profile
		return a, nil
	}
	if e.Format != sealedV1 || len(e.Body) < 16 {
		return a, store.ErrRevision
	}
	g, err := backupCipher(password, e.Salt)
	if err != nil || len(e.Nonce) != g.NonceSize() {
		return a, store.ErrRevision
	}
	plain, err := g.Open(nil, e.Nonce, e.Body, []byte(sealedV1))
	if err != nil {
		return a, err
	}
	defer clear(plain)
	err = json.Unmarshal(plain, &a)
	return a, err
}

type profileRequest struct {
	Site     string          `json:"siteId"`
	Password string          `json:"password"`
	Data     json.RawMessage `json:"archive"`
	Prefs    bool            `json:"preferences"`
	Mounts   bool            `json:"includeMounts"`
	Token    string          `json:"token"`
	Index    *int            `json:"index"`
}

func (s *server) profile(w response, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	raw, ok := read(w, r)
	if !ok {
		return
	}
	var in profileRequest
	if wire.Object(raw, &in) != nil {
		w.fail(422, "validation_failed")
		return
	}
	ctx := r.Context()
	site, session, err := s.lookup(ctx, in.Site)
	if err != nil || session == nil {
		w.fail(403, "forbidden")
		return
	}
	op := strings.TrimPrefix(r.URL.Path, "/v1/profile/")
	if in.Mounts || op == "mounts" || op == "mount" {
		if site.ID != "local" || !s.LocalKernel {
			w.fail(403, "forbidden")
			return
		}
		s.mountMu.Lock()
		defer s.mountMu.Unlock()
	}
	if op == "undo" {
		if err = s.Store.UndoProfile(ctx, site.ID); err != nil {
			w.fail(409, "conflict")
			return
		}
		w.send(200, "data", true)
		return
	}
	if op == "export" {
		var a archive
		a.Profile, err = s.Store.ExportProfile(ctx, site)
		if err != nil {
			workError(w, err)
			return
		}
		if in.Mounts {
			list, err := session.client.Storages(ctx)
			if err != nil {
				remoteError(w, err)
				return
			}
			for _, m := range list {
				if !m.Managed || !m.Enabled || !restorable(m.Driver) {
					continue
				}
				row, err := session.client.BackupStorage(ctx, m)
				if err != nil || !validBackupMount(row) {
					w.fail(409, "conflict")
					return
				}
				a.Mounts = append(a.Mounts, row)
			}
		}
		sealed, err := sealArchive(a, in.Password)
		if err != nil {
			w.fail(422, "validation_failed")
			return
		}
		w.send(200, "data", map[string]any{"archive": sealed, "mounts": len(a.Mounts), "entries": len(a.Profile.Entries), "skipped": a.Profile.Skipped})
		return
	}
	a, err := unseal(in.Data, in.Password)
	if err != nil {
		w.fail(422, "validation_failed")
		return
	}
	switch op {
	case "mounts":
		rows := []map[string]any{}
		for i, m := range a.Mounts {
			var config struct {
				Path string `json:"remote_path"`
			}
			if m.Driver == "Crypt" {
				_ = json.Unmarshal([]byte(m.Addition), &config)
			}
			rows = append(rows, map[string]any{"index": i, "driver": m.Driver, "mount_path": m.Mount, "source": config.Path})
		}
		w.send(200, "data", rows)
	case "mount":
		if in.Index == nil || *in.Index < 0 || *in.Index >= len(a.Mounts) {
			w.fail(422, "validation_failed")
			return
		}
		list, err := session.client.Storages(ctx)
		if err != nil {
			remoteError(w, err)
			return
		}
		body, _ := json.Marshal(a.Mounts[*in.Index])
		if code, v := restoreMount(w, r, session.client, list, body); code != 0 {
			w.send(code, "data", v)
		}
	default:
		if (op == "restore") != (in.Token != "") {
			w.fail(422, "validation_failed")
			return
		}
		plan, err := s.Store.RestoreProfile(ctx, site, a.Profile, in.Prefs, in.Token)
		if err != nil {
			workError(w, err)
			return
		}
		w.send(200, "data", map[string]any{"plan": plan, "source": a.Profile.Source, "target": site.Name, "mounts": len(a.Mounts), "omitted": a.Profile.Skipped, "preferences": a.Profile.Prefs})
	}
}
