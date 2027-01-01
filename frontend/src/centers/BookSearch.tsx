import { useEffect, useMemo, useRef, useState } from "react";
import { BookOpen, ChevronRight, Library, Search } from "lucide-react";
import { Virtuoso } from "react-virtuoso";
import { get, message, url, write, type Page } from "../api";
import { Modal } from "../ui";
import { refresh, submit, usePages, useWork } from "../workspace";

type Source = { id: string; name: string; enabled: boolean; unsupported: string[]; baseUrl: string };
type Hit = { key: string; title: string; author?: string };
type Result = { source: Source; hits: Hit[]; error?: string };
type Edition = { source: Source; hit: Hit };
type Book = { id: string; title: string; author?: string; editions: Edition[] };
type Sample = { chapter: string; latest: string; count: number; excerpt: string };

const normalized = (s = "") => s.normalize("NFKC").trim().toLowerCase().replace(/\s+/g, " ");
function mergeBooks(results: Result[], keyword: string, precise: boolean, popular: boolean) {
  const grouped = new Map<string, Book>();
  const q = normalized(keyword);
  for (const {source, hits} of results) {
    for (const hit of hits) {
      const title = normalized(hit.title), author = normalized(hit.author);
      if (precise && !title.includes(q) && !author.includes(q)) continue;
      const id = JSON.stringify([title, author]);
      const book = grouped.get(id) ?? { id, title: hit.title, author: hit.author, editions: [] as Edition[] };
      if (!book.editions.some(e => e.source.id === source.id && e.hit.key === hit.key))
        book.editions.push({source, hit});
      grouped.set(id, book);
    }
  }
  const score = (book: Book) => normalized(book.title) === q ? 3 :
    normalized(book.title).startsWith(q) ? 2 : normalized(book.title).includes(q) ? 1 : 0;
  return Array.from(grouped.values()).sort((a,b) => {
    const relevance = score(b) - score(a);
    const count = new Set(b.editions.map(e => e.source.id)).size - new Set(a.editions.map(e => e.source.id)).size;
    return (popular ? count || relevance : relevance || count) || a.title.localeCompare(b.title, "zh");
  });
}

export function BookSearch({library, close, manage}: {library?: string; close: () => void; manage: () => void}) {
  const sources = usePages<Source>("/book-sources");
  const enabled = sources.items.filter(s => s.enabled && !s.unsupported?.length);
  const [selected, select] = useState<Set<string>>();
  const chosen = enabled.filter((s, i) => selected ? selected.has(s.id) : i < 8);
  const [results, setResults] = useState<Result[]>([]);
  const [query, setQuery] = useState("");
  const [total, setTotal] = useState(0);
  const [running, setRunning] = useState(false);
  const [precise, setPrecise] = useState(false);
  const [popular, setPopular] = useState(false);
  const [opened, open] = useState<string>();
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  const books = useMemo(() => mergeBooks(results, query, precise, popular), [results, query, precise, popular]);
  const selectedBook = books.find(b => b.id === opened);
  const failures = results.filter(r => r.error);
  function stop() {
    controller.current?.abort();
    controller.current = null;
    setRunning(false);
  }
  async function search(term: string, targets: Source[], retry = false) {
    if (!term || !targets.length) return;
    stop();
    const task = new AbortController();
    controller.current = task;
    const queue = targets.slice();
    open(undefined);
    if (!retry) {
      setResults([]);
      setTotal(targets.length);
    } else {
      setResults(old => old.filter(r => !r.error));
    }
    setQuery(term);
    setRunning(true);
    async function worker() {
      while (queue.length && !task.signal.aborted) {
        const source = queue.shift()!;
        let result: Result;
        try {
          const page = await get<Page<Hit>>(url("/book-sources/" + source.id + "/search", {q:term, limit:200}), task.signal);
          result = {source, hits:page.items};
        } catch (e) {
          result = {source, hits:[], error:message(e)};
        }
        if (controller.current === task) setResults(old => [...old, result]);
      }
    }
    await Promise.all(Array.from({length:Math.min(4, queue.length)}, worker));
    if (controller.current === task) setRunning(false);
  }
  return <Modal label="搜书" className="wide novel-search" close={close}>
    <div className="work-stack">
      <form className="novel-query" onSubmit={e => {
        e.preventDefault();
        void search(String(new FormData(e.currentTarget).get("q") || "").trim(), chosen);
      }}>
        <input type="search" name="q" placeholder="输入书名或作者" aria-label="搜书关键词" required maxLength={80} />
        <button className="btn primary" disabled={!chosen.length}><Search size={16}/>搜书</button>
      </form>
      <details className="novel-source-list">
        <summary>已选 {chosen.length} 个书源 · 关键词只发送给勾选的网站</summary>
        <div className="work-actions">
          <button className="btn" onClick={() => select(new Set(enabled.map(s=>s.id)))}>全选已加载</button>
          <button className="btn" onClick={() => select(new Set())}>全不选</button>
          <button className="btn" onClick={manage}>管理书源</button>
        </div>
        {enabled.map(s => <label className="check" key={s.id}>
          <input type="checkbox" checked={chosen.some(v=>v.id===s.id)} onChange={e => {
            const ids = new Set(chosen.map(v=>v.id));
            if (e.target.checked) ids.add(s.id); else ids.delete(s.id);
            select(ids);
          }}/>
          <span>{s.name}<small className="block">{s.baseUrl}</small></span>
        </label>)}
      </details>
      {sources.footer}
      {!enabled.length && sources.ready && <button className="btn" onClick={manage}>导入或启用书源</button>}
      {query && <>
        <div className="work-actions">
          <strong role="status">{books.length} 本 · {results.length}/{total} 个书源</strong>
          {running && <button className="btn" onClick={stop}>停止搜索</button>}
          <label className="check"><input type="checkbox" checked={precise}
            onChange={e=>setPrecise(e.target.checked)}/>仅书名或作者匹配</label>
          <select aria-label="搜书排序" value={popular ? "sources" : "relevance"}
            onChange={e=>setPopular(e.target.value === "sources")}>
            <option value="relevance">相关度</option><option value="sources">来源数</option>
          </select>
        </div>
        {!!failures.length && <details>
          <summary>{failures.length} 个书源查询失败</summary>
          {failures.map(r=><p key={r.source.id}>{r.source.name} · {r.error}</p>)}
          <button className="btn" disabled={running} onClick={()=>void search(query,failures.map(r=>r.source),true)}>重试失败书源</button>
        </details>}
        {!books.length && !running && <p>没有匹配的书籍，试试其他关键词或书源。</p>}
        {!!books.length && <Virtuoso data={books} fixedItemHeight={76}
          style={{height:"min(48dvh," + Math.min(460,books.length*76) + "px)"}}
          computeItemKey={(_,book)=>book.id}
          itemContent={(_,book) => <button className="novel-hit" onClick={()=>open(book.id)}>
            <span className="novel-glyph" aria-hidden="true">{Array.from(book.title)[0]}</span>
            <span><strong className="truncate block">{book.title}</strong><small className="truncate block">{book.author || "作者未知"}</small></span>
            <small>{new Set(book.editions.map(e=>e.source.id)).size} 源</small><ChevronRight size={16}/>
          </button>} />}
      </>}
    </div>
    {selectedBook && <Editions book={selectedBook} library={library} back={()=>open(undefined)} done={close}/>}
  </Modal>;
}

