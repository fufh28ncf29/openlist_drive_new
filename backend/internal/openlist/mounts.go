package openlist

import (
	"context"
	"encoding/json"
	"sort"
	"strconv"
	"time"
)

// Never serialize an upstream storage, its addition, or arbitrary driver
// error text into an API response. All three may contain credentials.
const davMarker = "drive-webdav-v1"
const systemLocalMarker = "drive-managed-v1"

type Storage struct {
	ID      string            `json:"id"`
	Rev     string            `json:"rev"`
	Driver  string            `json:"driver"`
	Mount   string            `json:"mountPath"`
	Remark  string            `json:"remark,omitempty"`
	Enabled bool              `json:"enabled"`
	Status  string            `json:"status"`
	System  bool              `json:"system,omitempty"`
	Managed bool              `json:"managed"`
	Restore bool              `json:"imported"`
	Options map[string]string `json:"options"`
}

type rawStorage struct {
	ID                     uint
	Modified               time.Time
	Driver, Remark, Status string
	Disabled               bool
	Mount                  string `json:"mount_path"`
	Addition               string
	CacheExpiration        int `json:"cache_expiration"`
}

func isSystemLocalStorage(v rawStorage) bool {
	return v.Driver == "Local" && v.Mount == "/本机文件"
}

func (v rawStorage) public() Storage {
	system := isSystemLocalStorage(v)
	s := Storage{
		ID:      strconv.FormatUint(uint64(v.ID), 10),
		Rev:     strconv.FormatInt(v.Modified.UnixNano(), 10),
		Driver:  v.Driver,
		Mount:   v.Mount,
		Enabled: !v.Disabled,
		System:  system,
		Options: map[string]string{},
		Status:  "error",
	}
	if v.Remark != "" && v.Remark != restoreMarker && v.Remark != davMarker && v.Remark != systemLocalMarker {
		s.Remark = v.Remark
	}
	if v.Disabled {
		s.Status = "disabled"
	} else if v.Status == "work" {
		s.Status = "loaded"
	}
	if !system {
		s.Options["cacheMinutes"] = strconv.Itoa(v.CacheExpiration)
		s.Managed = true
		s.Restore = true
	}
	if v.Driver == "WebDav" && v.Remark == davMarker {
		var a struct{ Address, Username string }
		if json.Unmarshal([]byte(v.Addition), &a) == nil {
			if address, err := Base(a.Address); err == nil {
				s.Managed = true
				s.Restore = false
				s.Options = map[string]string{
					"address":  address,
					"username": a.Username,
				}
			}
		}
	}
	return s
}

func (c Client) Storages(ctx context.Context) ([]Storage, error) {
	out := []Storage{}
	for i := 1; i <= 100; i++ {
		var v struct {
			Content []rawStorage
			Total   *int
		}
		if err := c.call(ctx, "/api/admin/storage/list?page="+strconv.Itoa(i)+"&per_page=100", nil, &v); err != nil {
			return nil, err
		}
		if v.Total == nil {
			return nil, ErrUpstream
		}
		for _, s := range v.Content {
			out = append(out, s.public())
		}
		if len(out) == *v.Total {
			return out, nil
		}
		if len(out) > *v.Total || len(v.Content) == 0 {
			break
		}
	}
	return nil, ErrUpstream
}

func (c Client) Drivers(ctx context.Context) ([]string, error) {
	var names []string
	err := c.call(ctx, "/api/admin/driver/names", nil, &names)
	sort.Strings(names)
	return names, err
}

func (c Client) LoadAllStorages(ctx context.Context) error {
	return c.call(ctx, "/api/admin/storage/load_all", struct{}{}, nil)
}

func (c Client) SaveDAV(ctx context.Context, id uint64, mount, address, user, pass string) (Storage, error) {
	addition, err := json.Marshal(map[string]string{"vendor": "other", "address": address, "username": user, "password": pass, "root_folder_path": "/"})
	if err != nil {
		return Storage{}, err
	}
	body := map[string]any{"driver": "WebDav", "addition": string(addition), "mount_path": mount, "remark": davMarker, "web_proxy": true, "webdav_policy": "native_proxy"}
	var result struct{ ID uint64 }
	if id == 0 {
		if err := c.call(ctx, "/api/admin/storage/create", body, &result); err != nil {
			return Storage{}, err
		}
		id = result.ID
	} else {
		body["id"] = id
		if err := c.call(ctx, "/api/admin/storage/update", body, nil); err != nil {
			return Storage{}, err
		}
	}
	var saved rawStorage
	if err := c.call(ctx, "/api/admin/storage/get?id="+strconv.FormatUint(id, 10), nil, &saved); err != nil {
		return Storage{}, err
	}
	if id == 0 || uint64(saved.ID) != id || saved.Mount != mount {
		return Storage{}, ErrUpstream
	}
	return saved.public(), nil
}

func (c Client) RemoveDAV(ctx context.Context, id uint64) error {
	return c.call(ctx, "/api/admin/storage/delete?id="+strconv.FormatUint(id, 10), struct{}{}, nil)
}
