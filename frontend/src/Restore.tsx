import { useState } from "react";
import { get, message, write, type Page } from "./api";
import { refresh } from "./workspace";

type Row = {
  driver: string;
  mount_path: string;
  addition: string;
  disabled?: boolean;
  remark?: string;
  order?: number;
  cache_expiration?: number;
  order_by?: string;
  order_direction?: string;
  extract_folder?: string;
  disable_index?: boolean;
  enable_sign?: boolean;
  web_proxy?: boolean;
  webdav_policy?: string;
  down_proxy_url?: string;
  proxy_range?: boolean;
};

type ReasonCode =
  | ""
  | "driver_not_registered"
  | "platform_sandbox_restricted"
  | "auth_required"
  | "invalid_config"
  | "client_feature_pending"
  | "data_safety_risk";

const reasonBadge: Record<Exclude<ReasonCode, "">, string> = {
  driver_not_registered: "内核未注册驱动",
  platform_sandbox_restricted: "平台沙盒限制",
  auth_required: "缺少授权",
  invalid_config: "配置参数无效",
  client_feature_pending: "辅助功能待补齐",
  data_safety_risk: "数据安全风险",
};

type Sealed = { siteId: string; archive: unknown; password: string };
type Item = {
  row: Row;
  reasonCode: ReasonCode;
  reason: string;
  needsLanConfirm?: boolean;
  selected: boolean;
  result?: string;
  sources?: string[];
  retry?: boolean;
  sealedIndex?: number;
};

const fields = [
  "driver", "mount_path", "addition", "disabled", "remark", "order", "cache_expiration",
  "order_by", "order_direction", "extract_folder", "disable_index", "enable_sign",
  "web_proxy", "webdav_policy", "down_proxy_url", "proxy_range",
];

function isLanHostname(host: string): boolean {
  const h = host.trim().toLowerCase();
  if (!h) return false;
  if (h === "localhost" || h === "127.0.0.1" || h === "::1" || h === "[::1]" || h.endsWith(".local") || h.endsWith(".lan") || h.endsWith(".home.arpa")) {
    return true;
  }
  const m = h.match(/^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/);
  if (!m) return false;
  const [a, b] = [Number(m[1]), Number(m[2])];
  return a === 10 || a === 127 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168) || (a === 169 && b === 254);
}

function extractDeps(row: Row): string[] {
  try {
    const a = JSON.parse(row.addition || "{}");
    if (!a || typeof a !== "object") return [];
    if (row.driver === "Crypt" || row.driver === "Chunk" || row.driver === "Strm") {
      return typeof a.remote_path === "string" && a.remote_path.trim() ? [a.remote_path.trim()] : [];
    }
    if (row.driver === "Alias" && typeof a.paths === "string") {
      return a.paths
        .split("\n")
        .map((line: string) => line.trim())
        .filter(Boolean)
        .map((line: string) => {
          const idx = line.indexOf(":");
          if (idx >= 0) {
            const right = line.slice(idx + 1).trim();
            if (right.startsWith("/")) return right;
          }
          return line;
        });
    }
  } catch {
    // handled in inspectRow
  }
  return [];
}

