package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/files"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/openlist"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/store"
	"github.com/fufh28ncf29/openlist_drive_new/backend/internal/transport/wire"
)

type driverGuide struct {
	Category string   `json:"category"`
	AuthMode string   `json:"authMode"`
	Summary  string   `json:"summary"`
	Steps    []string `json:"steps"`
}

func unsupportedDriverReason(name string, okRestore bool, fieldCount int) string {
	if name == "Local" {
		return "出于沙盒与目录隔离安全边界，禁止通过后台挂载任意本机文件系统路径，请使用内置「/本机文件」目录。"
	}
	if !okRestore {
		return "该驱动暂未纳入本应用安全白名单（需先完成凭据隔离与代理流校验），暂不开放新建或备份恢复。"
	}
	if fieldCount == 0 {
		return "当前 OpenList 内核未返回该驱动的参数表单定义，暂不支持在此创建。"
	}
	return ""
}

func driverGuideFor(name string) *driverGuide {
	switch name {
	case "WebDav":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "通过 HTTPS WebDAV 挂载 NAS 或标准云盘服务。",
			Steps: []string{
				"填写以 https:// 开头的 WebDAV 地址（禁止关闭 TLS 证书校验）。",
				"建议在 NAS 或网盘侧创建权限受限的专用应用密码，而非主账号密码。",
				"根目录路径默认填写 /，如需挂载子目录可填写绝对路径（如 /Photos）。",
			},
		}
	case "Crypt":
		return &driverGuide{
			Category: "encrypt",
			AuthMode: "local_source",
			Summary:  "在已有已加载挂载之上叠加 rclone 兼容透明加密层。",
			Steps: []string{
				"先完成并验证源挂载（如 WebDAV 或网盘）处于「已加载」状态。",
				"「密文所在的源目录」填写源挂载内的绝对路径，禁止与本挂载路径互相包含。",
				"读取已有加密目录时，密码、盐值、文件名加密方式与编码必须与原配置完全一致。",
			},
		}
	case "OpenList":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "聚合挂载另一台启用 HTTPS 的 OpenList / AList 实例。",
			Steps: []string{
				"填写目标 OpenList 的 https:// 地址与远端根路径。",
				"使用目标实例的账号密码或静态令牌，建议授予只读或最小必需权限。",
			},
		}
	case "S3":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "access_key",
			Summary:  "挂载兼容 Amazon S3 协议的对象存储桶。",
			Steps: []string{
				"准备存储桶名称（Bucket）、区域（Region）与 HTTPS 服务端点（Endpoint）。",
				"创建仅限目标存储桶的 IAM Access Key ID 与 Secret Access Key。",
			},
		}
	case "AliyundriveOpen", "BaiduNetdisk", "Onedrive", "GoogleDrive", "Dropbox", "115 Open", "123 Open", "QuarkOpen":
		return &driverGuide{
			Category: "cloud",
			AuthMode: "oauth_token",
			Summary:  "通过开放平台 OAuth 刷新令牌挂载官方网盘接口。",
			Steps: []string{
				"在官方开放平台或可信 OAuth 授权页完成登录并获取刷新令牌（Refresh Token）。",
				"核对令牌刷新地址（API URL），避免将令牌发送到不可信第三方中转服务。",
				"保存后返回存储列表确认状态为「已加载」，令牌失效时使用「重新配置」更新。",
			},
		}
	case "Quark", "UC", "115 Cloud", "123Pan", "139Yun", "189Cloud", "Aliyundrive", "PikPak", "Doge":
		return &driverGuide{
			Category: "cloud",
			AuthMode: "cookie",
			Summary:  "通过网页 Cookie 或账号令牌挂载网盘目录。",
			Steps: []string{
				"在网盘网页端登录后，从浏览器开发者工具复制最新会话 Cookie 或刷新令牌。",
				"注意网页 Cookie 具有时效性，过期后在本机存储列表点击「重新配置」重新填入即可。",
			},
		}
	case "Local":
		return &driverGuide{
			Category: "local",
			AuthMode: "disabled",
			Summary:  "本机文件系统驱动仅由客户端自动托管「/本机文件」沙盒目录。",
			Steps: []string{
				"无需手动添加 Local 驱动；请直接浏览根目录下的「/本机文件」。",
			},
		}
	default:
		return nil
	}
}

