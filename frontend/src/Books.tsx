import { Virtuoso } from "react-virtuoso";
import { SourceImport } from "./centers/SourceImport";
import { ExportNotes, ReadAloud, readingPosition, restorePosition } from "./ReaderTools";
import { useState, useEffect, useRef, useLayoutEffect } from "react";
import { ChevronLeft, ChevronRight, Bookmark, Trash2 } from "lucide-react";
import { cache, write, url, message } from "./api";
import { FoliateReader } from "./FoliateReader";
import {
  usePages,
  useResource,
  useWork,
  field,
  WorkForm,
  submit,
  refresh,
} from "./workspace";
import { Modal, IconButton, Spinner, Empty, usePreference } from "./ui";
import type { Item } from "./Center";
type Mark = {
  id: string;
  rev: string;
  chapterId: string;
  start: number;
  note: string;
  quote: string;
  color?: string;
  cfi?: string;
};
type Progress = { rev: string; chapterId?: string; offset?: number; cfi?: string };
type Source = {
  id: string;
  name: string;
  baseUrl: string;
  enabled: boolean;
  rules: Record<string, string>;
  rev: string;
  unsupported: string[];
};
export function Sources({
  library,
  close,
}: {
  library?: string;
  close: () => void;
}) {
  const sources = usePages<Source>("/book-sources");
  const [id, select] = useState(""),
    [term, query] = useState("");
  const matches = usePages<{ key: string; title: string; author?: string }>(
    id && term ? url("/book-sources/" + id + "/search", { q: term }) : "",
  );
  const { busy, status, run } = useWork();
  const [health, show] = useState("");
  return (
    <Modal className="wide" label="书源管理" close={close}>
      <div className="work-stack">
        <SourceImport onImported={async () => {
          select("");
          query("");
          show("");
          await sources.refresh();
        }} />
        {!library && <p>可以先检查、导入和搜索书源。要加入书架，请先在图书中心添加目录。</p>}
        {status}
        {sources.items.map((v) => {
          const path = "/book-sources/" + v.id;
          return (
            <div className="work-block" key={v.id}>
              <div className="source-status-line">
                <strong>{v.name}</strong>
                <span className="status-pill">{v.unsupported?.length ? "规则不兼容" : v.enabled ? "已启用" : "已停用"}</span>
              </div>
              <small>{v.baseUrl}</small>
              {v.unsupported?.length > 0 && (
                <p>不支持的规则 · {v.unsupported.join("、")}</p>
              )}
              <div className="work-actions">
                {!v.unsupported?.length && (
                  <>
                    <button
                      className="btn"
                      disabled={busy}
                      onClick={() =>
                        run(async () => {
                          await write(
                            path,
                            {
                              name: v.name,
                              baseUrl: v.baseUrl,
                              enabled: !v.enabled,
                              rules: v.rules,
                            },
                            "PUT",
                            v.rev,
                          );
                          await sources.refresh();
                          select("");
                        })
                      }
                    >
                      {v.enabled ? "停用" : "启用"}
                    </button>
                    <button
                      className="btn"
                      disabled={!v.enabled || busy}
                      onClick={() =>
                        run(async () => {
                          const r = await write<{ available: boolean }>(
                            path + "/test",
                          );
                          show(v.name + (r.available ? " 首页可访问，搜索与章节待验证" : " 首页无法访问"));
                        })
                      }
                    >
                      测试
                    </button>
                    <button
                      className="btn"
                      disabled={!v.enabled}
                      onClick={() => {
                        select(v.id);
                        query("");
                      }}
                    >
                      搜索书籍
                    </button>
                  </>
                )}
                <button
                  className="btn"
                  onClick={() => {
                    if (
                      window.confirm("移除该书源会影响已订阅章节，确认移除？")
                    )
                      run(async () => {
                        await write(path, undefined, "DELETE", v.rev);
                        select("");
                        await sources.refresh();
                      });
                  }}
                >
                  移除
                </button>
              </div>
              {health && health.startsWith(v.name + " ") && <p>{health}</p>}
              {id === v.id && (
                <>
                  <WorkForm
                    busy={busy}
                    label="搜索"
                    save={(d) => query(field(d, "q"))}
                  >
                    <input name="q" placeholder="书名" required />
                  </WorkForm>
                  {term && matches.ready && !matches.items.length && <p role="status">没有找到相关书籍，请检查关键词或搜索规则。</p>}
                  {matches.items.map((b) => (
                    <div className="work-row" key={b.key}>
                      <strong>
                        {b.title} · {b.author}
                      </strong>
                      <button
                        className="btn"
                        disabled={!library || busy}
                        onClick={() =>
                          run(async () => {
                            await submit(path + "/subscribe", {
                              key: b.key,
                              libraryId: library,
                            });
                            refresh("center");
                            close();
                          })
                        }
                      >
                        加入书架
                      </button>
                    </div>
                  ))}
                  {matches.footer}
                </>
              )}
            </div>
          );
        })}
        {sources.footer}
      </div>
    </Modal>
  );
}
const FOLIATE_FORMATS = new Set(["epub", "mobi", "azw", "azw3", "kf8", "fb2", "cbz"]);