async function decode(file: File, password: string, summary: (s: string) => void): Promise<{ rows: Row[]; sealed?: Sealed }> {
  if (!file.size || file.size > 16 * 1024 * 1024)
    throw Error("请选择 16 MiB 以内的 OpenList JSON 备份。");
  let data;
  try {
    data = JSON.parse((await file.text()).replace(/^\uFEFF/, ""));
  } catch {
    throw Error("文件无法读取或 JSON 格式不正确。");
  }
  if (data?.format === "openlist-drive-sealed-v1") {
    const sealed = { siteId: "local", archive: data, password };
    const rows = await write<{ driver: string; mount_path: string; source: string }[]>("/profile/mounts", sealed);
    if (!rows.length) throw Error("这份 New 备份没有挂载，请在资料备份与恢复中导入个人资料。");
    return {
      sealed,
      rows: rows.map((v) => ({
        driver: v.driver,
        mount_path: v.mount_path,
        addition: JSON.stringify({ remote_path: v.source }),
      })),
    };
  }
  const excluded = [["用户", "users"], ["元信息", "metas"], ["全局设置", "settings"], ["分享", "shares"]]
    .map(([title, k]) => title + " " + (Array.isArray(data?.[k]) ? data[k].length : data?.[k] ? "有" : "0"));
  summary("以下项目暂不自动覆盖，保留当前认证与服务配置 · " + excluded.join(" · "));
  if (!Array.isArray(data?.storages) || !data.storages.length)
    throw Error("未找到存储记录。请从 OpenList 后台的「备份与恢复」导出包含存储的 JSON。");
  if (data.storages.length > 1000) throw Error("单次最多可检查 1000 个挂载。");
  let read = (value: unknown): unknown => value;
  if (data.encrypted) {
    if (!password) throw Error("这是加密备份，请填写导出时设置的密码。");
    const { default: crypto } = await import("crypto-js");
    read = (value) => {
      try {
        const encoded = crypto.enc.Base64.parse(String(value)).toString(crypto.enc.Utf8);
        return JSON.parse(crypto.AES.decrypt(encoded, password).toString(crypto.enc.Utf8));
      } catch {
        throw Error("备份密码错误或文件已损坏。");
      }
    };
    if (read(data.encrypted) !== "encrypted") throw Error("备份密码不正确。");
  }
  return {
    rows: data.storages.map((raw: Record<string, unknown>) => {
      const row: Record<string, unknown> = {};
      for (const k of fields) if (raw && Object.prototype.hasOwnProperty.call(raw, k)) row[k] = read(raw[k]);
      if (typeof row.addition === "object" && row.addition !== null) row.addition = JSON.stringify(row.addition);
      for (const k of ["driver", "mount_path", "addition"]) if (typeof row[k] !== "string") row[k] = "";
      return row as Row;
    }),
  };
}

type DriverMeta = { name: string; restorable: boolean; reasonCode?: ReasonCode; unsupportedReason?: string };

function inspectRow(
  row: Row,
  driverMap: Map<string, DriverMeta>,
  paths: Set<string>,
  sealed = false,
): { reasonCode: ReasonCode; reason: string; needsLanConfirm?: boolean } {
  const path = row.mount_path;
  if (path.trim() !== path || path.includes("\\") || (path.length > 1 && path.endsWith("/"))) {
    return { reasonCode: "invalid_config", reason: "挂载路径格式无效" };
  }
  if (!path.startsWith("/") || path.includes("//") || path.split("/").some((s) => s === ".." || s === ".")) {
    return { reasonCode: "invalid_config", reason: "挂载路径格式无效" };
  }
  if (row.driver === "Local") {
    return {
      reasonCode: "platform_sandbox_restricted",
      reason: "驱动 Local 已内置，但出于本机目录沙盒安全隔离，禁止自动导入宿主机绝对路径",
    };
  }
  if (path === "/本机文件" || path.startsWith("/本机文件/")) {
    return { reasonCode: "data_safety_risk", reason: "目标路径与系统托管「/本机文件」冲突，已保留原目录" };
  }
  if (paths.has(path)) {
    return { reasonCode: "data_safety_risk", reason: "挂载路径重复，已保留现有配置" };
  }
  const meta = driverMap.get(row.driver);
  if (!meta) {
    return {
      reasonCode: "driver_not_registered",
      reason: `运行中的 OpenList 内核未注册驱动「${row.driver || "空"}」`,
    };
  }
  if (!meta.restorable) {
    return {
      reasonCode: meta.reasonCode || "platform_sandbox_restricted",
      reason: meta.unsupportedReason || "受当前平台安全策略限制，暂不支持直接导入",
    };
  }
  if (sealed) {
    paths.add(path);
    return { reasonCode: "", reason: "" };
  }
  let needsLanConfirm = false;
  try {
    const a = JSON.parse(row.addition || "{}");
    if (!a || typeof a !== "object" || Array.isArray(a)) {
      return { reasonCode: "invalid_config", reason: "驱动配置 JSON 结构无效" };
    }
    if (row.driver === "WebDav" || row.driver === "OpenList" || row.driver === "AList V3") {
      const rawUrl = String(row.driver === "WebDav" ? a.address || "" : a.url || "");
      const url = new URL(rawUrl);
      if (url.username || url.password) {
        return { reasonCode: "invalid_config", reason: "地址中不得嵌入明文账号密码" };
      }
      const lan = isLanHostname(url.hostname);
      if (url.protocol === "http:") {
        if (!lan) {
          return { reasonCode: "invalid_config", reason: "公网地址必须使用 HTTPS，禁止明文传输凭据" };
        }
        needsLanConfirm = true;
      } else if (url.protocol !== "https:") {
        return { reasonCode: "invalid_config", reason: "地址协议无效，仅支持 HTTPS 或经确认的局域网 HTTP" };
      }
      if (a.tls_insecure_skip_verify) {
        if (!lan) {
          return { reasonCode: "invalid_config", reason: "公网地址禁止跳过 TLS 证书校验" };
        }
        needsLanConfirm = true;
      }
    }
    if (row.driver === "Crypt" && (!a.password || !a.remote_path)) {
      return { reasonCode: "invalid_config", reason: "缺少加密密码或源目录（remote_path）" };
    }
    if (row.driver === "Alias" && !extractDeps(row).length) {
      return { reasonCode: "invalid_config", reason: "Alias 缺少源路径列表（paths）" };
    }
  } catch {
    return { reasonCode: "invalid_config", reason: "无法解析驱动配置 JSON 或地址格式" };
  }
  paths.add(path);
  return { reasonCode: "", reason: "", needsLanConfirm };
}

