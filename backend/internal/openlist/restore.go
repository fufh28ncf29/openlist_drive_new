package openlist

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"time"
)

const restoreMarker = "drive-restore-v1"

// Restore only client-side storage settings. Never copy an upstream ID,
// status, remark, redirect proxy, account or server-wide authentication.
type BackupMount struct {
	Driver          string `json:"driver"`
	Mount           string `json:"mount_path"`
	Addition        string `json:"addition"`
	Order           int    `json:"order"`
	CacheExpiration int    `json:"cache_expiration"`
	DisableIndex    bool   `json:"disable_index"`
	EnableSign      bool   `json:"enable_sign"`
	OrderBy         string `json:"order_by"`
	OrderDirection  string `json:"order_direction"`
	ExtractFolder   string `json:"extract_folder"`
	ProxyRange      bool   `json:"proxy_range"`
}

func (c Client) Restore(ctx context.Context, in BackupMount) (Storage, error) {
	body := struct {
		BackupMount
		Remark string `json:"remark"`
		Proxy  bool   `json:"web_proxy"`
		Policy string `json:"webdav_policy"`
	}{in, restoreMarker, true, "native_proxy"}
	var result struct{ ID uint64 }
	err := c.call(ctx, "/api/admin/storage/create", body, &result)
	if err != nil || result.ID == 0 {
		// OpenList can persist the record before Init fails. Report the
		// actual row instead of retrying a potentially successful write.
		list, check := c.Storages(ctx)
		if check == nil {
			for _, v := range list {
				if v.Restore && v.Driver == in.Driver && v.Mount == in.Mount {
					return v, nil
				}
			}
		}
		return Storage{}, ErrUpstream
	}
	var row rawStorage
	err = c.call(ctx, "/api/admin/storage/get?id="+strconv.FormatUint(result.ID, 10), nil, &row)
	if err != nil || uint64(row.ID) != result.ID || row.Mount != in.Mount || row.Driver != in.Driver || row.Remark != restoreMarker {
		return Storage{}, ErrUpstream
	}
	return row.public(), nil
}

func (c Client) ToggleMount(ctx context.Context, id uint64, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return c.call(ctx, "/api/admin/storage/"+action+"?id="+strconv.FormatUint(id, 10), struct{}{}, nil)
}

type DriverField struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Default  string `json:"default"`
	Options  string `json:"options"`
	Help     string `json:"help,omitempty"`
	Required bool   `json:"required"`
}

type DriverForm struct {
	Additional []DriverField `json:"additional"`
}

func (c Client) DriverForms(ctx context.Context) (map[string]DriverForm, error) {
	var forms map[string]DriverForm
	err := c.call(ctx, "/api/admin/driver/list", nil, &forms)
	return forms, err
}

var ErrRestored = errors.New("previous configuration restored")
var ErrUnconfirmed = errors.New("rollback unconfirmed")

func sameConfig(a, b string) bool {
	var x, y map[string]any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

// ReplaceAddition never copies credentials to a new endpoint. Keep the
// original storage's order, signing and cache policy, and verify the result.
func (c Client) ReplaceAddition(ctx context.Context, id uint64, in BackupMount, cache *int) (Storage, error) {
	var old struct {
		BackupMount
		ID       uint64
		Remark   string
		Disabled bool
	}
	path := "/api/admin/storage/get?id=" + strconv.FormatUint(id, 10)
	if err := c.call(ctx, path, nil, &old); err != nil {
		return Storage{}, err
	}
	if old.ID != id || old.Driver != in.Driver || old.Mount != in.Mount || old.Remark != restoreMarker || old.Disabled {
		return Storage{}, ErrUpstream
	}
	body := struct {
		BackupMount
		ID     uint64 `json:"id"`
		Remark string `json:"remark"`
		Proxy  bool   `json:"web_proxy"`
		Policy string `json:"webdav_policy"`
	}{old.BackupMount, id, restoreMarker, true, "native_proxy"}
	// A policy-only edit cannot modify any connection parameter.
	if cache != nil {
		body.CacheExpiration = *cache
	} else {
		body.Addition = in.Addition
	}
	var saved rawStorage
	if c.call(ctx, "/api/admin/storage/update", body, nil) == nil &&
		c.call(ctx, path, nil, &saved) == nil && uint64(saved.ID) == id &&
		saved.Mount == in.Mount && saved.Driver == in.Driver && saved.Remark == restoreMarker && saved.Status == "work" && (cache == nil || saved.CacheExpiration == *cache) {
		return saved.public(), nil
	}
	// OpenList may persist a failed Init. Restore the previous configuration.
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	body.BackupMount = old.BackupMount
	check := func() bool {
		var row rawStorage
		return c.call(recovery, path, nil, &row) == nil && uint64(row.ID) == id && row.Remark == restoreMarker &&
			row.Driver == old.Driver && row.Mount == old.Mount && !row.Disabled && row.Status == "work" &&
			row.CacheExpiration == old.CacheExpiration && sameConfig(row.Addition, old.Addition)
	}
	if !check() {
		_ = c.call(recovery, "/api/admin/storage/update", body, nil)
		if !check() {
			return Storage{}, ErrUnconfirmed
		}
	}
	return Storage{}, ErrRestored
}

// BackupStorage is used only for an explicitly requested encrypted export.
func (c Client) BackupStorage(ctx context.Context, v Storage) (BackupMount, error) {
	var row struct {
		BackupMount
		ID       uint64
		Disabled bool
	}
	id, err := strconv.ParseUint(v.ID, 10, 64)
	if err != nil || !v.Managed || !v.Enabled || id == 0 {
		return BackupMount{}, ErrUpstream
	}
	if err = c.call(ctx, "/api/admin/storage/get?id="+v.ID, nil, &row); err != nil || row.ID != id || row.Driver != v.Driver || row.Mount != v.Mount || row.Disabled {
		return BackupMount{}, ErrUpstream
	}
	return row.BackupMount, nil
}
