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
type Item = {
  row: Row;
  reason: string;
  selected: boolean;
  result?: string;
};
const route = "/sites/local/";
const fields = [
  "driver", "mount_path", "addition", "disabled", "order", "cache_expiration",
  "order_by", "order_direction", "extract_folder", "disable_index", "enable_sign", "proxy_range",
];

async function decode(file: File, password: string): Promise<Row[]> {
  if (!file.size || file.size > 16 * 1024 * 1024)
    throw Error("请选择 16 MiB 以内的 OpenList JSON 备份。");
  let data;
  try {
    data = JSON.parse((await file.text()).replace(/^\uFEFF/, ""));
  } catch {
    throw Error("文件无法读取或 JSON 格式不正确。");
  }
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
  return data.storages.map((raw: Record<string, unknown>) => {
    const row: Record<string, unknown> = {};
    for (const k of fields) if (raw && Object.prototype.hasOwnProperty.call(raw, k)) row[k] = read(raw[k]);
    if (typeof row.addition === "object") row.addition = JSON.stringify(row.addition);
    for (const k of ["driver", "mount_path", "addition"]) if (typeof row[k] !== "string") row[k] = "";
    return row as Row;
  });
}

function skip(row: Row, drivers: Set<string>, paths: Set<string>) {
  const path = row.mount_path;
  if (path.trim() !== path || path.includes("\\") || (path.length > 1 && path.endsWith("/"))) return "路径无效";
  if (!path.startsWith("/") || path.includes("//") || path.split("/").some((s) => s === ".." || s === "."))
    return "路径无效";
  if (row.driver === "Local" || path === "/本机文件" || path.startsWith("/本机文件/")) return "保留本机目录";
  if (paths.has(path)) return "挂载路径重复，保留原配置";
  if (row.disabled) return "原挂载已停用";
  if (!drivers.has(row.driver)) return "当前内核不支持此驱动";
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

export function Restore({ back, busy, setBusy }: {
  back: () => void;
  busy: boolean;
  setBusy: (v: boolean) => void;
}) {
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
      const rows = await decode(d.get("backup") as File, String(d.get("password") || ""));
      const drivers = await get<{ name: string; restorable: boolean }[]>(route + "drivers");
      const names = new Set(drivers.filter((d) => d.restorable).map((d) => d.name));
      const paths = new Set<string>();
      let cursor = "";
      do {
        const page: Page<{mountPath: string}> = await get(route + "storages?limit=100" +
          (cursor ? "&cursor=" + encodeURIComponent(cursor) : ""));
        for (const m of page.items) paths.add(m.mountPath);
        cursor = page.next || "";
      } while (cursor);
      const list = rows.map((row) => {
        const reason = skip(row, names, paths);
        return {row, reason, selected: !reason};
      });
      list.sort((a, b) => Number(a.row.driver === "Crypt") - Number(b.row.driver === "Crypt"));
      setItems(list);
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
    let ok = 0, failed = 0, attention = 0;
    const next = [...items];
    for (const item of next) {
      if (!item.selected) continue;
      report("正在导入 " + (ok + failed + attention + 1) + " / " + count);
      try {
        const saved = await write<{status: string}>(route + "restore", {...item.row, disabled: undefined});
        if (saved.status === "loaded") {
          ok++;
          item.result = "已加载";
        } else {
          attention++;
          item.result = "配置已保存，驱动加载失败，请检查授权";
        }
      } catch (e) {
        failed++;
        item.result = "未确认导入 · " + message(e);
      }
    }
    setItems(next.map((i) => ({...i, row: {...i.row, addition: ""}})));
    report("已加载 " + ok + "，待检查 " + attention + "，失败 " + failed + "，跳过 " + (items.length - count));
    refresh("pages", "files", "resource", "search");
    finish(true);
    setBusy(false);
  }

  return <>
    <button className="btn" onClick={back} disabled={busy}>返回存储列表</button>
    <h3>导入 OpenList 备份</h3>
    {!items.length ? (
      <form onSubmit={(e) => { e.preventDefault(); void preview(e.currentTarget); }}>
        <p>选择官方后台导出的 JSON。只恢复存储挂载，不导入用户、全局设置、元信息或分享。已有挂载保持不变。</p>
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
        {!busy && <button className="btn" onClick={() => {setItems([]); finish(false); report("");}}>重新选择文件</button>}
      </>
    )}
    {error && <p role="alert">{error}</p>}
  </>;
}
