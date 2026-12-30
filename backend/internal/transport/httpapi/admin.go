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

func driverRestriction(name string) (string, string) {
	if sandboxRestrictedDriver(name) {
		return ReasonPlatformSandboxRestricted, "出于系统沙盒与目录隔离边界，禁止通过后台或备份挂载任意宿主机绝对路径；本机私有空间请直接使用内置「/本机文件」。"
	}
	return "", ""
}

func driverGuideFor(name string, fields []openlist.DriverField) *driverGuide {
	switch name {
	case "WebDav":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "通过 WebDAV 协议挂载 NAS 或标准云盘服务（外网要求 HTTPS，局域网 NAS 可经安全确认启用 HTTP）。",
			Steps: []string{
				"优先填写 https:// 开头的 WebDAV 地址；局域网内网 NAS 若仅提供 http:// 可在导入或表单中显式确认局域网风险后使用。",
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
	case "Alias":
		return &driverGuide{
			Category: "virtual",
			AuthMode: "local_source",
			Summary:  "将多个已挂载目录按自定义别名聚合到同一虚拟路径下。",
			Steps: []string{
				"先确保被引用的全部源挂载均已创建并处于「已加载」状态。",
				"在 paths 字段每行填写一个源路径（格式为「别名:/源路径」或直接填写「/源路径」）。",
			},
		}
	case "SMB", "FTP", "SFTP":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "直连局域网或远程服务器上的标准文件共享协议（SMB / FTP / SFTP）。",
			Steps: []string{
				"填写服务器地址、端口、共享名/根路径与专用账号凭据（SFTP 也可使用私钥）。",
				"若连接局域网 NAS，请确认当前设备已授予局域网访问权限且位于同一内网。",
			},
		}
	case "OpenList", "AList V3":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "聚合挂载另一台 OpenList / AList 实例。",
			Steps: []string{
				"填写目标实例地址与远端根路径（外网要求 https://，内网实例经确认后可用 http://）。",
				"使用目标实例的账号密码或静态令牌，建议授予只读或最小必需权限。",
			},
		}
	case "S3", "Doge":
		return &driverGuide{
			Category: "protocol",
			AuthMode: "access_key",
			Summary:  "挂载兼容 Amazon S3 协议的对象存储桶。",
			Steps: []string{
				"准备存储桶名称（Bucket）、区域（Region）与服务端点（Endpoint）。",
				"创建仅限目标存储桶的 IAM Access Key ID 与 Secret Access Key。",
			},
		}
	case "AliyundriveOpen", "BaiduNetdisk", "Onedrive", "OnedriveAPP", "GoogleDrive", "GooglePhoto", "Dropbox", "115 Open", "123 Open", "QuarkOpen", "HalalCloudOpen", "YandexDisk":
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
	case "Quark", "UC", "115 Cloud", "123Pan", "139Yun", "189Cloud", "189CloudPC", "189CloudTV", "QuarkTV", "UCTV", "Aliyundrive", "PikPak", "BaiduPhoto", "WeiYun", "WoPan", "WPS", "Terabox":
		return &driverGuide{
			Category: "cloud",
			AuthMode: "cookie",
			Summary:  "通过网页 Cookie、刷新令牌或客户端会话凭据挂载网盘目录。",
			Steps: []string{
				"按 OpenList 官方驱动文档获取对应网盘的 Cookie、Refresh Token 或账号会话凭据。",
				"注意会话凭据具有时效性，过期后在本机存储列表点击「重新配置」更新即可。",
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
	}
	// Dynamically infer guidance from kernel-provided driver schema so future
	// upstream OpenList drivers work without manual client updates.
	if strings.Contains(strings.ToLower(name), "share") {
		return &driverGuide{
			Category: "share",
			AuthMode: "share_link",
			Summary:  "挂载网盘公开或加密分享链接（通常为只读挂载）。",
			Steps: []string{
				"填写分享 ID / 链接以及提取码（如有）与根目录路径。",
				"分享类驱动通常仅支持浏览与下载，不支持直接上传写入。",
			},
		}
	}
	hasField := func(substrings ...string) bool {
		for _, f := range fields {
			low := strings.ToLower(f.Name)
			for _, sub := range substrings {
				if strings.Contains(low, sub) {
					return true
				}
			}
		}
		return false
	}
	switch {
	case hasField("refresh_token", "client_id", "oauth"):
		return &driverGuide{
			Category: "cloud",
			AuthMode: "oauth_token",
			Summary:  "通过 OAuth 刷新令牌或开放接口参数挂载此驱动。",
			Steps: []string{
				"按下方内核动态参数表单与字段说明填写 Refresh Token 及客户端参数。",
				"保存后在存储列表核对加载状态，令牌过期时可随时点击「重新配置」。",
			},
		}
	case hasField("cookie"):
		return &driverGuide{
			Category: "cloud",
			AuthMode: "cookie",
			Summary:  "通过网页 Cookie 或会话令牌挂载此驱动。",
			Steps: []string{
				"按下方字段说明填入对应服务的会话 Cookie 与根目录参数。",
				"若提示授权失效，请重新获取会话 Cookie 后点击「重新配置」。",
			},
		}
	case hasField("access_key", "secret_key", "app_key"):
		return &driverGuide{
			Category: "protocol",
			AuthMode: "access_key",
			Summary:  "通过访问密钥（Access Key / Secret）挂载对象存储或云服务。",
			Steps: []string{
				"准备服务端点、存储桶或空间标识以及最小权限密钥对。",
			},
		}
	case hasField("remote_path", "paths"):
		return &driverGuide{
			Category: "virtual",
			AuthMode: "local_source",
			Summary:  "基于本实例已有挂载路径构建虚拟聚合或衍生挂载。",
			Steps: []string{
				"请先确保所引用的源挂载已添加并处于「已加载」状态。",
			},
		}
	default:
		return &driverGuide{
			Category: "protocol",
			AuthMode: "credentials",
			Summary:  "由当前运行中的 OpenList 内核动态提供的官方存储驱动。",
			Steps: []string{
				"请按下方 OpenList 内核返回的参数表单与说明填写必填项。",
				"保存后返回存储列表确认状态为「已加载」。",
			},
		}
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
	case "index":
		return s.adminIndex(ctx, w, r, site, a.client, raw)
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

func (s *server) adminIndex(ctx context.Context, w response, r *http.Request, site string, c openlist.Client, raw []byte) (int, any) {
	if r.Method == "GET" {
		progress, err := c.IndexProgress(ctx)
		if err != nil {
			remoteError(w, err)
			return 0, nil
		}
		return 200, progress
	}
	var in struct {
		Action   string   `json:"action"`
		Paths    []string `json:"paths,omitempty"`
		MaxDepth int      `json:"maxDepth,omitempty"`
	}
	if wire.Object(raw, &in) != nil {
		w.fail(400, "invalid_request")
		return 0, nil
	}
	if !allowed("build, update, stop, clear", in.Action) || len(in.Paths) > 64 || in.MaxDepth < 0 || in.MaxDepth > 100 {
		w.fail(422, "validation_failed")
		return 0, nil
	}
	for _, p := range in.Paths {
		if !files.Path(p) {
			w.fail(422, "validation_failed")
			return 0, nil
		}
	}
	if err := c.IndexAction(ctx, in.Action, in.Paths, in.MaxDepth); err != nil {
		remoteError(w, err)
		return 0, nil
	}
	_ = s.Store.Batch(ctx, audit(w.id, "openlist.index."+in.Action, fmt.Sprintf("site=%s", site)))
	progress, err := c.IndexProgress(ctx)
	if err != nil {
		return 200, map[string]any{"ok": true, "action": in.Action}
	}
	return 200, progress
}