func (s *server) requireAdmin(ctx context.Context, w response, site string, v store.Site, a *session) (openlist.Account, bool) {
	if a == nil || a.ctx.Err() != nil {
		w.fail(403, "forbidden")
		return openlist.Account{}, false
	}
	if site == "local" && !s.LocalKernel {
		w.fail(403, "forbidden")
		return openlist.Account{}, false
	}
	me, err := a.client.Me(ctx)
	if err != nil {
		remoteError(w, err)
		return openlist.Account{}, false
	}
	if a.ctx.Err() != nil || me.ID != v.Account || !me.Admin {
		w.fail(403, "forbidden")
		return openlist.Account{}, false
	}
	return me, true
}

func (s *server) adminRequest(w response, r *http.Request, route, site string, v store.Site, a *session, raw []byte) (int, any) {
	ctx := r.Context()
	me, ok := s.requireAdmin(ctx, w, site, v, a)
	if !ok {
		return 0, nil
	}
	s.mountMu.Lock()
	defer s.mountMu.Unlock()

	switch route {
	case "users", "user":
		return s.adminUsers(ctx, w, r, route, site, me, a.client, raw)
	case "metas", "meta":
		return s.adminMetas(ctx, w, r, route, site, a.client, raw)
	case "site-settings":
		return s.adminSiteSettings(ctx, w, r, site, a.client, raw)
	default:
		w.fail(404, "not_found")
		return 0, nil
	}
}