type Existing = { mountPath: string; status: string; enabled: boolean; driver: string };

async function inventory(route: string) {
  const mounted = new Map<string, Existing>();
  let cursor = "";
  do {
    const page: Page<Existing> = await get(
      route + "storages?limit=100" + (cursor ? "&cursor=" + encodeURIComponent(cursor) : ""),
    );
    for (const m of page.items) mounted.set(m.mountPath, m);
    cursor = page.next || "";
  } while (cursor);
  return mounted;
}

// Resolve dependencies across Crypt, Alias, Chunk and Strm via DAG ordering.
function order(list: Item[], paths: Set<string>) {
  const ordered: Item[] = [];
  const state = new Map<Item, "visiting" | "done">();
  const byPath = new Map(list.filter((v) => !v.reason).map((v) => [v.row.mount_path, v]));
  const roots = [...paths].sort((a, b) => b.length - a.length);
  function visit(item: Item) {
    if (state.get(item) === "done") return;
    if (state.get(item) === "visiting") {
      item.reasonCode = "invalid_config";
      item.reason = `${item.row.driver} 源目录存在循环依赖`;
      item.selected = false;
      return;
    }
    state.set(item, "visiting");
    if (!item.reason && !item.row.disabled) {
      const deps = extractDeps(item.row);
      if (deps.length > 0) {
        const resolved: string[] = [];
        for (const dep of deps) {
          const root = roots.find((r) => r === "/" || dep === r || dep.startsWith(r + "/"));
          if (!root || root === item.row.mount_path) {
            item.reasonCode = "data_safety_risk";
            item.reason = `未找到源挂载（${dep}），请先添加源盘`;
            item.selected = false;
            break;
          }
          resolved.push(root);
          const source = byPath.get(root);
          if (source) {
            visit(source);
            if (source.reason) {
              item.reasonCode ||= "data_safety_risk";
              item.reason ||= `依赖源挂载 ${root} 不可用`;
              item.selected = false;
              break;
            }
          }
        }
        item.sources = resolved;
      }
    }
    state.set(item, "done");
    ordered.push(item);
  }
  list.forEach(visit);
  return ordered;
}

