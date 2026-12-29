import { useEffect, useState } from "react";
import { get, write, message, type Entry } from "./api";
import { Modal, Spinner } from "./ui";

type Share = { id: string; link: string; count: number; disabled: boolean; expires: string | null };
type List = { items: Share[]; more: boolean };

export function Shares({ site, file, close }: { site: string; file?: Entry; close: () => void }) {
  const root = "/sites/" + site + "/shares";
  const [page, go] = useState(1);
  const [version, refresh] = useState(0);
  const [list, show] = useState<List>();
  const [created, setCreated] = useState<Share>();
  const [pending, confirm] = useState("");
  const [busy, lock] = useState(false);
  const [error, warn] = useState("");
  const [notice, tell] = useState("");
  useEffect(() => {
    const ac = new AbortController();
    show(undefined);
    warn("");
    void get<List>(root + "?page=" + page, ac.signal).then(data => {
      if (!ac.signal.aborted) show(data);
    }).catch(e => {
      if (!ac.signal.aborted) warn("无法读取分享，请确认站点版本和账号权限。" + message(e));
    });
    return () => ac.abort();
  }, [root, page, version]);
  async function change(fn: () => Promise<void>) {
    lock(true);
    warn("");
    tell("");
    try {
      await fn();
      confirm("");
      go(1);
      refresh(n => n + 1);
    } catch (e) {
      warn(message(e) + "。如请求超时，请刷新列表核对后再操作。");
    } finally {
      lock(false);
    }
  }
  function link(v: Share) {
    return (
      <div className="work-block" key={v.id}>
        <small>{v.count} 项 · {v.disabled ? "已停用" : v.expires ? new Date(v.expires).toLocaleString() + " 到期" : "长期有效"}</small>
        <input readOnly aria-label="分享链接" value={v.link} onFocus={e => e.currentTarget.select()} />
        <div className="flex flex-wrap gap-2">
          <button className="btn" onClick={async () => {
            try {
              await navigator.clipboard.writeText(v.link);
              tell("链接已复制，提取码请单独发送。");
            } catch { tell("请选中上方链接手动复制。"); }
          }}>复制链接</button>
          {pending === v.id ? <>
            <button className="btn danger" disabled={busy} onClick={() => void change(async () => {
              await write(root + "/" + encodeURIComponent(v.id), undefined, "DELETE");
              if (created?.id === v.id) setCreated(undefined);
              tell("已撤销分享");
            })}>确认撤销</button>
            <button className="btn" onClick={() => confirm("")}>取消</button>
          </> : <button className="btn" onClick={() => confirm(v.id)}>撤销分享</button>}
        </div>
      </div>
    );
  }
  return (
    <Modal label="我的分享" close={close}>
      <div className="work-stack">
        {file && !created && list && <form onSubmit={e => {
          e.preventDefault();
          const data = new FormData(e.currentTarget);
          void change(async () => {
            const result = await write<Share>(root, {
              fileId: file.id, rev: file.rev, days: Number(data.get("days")),
              password: String(data.get("password") ?? ""), confirm: true,
            });
            setCreated(result);
            tell("分享已创建，请妥善保存提取码。");
          });
        }}>
          <strong className="break-all">{file.name}</strong>
          <label>有效天数<input type="number" name="days" min="1" max="30" defaultValue="7" required /></label>
          <label>提取码<input type="password" autoComplete="new-password" name="password" minLength={4} maxLength={64} placeholder="可选，留空则凭链接访问" /></label>
          <label><input type="checkbox" required /> 允许持有链接和所需提取码的人访问{file.kind === "folder" ? "整个目录及其内容" : "此文件"}</label>
          <footer><button className="btn primary" disabled={busy}>创建分享</button></footer>
        </form>}
        {error && <p role="alert">{error}</p>}
        {notice && <p role="status">{notice}</p>}
        {created && link(created)}
        <div className="flex flex-wrap gap-2">
          <button className="btn" disabled={busy} onClick={() => {setCreated(undefined);refresh(n => n + 1);}}>刷新分享</button>
          {page > 1 && <button className="btn" onClick={() => go(page - 1)}>上一页</button>}
          {list?.more && <button className="btn" onClick={() => go(page + 1)}>下一页</button>}
        </div>
        {!list && !error && <Spinner />}
        {list?.items.filter(v => v.id !== created?.id).map(link)}
        {list?.items.length === 0 && !created && <small>本页没有当前账号创建的分享。</small>}
      </div>
    </Modal>
  );
}
