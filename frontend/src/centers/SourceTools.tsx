import { useState } from "react";
import { ArrowUp, Folder, Search } from "lucide-react";
import type { Open } from "../main";
import type { Kind, Item } from "../Center";
import { url, type Entry } from "../api";
import { usePages } from "../workspace";
import { Modal } from "../ui";
import { LibraryThumb } from "../Media";

export function PickDirectory({ site, choose, close }: { site: string; choose: (path: string) => void; close: () => void }) {
  const [path, setPath] = useState("/");
  const dirs = usePages<Entry>(url("/files", { siteId: site, path, foldersFirst: "true" }));
  return <Modal label="选择云端目录" close={close}>
    <div className="work-row">
      <button className="btn" disabled={path === "/"} onClick={() => setPath(path.slice(0, path.lastIndexOf("/")) || "/")}><ArrowUp size={15}/>上级</button>
      <strong className="truncate flex-1">{path}</strong>
      <button className="btn primary" onClick={() => choose(path)}>选择此目录</button>
    </div>
    {dirs.items.filter(v => v.kind === "folder").map(v => <button className="action" key={v.id} onClick={() => setPath(v.path)}>
      <Folder size={18}/><span className="truncate">{v.name}</span>
    </button>)}
    {dirs.footer}
  </Modal>;
}

export function PhotoFolders({ id, choose, close, lite }: { id: string; lite: boolean; choose: (p:string) => void; close: () => void }) {
  const groups = usePages<{path:string; count:number; coverId:string}>(url("/photos", {libraryId:id, folders:"true"}));
  return <Modal label="相册文件夹" className="wide" close={close}>
    <button className="action" onClick={() => choose("")}>全部照片</button>
    {groups.items.map(g => <button key={g.path} className="action indexed-row" onClick={() => choose(g.path)}>
      <LibraryThumb file={{ id:g.coverId, lite, kind:"photo", name:"目录封面" }} edge={160}/>
      <strong className="truncate flex-1">{g.path}</strong><small>{g.count} 项</small>
    </button>)}
    {groups.footer}
  </Modal>;
}

export function IndexedShelf({ site, kind, open, readFile, close }: {
  site: string; kind: Kind; open: Open; readFile: (v:Item) => void; close: () => void;
}) {
  const [q, set] = useState("");
  const fileKind = {music:"audio", movies:"video", photos:"photo", books:"reading"}[kind];
  const index = usePages<Entry>(url("/search", { siteId:site, path:"/", scope:"index", q, kind:fileKind }));
  return <Modal label="全盘索引" className="wide" close={close}>
    <p>只浏览文件管理已索引的内容，不启动扫描或更改目录库。</p>
    <form onSubmit={event => { event.preventDefault(); set(String(new FormData(event.currentTarget).get("q") || "").trim()); }}>
      <input type="search" name="q" aria-label="搜索全盘索引" placeholder="文件名" />
      <button className="btn"><Search size={16}/>搜索</button>
    </form>
    {index.items.map((v,i) => <button className="action indexed-row" key={v.id} onClick={() => {
      close();
      if (kind === "books") readFile({id:v.id,rev:v.rev,fileId:v.id,title:v.name.replace(/\.[^.]+$/,""),format:v.name.split(".").pop()?.toLowerCase()});
      else open(index.items,i);
    }}>
      <LibraryThumb file={{...v, artwork:v.kind === "audio"}} edge={160}/>
      <span className="truncate flex-1">{v.name}<small className="block truncate">{v.path}</small></span>
    </button>)}
    {index.ready && !index.items.length && <p>未找到已索引的匹配文件。</p>}
    {index.footer}
  </Modal>;
}