export function Restore({
  siteId = "local",
  back,
  busy,
  setBusy,
}: {
  siteId?: string;
  back: () => void;
  busy: boolean;
  setBusy: (v: boolean) => void;
}) {
  const route = "/sites/" + siteId + "/";
  const [bundle, keep] = useState<Sealed>();
  const [excluded, summary] = useState("");
  const [items, setItems] = useState<Item[]>([]);
  const [allowLanHttp, setAllowLanHttp] = useState(false);
  const [error, warn] = useState("");
  const [progress, report] = useState("");
  const [finished, finish] = useState(false);

  const hasLanItems = items.some((i) => !i.reason && i.needsLanConfirm);
  const runnable = (i: Item) => i.selected && (!i.needsLanConfirm || allowLanHttp);
  const count = items.filter(runnable).length;

  async function preview(form: HTMLFormElement) {
    const d = new FormData(form);
    warn("");
    setBusy(true);
    try {
      summary("");
      setAllowLanHttp(false);
      const { rows, sealed } = await decode(d.get("backup") as File, String(d.get("password") || ""), summary);
      const drivers = await get<DriverMeta[]>(route + "drivers");
      const driverMap = new Map(drivers.map((drv) => [drv.name, drv]));
      const existing = await inventory(route);
      const paths = new Set(existing.keys());
      const list: Item[] = rows.map((row, index) => {
        const res = inspectRow(row, driverMap, paths, !!sealed);
        return {
          row,
          reasonCode: res.reasonCode,
          reason: res.reason,
          needsLanConfirm: res.needsLanConfirm,
          // Keep disabled backup mounts selectable while unchecked by default.
          selected: !res.reason && !row.disabled,
          sealedIndex: sealed ? index : undefined,
        };
      });
      keep(sealed);
      setItems(order(list, paths));
      form.reset();
    } catch (e) {
      warn(message(e));
    } finally {
      setBusy(false);
    }
  }

  async function apply() {
    if (busy || !count) return;
    setBusy(true);
    warn("");
    const next = items.map((i) => ({ ...i }));
    try {
      const existing = await inventory(route);
      let index = 0;
      const queue = next.filter((item) => runnable(item) && (!finished || item.retry));
      for (const item of queue) {
        report("正在检查 " + ++index + " / " + queue.length);
        const path = item.row.mount_path;
        const known = existing.get(path);
        if (known) {
          item.retry = false;
          item.result =
            "路径已有配置，未重复写入 · " +
            (known.status === "loaded" ? "已加载" : "请在存储列表检查授权或启用挂载");
          continue;
        }
        if (item.sources?.length && !item.row.disabled) {
          const missing = item.sources.find((src) => {
            const found = existing.get(src);
            return !found?.enabled || found.status !== "loaded";
          });
          if (missing) {
            item.result = "等待源挂载 " + missing + "，请检查勾选、启用状态与授权";
            item.retry = true;
            continue;
          }
        }
        try {
          const saved = bundle
            ? await write<Existing>("/profile/mount", { ...bundle, index: item.sealedIndex })
            : await write<Existing>(route + "restore", {
                ...item.row,
                allowLanHttp: !!(item.needsLanConfirm && allowLanHttp),
              });
          existing.set(path, saved);
          item.retry = false;
          item.result =
            saved.status === "loaded"
              ? "已加载"
              : saved.status === "disabled"
                ? "已按停用状态保存"
                : "已保存未加载（缺少授权或网络不可达，请返回列表检查）";
        } catch (e) {
          item.retry = true;
          item.result = "未确认导入 · " + message(e);
        }
      }
      setItems(next.map((i) => (i.retry ? i : { ...i, row: { ...i.row, addition: "" } })));
      const ok = next.filter((i) => i.result === "已加载" || i.result === "已按停用状态保存").length;
      const retry = next.filter((i) => i.retry).length;
      report(
        "已加载 " + ok + "，待检查 " + (count - ok - retry) + "，待重试 " + retry + "，跳过 " + (items.length - count),
      );
      refresh("pages", "files", "resource", "search");
      if (!retry) keep(undefined);
      finish(true);
    } catch {
      report("");
      warn("无法核对现有挂载，未写入。请确认服务已就绪后重试。");
    } finally {
      setBusy(false);
    }
  }

  return (
    <>
      <button className="btn" onClick={back} disabled={busy}>
        返回存储列表
      </button>
      <h3>导入 OpenList 备份</h3>
      {!items.length ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void preview(e.currentTarget);
          }}
        >
          <p>
            选择官方后台导出的 JSON（明文或 CryptoJS 加密）或 New 加密备份。支持当前 OpenList
            内核注册的全部网盘与协议驱动，按依赖顺序（Crypt / Alias / Chunk / Strm）恢复；已有挂载保持不变。
          </p>
          <label>
            备份文件
            <input required type="file" name="backup" accept=".json,application/json" disabled={busy} />
          </label>
          <label>
            备份密码（仅加密备份需要）
            <input type="password" autoComplete="off" name="password" disabled={busy} />
          </label>
          <footer>
            <button className="btn primary" disabled={busy}>
              {busy ? "正在检查…" : "预览备份"}
            </button>
          </footer>
        </form>
      ) : (
        <>
          {!finished && (
            <p>
              共 {items.length} 项，已选 {count} 项。确认后将按依赖顺序写入并校验挂载状态。原备份中停用的挂载默认不勾选，可按需勾选并以停用状态导入。
            </p>
          )}
          {!finished && hasLanItems && (
            <div className="work-block admin-notice">
              <label className="check">
                <input
                  type="checkbox"
                  checked={allowLanHttp}
                  disabled={busy}
                  onChange={(e) => setAllowLanHttp(e.target.checked)}
                />
                允许导入局域网 HTTP / 自签证书挂载（仅限可信内网 NAS）
              </label>
              <small>未勾选时将跳过使用内网 HTTP 或跳过 TLS 证书校验的 WebDAV / OpenList 挂载。</small>
            </div>
          )}
          {progress && <p role="status">{progress}</p>}
          <div className="work-stack">
            {items.map(({ row, reasonCode, reason, needsLanConfirm, selected, result }, i) => {
              const lanBlocked = !reason && needsLanConfirm && !allowLanHttp;
              return (
                <div key={i} className="work-block">
                  <div className="work-row">
                    <strong className="break-all">{row.mount_path || "未知路径"}</strong>
                    {!finished && !reason && (
                      <input
                        style={{ width: 20 }}
                        type="checkbox"
                        aria-label={"选择 " + row.mount_path}
                        disabled={busy || lanBlocked}
                        checked={selected && !lanBlocked}
                        onChange={() =>
                          setItems(items.map((it, k) => (i === k ? { ...it, selected: !selected } : it)))
                        }
                      />
                    )}
                  </div>
                  <small className="break-all">
                    {row.driver || "未知驱动"}
                    {reasonCode ? ` · [${reasonBadge[reasonCode]}]` : ""}
                    {" · "}
                    {result ||
                      reason ||
                      (lanBlocked
                        ? "需先勾选上方「允许导入局域网 HTTP / 自签证书挂载」"
                        : row.disabled
                          ? selected
                            ? "原已停用（将按停用状态导入）"
                            : "原挂载已停用（可勾选导入）"
                          : selected
                            ? "待导入"
                            : "已跳过")}
                  </small>
                </div>
              );
            })}
          </div>
          {!finished && (
            <button className="btn primary" disabled={busy || !count} onClick={apply}>
              确认导入 {count} 项
            </button>
          )}
          {finished && items.some((i) => i.retry) && (
            <button disabled={busy} className="btn primary" onClick={apply}>
              核对并仅重试失败项
            </button>
          )}
          {!busy && (
            <button
              className="btn"
              onClick={() => {
                setItems([]);
                keep(undefined);
                summary("");
                finish(false);
                report("");
                setAllowLanHttp(false);
              }}
            >
              重新选择文件
            </button>
          )}
        </>
      )}
      {excluded && <p>{excluded}</p>}
      {error && <p role="alert">{error}</p>}
    </>
  );
}
