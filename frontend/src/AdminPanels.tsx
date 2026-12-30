import { useState } from "react";
import { write } from "./api";
import { DriverGuideCard, type Driver } from "./DriverForm";
import { Empty, Spinner } from "./ui";
import { field, refresh, usePages, useResource, useWork, WorkForm } from "./workspace";

export type Account = {
  id: string;
  username: string;
  role: string;
  admin: boolean;
  basePath: string;
  permissions: string[];
};

export type AdminUser = {
  id: string;
  rev: string;
  username: string;
  role: string;
  basePath: string;
  disabled: boolean;
  permission: number;
  permissions: string[];
  otp: boolean;
};

export type AdminMeta = {
  id: string;
  rev: string;
  path: string;
  hasPassword: boolean;
  passwordSub: boolean;
  write: boolean;
  writeSub: boolean;
  hide: string;
  hideSub: boolean;
  readme: string;
  readmeSub: boolean;
  header: string;
  headerSub: boolean;
};

export type SiteSetting = {
  key: string;
  value: string;
  type: string;
  options?: string[];
  group: string;
  help?: string;
  writable: boolean;
  redacted?: boolean;
  readonlyReason?: string;
};

export type SiteSettingsSnapshot = {
  rev: string;
  items: SiteSetting[];
};

export const PERMISSIONS: readonly [string, string][] = [
  ["see_hides", "查看隐藏文件"],
  ["access_without_password", "无需密码访问"],
  ["offline_download", "添加离线下载"],
  ["write", "新建与上传"],
  ["rename", "重命名"],
  ["move", "移动"],
  ["copy", "复制"],
  ["remove", "删除"],
  ["webdav_read", "WebDAV 读取"],
  ["webdav_write", "WebDAV 管理"],
  ["ftp_read", "FTP 读取"],
  ["ftp_write", "FTP 管理"],
  ["read_archives", "读取压缩包"],
  ["decompress", "解压压缩包"],
  ["share", "分享文件"],
  ["custom_share_id", "自定义分享 ID"],
];

const permLabel = (k: string) => PERMISSIONS.find(([key]) => key === k)?.[1] ?? k;

export function roleLabel(role: string) {
  if (role === "admin") return "管理员";
  if (role === "guest") return "访客";
  return "普通用户";
}

const groupLabels: Record<string, string> = {
  site: "站点信息",
  style: "界面样式",
  preview: "预览与播放",
  global: "全局策略",
  offline_download: "离线下载",
  index: "搜索索引",
  sso: "单点登录",
  ldap: "LDAP",
  s3: "S3 服务",
  ftp: "FTP / SFTP",
  traffic: "传输并发",
  media: "媒体库",
  transcode: "转码",
  single: "单项设置",
  other: "其他设置",
};

const settingLabels: Record<string, string> = {
  site_title: "站点标题",
  announcement: "站点公告",
  pagination_type: "分页模式",
  default_page_size: "默认每页数量",
  robots_txt: "爬虫规则 (robots.txt)",
  allow_indexed: "允许搜索引擎索引",
  allow_mounted: "允许挂载页面",
  package_download: "允许打包下载",
  check_parent_folder: "检查父目录权限",
  default_sort_order: "默认排序方式",
  home_container: "首页容器宽度",
  settings_layout: "设置页布局",
  show_disk_usage_in_plain_text: "纯文本显示空间占用",
  audio_autoplay: "音频自动播放",
  video_autoplay: "视频自动播放",
  readme_auto_render: "自动渲染说明文档",
  filter_readme_scripts: "过滤说明文档脚本",
  token: "全局 API 令牌",
  version: "OpenList 版本",
  customize_head: "自定义头部脚本",
  customize_body: "自定义页尾脚本",
  sign_all: "全站签名链接",
};

type UserDraft = {
  username: string;
  password: string;
  basePath: string;
  disabled: boolean;
  permissions: string[];
};

