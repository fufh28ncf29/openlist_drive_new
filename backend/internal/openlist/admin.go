package openlist

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// PermissionNames matches OpenList's 16-bit User.Permission bitmask (bits 0..15).
var PermissionNames = []string{
	"see_hides",
	"access_without_password",
	"offline_download",
	"write",
	"rename",
	"move",
	"copy",
	"remove",
	"webdav_read",
	"webdav_write",
	"ftp_read",
	"ftp_write",
	"read_archives",
	"decompress",
	"share",
	"custom_share_id",
}

func DecodePermissions(mask int32) []string {
	out := []string{}
	for bit, name := range PermissionNames {
		if (mask>>uint(bit))&1 == 1 {
			out = append(out, name)
		}
	}
	return out
}

func EncodePermissions(names []string) (int32, bool) {
	var mask int32
	for _, name := range names {
		idx := slices.Index(PermissionNames, name)
		if idx < 0 {
			return 0, false
		}
		mask |= 1 << uint(idx)
	}
	return mask, true
}

func stableRev(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(h[:8])
}

type AdminUser struct {
	ID          string   `json:"id"`
	Rev         string   `json:"rev"`
	Username    string   `json:"username"`
	Role        string   `json:"role"`
	BasePath    string   `json:"basePath"`
	Disabled    bool     `json:"disabled"`
	Permission  int32    `json:"permission"`
	Permissions []string `json:"permissions"`
	OTP         bool     `json:"otp"`
}

type UserInput struct {
	Username    string   `json:"username"`
	Password    string   `json:"password,omitempty"`
	BasePath    string   `json:"basePath"`
	Disabled    bool     `json:"disabled"`
	Permissions []string `json:"permissions"`
}

type rawUser struct {
	ID         uint   `json:"id"`
	Username   string `json:"username"`
	Password   string `json:"password,omitempty"`
	BasePath   string `json:"base_path"`
	Role       int    `json:"role"`
	Disabled   bool   `json:"disabled"`
	Permission int32  `json:"permission"`
	SsoID      string `json:"sso_id,omitempty"`
	AllowLdap  bool   `json:"allow_ldap"`
	OTP        bool   `json:"otp,omitempty"`
}

func (u rawUser) public() AdminUser {
	base := u.BasePath
	if base == "" {
		base = "/"
	}
	role := roleName(u.Role)
	id := strconv.FormatUint(uint64(u.ID), 10)
	return AdminUser{
		ID:          id,
		Rev:         stableRev("user", id, u.Username, role, base, strconv.FormatBool(u.Disabled), strconv.FormatInt(int64(u.Permission), 10), strconv.FormatBool(u.OTP)),
		Username:    u.Username,
		Role:        role,
		BasePath:    base,
		Disabled:    u.Disabled,
		Permission:  u.Permission,
		Permissions: DecodePermissions(u.Permission),
		OTP:         u.OTP,
	}
}