export function Reader({ book, close }: { book: Item; close: () => void }) {
  const fmt = (book.format || "").toLowerCase();
  const supportsFoliate = Boolean(book.fileId) && FOLIATE_FORMATS.has(fmt);
  const supportsPlain = fmt === "epub" || fmt === "txt" || fmt === "md" || fmt === "online" || !supportsFoliate;
  const [plainMode, setPlainMode] = useState(!supportsFoliate);

  if (supportsFoliate && !plainMode) {
    return (
      <Modal className="book-modal" label={book.title || "阅读"} close={close}>
        <FoliateReader
          book={book}
          onSwitchPlain={supportsPlain ? () => setPlainMode(true) : undefined}
        />
      </Modal>
    );
  }
  return (
    <PlainReader
      book={book}
      close={close}
      onSwitchRich={supportsFoliate ? () => setPlainMode(false) : undefined}
    />
  );
}

function PlainReader({
  book,
  close,
  onSwitchRich,
}: {
  book: Item;
  close: () => void;
  onSwitchRich?: () => void;
}) {
  const base = "/books/" + book.id;
  const chapters = usePages<{ id: string; title: string }>(base + "/chapters");
  const progress = useResource<Progress>(base + "/progress"),
    marks = usePages<Mark>(base + "/highlights");
  const [chosen, select] = useState<string>(),
    [offset, setOffset] = useState<number>(),
    [list, show] = useState(false);
  const [font, resize] = usePreference("reading.font", 18);
  const [paperTheme, setPaperTheme] = usePreference<"paper" | "sepia" | "night">(
    "reading.paperTheme",
    "paper",
  );
  const ref = useRef<HTMLElement>(null);
  const work = useWork();
  const target = chosen ?? progress.data?.chapterId;
  const i = target ? chapters.items.findIndex((c) => c.id === target) : 0;
  const chapter = chapters.items[Math.max(i, 0)];
  const text = useResource<{ text: string }>(
    chapter && !progress.isLoading && (i >= 0 || !chapters.more)
      ? base + "/chapters/" + chapter.id
      : "",
  );
  const body = text.data?.text ?? "";
  useEffect(() => {
    if (i < 0 && chapters.more && !chapters.ready) return;
    if (i < 0 && chapters.more) void chapters.refreshNext();
  }, [i, chapters.more, chapters.items.length]);
  const start = offset ?? progress.data?.offset ?? 0;
  const [paged, paginate] = usePreference("reading.paged", true);
  const [immersive, focus] = useState(false);
  const [find, setFind] = useState(false);
  const [toc, openToc] = useState(false);
  const [tocQuery, filterToc] = useState("");
  const [reversed, reverse] = useState(false);
  const [spacing, setSpacing] = usePreference("reading.paragraphGap", 0.7);
  const [indent, setIndent] = usePreference("reading.indent", false);
  const [autoSave, setAutoSave] = usePreference("reading.autoSave", true);
  const [checkpoint, setCheckpoint] = useState("");
  const [dirty, setDirty] = useState(0);
  const saving = useRef(Promise.resolve());
  const pending = useRef<{chapterId: string; offset: number} | null>(null);
  const rev = useRef<string | undefined>(undefined);
  const autoTimer = useRef(0);
  useEffect(() => {
    if (progress.data && rev.current == null) rev.current = progress.data.rev;
  }, [progress.data]);
  const filtered = toc ? chapters.items.filter(c =>
    c.title.toLowerCase().includes(tocQuery.trim().toLowerCase())) : [];
  if (reversed) filtered.reverse();
  const [term, setTerm] = useState("");
  const [family, setFamily] = usePreference("reading.family", "serif");
  const [leading, setLeading] = usePreference("reading.leading", 1.85);
  const [page, setPage] = useState(1), [pages, setPages] = useState(1);
  const anchor = useRef(0);
  const restoredScroll = useRef(-1);
  const touch = useRef<{ x:number; y:number } | null>(null);
  const suppress = useRef(0);
  function current() {
    return readingPosition(ref.current!, paged);
  }
  function update(userMoved = true) {
    const el = ref.current;
    if (!el?.clientWidth) return;
    setPage(1 + Math.round(el.scrollLeft / el.clientWidth));
    setPages(Math.max(1,Math.round(el.scrollWidth / el.clientWidth)));
    if (userMoved && body && chapter) {
      anchor.current = current().start;
      if (autoSave) {
        pending.current = {chapterId: chapter.id, offset: anchor.current};
        setDirty(n => n + 1);
      }
    }
  }
  useLayoutEffect(() => { anchor.current = start; }, [body, chapter?.id, offset]);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !body) return;
    function layout() {
      if (!el!.clientWidth) return;
      restorePosition(el!, paged, anchor.current);
      restoredScroll.current = el!.scrollTop;
      update(false);
    }
    layout();
    const resize = new ResizeObserver(layout);
    resize.observe(el);
    return () => resize.disconnect();
  }, [body, chapter?.id, offset, paged, immersive, family, font, leading, spacing, indent]);
  useLayoutEffect(() => {
    if (!chosen || !chapter || !body || !ref.current || !autoSave || i < 0) return;
    pending.current = {chapterId:chapter.id, offset:current().start};
    setDirty(n => n + 1);
  }, [body, chapter?.id, chosen, offset]);
  function move(id: string, n = 0) {
    select(id);
    setOffset(n);
    show(false);
    openToc(false);
    if (id === chapter?.id && ref.current) {
      restorePosition(ref.current,paged,n);
      update();
    }
  }
  async function turn(delta: number) {
    const el = ref.current;
    if (!el || !body) return;
    const old = paged ? el.scrollLeft : el.scrollTop;
    if (paged) el.scrollLeft += delta * el.clientWidth;
    else el.scrollTop += delta * Math.max(1,el.clientHeight - 2*font);
    update();
    if (old !== (paged ? el.scrollLeft : el.scrollTop)) return;
    if (delta < 0 && i > 0) move(chapters.items[i-1].id,Number.MAX_SAFE_INTEGER);
    if (delta > 0) {
      const next = chapters.items[i+1] ?? (chapters.more ? (await chapters.refreshNext()).data?.pages.at(-1)?.items[0] : undefined);
      if (next) move(next.id);
    }
  }
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (toc) return;
      if (e.key === "Escape" && immersive) { e.preventDefault(); focus(false); return; }
      if (e.altKey || e.ctrlKey || e.metaKey || (e.target as HTMLElement)?.closest?.("select,input,textarea")) return;
      if (["ArrowLeft","ArrowRight","PageUp","PageDown"].includes(e.key)) {
        e.preventDefault();
        void turn(["ArrowLeft","PageUp"].includes(e.key) ? -1 : 1);
      }
    }
    window.addEventListener("keydown",key);
    return () => window.removeEventListener("keydown",key);
  });
  const matches: {at:number;preview:string}[] = [];
  if (find && term) {
    let last = 0, runes = 0;
    while (matches.length < 100) {
      const index = body.indexOf(term,last);
      if (index === -1) break;
      runes += Array.from(body.slice(last,index)).length;
      matches.push({at:runes,preview:body.slice(Math.max(0,index-16),index+term.length+24)});
      last = index+term.length;
      runes += Array.from(term).length;
    }
  }
  function commit(pos: {chapterId:string; offset:number}) {
    window.clearTimeout(autoTimer.current);
    pending.current = null;
    const path = base + "/progress";
    const task = saving.current.then(async () => {
      if (rev.current == null || progress.data?.cfi) return;
      const saved = await write<Progress>(path, {...pos, completed:false}, "PUT", rev.current);
      rev.current = saved.rev;
      cache.setQueryData(["resource", path], saved);
      setCheckpoint("进度已同步");
    });
    saving.current = task.catch(e => setCheckpoint("未保存 · " + message(e)));
    return task;
  }
  const save = () => work.run(async () => {
    if (progress.data?.cfi) throw Error("请在原版排版中保存，以保留原有定位。");
    await commit({chapterId:chapter.id, offset:current().start});
  }, "已保存进度");
  useEffect(() => {
    if (!autoSave || !pending.current || progress.data?.cfi) return;
    autoTimer.current = window.setTimeout(() => {
      if (pending.current) void commit(pending.current);
    }, 1600);
    return () => window.clearTimeout(autoTimer.current);
  }, [dirty, autoSave, progress.data?.cfi]);
  const flush = useRef(() => Promise.resolve());
  flush.current = () => autoSave && pending.current && !progress.data?.cfi
    ? commit(pending.current) : saving.current;
  useEffect(() => {
    const hidden = () => {
      if (document.hidden) void flush.current();
    };
    document.addEventListener("visibilitychange", hidden);
    return () => {
      document.removeEventListener("visibilitychange", hidden);
      void flush.current().catch(() => {}).finally(() => refresh("center"));
    };
  }, []);
  async function updateBook() {
    const cut = book.id.indexOf(".");
    if (!book.sourceId || cut <= 0) return;
    await submit("/book-sources/" + book.sourceId + "/subscribe", {
      libraryId:book.id.slice(0,cut), key:book.id.slice(cut+1),
    });
    await chapters.refresh();
    refresh("center", "libraries");
  }
  let pos = 0;
  return (
    <Modal className="book-modal" label={book.title || "阅读"} close={close}>
      {!chapter && chapters.footer}
      {progress.error || text.error ? (
        <Empty error={progress.error || text.error} />
      ) : !chapter ? null : (
        <>
          {toc && <Modal className="wide" label="章节目录" close={()=>openToc(false)}>
            <div className="work-stack novel-toc">
              <div className="novel-query">
                <input type="search" aria-label="搜索已加载章节" placeholder="按章节标题搜索"
                  value={tocQuery} onChange={e=>filterToc(e.target.value)}/>
                <button className="btn" onClick={()=>reverse(!reversed)}>{reversed ? "改为正序" : "倒序"}</button>
              </div>
              <div className="source-status-line">
                <span>已加载 {chapters.items.length} 章 · 匹配 {filtered.length} 章</span>
                {book.sourceId && <button className="btn" disabled={work.busy}
                  onClick={()=>void work.run(updateBook, "已更新章节目录")}>检查更新</button>}
              </div>
              {work.status}
              {filtered.length > 0 && <Virtuoso key={String(reversed)+tocQuery}
                data={filtered} fixedItemHeight={48} style={{height:"min(48dvh,420px)"}}
                initialTopMostItemIndex={Math.max(0, filtered.findIndex(c=>c.id === chapter.id) - 2)}
                computeItemKey={(_,c)=>c.id}
                itemContent={(_,c)=><button type="button" className="toc-jump truncate"
                  aria-current={c.id === chapter.id ? "location" : undefined}
                  onClick={()=>move(c.id)}>{c.title}</button>}/>}
              {chapters.footer}
            </div>
          </Modal>}
          <div className="chapters">
            <button className="btn" onClick={()=>{filterToc(""); openToc(true);}}>目录</button>
            <IconButton
              label="上一章"
              icon={ChevronLeft}
              disabled={i <= 0}
              onClick={() => move(chapters.items[i - 1].id)}
            />
            <select
              aria-label="章节"
              value={chapter.id}
              onChange={(e) => move(e.target.value)}
            >
              {chapters.items.map((v) => (
                <option key={v.id} value={v.id}>
                  {v.title}
                </option>
              ))}
            </select>
            <IconButton
              label="下一章"
              icon={ChevronRight}
              disabled={!chapters.items[i + 1] && !chapters.more}
              onClick={async () => {
                const c =
                  chapters.items[i + 1] ??
                  (await chapters.refreshNext()).data?.pages.at(-1)?.items[0];
                if (c) move(c.id);
              }}
            />
          </div>
          <div className="work-actions mt-3 reader-toolbar">
            <button className="btn primary" onClick={() => focus(true)}>沉浸阅读</button>
            <button className="btn" onClick={() => paginate(!paged)}>{paged ? "切换滚动" : "切换分页"}</button>
            <select aria-label="正文字体" value={family} onChange={e => setFamily(e.target.value)}>
              <option value="serif">宋体</option><option value="sans-serif">黑体</option><option value="KaiTi, STKaiti, serif">楷体</option>
            </select>
            <select aria-label="行距" value={leading} onChange={e => setLeading(Number(e.target.value))}>
              <option value={1.5}>紧凑</option><option value={1.85}>标准</option><option value={2.2}>宽松</option>
            </select>
            <ReadAloud text={body}/>
            <button className="btn" onClick={() => setFind(!find)}>章内搜索</button>
            <button
              className="btn"
              onClick={() => resize(Math.max(14, font - 2))}
            >
              A−
            </button>
            <button
              className="btn"
              onClick={() => resize(Math.min(34, font + 2))}
            >
              A+
            </button>
            <div className="reader-theme-dots" role="group" aria-label="阅读纸张主题">
              {(
                [
                  ["paper", "纸白"],
                  ["sepia", "羊皮纸"],
                  ["night", "深墨"],
                ] as const
              ).map(([k, label]) => (
                <button
                  key={k}
                  type="button"
                  className={`reader-dot ${k} ${paperTheme === k ? "active" : ""}`}
                  aria-label={label}
                  aria-pressed={paperTheme === k}
                  title={label}
                  onClick={() => setPaperTheme(k)}
                />
              ))}
            </div>
            <button
              className="btn"
              disabled={!body || work.busy || !progress.data}
              onClick={save}
            >
              保存进度
            </button>
            <button className="btn" onClick={() => show(!list)}>
              <Bookmark size={16} aria-hidden="true" />
              书签
            </button>
            {onSwitchRich && (
              <button className="btn" onClick={onSwitchRich}>
                原版排版
              </button>
            )}
          </div>
          <div className="reading-choices">
            <label className="check"><input type="checkbox" checked={indent}
              onChange={e=>setIndent(e.target.checked)}/>首行缩进</label>
            <label>段距 <select aria-label="段距" value={spacing} onChange={e=>setSpacing(Number(e.target.value))}>
              <option value={0}>无</option><option value={0.4}>紧凑</option>
              <option value={0.7}>标准</option><option value={1.2}>宽松</option>
            </select></label>
            {!progress.data?.cfi && <label className="check"><input type="checkbox" checked={autoSave}
              onChange={e=>{setAutoSave(e.target.checked); pending.current=null; setCheckpoint("");}}/>自动保存</label>}
            {!!checkpoint && <small>{checkpoint}</small>}
          </div>
          {!toc && work.status}
          {find && <div className="work-stack foliate-drawer">
            <input type="search" aria-label="章内关键词" placeholder="搜索本章" value={term} onChange={e=>setTerm(e.target.value)}/>
            {term && !matches.length && <small>本章无匹配段落</small>}
            {matches.map(hit => <button key={hit.at} className="action" onClick={() => {
              move(chapter.id,hit.at); setFind(false);
            }}>{hit.preview}</button>)}
            {matches.length === 100 && <small>仅展示前 100 处，请缩小搜索范围</small>}
          </div>}
          {list && (
            <div className="work-stack">
              <WorkForm
                busy={!body || work.busy}
                label="添加书签"
                save={(d) =>
                  work.run(async () => {
                    const { start, quote } = current();
                    await write(base + "/highlights", {
                      chapterId: chapter.id,
                      start,
                      end: start,
                      quote,
                      note: field(d, "note"),
                      color: "blue",
                    });
                    await marks.refresh();
                  }, "已添加书签")
                }
              >
                <input name="note" placeholder="备注（可选）" />
              </WorkForm>
              <ExportNotes records={marks.items} />
              {marks.items.map((m) => (
                <div className="work-row" key={m.id}>
                  <button
                    className="truncate flex-1 text-left"
                    onClick={() => move(m.chapterId, m.start)}
                  >
                    {m.note || m.quote || "第 " + m.chapterId + " 章"}
                  </button>
                  <IconButton
                    label="删除书签"
                    icon={Trash2}
                    onClick={() =>
                      work.run(async () => {
                        await write(
                          base + "/highlights/" + m.id,
                          undefined,
                          "DELETE",
                          m.rev,
                        );
                        await marks.refresh();
                      })
                    }
                  />
                </div>
              ))}
              {marks.footer}
            </div>
          )}
          <article
            className={`reader reader-paper-${paperTheme} ${paged ? "reader-paged" : ""} ${immersive ? "is-focus" : ""}`}
            ref={ref}
            style={{ fontSize: font, lineHeight: leading, fontFamily: family }}
            onScroll={e => {
              if (!paged && e.currentTarget.scrollTop !== restoredScroll.current) {
                restoredScroll.current = -1;
                update();
              }
            }}
            onTouchStart={e => { touch.current = e.touches.length === 1 ? { x:e.touches[0].clientX,y:e.touches[0].clientY } : null; }}
            onTouchEnd={e => {
              if (!touch.current || !paged) return;
              const dx = e.changedTouches[0].clientX - touch.current.x;
              const dy = e.changedTouches[0].clientY - touch.current.y;
              if (Math.abs(dx) > Math.max(42,Math.abs(dy)*1.4) && !window.getSelection()?.toString()) {
                suppress.current = Date.now()+400;
                void turn(dx<0 ? 1 : -1);
              }
            }}
            onClick={e => {
              if (Date.now() < suppress.current || window.getSelection()?.toString()) return;
              const x = (e.clientX - e.currentTarget.getBoundingClientRect().left) / e.currentTarget.clientWidth;
              if (paged && (x < .32 || x > .68)) void turn(x < .32 ? -1 : 1);
              else focus(!immersive);
            }}
          >
            {text.isLoading ? (
              <Spinner />
            ) : (
              body.split("\n").map((line, k) => {
                const n = pos;
                pos += Array.from(line).length + 1;
                return (
                  <p key={k} data-start={n} style={{marginBlock: "0 " + spacing + "em", textIndent: indent && k > 0 ? "2em" : 0}}>
                    {line || " "}
                  </p>
                );
              })
            )}
          </article>
          <nav className="page-nav" aria-label="翻页">
            <IconButton icon={ChevronLeft} label="上一页" onClick={() => void turn(-1)} />
            <span className="truncate">{chapter.title}</span>
            {paged && <small aria-live="polite">{page} / {pages}</small>}
            {immersive && <button className="btn" onClick={() => focus(false)}>退出沉浸</button>}
            <IconButton icon={ChevronRight} label="下一页" onClick={() => void turn(1)} />
          </nav>
        </>
      )}
      {chapters.ready && !chapter && <p>暂无章节</p>}
      {marksError(marks.error)}
    </Modal>
  );
}
function marksError(e: unknown) {
  return e ? <p role="alert">{message(e)}</p> : null;
}