export function UsersPanel({
  siteId,
  siteLabel,
  me,
  onBusy,
}: {
  siteId: string;
  siteLabel: string;
  me: Account;
  onBusy: (busy: boolean) => void;
}) {
  const base = "/sites/" + siteId + "/users";
  const list = usePages<AdminUser>(base);
  const w = useWork();
  const [view, setView] = useState<"list" | "create" | "edit" | "review" | "delete">("list");
  const [selected, setSelected] = useState<AdminUser>();
  const [draft, setDraft] = useState<UserDraft>({
    username: "",
    password: "",
    basePath: "/",
    disabled: false,
    permissions: [],
  });

  function reset() {
    setView("list");
    setSelected(undefined);
    refresh("pages", "resource");
  }

  function startCreate() {
    setSelected(undefined);
    setDraft({
      username: "",
      password: "",
      basePath: "/",
      disabled: false,
      permissions: ["webdav_read"],
    });
    setView("create");
  }

  function startEdit(u: AdminUser) {
    setSelected(u);
    setDraft({
      username: u.username,
      password: "",
      basePath: u.basePath || "/",
      disabled: u.disabled,
      permissions: [...u.permissions],
    });
    setView("edit");
  }

  function togglePerm(key: string) {
    setDraft((d) => ({
      ...d,
      permissions: d.permissions.includes(key)
        ? d.permissions.filter((k) => k !== key)
        : [...d.permissions, key],
    }));
  }

  function submitCreate() {
    void w.run(async () => {
      onBusy(true);
      try {
        await write(base, {
          username: draft.username.trim(),
          password: draft.password,
          basePath: draft.basePath.trim() || "/",
          disabled: draft.disabled,
          permissions: draft.permissions,
        });
        reset();
      } finally {
        onBusy(false);
      }
    }, "用户已创建");
  }

  function confirmUpdate() {
    if (!selected) return;
    void w.run(async () => {
      onBusy(true);
      try {
        const body: Record<string, unknown> = {
          username: draft.username.trim(),
          basePath: draft.basePath.trim() || "/",
          disabled: draft.disabled,
          permissions: draft.permissions,
        };
        if (draft.password) body.password = draft.password;
        await write(base + "/" + selected.id, body, "PUT", selected.rev);
        reset();
      } finally {
        onBusy(false);
      }
    }, "用户权限与配置已更新");
  }

  function confirmDelete() {
    if (!selected) return;
    void w.run(async () => {
      onBusy(true);
      try {
        await write(base + "/" + selected.id, undefined, "DELETE", selected.rev);
        reset();
      } finally {
        onBusy(false);
      }
    }, "用户已删除");
  }

  if (view === "create") {
    return (
      <div className="work-stack">
        <button className="btn" disabled={w.busy} onClick={() => setView("list")}>
          返回用户列表
        </button>
        <WorkForm busy={w.busy} label="创建普通用户" save={submitCreate}>
          <label>
            用户名
            <input
              required
              maxLength={128}
              value={draft.username}
              onChange={(e) => setDraft({ ...draft, username: e.target.value })}
              placeholder="例如 family-viewer"
            />
          </label>
          <label>
            初始密码（至少 6 位）
            <input
              required
              minLength={6}
              maxLength={128}
              type="password"
              autoComplete="new-password"
              value={draft.password}
              onChange={(e) => setDraft({ ...draft, password: e.target.value })}
            />
          </label>
          <label>
            基础路径
            <input
              required
              pattern="/.*"
              value={draft.basePath}
              onChange={(e) => setDraft({ ...draft, basePath: e.target.value })}
            />
          </label>
          <label className="check">
            <input
              type="checkbox"
              checked={draft.disabled}
              onChange={(e) => setDraft({ ...draft, disabled: e.target.checked })}
            />
            创建后先停用该账号
          </label>
          <fieldset className="perm-fieldset">
            <legend>授予权限</legend>
            <div className="perm-grid">
              {PERMISSIONS.map(([key, label]) => (
                <label key={key} className="check">
                  <input
                    type="checkbox"
                    checked={draft.permissions.includes(key)}
                    onChange={() => togglePerm(key)}
                  />
                  {label}
                </label>
              ))}
            </div>
          </fieldset>
        </WorkForm>
        {w.status}
      </div>
    );
  }

  if (view === "edit" && selected) {
    const protectedAccount = selected.role === "admin" || selected.id === me.id;
    const isAdmin = selected.role === "admin";
    const isGuest = selected.role === "guest";
    return (
      <div className="work-stack">
        <button className="btn" disabled={w.busy} onClick={() => setView("list")}>
          返回用户列表
        </button>
        {protectedAccount && (
          <div className="work-block admin-notice" role="status">
            为防止锁死管理员后台，禁止停用或删除管理员及当前登录账号，也禁止缩窄管理员基础路径。
          </div>
        )}
        <WorkForm
          busy={w.busy}
          label="复查权限变更"
          save={() => setView("review")}
        >
          <label>
            用户名
            <input
              required
              maxLength={128}
              readOnly={isGuest}
              value={draft.username}
              onChange={(e) => setDraft({ ...draft, username: e.target.value })}
            />
          </label>
          <label>
            重置密码（留空保留原密码）
            <input
              minLength={6}
              maxLength={128}
              type="password"
              autoComplete="new-password"
              value={draft.password}
              onChange={(e) => setDraft({ ...draft, password: e.target.value })}
            />
          </label>
          <label>
            基础路径
            <input
              required
              pattern="/.*"
              readOnly={isAdmin}
              value={draft.basePath}
              onChange={(e) => setDraft({ ...draft, basePath: e.target.value })}
            />
          </label>
          <label className="check">
            <input
              type="checkbox"
              disabled={protectedAccount}
              checked={draft.disabled}
              onChange={(e) => setDraft({ ...draft, disabled: e.target.checked })}
            />
            停用该账号
          </label>
          <fieldset className="perm-fieldset">
            <legend>账号权限</legend>
            <div className="perm-grid">
              {PERMISSIONS.map(([key, label]) => (
                <label key={key} className="check">
                  <input
                    type="checkbox"
                    checked={draft.permissions.includes(key)}
                    onChange={() => togglePerm(key)}
                  />
                  {label}
                </label>
              ))}
            </div>
          </fieldset>
        </WorkForm>
        {w.status}
      </div>
    );
  }

  if (view === "review" && selected) {
    const added = draft.permissions.filter((k) => !selected.permissions.includes(k));
    const removed = selected.permissions.filter((k) => !draft.permissions.includes(k));
    const changes: string[] = [];
    if (draft.username.trim() !== selected.username)
      changes.push(`用户名：${selected.username} → ${draft.username.trim()}`);
    if ((draft.basePath.trim() || "/") !== (selected.basePath || "/"))
      changes.push(`基础路径：${selected.basePath || "/"} → ${draft.basePath.trim() || "/"}`);
    if (draft.disabled !== selected.disabled)
      changes.push(`账号状态：${selected.disabled ? "已停用" : "已启用"} → ${draft.disabled ? "已停用" : "已启用"}`);
    if (draft.password) changes.push("登录密码：将更新为新密码（明文不展示、不记入审计）");
    if (added.length) changes.push("新增权限：" + added.map(permLabel).join("、"));
    if (removed.length) changes.push("移除权限：" + removed.map(permLabel).join("、"));

    return (
      <div className="work-stack">
        <div className="work-block admin-diff">
          <strong>权限变更复查</strong>
          <small>
            目标站点：{siteLabel} · 目标账号：{selected.username}（{roleLabel(selected.role)}）
          </small>
          {changes.length ? (
            <ul className="diff-list">
              {changes.map((line, i) => (
                <li key={i}>{line}</li>
              ))}
            </ul>
          ) : (
            <p className="muted">未检测到权限或配置变更。</p>
          )}
          <div className="work-actions">
            <button className="btn" disabled={w.busy} onClick={() => setView("edit")}>
              返回修改
            </button>
            <button
              className="btn primary"
              disabled={w.busy || changes.length === 0}
              onClick={confirmUpdate}
            >
              确认保存变更
            </button>
          </div>
        </div>
        {w.status}
      </div>
    );
  }

  if (view === "delete" && selected) {
    return (
      <div className="work-stack">
        <button className="btn" disabled={w.busy} onClick={() => setView("list")}>
          返回用户列表
        </button>
        <div className="work-block">
          <p>
            确认从 {siteLabel} 删除普通用户 <strong>{selected.username}</strong>？该账号将立即失效，站点文件不受影响。
          </p>
          <button className="btn danger" disabled={w.busy} onClick={confirmDelete}>
            确认删除用户
          </button>
        </div>
        {w.status}
      </div>
    );
  }

  return (
    <div className="work-stack">
      <div className="work-row">
        <strong>用户与权限</strong>
        <button className="btn primary" disabled={w.busy} onClick={startCreate}>
          新建用户
        </button>
      </div>
      {list.items.map((u) => {
        const canDelete = u.role === "general" && u.id !== me.id;
        return (
          <div key={u.id} className="work-block">
            <div className="work-row">
              <strong>
                {u.username}
                {u.id === me.id ? "（当前登录）" : ""}
              </strong>
              <small>
                {roleLabel(u.role)} · {u.disabled ? "已停用" : "已启用"}
                {u.otp ? " · 2FA" : ""}
              </small>
            </div>
            <small>基础路径：{u.basePath || "/"}</small>
            <div className="admin-chips">
              {u.permissions.length ? (
                u.permissions.map((k) => (
                  <span key={k} className="chip">
                    {permLabel(k)}
                  </span>
                ))
              ) : (
                <small>仅基础只读权限</small>
              )}
            </div>
            <div className="work-actions">
              <button className="btn" disabled={w.busy} onClick={() => startEdit(u)}>
                编辑权限
              </button>
              {canDelete && (
                <button
                  className="btn danger"
                  disabled={w.busy}
                  onClick={() => {
                    setSelected(u);
                    setView("delete");
                  }}
                >
                  删除用户
                </button>
              )}
            </div>
          </div>
        );
      })}
      {list.footer}
      {list.ready && !list.items.length && <p className="muted">暂无用户记录</p>}
      {w.status}
    </div>
  );
}

