package httpapi

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/media/books"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

const sealedV1 = "openlist-drive-sealed-v1"

var profileKeyID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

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

// resolveProfile resolves pending EPUB CFI entries against live indexed EPUB files
// outside any database write transaction. Unconfirmed mappings are skipped with an
// explicit reason and never guessed.
func (s *server) resolveProfile(ctx context.Context, site store.Site, p store.Profile) (store.Profile, store.ProfileMeta, error) {
	meta := store.ProfileMeta{}
	if len(p.Entries) == 0 || len(p.Entries) > 50000 {
		return p, meta, nil
	}
	skip := func(reason string) {
		meta.Skipped++
		if meta.Reasons == nil {
			meta.Reasons = map[string]int{}
		}
		meta.Reasons[reason]++
	}
	type cachedEPUB struct {
		idx    *books.EPUBIndex
		reason string
	}
	cache := map[string]cachedEPUB{}
	fingerprints := map[string]string{}
	var totalBytes int64
	const maxResolveBytes = 64 << 20
	loadEPUB := func(remotePath string) (*books.EPUBIndex, string, error) {
		if c, ok := cache[remotePath]; ok {
			return c.idx, c.reason, nil
		}
		if !strings.HasPrefix(remotePath, "/") || strings.ContainsAny(remotePath, "\\\x00") || path.Clean(remotePath) != remotePath {
			cache[remotePath] = cachedEPUB{reason: "invalid_entry"}
			return nil, "invalid_entry", nil
		}
		f, err := s.Store.ByPath(ctx, site.ID, remotePath)
		if errors.Is(err, sql.ErrNoRows) {
			cache[remotePath] = cachedEPUB{reason: "unindexed"}
			return nil, "unindexed", nil
		}
		if err != nil {
			return nil, "", err
		}
		fingerprints[remotePath] = f.ID + "\x00" + f.Rev
		if !strings.EqualFold(path.Ext(f.Path), ".epub") {
			cache[remotePath] = cachedEPUB{reason: "unsupported_format"}
			return nil, "unsupported_format", nil
		}
		if totalBytes >= maxResolveBytes {
			cache[remotePath] = cachedEPUB{reason: "unreadable_epub"}
			return nil, "unreadable_epub", nil
		}
		limit := min(int64(32<<20), maxResolveBytes-totalBytes)
		raw, err := s.fileBytes(ctx, f, limit, false)
		if err != nil {
			cache[remotePath] = cachedEPUB{reason: "unreadable_epub"}
			return nil, "unreadable_epub", nil
		}
		totalBytes += int64(len(raw))
		idx, err := books.ParseEPUBIndex(raw)
		if err != nil {
			cache[remotePath] = cachedEPUB{reason: "unreadable_epub"}
			return nil, "unreadable_epub", nil
		}
		cache[remotePath] = cachedEPUB{idx: idx}
		return idx, "", nil
	}

	resolved := make([]store.Entry, 0, len(p.Entries))
	for _, v := range p.Entries {
		switch v.Scope {
		case "highlights":
			var h struct {
				Chapter     string `json:"chapterId"`
				Page        *int   `json:"page"`
				Start       *int   `json:"start"`
				End         *int   `json:"end"`
				Quote       string `json:"quote"`
				Note        string `json:"note"`
				Color       string `json:"color"`
				CFI         string `json:"cfi"`
				ChapterHint string `json:"chapterHint"`
			}
			if json.Unmarshal(v.Value, &h) == nil && h.CFI != "" && h.Chapter == "" && h.Page == nil && h.Start == nil && h.End == nil {
				markID, remotePath, ok := strings.Cut(v.Key, ":")
				if !ok || !profileKeyID.MatchString(markID) || len(h.Quote) > 65536 || len(h.Note) > 65536 || len(h.Color) > 32 {
					skip("invalid_entry")
					continue
				}
				if books.ValidateCFI(h.CFI) != nil {
					skip("invalid_cfi")
					continue
				}
				idx, reason, err := loadEPUB(remotePath)
				if err != nil {
					return p, meta, err
				}
				if reason != "" {
					skip(reason)
					continue
				}
				loc, err := idx.ResolveCFI(h.CFI)
				if err != nil {
					skip("unconfirmed_cfi")
					continue
				}
				start, end := loc.Start, loc.End
				raw, err := json.Marshal(books.HighlightInput{
					Chapter: loc.ChapterID,
					Start:   &start,
					End:     &end,
					Quote:   h.Quote,
					Note:    h.Note,
					Color:   h.Color,
					CFI:     loc.CanonicalCFI,
				})
				if err != nil {
					return p, meta, err
				}
				resolved = append(resolved, store.Entry{Scope: v.Scope, Key: v.Key, Value: raw})
				continue
			}
		case "progress":
			var pr struct {
				Position  *int64 `json:"positionMs"`
				Duration  *int64 `json:"durationMs"`
				Chapter   string `json:"chapterId"`
				Page      *int   `json:"page"`
				Offset    *int   `json:"offset"`
				CFI       string `json:"cfi"`
				Completed *bool  `json:"completed"`
			}
			if json.Unmarshal(v.Value, &pr) == nil && pr.CFI != "" && pr.Chapter == "" && pr.Page == nil && pr.Position == nil {
				if pr.Completed == nil {
					skip("invalid_entry")
					continue
				}
				if books.ValidateCFI(pr.CFI) != nil {
					skip("invalid_cfi")
					continue
				}
				idx, reason, err := loadEPUB(v.Key)
				if err != nil {
					return p, meta, err
				}
				if reason != "" {
					skip(reason)
					continue
				}
				loc, err := idx.ResolveCFI(pr.CFI)
				if err != nil {
					skip("unconfirmed_cfi")
					continue
				}
				raw, err := json.Marshal(map[string]any{
					"chapterId": loc.ChapterID,
					"offset":    loc.Start,
					"cfi":       loc.CanonicalCFI,
					"completed": *pr.Completed,
				})
				if err != nil {
					return p, meta, err
				}
				resolved = append(resolved, store.Entry{Scope: v.Scope, Key: v.Key, Value: raw})
				continue
			}
		}
		resolved = append(resolved, v)
	}
	if len(fingerprints) > 0 {
		keys := make([]string, 0, len(fingerprints))
		for k := range fingerprints {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		h := sha256.New()
		for _, k := range keys {
			h.Write([]byte(k))
			h.Write([]byte{0})
			h.Write([]byte(fingerprints[k]))
			h.Write([]byte{'\n'})
		}
		meta.Fingerprint = hex.EncodeToString(h.Sum(nil))
	}
	p.Entries = resolved
	return p, meta, nil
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
	if op == "mount" && site.Locked != "" {
		w.fail(403, "forbidden")
		return
	}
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
				if m.System || !m.Managed || !m.Enabled || sandboxRestrictedDriver(m.Driver) {
					continue
				}
				row, err := session.client.BackupStorage(ctx, m)
				if err != nil {
					w.fail(409, "conflict")
					return
				}
				if !validBackupMount(row) {
					row.AllowLanHTTP = true
					if !validBackupMount(row) {
						w.fail(409, "conflict")
						return
					}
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
		resolved, meta, err := s.resolveProfile(ctx, site, a.Profile)
		if err != nil {
			workError(w, err)
			return
		}
		plan, err := s.Store.RestoreProfileWithMeta(ctx, site, resolved, in.Prefs, in.Token, meta)
		if err != nil {
			workError(w, err)
			return
		}
		w.send(200, "data", map[string]any{"plan": plan, "source": a.Profile.Source, "target": site.Name, "mounts": len(a.Mounts), "omitted": a.Profile.Skipped, "preferences": a.Profile.Prefs})
	}
}
