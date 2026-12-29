package httpapi

import (
	"context"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/secrets"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"time"
)

type credentials struct {
	provider secrets.Provider
	stop     context.CancelFunc
	done     chan struct{}
}

func scope(site store.Site) string { return site.ID + "\x00" + site.Base + "\x00" + site.Account }

func (s *server) restoreCredentials() {
	ctx, cancel := context.WithCancel(context.Background())
	s.vault = credentials{secrets.ForProfile(s.DataDir), cancel, make(chan struct{})}
	go func() {
		defer close(s.vault.done)
		if s.vault.provider == nil {
			return
		}
		list, err := s.Store.Sites(ctx)
		if err != nil {
			return
		}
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
	}()
}