export function MetasPanel({
  siteId,
  onBusy,
}: {
  siteId: string;
  onBusy: (busy: boolean) => void;
}) {
  const base = "/sites/" + siteId + "/metas";
  const list = usePages<AdminMeta>(base);
  const w = useWork();
  const [view, setView] = useState<"list" | "form" | "delete">("list");
  const [selected, setSelected] = useState<AdminMeta>();
  const [clearPwd, setClearPwd] = useState(false);

  function reset() {
    setView("list");
    setSelected(undefined);
    setClearPwd(false);
    refresh("pages", "resource");
  }

  function save(d: FormData) {
    void w.run(async () => {
      onBusy(true);
      try {
        const pwd = String(d.get("password") ?? "");
        const body: Record<string, unknown> = {
          path: field(d, "path"),
          clearPassword: clearPwd,
          passwordSub: d.has("passwordSub"),
          write: d.has("write"),
          writeSub: d.has("writeSub"),
          hide: String(d.get("hide") ?? ""),
          hideSub: d.has("hideSub"),
          readme: String(d.get("readme") ?? ""),
          readmeSub: d.has("readmeSub"),
          header: String(d.get("header") ?? ""),
          headerSub: d.has("headerSub"),
        };
        if (!clearPwd && pwd !== "") body.password = pwd;
        await write(
          selected ? base + "/" + selected.id : base,
          body,
          selected ? "PUT" : "POST",
          selected?.rev,
        );
        reset();
      } finally {
        onBusy(false);
      }
    }, selected ? "元信息已更新" : "元信息已创建");
  }

  if (view === "form") {
    return (
      <div className="work-stack">
        <button className="btn" disabled={w.busy} onClick={() => setView("list")}>
          返回元信息列表
        </button>
        <WorkForm busy={w.busy} label={selected ? "保存元信息" : "创建元信息"} save={save}>
          <label>
            目标路径
            <input
              name="path"
              required
              pattern="/.*"
              defaultValue={selected?.path ?? "/"}
              placeholder="/共享资料"
            />
          </label>
          <label>
            {selected?.hasPassword ? "访问密码（留空保持原密码）" : "访问密码（可选）"}
            <input
              name="password"
              type="password"
              autoComplete="new-password"
              disabled={clearPwd}
              placeholder={selected?.hasPassword ? "已设置密码，留空不变" : "不设密码请留空"}
            />
          </label>
          {selected?.hasPassword && (
            <label className="check">
              <input
                type="checkbox"
                checked={clearPwd}
                onChange={(e) => setClearPwd(e.target.checked)}
              />
              清除已有访问密码
            </label>
          )}
          <label className="check">
            <input name="passwordSub" type="checkbox" defaultChecked={selected?.passwordSub} />
            访问密码应用于子目录
          </label>
          <label className="check">
            <input name="write" type="checkbox" defaultChecked={selected?.write} />
            允许访客写入该路径
          </label>
          <label className="check">
            <input name="writeSub" type="checkbox" defaultChecked={selected?.writeSub} />
            写入权限应用于子目录
          </label>
          <label>
            隐藏规则（每行一条正则）
            <textarea name="hide" rows={2} defaultValue={selected?.hide ?? ""} />
          </label>
          <label className="check">
            <input name="hideSub" type="checkbox" defaultChecked={selected?.hideSub} />
            隐藏规则应用于子目录
          </label>
          <label>
            目录说明 (README)
            <textarea name="readme" rows={3} defaultValue={selected?.readme ?? ""} />
          </label>
          <label className="check">
            <input name="readmeSub" type="checkbox" defaultChecked={selected?.readmeSub} />
            目录说明应用于子目录
          </label>
          <label>
            顶部页眉 (Header)
            <textarea name="header" rows={2} defaultValue={selected?.header ?? ""} />
          </label>
          <label className="check">
            <input name="headerSub" type="checkbox" defaultChecked={selected?.headerSub} />
            顶部页眉应用于子目录
          </label>
        </WorkForm>
        {w.status}
      </div>
    );
  }

  if (view === "delete" && selected) {
    return (
      <div className="work-stack">
        <button className="btn" disabled={w.busy} onClick={() => setView("list")}>
          返回元信息列表
        </button>
        <div className="work-block">
          <p>
            确认删除路径 <strong>{selected.path}</strong> 的元信息规则？
          </p>
          <button
            className="btn danger"
            disabled={w.busy}
            onClick={() =>
              w.run(async () => {
                onBusy(true);
                try {
                  await write(base + "/" + selected.id, undefined, "DELETE", selected.rev);
                  reset();
                } finally {
                  onBusy(false);
                }
              }, "元信息已删除")
            }
          >
            确认删除元信息
          </button>
        </div>
        {w.status}
      </div>
    );
  }

  return (
    <div className="work-stack">
      <div className="work-row">
        <strong>路径元信息</strong>
        <button
          className="btn primary"
          disabled={w.busy}
          onClick={() => {
            setSelected(undefined);
            setClearPwd(false);
            setView("form");
          }}
        >
          新建元信息
        </button>
      </div>
      {list.items.map((m) => (
        <div key={m.id} className="work-block">
          <div className="work-row">
            <strong>{m.path}</strong>
            <small>
              {m.hasPassword ? "已设密码" : "无密码"}
              {m.write ? " · 允许写入" : ""}
            </small>
          </div>
          <div className="admin-chips">
            {m.hasPassword && <span className="chip">{m.passwordSub ? "密码含子目录" : "仅当前路径密码"}</span>}
            {m.hide && <span className="chip">{m.hideSub ? "隐藏规则(含子目录)" : "隐藏规则"}</span>}
            {m.readme && <span className="chip">含 README</span>}
            {m.header && <span className="chip">含 Header</span>}
          </div>
          {m.readme && <small className="truncate">{m.readme}</small>}
          <div className="work-actions">
            <button
              className="btn"
              disabled={w.busy}
              onClick={() => {
                setSelected(m);
                setClearPwd(false);
                setView("form");
              }}
            >
              编辑元信息
            </button>
            <button
              className="btn danger"
              disabled={w.busy}
              onClick={() => {
                setSelected(m);
                setView("delete");
              }}
            >
              删除元信息
            </button>
          </div>
        </div>
      ))}
      {list.footer}
      {list.ready && !list.items.length && <p className="muted">暂无路径元信息规则</p>}
      {w.status}
    </div>
  );
}

