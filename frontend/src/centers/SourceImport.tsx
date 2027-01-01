import { useRef, useState } from "react";
import { CheckCircle2, CircleAlert, Copy, FileJson } from "lucide-react";
import { Virtuoso } from "react-virtuoso";
import { write } from "../api";
import { submit, useWork } from "../workspace";

type Inspection = {
  name: string;
  baseUrl: string;
  enabled: boolean;
  duplicate: boolean;
  unsupported: string[];
};
type Preview = { rows: Inspection[]; raw: unknown[] };
type Mode = "file" | "paste";

export function SourceImport({ onImported }: { onImported: () => Promise<void> }) {
  const [mode, setMode] = useState<Mode>("file");
  const [preview, inspect] = useState<Preview>();
  const [selected, select] = useState(new Set<number>());
  const [replace, overwrite] = useState(false);
  const form = useRef<HTMLFormElement>(null);
  const { busy, run, status } = useWork();
  const rows = preview?.rows ?? [];
  const compatible = rows.filter(r => !r.unsupported.length).length;
  const duplicates = rows.filter(r => r.duplicate).length;
  const recommended = (list: Inspection[]) =>
    new Set(list.flatMap((r, i) => r.unsupported.length || r.duplicate ? [] : [i]));

  function reset() {
    inspect(undefined);
    select(new Set());
    overwrite(false);
  }

  async function check(data: FormData) {
    const file = data.get("file") as File | null;
    if (file && file.size > 1048000) throw Error("请选择小于 1 MB 的文件");
    const input = file ? await file.text() : String(data.get("text") ?? "");
    let content: unknown;
    try {
      content = JSON.parse(input.trim());
    } catch {
      throw Error("无法解析 JSON，请提供一个书源对象或书源数组。");
    }
    const raw = Array.isArray(content) ? content : [content];
    if (!raw.length || raw.length > 500 || raw.some(v => !v || typeof v !== "object" || Array.isArray(v)))
      throw Error("一次可检查 1 至 500 个书源对象。");
    if (new Blob([JSON.stringify(raw)]).size > 1048000)
      throw Error("书源内容过大，请分批导入。");
    const result = await write<Inspection[]>("/book-sources/preview", { content: raw });
    if (result.length !== raw.length) throw Error("预检结果不完整，请重新检查。");
    inspect({ raw, rows: result });
    select(recommended(result));
  }

  return <section className="source-import" aria-label="导入阅读书源">
    <div className="source-status-line">
      <strong><FileJson size={17} aria-hidden="true" />阅读书源</strong>
      <div className="source-modes">
        {(["file", "paste"] as const).map(m => <button type="button" key={m}
          disabled={busy} aria-pressed={mode === m}
          onClick={() => { if (m !== mode) { setMode(m); reset(); } }}>
          {m === "file" ? "本地文件" : "粘贴 JSON"}
        </button>)}
      </div>
    </div>
    <form ref={form} onSubmit={e => {
      e.preventDefault();
      const data = new FormData(e.currentTarget);
      void run(() => check(data));
    }}>
      {mode === "file" ?
        <input type="file" aria-label="书源 JSON" accept=".json,application/json"
          name="file" required disabled={busy} onChange={reset} /> :
        <textarea name="text" rows={4} aria-label="书源 JSON 内容" spellCheck={false}
          placeholder="粘贴单个书源或 JSON 数组" required disabled={busy} onChange={reset} />}
      <small>预检只在本机进行。支持 CSS、简单 JSON 路径和 ## 正则清理。请勿导入登录信息或密钥。</small>
      {!preview && <button className="btn primary" disabled={busy}>检查书源</button>}
    </form>
    {preview && <>
      <div className="source-status-line" role="status">
        <strong>共 {rows.length} 个 · 规则兼容 {compatible} 个</strong>
        <span>重复地址 {duplicates} 个</span>
      </div>
      <div className="work-actions">
        <button className="btn" disabled={busy} onClick={() => select(recommended(rows))}>只选兼容的新书源</button>
        <button className="btn" disabled={busy} onClick={() => select(new Set())}>清空选择</button>
      </div>
      {duplicates > 0 && <label className="check">
        <input type="checkbox" disabled={busy} checked={replace} onChange={e => {
          overwrite(e.target.checked);
          if (!e.target.checked) select(new Set([...selected].filter(i => !rows[i].duplicate)));
        }} />允许替换同地址的配置，重复项以最后选中项为准
      </label>}
      <Virtuoso className="source-inspections" data={rows}
        style={{height: Math.min(rows.length * 104, 280)}}
        itemContent={(i, row) => {
          const issue = !!row.unsupported.length;
          const Icon = issue ? CircleAlert : row.duplicate ? Copy : CheckCircle2;
          return <label className="source-inspection">
            <input type="checkbox" aria-label={"选择书源 " + (row.name || (i + 1))}
              disabled={busy || (row.duplicate && (!replace || issue))}
              checked={selected.has(i)} onChange={e => {
                const ids = new Set(selected);
                if (e.target.checked) ids.add(i); else ids.delete(i);
                select(ids);
              }}/>
            <span>
              <strong><Icon size={15} aria-hidden="true"/>{row.name || "未命名"}</strong>
              <small className="truncate block">{row.baseUrl}</small>
              <small>{row.duplicate && "重复地址 · "}{issue
                ? "不支持的规则 · " + row.unsupported.join("、") + (row.duplicate ? "（保留原配置）" : "（导入后停用）")
                : row.enabled ? "导入后启用" : "导入后停用"}</small>
            </span>
          </label>;
        }} />
      <div className="source-status-line">
        <span>已选择 {selected.size} 个</span>
        <button className="btn primary" disabled={busy || !selected.size} onClick={() =>
          void run(async () => {
            const content = preview.raw.filter((_, i) => selected.has(i));
            await submit("/book-sources/import", { content, replace });
            reset();
            form.current?.reset();
            await onImported();
          }, "导入完成，请在下方查看书源。")
        }>导入书源</button>
      </div>
    </>}
    {status}
  </section>;
}
