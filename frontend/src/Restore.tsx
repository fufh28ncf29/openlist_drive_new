import { useState } from "react";
import { get, message, write, type Page } from "./api";
import { refresh } from "./workspace";

type Row = {
  driver: string;
  mount_path: string;
  addition: string;
  disabled?: boolean;
  order?: number;
  cache_expiration?: number;
  order_by?: string;
  order_direction?: string;
  extract_folder?: string;
  disable_index?: boolean;
  enable_sign?: boolean;
  proxy_range?: boolean;
};
type Sealed = { siteId: string; archive: unknown; password: string };
type Item = {
  row: Row;
  reason: string;
  selected: boolean;
  result?: string;
  source?: string;
  retry?: boolean;
  sealedIndex?: number;
};
const route = "/sites/local/";
const fields = [
  "driver", "mount_path", "addition", "disabled", "order", "cache_expiration",
  "order_by", "order_direction", "extract_folder", "disable_index", "enable_sign", "proxy_range",
];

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
    const sealed = {siteId: "local", archive: data, password};
    const rows = await write<{driver: string; mount_path: string; source: string}[]>("/profile/mounts", sealed);
    if (!rows.length) throw Error("这份 New 备份没有挂载，请在资料备份与恢复中导入个人资料。");
    return {sealed, rows: rows.map(v => ({
      driver: v.driver, mount_path: v.mount_path,
      addition: JSON.stringify({remote_path: v.source}),
    }))};
  }
  const excluded = [["用户", "users"], ["元信息", "metas"], ["全局设置", "settings"], ["分享", "shares"]]
    .map(([title, k]) => title + " " + (Array.isArray(data?.[k]) ? data[k].length : data?.[k] ? "有" : "0"));
  summary("以下项目跳过，保留本机认证与服务配置 · " + excluded.join(" · "));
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
  return { rows: data.storages.map((raw: Record<string, unknown>) => {
    const row: Record<string, unknown> = {};
    for (const k of fields) if (raw && Object.prototype.hasOwnProperty.call(raw, k)) row[k] = read(raw[k]);
    if (typeof row.addition === "object") row.addition = JSON.stringify(row.addition);
    for (const k of ["driver", "mount_path", "addition"]) if (typeof row[k] !== "string") row[k] = "";
    return row as Row;
  }) };
}

function skip(row: Row, drivers: Set<string>, paths: Set<string>, sealed = false) {
  const path = row.mount_path;
  if (path.trim() !== path || path.includes("\\") || (path.length > 1 && path.endsWith("/"))) return "路径无效";
  if (!path.startsWith("/") || path.includes("//") || path.split("/").some((s) => s === ".." || s === "."))
    return "路径无效";
  if (row.driver === "Local" || path === "/本机文件" || path.startsWith("/本机文件/")) return "保留本机目录";
  if (paths.has(path)) return "挂载路径重复，保留原配置";
  if (row.disabled) return "原挂载已停用";
  if (!drivers.has(row.driver)) return "当前内核不支持此驱动";
  if (sealed) { paths.add(path); return ""; }
  try {
    const a = JSON.parse(row.addition);
    if (!a || typeof a !== "object" || Array.isArray(a) || !Object.keys(a).length)
      return "缺少驱动配置";
    if (row.driver === "WebDav" || row.driver === "OpenList") {
      const url = new URL(row.driver === "WebDav" ? a.address : a.url);
      if (url.protocol !== "https:" || url.username || url.password || a.tls_insecure_skip_verify)
        return "需使用有效 HTTPS 地址并开启证书校验";
    }
    if (row.driver === "Crypt" && (!a.password || !a.remote_path)) return "缺少加密密码或源目录";
  } catch {
    return "无法读取驱动配置";
  }
  paths.add(path);
  return "";
}

type Existing = {mountPath: string; status: string; enabled: boolean; driver: string};

async function inventory() {
  const mounted = new Map<string, Existing>();
  let cursor = "";
  do {
    const page: Page<Existing> = await get(route + "storages?limit=100" +
      (cursor ? "&cursor=" + encodeURIComponent(cursor) : ""));
    for (const m of page.items) mounted.set(m.mountPath, m);
    cursor = page.next || "";
  } while (cursor);
  return mounted;
}

// Resolve dependencies against the full plan, including deselected rows.
// A failed nested mount must not fall back to an unrelated parent.
function order(list: Item[], paths: Set<string>) {
  const ordered: Item[] = [];
  const state = new Map<Item, "visiting" | "done">();
  const byPath = new Map(list.filter(v => !v.reason).map(v => [v.row.mount_path, v]));
  const roots = [...paths].sort((a,b) => b.length - a.length);
  function visit(item: Item) {
    if (state.get(item) === "done") return;
    if (state.get(item) === "visiting") {
      item.reason = "Crypt 源目录存在循环依赖";
      item.selected = false;
      return;
    }
    state.set(item, "visiting");
    if (!item.reason && item.row.driver === "Crypt") {
      const path = JSON.parse(item.row.addition).remote_path;
      const root = typeof path === "string" && roots.find(r =>
        r === "/" || path === r || path.startsWith(r + "/"));
      if (!root) {
        item.reason = "未找到密文源挂载，请先添加源盘";
        item.selected = false;
      } else {
        item.source = root;
        const source = byPath.get(root);
        if (source) {
          visit(source);
          if (source.reason) {
            item.reason ||= "密文源挂载不可用";
            item.selected = false;
          }
        }
      }
    }
    state.set(item, "done");
    ordered.push(item);
  }
  list.forEach(visit);
  return ordered;
}