type IndexProgress = {
  enabled: boolean;
  objCount: number;
  isDone: boolean;
  lastDoneTime?: string;
  error?: string;
};

export function SiteSettingsPanel({
  siteId,
  onBusy,
}: {
  siteId: string;
  onBusy: (busy: boolean) => void;
}) {
  const path = "/sites/" + siteId + "/site-settings";
  const indexPath = "/sites/" + siteId + "/index";
  const snap = useResource<SiteSettingsSnapshot>(path);
  const indexInfo = useResource<IndexProgress>(indexPath);
  const archiveExts = useResource<string[]>("/sites/" + siteId + "/archive-extensions");
  const w = useWork();
  const [edits, setEdits] = useState<Record<string, string>>({});

  const items = snap.data?.items ?? [];
  const writableItems = items.filter((it) => it.writable);
  const protectedItems = items.filter((it) => !it.writable);

  const dirtyUpdates = writableItems
    .filter((it) => edits[it.key] !== undefined && edits[it.key] !== it.value)
    .map((it) => ({ key: it.key, value: edits[it.key] }));

  function saveSettings() {
    if (!snap.data || !dirtyUpdates.length) return;
    void w.run(async () => {
      onBusy(true);
      try {
        await write(path, { items: dirtyUpdates }, "PUT", snap.data!.rev);
        setEdits({});
        refresh("resource");
      } finally {
        onBusy(false);
      }
    }, "站点设置已保存");
  }

  function runIndexAction(action: "build" | "update" | "stop" | "clear", label: string) {
    if (action === "clear" && !window.confirm("确认清空该站点的全站搜索索引？不会删除网盘文件。")) {
      return;
    }
    void w.run(async () => {
      onBusy(true);
      try {
        await write(indexPath, { action }, "POST");
        await indexInfo.refetch();
      } finally {
        onBusy(false);
      }
    }, label);
  }

  const idx = indexInfo.data;

  return (
    <div className="work-stack">
      <div className="work-row">
        <strong>站点设置</strong>
        <button
          className="btn primary"
          disabled={w.busy || !dirtyUpdates.length}
          onClick={saveSettings}
        >
          {dirtyUpdates.length ? `保存站点设置（${dirtyUpdates.length} 项）` : "保存站点设置"}
        </button>
      </div>
      <small>
        仅开放白名单内的安全站点项；令牌、密钥与脚本注入项均由后端自动脱敏或锁定为只读。
      </small>
      <div className="work-block">
        <div className="work-row">
          <strong>全站搜索索引与压缩包能力</strong>
          <button
            className="btn"
            disabled={w.busy}
            onClick={() => void indexInfo.refetch()}
          >
            刷新状态
          </button>
        </div>
        <small>
          {idx
            ? idx.enabled
              ? `索引状态：${idx.isDone ? "已完成" : "构建中"} · 已索引 ${idx.objCount} 项${idx.lastDoneTime ? ` · 上次完成 ${idx.lastDoneTime}` : ""}${idx.error ? ` · 错误：${idx.error}` : ""}`
              : "当前站点未开启 OpenList 搜索索引（可在后台配置 search_index 为 bleve / database 启用）。"
            : "正在查询索引状态…"}
        </small>
        {idx?.enabled && (
          <div className="work-actions flex-wrap">
            <button
              className="btn"
              disabled={w.busy || !idx.isDone}
              onClick={() => runIndexAction("build", "已启动全站索引重建")}
            >
              重建索引
            </button>
            <button
              className="btn"
              disabled={w.busy || !idx.isDone}
              onClick={() => runIndexAction("update", "已启动索引增量更新")}
            >
              增量更新
            </button>
            <button
              className="btn"
              disabled={w.busy || idx.isDone}
              onClick={() => runIndexAction("stop", "已请求停止索引")}
            >
              停止构建
            </button>
            <button
              className="btn"
              disabled={w.busy}
              onClick={() => runIndexAction("clear", "已清空全站索引")}
            >
              清空索引
            </button>
          </div>
        )}
        {archiveExts.data && archiveExts.data.length > 0 && (
          <small className="break-all">
            内核压缩包引擎已就绪（{archiveExts.data.length} 种格式）：{archiveExts.data.slice(0, 12).join("、")}
            {archiveExts.data.length > 12 ? " 等" : ""}
          </small>
        )}
      </div>
      {snap.error ? (
        <Empty error={snap.error} retry={() => snap.refetch()} />
      ) : !snap.data ? (
        <Spinner />
      ) : (
        <>
          <div className="work-block">
            <strong>可编辑安全配置</strong>
            {writableItems.map((it) => {
              const value = edits[it.key] ?? it.value;
              const label = settingLabels[it.key] || it.key;
              const group = groupLabels[it.group] || it.group;
              if (it.type === "bool") {
                return (
                  <div key={it.key} className="field-group">
                    <label className="check">
                      <input
                        type="checkbox"
                        checked={value === "true"}
                        onChange={(e) =>
                          setEdits((prev) => ({ ...prev, [it.key]: e.target.checked ? "true" : "false" }))
                        }
                      />
                      {label}
                    </label>
                    <small>
                      {group} · {it.key}
                      {it.help ? ` · ${it.help}` : ""}
                    </small>
                  </div>
                );
              }
              return (
                <div key={it.key} className="field-group">
                  <label>
                    {label}
                    {it.options?.length ? (
                      <select
                        value={value}
                        onChange={(e) => setEdits((prev) => ({ ...prev, [it.key]: e.target.value }))}
                      >
                        {it.options.map((opt) => (
                          <option key={opt} value={opt}>
                            {opt}
                          </option>
                        ))}
                      </select>
                    ) : it.type === "text" ? (
                      <textarea
                        rows={2}
                        value={value}
                        onChange={(e) => setEdits((prev) => ({ ...prev, [it.key]: e.target.value }))}
                      />
                    ) : (
                      <input
                        type={it.type === "number" ? "number" : "text"}
                        value={value}
                        onChange={(e) => setEdits((prev) => ({ ...prev, [it.key]: e.target.value }))}
                      />
                    )}
                  </label>
                  <small>
                    {group} · {it.key}
                    {it.help ? ` · ${it.help}` : ""}
                  </small>
                </div>
              );
            })}
            {!writableItems.length && <p className="muted">该站点未返回可编辑白名单项。</p>}
          </div>

          <details className="work-block">
            <summary>只读与脱敏保护项（{protectedItems.length} 项）</summary>
            <div className="work-stack">
              {protectedItems.map((it) => (
                <div key={it.key} className="work-row">
                  <div>
                    <strong>{settingLabels[it.key] || it.key}</strong>
                    <small className="block">
                      {groupLabels[it.group] || it.group} · {it.key}
                    </small>
                    {it.readonlyReason && <small className="block">{it.readonlyReason}</small>}
                  </div>
                  <small className="break-all">
                    {it.redacted ? "已脱敏隐藏" : it.value || "（空）"}
                  </small>
                </div>
              ))}
            </div>
          </details>
        </>
      )}
      {w.status}
    </div>
  );
}