function Editions({book, library, back, done}: {book:Book; library?:string; back:()=>void; done:()=>void}) {
  const [index, select] = useState(0);
  const [sample, setSample] = useState<Sample>();
  const [error, fail] = useState("");
  const [loading, pending] = useState(false);
  const {source, hit} = book.editions[index];
  const active = useRef<AbortController | null>(null);
  const {busy, run, status} = useWork();
  const path = "/book-sources/" + source.id;
  useEffect(() => () => active.current?.abort(), []);
  async function preview() {
    active.current?.abort();
    const request = new AbortController();
    active.current = request;
    pending(true); fail(""); setSample(undefined);
    try {
      const response = await write<Sample>(path + "/sample", {key:hit.key}, "POST", undefined, request.signal);
      if (!request.signal.aborted) setSample(response);
    } catch (e) {
      if (!request.signal.aborted) fail(message(e));
    } finally {
      if (!request.signal.aborted) pending(false);
    }
  }
  return <Modal label={book.title} className="wide" close={back}>
    <section className="work-stack novel-editions">
      <div className="source-status-line"><strong>{book.author || "作者未知"}</strong><small>选择书源后可试读首章</small></div>
      <select aria-label="切换试读书源" disabled={busy} value={index} onChange={e => {
        active.current?.abort();
        pending(false); fail(""); setSample(undefined); select(Number(e.target.value));
      }}>
        {book.editions.map((edition,i)=><option key={edition.hit.key} value={i}>{edition.source.name} · {i+1}</option>)}
      </select>
      <div className="work-actions">
        <button className="btn" disabled={loading || busy} onClick={()=>void preview()}>
          <BookOpen size={16}/>{loading ? "读取中…" : "试读首章"}
        </button>
        <button className="btn primary" disabled={!library || busy} onClick={()=>void run(async ()=>{
          await submit(path + "/subscribe", {key:hit.key, libraryId:library});
          refresh("center","libraries","pages");
          done();
        })}><Library size={16}/>加入书架</button>
      </div>
      {!library && <small>加入书架前请先添加图书目录。</small>}
      {status}
      {error && <p role="alert">{error}。可以切换其他来源再试。</p>}
      {sample && <>
        <small>共 {sample.count} 章 · 最新 {sample.latest}</small>
        <article className="novel-excerpt"><h3>{sample.chapter}</h3>{sample.excerpt}</article>
      </>}
    </section>
  </Modal>;
}