export function Restore({ back, busy, setBusy }: {
  back: () => void;
  busy: boolean;
  setBusy: (v: boolean) => void;
}) {
  const [bundle, keep] = useState<Sealed>();
  const [excluded, summary] = useState("");
  const [items, setItems] = useState<Item[]>([]);
  const [error, warn] = useState("");
  const [progress, report] = useState("");
  const [finished, finish] = useState(false);
  const count = items.filter((i) => i.selected).length;

  async function preview(form: HTMLFormElement) {
    const d = new FormData(form);
    warn("");
    setBusy(true);
    try {
      summary("");
      const { rows, sealed } = await decode(d.get("backup") as File, String(d.get("password") || ""), summary);
      const drivers = await get<{ name: string; restorable: boolean }[]>(route + "drivers");
      const names = new Set(drivers.filter((d) => d.restorable).map((d) => d.name));
      const existing = await inventory();
      const paths = new Set(existing.keys());
      const list = rows.map((row, index) => {
        const reason = skip(row, names, paths, !!sealed);
        return {row, reason, selected: !reason, sealedIndex: sealed ? index : undefined};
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
    const next = items.map(i => ({...i}));
    try {
      const existing = await inventory();
      let index = 0;
      const queue = next.filter(item => item.selected && (!finished || item.retry));
      for (const item of queue) {
        report("正在检查 " + (++index) + " / " + queue.length);
        const path = item.row.mount_path;
        const known = existing.get(path);
        if (known) {
          item.retry = false;
          item.result = "路径已有配置，未重复写入 · " +
            (known.status === "loaded" ? "已加载" : "请在存储列表检查授权或启用挂载");
          continue;
        }
        if (item.source) {
          const source = existing.get(item.source);
          if (!source?.enabled || source.status !== "loaded") {
            item.result = "等待源挂载 " + item.source + "，请检查勾选、启用状态与授权";
            item.retry = true;
            continue;
          }
        }
        try {
          const saved = bundle ? await write<Existing>("/profile/mount", {...bundle, index: item.sealedIndex})
            : await write<Existing>(route + "restore", {...item.row, disabled: undefined});
          existing.set(path, saved);
          item.retry = false;
          item.result = saved.status === "loaded" ? "已加载" : "已保存未加载，请返回列表重新配置授权";
        } catch (e) {
          item.retry = true;
          item.result = "未确认导入 · " + message(e);
        }
      }
      setItems(next.map(i => i.retry ? i : {...i, row: {...i.row, addition: ""}}));
      const ok = next.filter(i => i.result === "已加载").length;
      const retry = next.filter(i => i.retry).length;
      report("已加载 " + ok + "，待检查 " + (count-ok-retry) + "，待重试 " + retry + "，跳过 " + (items.length-count));
      refresh("pages", "files", "resource", "search");
      if (!retry) keep(undefined);
      finish(true);
    } catch {
      report("");
      warn("无法核对现有挂载，未写入。请确认本机服务已就绪后重试。");
    } finally {
      setBusy(false);
    }
  }

  return <>
    <button className="btn" onClick={back} disabled={busy}>返回存储列表</button>
    <h3>导入 OpenList 备份</h3>
    {!items.length ? (
      <form onSubmit={(e) => { e.preventDefault(); void preview(e.currentTarget); }}>
        <p>选择官方后台导出的 JSON 或包含挂载的 New 加密备份。只恢复存储挂载，不导入用户、全局设置、元信息或分享。已有挂载保持不变。</p>
        <label>备份文件<input required type="file" name="backup" accept=".json,application/json" disabled={busy} /></label>
        <label>备份密码（仅加密备份需要）<input type="password" autoComplete="off" name="password" disabled={busy} /></label>
        <footer><button className="btn primary" disabled={busy}>{busy ? "正在检查…" : "预览备份"}</button></footer>
      </form>
    ) : (
      <>
        {!finished && <p>共 {items.length} 项，已选 {count} 项。确认后，所选凭据将保存到本机 OpenList 并连接对应服务。仅导入可信备份。Crypt 会在源挂载之后加载。</p>}
        {progress && <p role="status">{progress}</p>}
        <div className="work-stack">
          {items.map(({row, reason, selected, result}, i) => (
            <div key={i} className="work-block">
              <div className="work-row">
                <strong className="break-all">{row.mount_path || "未知路径"}</strong>
                {!finished && !reason && <input style={{width: 20}} type="checkbox" aria-label={"选择 " + row.mount_path}
                  disabled={busy} checked={selected}
                  onChange={() => setItems(items.map((it, k) => i === k ? {...it, selected: !selected} : it))} />}
              </div>
              <small className="break-all">{row.driver || "未知驱动"} · {result || reason || (selected ? "待导入" : "已跳过")}</small>
            </div>
          ))}
        </div>
        {!finished && <button className="btn primary" disabled={busy || !count} onClick={apply}>确认导入 {count} 项</button>}
        {finished && items.some(i => i.retry) && <button disabled={busy} className="btn primary" onClick={apply}>核对并仅重试失败项</button>}
        {!busy && <button className="btn" onClick={() => {setItems([]); keep(undefined); summary(""); finish(false); report("");}}>重新选择文件</button>}
      </>
    )}
    {excluded && <p>{excluded}</p>}
    {error && <p role="alert">{error}</p>}
  </>;
}