func (s *server) adminUsers(ctx context.Context, w response, r *http.Request, route, site string, me openlist.Account, c openlist.Client, raw []byte) (int, any) {
	list, err := c.Users(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if route == "users" && r.Method == "GET" {
		pageOf(w, r, list)
		return 0, nil
	}
	var current openlist.AdminUser
	var id uint64
	if route == "user" {
		parts := strings.Split(r.URL.Path, "/")
		key := parts[len(parts)-1]
		for _, u := range list {
			if u.ID == key {
				current = u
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
		if !precondition(w, r, current.Rev) {
			return 0, nil
		}
		id, err = strconv.ParseUint(current.ID, 10, 64)
		if err != nil || id == 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
	}
	if r.Method == "DELETE" {
		if len(raw) != 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		// Never allow deleting an admin, the built-in guest user, or the current caller.
		if current.Role == "admin" || current.Role == "guest" || current.ID == me.ID {
			w.fail(409, "conflict")
			return 0, nil
		}
		if err = c.DeleteUser(ctx, id); err != nil {
			remoteError(w, err)
			return 0, nil
		}
		_ = s.Store.Batch(ctx, audit(w.id, "openlist.user.delete", fmt.Sprintf("site=%s user=%s", site, current.Username)))
		return 200, map[string]bool{"ok": true}
	}

	var in openlist.UserInput
	if wire.Object(raw, &in) != nil {
		w.fail(400, "invalid_request")
		return 0, nil
	}
	in.Username = strings.TrimSpace(in.Username)
	if in.BasePath == "" {
		in.BasePath = "/"
	}
	mask, validPerms := openlist.EncodePermissions(in.Permissions)
	if !validPerms || in.Username == "" || len(in.Username) > 128 || strings.ContainsAny(in.Username, "\r\n\x00") || !files.Path(in.BasePath) || len(in.BasePath) > 1024 {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	if in.Password != "" && (len(in.Password) < 6 || len(in.Password) > 128) {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	if route == "users" {
		if in.Password == "" {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		for _, u := range list {
			if strings.EqualFold(u.Username, in.Username) {
				w.fail(409, "conflict")
				return 0, nil
			}
		}
		created, err := c.CreateUser(ctx, in, mask)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		_ = s.Store.Batch(ctx, audit(w.id, "openlist.user.create", fmt.Sprintf("site=%s user=%s perm=%d", site, created.Username, created.Permission)))
		return 201, created
	}

	// Guard against locking out the administrator or current caller.
	if current.Role == "admin" || current.ID == me.ID {
		if in.Disabled {
			w.fail(409, "conflict")
			return 0, nil
		}
		if current.Role == "admin" && in.BasePath != "/" {
			w.fail(409, "conflict")
			return 0, nil
		}
	}
	if current.Role == "guest" && in.Username != current.Username {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	for _, u := range list {
		if u.ID != current.ID && strings.EqualFold(u.Username, in.Username) {
			w.fail(409, "conflict")
			return 0, nil
		}
	}
	updated, err := c.UpdateUser(ctx, id, in, mask)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	_ = s.Store.Batch(ctx, audit(w.id, "openlist.user.update", fmt.Sprintf("site=%s user=%s perm=%d->%d disabled=%t->%t", site, updated.Username, current.Permission, updated.Permission, current.Disabled, updated.Disabled)))
	return 200, updated
}

func (s *server) adminMetas(ctx context.Context, w response, r *http.Request, route, site string, c openlist.Client, raw []byte) (int, any) {
	list, err := c.Metas(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if route == "metas" && r.Method == "GET" {
		pageOf(w, r, list)
		return 0, nil
	}
	var current openlist.AdminMeta
	var id uint64
	if route == "meta" {
		parts := strings.Split(r.URL.Path, "/")
		key := parts[len(parts)-1]
		for _, m := range list {
			if m.ID == key {
				current = m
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
		if !precondition(w, r, current.Rev) {
			return 0, nil
		}
		id, err = strconv.ParseUint(current.ID, 10, 64)
		if err != nil || id == 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
	}
	if r.Method == "DELETE" {
		if len(raw) != 0 {
			w.fail(400, "invalid_request")
			return 0, nil
		}
		if err = c.DeleteMeta(ctx, id); err != nil {
			remoteError(w, err)
			return 0, nil
		}
		_ = s.Store.Batch(ctx, audit(w.id, "openlist.meta.delete", fmt.Sprintf("site=%s path=%s", site, current.Path)))
		return 200, map[string]bool{"ok": true}
	}

	var in openlist.MetaInput
	if wire.Object(raw, &in) != nil {
		w.fail(400, "invalid_request")
		return 0, nil
	}
	if !files.Path(in.Path) || len(in.Path) > 1024 || len(in.Hide) > 16384 || len(in.Readme) > 65536 || len(in.Header) > 65536 || (in.Password != nil && len(*in.Password) > 256) {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	for _, m := range list {
		if m.Path == in.Path && m.ID != current.ID {
			w.fail(409, "conflict")
			return 0, nil
		}
	}
	if route == "metas" {
		created, err := c.CreateMeta(ctx, in)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		_ = s.Store.Batch(ctx, audit(w.id, "openlist.meta.create", fmt.Sprintf("site=%s path=%s", site, created.Path)))
		return 201, created
	}
	updated, err := c.UpdateMeta(ctx, id, in)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	_ = s.Store.Batch(ctx, audit(w.id, "openlist.meta.update", fmt.Sprintf("site=%s path=%s", site, updated.Path)))
	return 200, updated
}

func (s *server) adminSiteSettings(ctx context.Context, w response, r *http.Request, site string, c openlist.Client, raw []byte) (int, any) {
	snap, err := c.SiteSettings(ctx)
	if err != nil {
		remoteError(w, err)
		return 0, nil
	}
	if r.Method == "GET" {
		return 200, snap
	}
	if !precondition(w, r, snap.Rev) {
		return 0, nil
	}
	var in struct {
		Items []openlist.SiteSettingUpdate `json:"items"`
	}
	if wire.Object(raw, &in) != nil {
		w.fail(400, "invalid_request")
		return 0, nil
	}
	if len(in.Items) == 0 || len(in.Items) > 64 {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	updated, err := c.SaveSiteSettings(ctx, in.Items)
	if err != nil {
		if errors.Is(err, openlist.ErrSettingProtected) {
			w.fail(422, "validation_failed")
			return 0, nil
		}
		remoteError(w, err)
		return 0, nil
	}
	keys := make([]string, 0, len(in.Items))
	for _, it := range in.Items {
		keys = append(keys, it.Key)
	}
	_ = s.Store.Batch(ctx, audit(w.id, "openlist.settings.update", fmt.Sprintf("site=%s keys=%s", site, strings.Join(keys, ","))))
	return 200, updated
}
