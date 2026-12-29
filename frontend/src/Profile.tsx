import { useState } from "react";
import { message, write } from "./api";
import { Modal } from "./ui";
import { refresh } from "./workspace";

type Request = { siteId: string; password: string; archive: unknown; preferences: boolean };
type Preview = {
  source: string; target: string; mounts: number; omitted: number;
  preferences?: { parallel: number; cacheBytes: string };
  plan: { added: number; conflicts: number; skipped: number; counts: Record<string, number>; reasons?: Record<string, number>; token: string };
};
type Export = { archive: unknown; entries: number; mounts: number; skipped: number };
const labels: Record<string, string> = {
  tags: "标签", favorites: "收藏", progress: "进度", playlists: "歌单",
  highlights: "书签", watched: "已看", preferences: "资源偏好", libraries: "媒体目录",
};
const reasonLabels: Record<string, string> = {
  unindexed: "文件未索引",
  unconfirmed_cfi: "CFI 未确认章节",
  invalid_cfi: "CFI 格式无效",
  unsupported_format: "非 EPUB 格式无法核验 CFI",
  unreadable_epub: "EPUB 暂不可读取",
  duplicate_scope: "重复媒体目录",
  existing_record: "已有同名记录",
  invalid_entry: "记录格式无效",
};

export function Profile({ site, close }: { site: string; close: () => void }) {
  const [pending, stage] = useState<{ input: Request; preview: Preview }>();
  const [busy, lock] = useState(false);
  const [notice, report] = useState("");
  const [error, warn] = useState("");
  const update = () => refresh("files", "libraries", "resource", "pages", "center", "search", "media");
  async function run(fn: () => Promise<void>) {
    if (busy) return;
    lock(true);
    report("");
    warn("");
    try { await fn(); } catch (e) { warn(message(e)); } finally { lock(false); }
  }
  async function save(form: HTMLFormElement) {
    const d = new FormData(form);
    const password = String(d.get("key") || "");
    if (password !== d.get("again")) throw Error("两次输入的密码不一致。");
    const data = await write<Export>("/profile/export", {
      siteId: site, password, includeMounts: d.has("mounts"),
    });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([JSON.stringify(data.archive)], { type: "application/json" }));
    a.download = "OpenListDrive-" + new Date().toISOString().slice(0, 10) + ".json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 30000);
    form.reset();
    report("已请求保存加密文件。资料 " + data.entries + " 项，挂载 " + data.mounts +
      " 项，未关联 " + data.skipped + " 项。请确认文件已保存。");
  }
  async function inspect(form: HTMLFormElement) {
    const d = new FormData(form), file = d.get("file") as File;
    if (!file.size || file.size > 16 * 1024 * 1024) throw Error("请选择 16 MiB 以内的备份。");
    const input = {
      siteId: site, preferences: d.has("prefs"), password: String(d.get("key") || ""),
      archive: JSON.parse((await file.text()).replace(/^\uFEFF/, "")) as unknown,
    };
    const preview = await write<Preview>("/profile/preview", input);
    stage({ input, preview });
    form.reset();
  }
  const v = pending?.preview, plan = v?.plan;
  return (
    <Modal label="资料备份与恢复" close={close}>
      <div className="work-stack">
        {pending && v && plan ? <>
          <h3>恢复预览</h3>
          <p className="break-all">来源 {v.source} → 当前站点 {v.target}。请确认站点和账号对应。</p>
          <p>新增 {plan.added} 项，保留已有或重复 {plan.conflicts} 项，跳过无效或未索引 {plan.skipped} 项，来源未转换 {v.omitted} 项。</p>
          {Object.entries(plan.counts).map(([k, n]) => <p key={k}>{labels[k] ?? k} · {n}</p>)}
          {plan.reasons && Object.entries(plan.reasons).map(([k, n]) => <p key={"reason-" + k}>未写入明细：{reasonLabels[k] ?? k} · {n}</p>)}
          {pending.input.preferences && v.preferences && <p>应用全局并发数 {v.preferences.parallel}、缓存预算 {v.preferences.cacheBytes} 字节。</p>}
          {!!v.mounts && <p>另有 {v.mounts} 个挂载。请到「本机存储 → 导入备份」单独选择并核对授权。</p>}
          <p>只在本机恢复。先登录并建立索引，未匹配的路径或未确认章节可检查报告后重试。新增媒体目录需手动扫描。</p>
          <button className="btn primary" disabled={busy || !(plan.added || plan.counts.preferences)}
            onClick={() => run(async () => {
              await write("/profile/restore", { ...pending.input, token: plan.token });
              update();
              stage(undefined);
              report("已恢复资料，新增 " + plan.added + " 项。");
            })}>确认恢复到当前站点</button>
          <button className="btn" disabled={busy} onClick={() => { stage(undefined); warn(""); }}>取消预览</button>
        </> : <>
          <form className="work-block" onSubmit={e => {
            e.preventDefault();
            const form = e.currentTarget;
            void run(() => save(form));
          }}>
            <h3>导出当前站点资料</h3>
            <p>含收藏、媒体目录、已索引文件的个人资料和资源偏好。排除登录会话与账号密码。请妥善保存密码。</p>
            <label>导出密码<input name="key" required type="password" autoComplete="new-password" minLength={10} placeholder="至少 10 个字符" /></label>
            <label>重复导出密码<input name="again" required type="password" autoComplete="new-password" minLength={10} /></label>
            {site === "local" && <label><input type="checkbox" name="mounts" style={{ width: 20 }} />加密包含已启用、由客户端管理且支持恢复的挂载及其凭据</label>}
            <button className="btn" disabled={busy}>导出加密备份</button>
          </form>
          <form className="work-block" onSubmit={e => {
            e.preventDefault();
            const form = e.currentTarget;
            void run(() => inspect(form));
          }}>
            <h3>导入资料</h3>
            <label>New 备份或 Glass 转换文件<input type="file" name="file" required accept=".json,application/json" /></label>
            <label>解密密码（Glass 转换文件留空）<input name="key" type="password" autoComplete="off" /></label>
            <label><input name="prefs" type="checkbox" style={{ width: 20 }} />允许更新全局并发数与缓存预算</label>
            <button className="btn primary" disabled={busy}>预览资料</button>
          </form>
          <button className="btn" disabled={busy} onClick={() => {
            if (window.confirm("撤销本站最近一次资料恢复？导入项若有后续修改，整次撤销会停止。挂载不受影响。"))
              void run(async () => {
                await write("/profile/undo", { siteId: site });
                update();
                report("已撤销最近一次资料恢复。");
              });
          }}>撤销最近一次资料恢复</button>
        </>}
        {busy && <p role="status">正在处理…</p>}
        {notice && <p role="status">{notice}</p>}
        {error && <p role="alert">{error} 请核对密码、文件格式或重新预览。</p>}
      </div>
    </Modal>
  );
}