export function UnsupportedDriversBlock({ drivers }: { drivers?: Driver[] }) {
  const unsupported = drivers?.filter((d) => d.supported === false || !!d.unsupportedReason) ?? [];
  if (!unsupported.length) return null;
  return (
    <details className="work-block">
      <summary>平台受限驱动及原因（{unsupported.length} 项）</summary>
      <div className="work-stack">
        {unsupported.map((d) => (
          <div key={d.name} className="work-row">
            <strong>
              {d.name}
              {d.reasonCode === "platform_sandbox_restricted" ? " · [平台沙盒限制]" : ""}
            </strong>
            <small>{d.unsupportedReason || "当前驱动受平台安全边界限制"}</small>
          </div>
        ))}
      </div>
    </details>
  );
}

export function RemoteDriversReadonly({ drivers }: { drivers?: Driver[] }) {
  const supported = drivers?.filter((d) => d.supported !== false && !d.unsupportedReason && d.additional?.length) ?? [];
  const [picked, setPicked] = useState("");
  const active = supported.find((d) => d.name === picked) ?? supported[0];
  return (
    <div className="work-stack">
      <div className="work-block admin-notice">
        <strong>仅限只读查看远端驱动与授权向导</strong>
        <small>
          为防止凭据误写与目录越权，挂载增删、驱动替换和备份导入仅对本机内嵌 OpenList 开放；下方可查看远端站点支持的驱动字段、授权步骤与未支持原因。
        </small>
      </div>
      {supported.length > 0 && (
        <div className="work-block">
          <label>
            查看驱动授权向导
            <select
              value={active?.name ?? ""}
              onChange={(e) => setPicked(e.target.value)}
            >
              {supported.map((d) => (
                <option key={d.name} value={d.name}>
                  {d.name}
                </option>
              ))}
            </select>
          </label>
          {active?.guide && <DriverGuideCard name={active.name} guide={active.guide} />}
          {active?.additional && active.additional.length > 0 && (
            <small className="break-all">
              驱动参数字段：{active.additional.map((f) => f.name).join("、")}
            </small>
          )}
        </div>
      )}
      <UnsupportedDriversBlock drivers={drivers} />
    </div>
  );
}
