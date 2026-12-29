package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

func (s *server) shares(w response, r *http.Request, site store.Site, a *session, raw []byte) (int, any) {
	if site.Kind != "remote" {
		w.fail(422, "capability_unavailable")
		return 0, nil
	}
	if a == nil {
		w.fail(403, "forbidden")
		return 0, nil
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(a.ctx, cancel)
	defer stop()
	me, err := a.client.Me(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if me.ID != site.Account || a.ctx.Err() != nil {
		w.fail(403, "forbidden")
		return 0, nil
	}
	switch r.Method {
	case "GET":
		page := 1
		if r.URL.Query().Has("page") {
			page, err = strconv.Atoi(r.URL.Query().Get("page"))
		}
		if err != nil || page < 1 || page > 100000 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		items, more, err := a.client.Shares(ctx, me, page)
		if err == openlist.ErrNotFound {
			err = openlist.ErrUnsupported
		}
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		if a.ctx.Err() == nil {
			return 200, map[string]any{"items": items, "more": more}
		}
	case "POST":
		var in struct {
			FileID   string `json:"fileId"`
			Rev      string `json:"rev"`
			Password string `json:"password"`
			Days     int    `json:"days"`
			Confirm  bool   `json:"confirm"`
		}
		if wire.Object(raw, &in) != nil || !in.Confirm || in.Days < 1 || in.Days > 30 ||
			len(in.Password) > 64 || (in.Password != "" && len(in.Password) < 4) {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		f, err := s.Store.File(ctx, in.FileID)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		if f.Site != site.ID || f.Rev != in.Rev {
			w.fail(412, "revision_mismatch")
			return 0, nil
		}
		item, err := a.client.ShareFile(ctx, me, f.Path, in.Password, in.Days)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		if a.ctx.Err() == nil {
			return 201, item
		}
	case "DELETE":
		// Revocation reduces exposure and remains available under read-only policy.
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if err := a.client.RevokeShare(ctx, me, id); err != nil {
			remoteError(w, err)
			return 0, nil
		}
		return 200, map[string]bool{"ok": true}
	}
	w.fail(403, "forbidden")
	return 0, nil
}