func (c Client) Users(ctx context.Context) ([]AdminUser, error) {
	out := []AdminUser{}
	for page := 1; page <= 100; page++ {
		var v struct {
			Content []rawUser `json:"content"`
			Total   *int      `json:"total"`
		}
		if err := c.call(ctx, "/api/admin/user/list?page="+strconv.Itoa(page)+"&per_page=100", nil, &v); err != nil {
			return nil, err
		}
		if v.Total == nil {
			return nil, ErrUpstream
		}
		for _, u := range v.Content {
			out = append(out, u.public())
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

func (c Client) CreateUser(ctx context.Context, in UserInput, mask int32) (AdminUser, error) {
	body := rawUser{
		Username:   in.Username,
		Password:   in.Password,
		BasePath:   in.BasePath,
		Role:       0, // OpenList only allows creating GENERAL users.
		Disabled:   in.Disabled,
		Permission: mask,
		AllowLdap:  true,
	}
	if err := c.call(ctx, "/api/admin/user/create", body, nil); err != nil {
		return AdminUser{}, err
	}
	users, err := c.Users(ctx)
	if err != nil {
		return AdminUser{}, err
	}
	for _, u := range users {
		if u.Username == in.Username {
			return u, nil
		}
	}
	return AdminUser{}, ErrUpstream
}

func (c Client) UpdateUser(ctx context.Context, id uint64, in UserInput, mask int32) (AdminUser, error) {
	var old rawUser
	if err := c.call(ctx, "/api/admin/user/get?id="+strconv.FormatUint(id, 10), nil, &old); err != nil {
		return AdminUser{}, err
	}
	if uint64(old.ID) != id {
		return AdminUser{}, ErrUpstream
	}
	old.Username = in.Username
	old.BasePath = in.BasePath
	old.Disabled = in.Disabled
	old.Permission = mask
	old.Password = in.Password // empty preserves existing hash on upstream
	if err := c.call(ctx, "/api/admin/user/update", old, nil); err != nil {
		return AdminUser{}, err
	}
	var saved rawUser
	if err := c.call(ctx, "/api/admin/user/get?id="+strconv.FormatUint(id, 10), nil, &saved); err != nil {
		return AdminUser{}, err
	}
	if uint64(saved.ID) != id {
		return AdminUser{}, ErrUpstream
	}
	return saved.public(), nil
}

func (c Client) DeleteUser(ctx context.Context, id uint64) error {
	return c.call(ctx, "/api/admin/user/delete?id="+strconv.FormatUint(id, 10), struct{}{}, nil)
}

// AdminMeta exposes path metadata rules without ever returning raw passwords.
type AdminMeta struct {
	ID          string `json:"id"`
	Rev         string `json:"rev"`
	Path        string `json:"path"`
	HasPassword bool   `json:"hasPassword"`
	PasswordSub bool   `json:"passwordSub"`
	Write       bool   `json:"write"`
	WriteSub    bool   `json:"writeSub"`
	Hide        string `json:"hide"`
	HideSub     bool   `json:"hideSub"`
	Readme      string `json:"readme"`
	ReadmeSub   bool   `json:"readmeSub"`
	Header      string `json:"header"`
	HeaderSub   bool   `json:"headerSub"`
}

type MetaInput struct {
	Path          string  `json:"path"`
	Password      *string `json:"password,omitempty"`
	ClearPassword bool    `json:"clearPassword,omitempty"`
	PasswordSub   bool    `json:"passwordSub"`
	Write         bool    `json:"write"`
	WriteSub      bool    `json:"writeSub"`
	Hide          string  `json:"hide"`
	HideSub       bool    `json:"hideSub"`
	Readme        string  `json:"readme"`
	ReadmeSub     bool    `json:"readmeSub"`
	Header        string  `json:"header"`
	HeaderSub     bool    `json:"headerSub"`
}

type rawMeta struct {
	ID            uint   `json:"id"`
	Path          string `json:"path"`
	ReadUsers     []uint `json:"read_users,omitempty"`
	ReadUsersSub  bool   `json:"read_users_sub"`
	WriteUsers    []uint `json:"write_users,omitempty"`
	WriteUsersSub bool   `json:"write_users_sub"`
	Password      string `json:"password"`
	PSub          bool   `json:"p_sub"`
	Write         bool   `json:"write"`
	WSub          bool   `json:"w_sub"`
	Hide          string `json:"hide"`
	HSub          bool   `json:"h_sub"`
	Readme        string `json:"readme"`
	RSub          bool   `json:"r_sub"`
	Header        string `json:"header"`
	HeaderSub     bool   `json:"header_sub"`
}

func (m rawMeta) public() AdminMeta {
	id := strconv.FormatUint(uint64(m.ID), 10)
	hasPwd := m.Password != ""
	pwdHash := ""
	if hasPwd {
		sum := sha256.Sum256([]byte(m.Password))
		pwdHash = hex.EncodeToString(sum[:8])
	}
	return AdminMeta{
		ID:          id,
		Rev:         stableRev("meta", id, m.Path, pwdHash, strconv.FormatBool(m.PSub), strconv.FormatBool(m.Write), strconv.FormatBool(m.WSub), m.Hide, strconv.FormatBool(m.HSub), m.Readme, strconv.FormatBool(m.RSub), m.Header, strconv.FormatBool(m.HeaderSub)),
		Path:        m.Path,
		HasPassword: hasPwd,
		PasswordSub: m.PSub,
		Write:       m.Write,
		WriteSub:    m.WSub,
		Hide:        m.Hide,
		HideSub:     m.HSub,
		Readme:      m.Readme,
		ReadmeSub:   m.RSub,
		Header:      m.Header,
		HeaderSub:   m.HeaderSub,
	}
}

func (c Client) Metas(ctx context.Context) ([]AdminMeta, error) {
	out := []AdminMeta{}
	for page := 1; page <= 100; page++ {
		var v struct {
			Content []rawMeta `json:"content"`
			Total   *int      `json:"total"`
		}
		if err := c.call(ctx, "/api/admin/meta/list?page="+strconv.Itoa(page)+"&per_page=100", nil, &v); err != nil {
			return nil, err
		}
		if v.Total == nil {
			return nil, ErrUpstream
		}
		for _, m := range v.Content {
			out = append(out, m.public())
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

func (c Client) CreateMeta(ctx context.Context, in MetaInput) (AdminMeta, error) {
	pwd := ""
	if in.Password != nil && !in.ClearPassword {
		pwd = *in.Password
	}
	body := rawMeta{
		Path:      in.Path,
		Password:  pwd,
		PSub:      in.PasswordSub,
		Write:     in.Write,
		WSub:      in.WriteSub,
		Hide:      in.Hide,
		HSub:      in.HideSub,
		Readme:    in.Readme,
		RSub:      in.ReadmeSub,
		Header:    in.Header,
		HeaderSub: in.HeaderSub,
	}
	if err := c.call(ctx, "/api/admin/meta/create", body, nil); err != nil {
		return AdminMeta{}, err
	}
	list, err := c.Metas(ctx)
	if err != nil {
		return AdminMeta{}, err
	}
	for _, m := range list {
		if m.Path == in.Path {
			return m, nil
		}
	}
	return AdminMeta{}, ErrUpstream
}

func (c Client) UpdateMeta(ctx context.Context, id uint64, in MetaInput) (AdminMeta, error) {
	var old rawMeta
	if err := c.call(ctx, "/api/admin/meta/get?id="+strconv.FormatUint(id, 10), nil, &old); err != nil {
		return AdminMeta{}, err
	}
	if uint64(old.ID) != id {
		return AdminMeta{}, ErrUpstream
	}
	old.Path = in.Path
	if in.ClearPassword {
		old.Password = ""
	} else if in.Password != nil {
		old.Password = *in.Password
	}
	old.PSub = in.PasswordSub
	old.Write = in.Write
	old.WSub = in.WriteSub
	old.Hide = in.Hide
	old.HSub = in.HideSub
	old.Readme = in.Readme
	old.RSub = in.ReadmeSub
	old.Header = in.Header
	old.HeaderSub = in.HeaderSub
	if err := c.call(ctx, "/api/admin/meta/update", old, nil); err != nil {
		return AdminMeta{}, err
	}
	var saved rawMeta
	if err := c.call(ctx, "/api/admin/meta/get?id="+strconv.FormatUint(id, 10), nil, &saved); err != nil {
		return AdminMeta{}, err
	}
	if uint64(saved.ID) != id {
		return AdminMeta{}, ErrUpstream
	}
	return saved.public(), nil
}

func (c Client) DeleteMeta(ctx context.Context, id uint64) error {
	return c.call(ctx, "/api/admin/meta/delete?id="+strconv.FormatUint(id, 10), struct{}{}, nil)
}

// SiteSettingItem mirrors OpenList's /api/admin/setting/list element.
type rawSettingItem struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Help    string `json:"help"`
	Type    string `json:"type"`
	Options string `json:"options"`
	Group   int    `json:"group"`
	Flag    int    `json:"flag"`
	Index   uint   `json:"index"`
}

type SiteSetting struct {
	Key            string   `json:"key"`
	Value          string   `json:"value"`
	Type           string   `json:"type"`
	Options        []string `json:"options,omitempty"`
	Group          string   `json:"group"`
	Help           string   `json:"help,omitempty"`
	Writable       bool     `json:"writable"`
	Redacted       bool     `json:"redacted,omitempty"`
	ReadonlyReason string   `json:"readonlyReason,omitempty"`
}

type SiteSettingsSnapshot struct {
	Rev   string        `json:"rev"`
	Items []SiteSetting `json:"items"`
}

type SiteSettingUpdate struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var ErrSettingProtected = errors.New("setting is protected or invalid")

// Safe allowlist of non-secret, non-script-injection OpenList site settings.
var writableSiteSettings = map[string]bool{
	"site_title":                    true,
	"announcement":                  true,
	"pagination_type":               true,
	"default_page_size":             true,
	"robots_txt":                    true,
	"allow_indexed":                 true,
	"allow_mounted":                 true,
	"package_download":              true,
	"check_parent_folder":           true,
	"default_sort_order":            true,
	"home_container":                true,
	"settings_layout":               true,
	"show_disk_usage_in_plain_text": true,
	"audio_autoplay":                true,
	"video_autoplay":                true,
	"readme_auto_render":            true,
	"filter_readme_scripts":         true,
	"search_index":                  true,
	"auto_update_index":             true,
}

func settingGroupName(g int) string {
	switch g {
	case 0:
		return "single"
	case 1:
		return "site"
	case 2:
		return "style"
	case 3:
		return "preview"
	case 4:
		return "global"
	case 5:
		return "offline_download"
	case 6:
		return "index"
	case 7:
		return "sso"
	case 8:
		return "ldap"
	case 9:
		return "s3"
	case 10:
		return "ftp"
	case 11:
		return "traffic"
	case 12:
		return "media"
	case 13:
		return "transcode"
	default:
		return "other"
	}
}

func isSensitiveSetting(s rawSettingItem) bool {
	if s.Flag == 1 { // model.PRIVATE
		return true
	}
	lower := strings.ToLower(s.Key)
	for _, word := range []string{"token", "secret", "password", "passwd", "key", "cookie", "dsn", "private", "salt", "cert"} {
		if strings.Contains(lower, word) {
			return true
		}
	}
	return false
}

func publicSetting(s rawSettingItem) SiteSetting {
	out := SiteSetting{
		Key:   s.Key,
		Type:  s.Type,
		Group: settingGroupName(s.Group),
		Help:  s.Help,
	}
	if s.Options != "" {
		for _, opt := range strings.Split(s.Options, ",") {
			if trimmed := strings.TrimSpace(opt); trimmed != "" {
				out.Options = append(out.Options, trimmed)
			}
		}
	}
	if isSensitiveSetting(s) {
		out.Redacted = true
		out.ReadonlyReason = "安全敏感项已脱敏，禁止在客户端查看或修改"
		return out
	}
	out.Value = s.Value
	if s.Flag == 2 { // READONLY
		out.ReadonlyReason = "上游标记为只读项"
		return out
	}
	if s.Flag == 3 { // DEPRECATED
		out.ReadonlyReason = "上游已弃用"
		return out
	}
	if writableSiteSettings[s.Key] {
		out.Writable = true
	} else {
		out.ReadonlyReason = "受安全策略保护，当前仅支持只读查看"
	}
	return out
}

func settingsSnapshot(raw []rawSettingItem) SiteSettingsSnapshot {
	sorted := append([]rawSettingItem(nil), raw...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Group != sorted[j].Group {
			return sorted[i].Group < sorted[j].Group
		}
		if sorted[i].Index != sorted[j].Index {
			return sorted[i].Index < sorted[j].Index
		}
		return sorted[i].Key < sorted[j].Key
	})
	items := make([]SiteSetting, 0, len(sorted))
	hashParts := make([]string, 0, len(sorted)+1)
	hashParts = append(hashParts, "site-settings")
	for _, s := range sorted {
		if s.Flag == 3 { // omit deprecated entries from UI noise
			continue
		}
		pub := publicSetting(s)
		items = append(items, pub)
		if pub.Writable {
			hashParts = append(hashParts, fmt.Sprintf("%s=%s", s.Key, s.Value))
		}
	}
	return SiteSettingsSnapshot{
		Rev:   stableRev(hashParts...),
		Items: items,
	}
}

func (c Client) rawSiteSettings(ctx context.Context) ([]rawSettingItem, error) {
	var list []rawSettingItem
	if err := c.call(ctx, "/api/admin/setting/list", nil, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (c Client) SiteSettings(ctx context.Context) (SiteSettingsSnapshot, error) {
	list, err := c.rawSiteSettings(ctx)
	if err != nil {
		return SiteSettingsSnapshot{}, err
	}
	return settingsSnapshot(list), nil
}

func validateSettingValue(item rawSettingItem, val string) bool {
	if len(val) > 16384 || strings.ContainsRune(val, '\x00') {
		return false
	}
	switch item.Type {
	case "bool":
		return val == "true" || val == "false"
	case "number":
		_, err := strconv.ParseInt(val, 10, 64)
		return err == nil
	case "select":
		if item.Options == "" {
			return true
		}
		for _, opt := range strings.Split(item.Options, ",") {
			if strings.TrimSpace(opt) == val {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func (c Client) SaveSiteSettings(ctx context.Context, updates []SiteSettingUpdate) (SiteSettingsSnapshot, error) {
	if len(updates) == 0 || len(updates) > 64 {
		return SiteSettingsSnapshot{}, ErrSettingProtected
	}
	raw, err := c.rawSiteSettings(ctx)
	if err != nil {
		return SiteSettingsSnapshot{}, err
	}
	byKey := make(map[string]rawSettingItem, len(raw))
	for _, item := range raw {
		byKey[item.Key] = item
	}
	payload := make([]rawSettingItem, 0, len(updates))
	seen := map[string]bool{}
	for _, u := range updates {
		if seen[u.Key] || !writableSiteSettings[u.Key] {
			return SiteSettingsSnapshot{}, ErrSettingProtected
		}
		seen[u.Key] = true
		item, ok := byKey[u.Key]
		if !ok || isSensitiveSetting(item) || item.Flag != 0 || !validateSettingValue(item, u.Value) {
			return SiteSettingsSnapshot{}, ErrSettingProtected
		}
		item.Value = u.Value
		payload = append(payload, item)
	}
	// OpenList /api/admin/setting/save accepts a JSON array of SettingItem.
	if err = c.call(ctx, "/api/admin/setting/save", payload, nil); err != nil {
		return SiteSettingsSnapshot{}, err
	}
	return c.SiteSettings(ctx)
}

type IndexProgress struct {
	Enabled      bool   `json:"enabled"`
	ObjCount     int64  `json:"objCount"`
	IsDone       bool   `json:"isDone"`
	LastDoneTime string `json:"lastDoneTime,omitempty"`
	Error        string `json:"error,omitempty"`
}

func (c Client) IndexProgress(ctx context.Context) (IndexProgress, error) {
	var raw struct {
		ObjCount     int64  `json:"obj_count"`
		IsDone       bool   `json:"is_done"`
		LastDoneTime string `json:"last_done_time"`
		Error        string `json:"error"`
	}
	if err := c.call(ctx, "/api/admin/index/progress", nil, &raw); err != nil {
		// OpenList's SearchIndex middleware returns code=404 (ErrNotFound) when search_index is "none".
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrUpstream) {
			return IndexProgress{Enabled: false, IsDone: true}, nil
		}
		return IndexProgress{}, err
	}
	return IndexProgress{
		Enabled:      true,
		ObjCount:     raw.ObjCount,
		IsDone:       raw.IsDone,
		LastDoneTime: raw.LastDoneTime,
		Error:        raw.Error,
	}, nil
}

func (c Client) IndexAction(ctx context.Context, action string, paths []string, maxDepth int) error {
	switch action {
	case "build":
		return c.call(ctx, "/api/admin/index/build", map[string]any{}, nil)
	case "update":
		if len(paths) == 0 {
			paths = []string{"/"}
		}
		if maxDepth <= 0 {
			maxDepth = 20
		}
		return c.call(ctx, "/api/admin/index/update", map[string]any{"paths": paths, "max_depth": maxDepth}, nil)
	case "stop":
		return c.call(ctx, "/api/admin/index/stop", map[string]any{}, nil)
	case "clear":
		return c.call(ctx, "/api/admin/index/clear", map[string]any{}, nil)
	default:
		return ErrUpstream
	}
}

func (c Client) ArchiveExtensions(ctx context.Context) ([]string, error) {
	var exts []string
	if err := c.call(ctx, "/api/public/archive_extensions", nil, &exts); err != nil {
		return nil, err
	}
	sort.Strings(exts)
	if exts == nil {
		exts = []string{}
	}
	return exts, nil
}

// Keep json import used even when Marshal is not called directly in this file.
var _ = json.Valid
