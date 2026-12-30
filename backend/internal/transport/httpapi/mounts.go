package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type davInput struct {
	Driver  string          `json:"driver"`
	Mount   string          `json:"mountPath"`
	Enabled bool            `json:"enabled"`
	Options json.RawMessage `json:"options"`
	Secrets json.RawMessage `json:"secrets"`
}

func (s *server) mounts(w response, r *http.Request, route, site string, v store.Site, a *session, raw []byte) (int, any) {
	ctx := r.Context()
	if _, ok := s.requireAdmin(ctx, w, site, v, a); !ok {
		return 0, nil
	}
	s.mountMu.Lock()
	defer s.mountMu.Unlock()
	if route == "offline-tools" {
		tools, err := a.client.OfflineTools(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		return 200, tools
	}
	if route == "archive-extensions" {
		exts, err := a.client.ArchiveExtensions(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		return 200, exts
	}
	if route == "drivers" {
		names, err := a.client.Drivers(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		forms, err := a.client.DriverForms(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		out := []map[string]any{}
		for _, name := range names {
			fields := []map[string]any{}
			if name == "WebDav" {
				for _, key := range []string{"address", "username", "password"} {
					kind := "text"
					if key == "password" {
						kind = "secret"
					}
					fields = append(fields, map[string]any{"name": key, "type": kind, "required": true})
				}
			}
			form := forms[name]
			additional := form.Additional
			okRestore := !sandboxRestrictedDriver(name)
			reasonCode, reason := driverRestriction(name)
			item := map[string]any{
				"name":        name,
				"fields":      fields,
				"proxyStream": true,
				"webdavProxy": true,
				"writable":    site == "local" && name == "WebDav",
				"restorable":  okRestore,
				"supported":   okRestore,
				"common":      form.Common,
				"additional":  additional,
			}
			if reasonCode != "" {
				item["reasonCode"] = reasonCode
			}
			if reason != "" {
				item["unsupportedReason"] = reason
			}
			if g := driverGuideFor(name, additional); g != nil {
				item["guide"] = g
			}
			out = append(out, item)
		}
		return 200, out
	}
	if site == "local" && !s.LocalKernel {
		w.fail(403, "forbidden")
		return 0, nil
	}
	if route == "storages-reload" {
		if len(raw) != 0 && wire.Object(raw, &struct{}{}) != nil {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		if err := a.client.LoadAllStorages(ctx); err != nil {
			remoteError(w, err)
			return 0, nil
		}
		s.started = time.Now()
		return 200, map[string]bool{"ok": true}
	}
	list, err := a.client.Storages(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if route == "restore" {
		return restoreMount(w, r, a.client, list, raw)
	}
	if route == "storages" && r.Method == "GET" {
		pageOf(w, r, list)
		return 0, nil
	}
	var current openlist.Storage
	var id uint64
	if route == "storage" {
		parts := strings.Split(r.URL.Path, "/")
		key := parts[len(parts)-1]
		for _, v := range list {
			if v.ID == key {
				current = v
				break
			}
		}
		if current.ID == "" {
			w.fail(404, "not_found")
			return 0, nil
		}
		if r.Method == "GET" {
			return 200, current
		}
		if current.System || !current.Managed {
			w.fail(403, "forbidden")
			return 0, nil
		}
		if !precondition(w, r, current.Rev) {
			return 0, nil
		}
		id, err = strconv.ParseUint(current.ID, 10, 64)
		if err != nil || id == 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		tasks, err := s.work.engine.List()
		if err != nil {
			workError(w, err)
			return 0, nil
		}
		for _, task := range tasks {
			if _, ok := task.Owners[site]; ok && !allowed("failed, cancelled, partial, succeeded", task.Job.State) {
				w.fail(409, "conflict")
				return 0, nil
			}
		}
	}
	if r.Method == "DELETE" {
		if len(raw) != 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		if err = a.client.RemoveDAV(ctx, id); err != nil {
			remoteError(w, err)
			return 0, nil
		}
		if err = s.Store.ForgetMount(ctx, site, current.Mount); err != nil {
			workError(w, err)
			return 0, nil
		}
		return 200, map[string]bool{"ok": true}
	}
	if id != 0 {
		var toggle struct {
			Enabled *bool `json:"enabled"`
		}
		if wire.Object(raw, &toggle) == nil && toggle.Enabled != nil {
			if *toggle.Enabled != current.Enabled {
				if err := a.client.ToggleMount(ctx, id, *toggle.Enabled); err != nil {
					remoteError(w, err)
					return 0, nil
				}
				s.started = time.Now()
			}
			return 200, map[string]bool{"ok": true}
		}
		if current.Restore {
			var in openlist.BackupMount
			var policy struct {
				Cache *int `json:"cacheMinutes"`
			}
			if wire.Object(raw, &policy) == nil && policy.Cache != nil {
				if *policy.Cache < 0 || *policy.Cache > 525600 {
					w.fail(422, ReasonInvalidConfig)
					return 0, nil
				}
				in.Mount, in.Driver = current.Mount, current.Driver
			} else if wire.Object(raw, &in) != nil || in.Driver != current.Driver || in.Mount != current.Mount {
				w.fail(422, ReasonInvalidConfig)
				return 0, nil
			} else if reason := validateBackupMountReason(in, nil); reason != "" {
				w.fail(422, reason)
				return 0, nil
			} else if !sourceReady(in, list) {
				w.fail(409, "source_unavailable")
				return 0, nil
			} else {
				policy.Cache = nil
			}
			result, err := a.client.ReplaceAddition(ctx, id, in, policy.Cache)
			if err != nil {
				switch err {
				case openlist.ErrRestored:
					w.fail(409, "config_restored")
				case openlist.ErrUnconfirmed:
					w.fail(502, "rollback_unknown")
				default:
					remoteError(w, err)
				}
				return 0, nil
			}
			if policy.Cache != nil {
				return 200, result
			}
			if err = s.Store.ForgetMount(ctx, site, current.Mount); err != nil {
				workError(w, err)
				return 0, nil
			}
			s.started = time.Now()
			return 200, result
		}
		if !current.Enabled {
			w.fail(403, "forbidden")
			return 0, nil
		}
	}
	var in davInput
	var o struct {
		Address  string `json:"address"`
		Username string `json:"username"`
	}
	var secret struct {
		Password string `json:"password"`
	}
	if wire.Object(raw, &in) != nil || wire.Object(in.Options, &o) != nil || (in.Secrets != nil && wire.Object(in.Secrets, &secret) != nil) {
		w.fail(400, "invalid_request")
		return 0, nil
	}
	address, err := openlist.Base(o.Address)
	if in.Driver != "WebDav" || !in.Enabled || !files.Path(in.Mount) || strings.Count(in.Mount, "/") != 1 || len(in.Mount) < 2 || len(in.Mount) > 256 || strings.TrimSpace(o.Username) == "" || err != nil || !strings.HasPrefix(address, "https://") {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	status := 201
	if id != 0 {
		status = 200
		// Never forward an existing password to a new identity or host.
		if current.Mount != in.Mount || current.Options["address"] != address || current.Options["username"] != o.Username {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		if in.Secrets == nil {
			return 200, current
		}
	} else {
		for _, v := range list {
			if v.Mount == in.Mount {
				w.fail(409, "conflict")
				return 0, nil
			}
		}
	}
	if secret.Password == "" {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	result, err := a.client.SaveDAV(ctx, id, in.Mount, address, o.Username, secret.Password)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	s.started = time.Now()
	return status, result
}
