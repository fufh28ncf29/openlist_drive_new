package httpapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/nas"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
)

type credentials struct {
	provider secrets.Provider
	stop     context.CancelFunc
	done     chan struct{}
}

type nasVaultEntry struct {
	Scope    string `json:"scope"`
	Username string `json:"username,omitempty"`
	Enc      []byte `json:"enc"`
}

type savedNasSecret struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Token    string `json:"token,omitempty"`
}

func scope(site store.Site) string    { return site.ID + "\x00" + site.Base + "\x00" + site.Account }
func nasScope(svc nas.Service) string { return "nas:" + svc.ID + "\x00" + nas.ServiceFingerprint(svc) }

func (s *server) sealNasCreds(svc nas.Service, in openlist.Login) (store.Change, bool) {
	if s.vault.provider == nil {
		return store.Change{}, false
	}
	plain, err := json.Marshal(savedNasSecret{
		Username: in.Username,
		Password: in.Password,
		Token:    in.Token,
	})
	if err != nil {
		return store.Change{}, false
	}
	defer clear(plain)
	enc, err := s.vault.provider.Seal(nasScope(svc), plain)
	if err != nil {
		return store.Change{}, false
	}
	return store.Change{
		Bucket: "nas-vault",
		ID:     svc.ID,
		Value: nasVaultEntry{
			Scope:    nas.ServiceFingerprint(svc),
			Username: in.Username,
			Enc:      enc,
		},
	}, true
}

func (s *server) deleteNasCreds(serviceID string) store.Change {
	return store.Change{Bucket: "nas-vault", ID: serviceID}
}

func (s *server) savedNasInfo(ctx context.Context, svc nas.Service) (bool, string) {
	if s.vault.provider == nil {
		return false, ""
	}
	var entry nasVaultEntry
	if err := s.Store.Load(ctx, "nas-vault", svc.ID, &entry); err != nil {
		return false, ""
	}
	if entry.Scope != nas.ServiceFingerprint(svc) || len(entry.Enc) == 0 {
		return false, ""
	}
	return true, entry.Username
}

func (s *server) tryRestoreNasService(ctx context.Context, svc nas.Service) bool {
	if s.vault.provider == nil {
		return false
	}
	var entry nasVaultEntry
	if err := s.Store.Load(ctx, "nas-vault", svc.ID, &entry); err != nil {
		return false
	}
	if entry.Scope != nas.ServiceFingerprint(svc) || len(entry.Enc) == 0 {
		return false
	}
	plain, err := s.vault.provider.Open(nasScope(svc), entry.Enc)
	if err != nil || len(plain) == 0 {
		return false
	}
	var sec savedNasSecret
	err = json.Unmarshal(plain, &sec)
	clear(plain)
	if err != nil {
		return false
	}
	deadline, end := context.WithTimeout(ctx, 10*time.Second)
	defer end()
	auth, err := s.work.nas.Login(deadline, svc, openlist.Login{
		Username: sec.Username,
		Password: sec.Password,
		Token:    sec.Token,
	})
	if err != nil || auth.State != "authenticated" {
		return false
	}
	r := s.work.nas.Route(svc)
	r.HasSavedCreds = true
	if r.Username == "" {
		r.Username = entry.Username
	}
	_ = s.Bus.Publish("nas.route.changed", "", r)
	s.work.engine.Wake()
	return true
}

func (s *server) restoreCredentials() {
	ctx, cancel := context.WithCancel(context.Background())
	s.vault = credentials{secrets.ForProfile(s.DataDir), cancel, make(chan struct{})}
	go func() {
		defer close(s.vault.done)
		if s.vault.provider == nil {
			return
		}
		list, err := s.Store.Sites(ctx)
		if err == nil {
			for _, v := range list {
				if ctx.Err() != nil {
					return
				}
				if (v.Kind != "remote" && v.Kind != "webdav") || v.Account == "" {
					continue
				}
				var enc []byte
				if s.Store.Load(ctx, "vault", v.ID, &enc) != nil {
					continue
				}
				token, err := s.vault.provider.Open(scope(v), enc)
				if err != nil || len(token) == 0 {
					continue
				}
				c := openlist.Client{Base: v.Base, Token: string(token), DAV: v.Kind == "webdav", Locked: v.Locked}
				clear(token)
				deadline, end := context.WithTimeout(ctx, 10*time.Second)
				me, err := c.Me(deadline)
				end()
				if err != nil || me.ID != v.Account {
					continue
				}
				// A logout, endpoint change or account switch may race the probe.
				s.remote.mu.Lock()
				latest, err := s.Store.Sites(ctx)
				if err == nil && ctx.Err() == nil {
					for _, now := range latest {
						if now.ID == v.ID && now.Rev == v.Rev && s.remote.sessions[v.ID] == nil {
							live, revoke := context.WithCancel(ctx)
							s.remote.sessions[v.ID] = &session{c, live, revoke}
							_ = s.Bus.Publish("site.changed", "", map[string]string{"id": v.ID, "op": "upsert", "rev": v.Rev})
							s.work.engine.Wake()
						}
					}
				}
				s.remote.mu.Unlock()
			}
		}
		devices, err := store.All[nas.Device](ctx, s.Store, "devices")
		if err != nil {
			return
		}
		for _, d := range devices {
			for _, svc := range d.Services {
				if ctx.Err() != nil {
					return
				}
				if _, err := s.work.nas.Use(svc); err == nil {
					continue
				}
				s.tryRestoreNasService(ctx, svc)
			}
		}
	}()
}
