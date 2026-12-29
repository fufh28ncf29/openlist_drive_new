package openlist

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"time"
)

const restoreMarker = "drive-restore-v1"

// BackupMount carries storage settings for official JSON backup restore and
// dynamic driver creation without copying upstream IDs or server-wide secrets.
type BackupMount struct {
	Driver          string `json:"driver"`
	Mount           string `json:"mount_path"`
	Addition        string `json:"addition"`
	Disabled        bool   `json:"disabled,omitempty"`
	Remark          string `json:"remark,omitempty"`
	Order           int    `json:"order"`
	CacheExpiration int    `json:"cache_expiration"`
	DisableIndex    bool   `json:"disable_index"`
	EnableSign      bool   `json:"enable_sign"`
	OrderBy         string `json:"order_by"`
	OrderDirection  string `json:"order_direction"`
	ExtractFolder   string `json:"extract_folder"`
	WebProxy        *bool  `json:"web_proxy,omitempty"`
	WebdavPolicy    string `json:"webdav_policy,omitempty"`
	DownProxyURL    string `json:"down_proxy_url,omitempty"`
	ProxyRange      bool   `json:"proxy_range"`
	AllowLanHTTP    bool   `json:"allowLanHttp,omitempty"`
}

func safeWebdavPolicy(policy string) string {
	switch policy {
	case "302_redirect", "use_proxy_url", "native_proxy":
		return policy
	default:
		return "native_proxy"
	}
}

func safeRemark(remark string) string {
	remark = strings.TrimSpace(remark)
	if remark == "" || len(remark) > 512 || remark == systemLocalMarker || remark == davMarker {
		return restoreMarker
	}
	return remark
}

func (c Client) Restore(ctx context.Context, in BackupMount) (Storage, error) {
	proxy := true
	if in.WebProxy != nil {
		proxy = *in.WebProxy
	}
	remark := safeRemark(in.Remark)
	policy := safeWebdavPolicy(in.WebdavPolicy)
	payload := in
	payload.AllowLanHTTP = false
	payload.Remark = remark
	payload.WebProxy = &proxy
	payload.WebdavPolicy = policy

	var result struct{ ID uint64 }
	err := c.call(ctx, "/api/admin/storage/create", payload, &result)
	if err != nil || result.ID == 0 {
		// OpenList can persist the record before Init fails. Report the
		// actual row instead of retrying a potentially successful write.
		list, check := c.Storages(ctx)
		if check == nil {
			for _, v := range list {
				if !v.System && v.Driver == in.Driver && v.Mount == in.Mount {
					if in.Disabled && v.Enabled {
						if id, parseErr := strconv.ParseUint(v.ID, 10, 64); parseErr == nil && id > 0 {
							_ = c.ToggleMount(ctx, id, false)
							if refreshed, err2 := c.getStorage(ctx, id); err2 == nil {
								return refreshed, nil
							}
						}
					}
					return v, nil
				}
			}
		}
		return Storage{}, ErrUpstream
	}
	if in.Disabled {
		_ = c.ToggleMount(ctx, result.ID, false)
	}
	row, err := c.getStorageRaw(ctx, result.ID)
	if err != nil || uint64(row.ID) != result.ID || row.Mount != in.Mount || row.Driver != in.Driver {
		return Storage{}, ErrUpstream
	}
	return row.public(), nil
}

func (c Client) getStorageRaw(ctx context.Context, id uint64) (rawStorage, error) {
	var row rawStorage
	err := c.call(ctx, "/api/admin/storage/get?id="+strconv.FormatUint(id, 10), nil, &row)
	return row, err
}

func (c Client) getStorage(ctx context.Context, id uint64) (Storage, error) {
	row, err := c.getStorageRaw(ctx, id)
	if err != nil {
		return Storage{}, err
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
	Common     []DriverField `json:"common,omitempty"`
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
// original storage's order, signing, remark and policy, and verify the result.
func (c Client) ReplaceAddition(ctx context.Context, id uint64, in BackupMount, cache *int) (Storage, error) {
	var old struct {
		BackupMount
		ID       uint64 `json:"id"`
		Disabled bool   `json:"disabled"`
	}
	path := "/api/admin/storage/get?id=" + strconv.FormatUint(id, 10)
	if err := c.call(ctx, path, nil, &old); err != nil {
		return Storage{}, err
	}
	if old.ID != id || old.Driver != in.Driver || old.Mount != in.Mount || (old.Driver == "Local" && old.Mount == "/本机文件") {
		return Storage{}, ErrUpstream
	}
	body := old.BackupMount
	body.AllowLanHTTP = false
	if body.WebdavPolicy == "" {
		body.WebdavPolicy = "native_proxy"
	}
	if body.WebProxy == nil {
		proxy := true
		body.WebProxy = &proxy
	}
	// A policy-only edit cannot modify any connection parameter.
	if cache != nil {
		body.CacheExpiration = *cache
	} else {
		body.Addition = in.Addition
	}
	reqBody := struct {
		BackupMount
		ID       uint64 `json:"id"`
		Disabled bool   `json:"disabled"`
	}{body, id, old.Disabled}

	var saved rawStorage
	okState := func(r rawStorage) bool {
		if old.Disabled {
			return r.Disabled
		}
		return !r.Disabled && r.Status == "work"
	}
	if c.call(ctx, "/api/admin/storage/update", reqBody, nil) == nil &&
		c.call(ctx, path, nil, &saved) == nil && uint64(saved.ID) == id &&
		saved.Mount == in.Mount && saved.Driver == in.Driver && okState(saved) && (cache == nil || saved.CacheExpiration == *cache) {
		return saved.public(), nil
	}
	// OpenList may persist a failed Init. Restore the previous configuration.
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer cancel()
	reqBody.BackupMount = old.BackupMount
	reqBody.BackupMount.AllowLanHTTP = false
	check := func() bool {
		var row rawStorage
		return c.call(recovery, path, nil, &row) == nil && uint64(row.ID) == id &&
			row.Driver == old.Driver && row.Mount == old.Mount && okState(row) &&
			row.CacheExpiration == old.CacheExpiration && sameConfig(row.Addition, old.Addition)
	}
	if !check() {
		_ = c.call(recovery, "/api/admin/storage/update", reqBody, nil)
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
	if err != nil || !v.Managed || v.System || !v.Enabled || id == 0 {
		return BackupMount{}, ErrUpstream
	}
	if err = c.call(ctx, "/api/admin/storage/get?id="+v.ID, nil, &row); err != nil || row.ID != id || row.Driver != v.Driver || row.Mount != v.Mount || row.Disabled {
		return BackupMount{}, ErrUpstream
	}
	return row.BackupMount, nil
}
