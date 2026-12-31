import { ExportNotes, ReadAloud } from "./ReaderTools";
import { useEffect, useRef, useState } from "react";
import {
  Bookmark,
  ChevronLeft,
  ChevronRight,
  List,
  Search,
  Trash2,
} from "lucide-react";
import { blob, content, message, write } from "./api";
import type { Item } from "./Center";
import { Empty, IconButton, Spinner, usePreference } from "./ui";
import { field, usePages, useResource, useWork, WorkForm } from "./workspace";

type Mark = {
  id: string;
  rev: string;
  chapterId?: string;
  start: number;
  note?: string;
  quote?: string;
  color?: string;
  cfi?: string;
};

type Progress = {
  rev: string;
  chapterId?: string;
  offset?: number;
  cfi?: string;
};

type TocItem = {
  label: string;
  href: string;
  subitems?: TocItem[];
};

type SearchHit = {
  cfi: string;
  excerpt: string;
  label?: string;
};

type FoliateViewEl = HTMLElement & {
  open: (file: File) => Promise<void>;
  init: (opts?: { lastLocation?: string; showTextStart?: boolean }) => Promise<void>;
  close: () => void;
  prev: (distance?: number) => Promise<void>;
  next: (distance?: number) => Promise<void>;
  getCFI: (index:number, range:Range) => string;
  goTo: (target: string | number) => Promise<unknown>;
  addAnnotation: (a: { value: string; color?: string }, remove?: boolean) => Promise<unknown>;
  search: (opts: { query: string }) => AsyncGenerator<{
    label?: string;
    subitems?: { cfi: string; excerpt?: { pre?: string; match?: string; post?: string } }[];
    cfi?: string;
    excerpt?: { pre?: string; match?: string; post?: string };
  }>;
  book?: {
    toc?: TocItem[];
    metadata?: { title?: string; author?: string };
    sections?: unknown[];
  };
  renderer?: HTMLElement & {
    setStyles?: (css: string) => void;
    getContents?: () => { doc?: Document; index?: number }[];
  };
};

type ThemeKey = "auto" | "light" | "sepia" | "sage" | "dark";
type LayoutKey = "paginated" | "scrolled" | "double";

const THEMES: Record<ThemeKey, { label: string; bg: string; fg: string }> = {
  auto: { label: "跟随系统", bg: "", fg: "" },
  light: { label: "浅色", bg: "#fafafa", fg: "#1d2129" },
  sepia: { label: "护眼纸", bg: "#f5eedc", fg: "#3c3123" },
  sage: { label: "青瓷", bg: "#e5efe6", fg: "#1f3324" },
  dark: { label: "暗夜", bg: "#111319", fg: "#e7ebf2" },
};

const COLORS: Record<string, string> = {
  yellow: "#f59e0b",
  blue: "#3b82f6",
  green: "#10b981",
  pink: "#ec4899",
};

function flattenToc(items: TocItem[] | undefined, depth = 0): { label: string; href: string; depth: number }[] {
  if (!items?.length) return [];
  const out: { label: string; href: string; depth: number }[] = [];
  for (const it of items) {
    if (it.label && it.href) out.push({ label: it.label.trim(), href: it.href, depth });
    if (it.subitems?.length) out.push(...flattenToc(it.subitems, depth + 1));
  }
  return out;
}

function buildReaderCSS(font: number, theme: ThemeKey, fontName:string, leading:number): string {
  const t = THEMES[theme];
  const colorRules =
    theme === "auto"
      ? "html { color-scheme: light dark; }"
      : `html, body { background: ${t.bg} !important; color: ${t.fg} !important; }`;
  return `
    ${colorRules}
    html, body {
      font-size: ${font}px !important;
      line-height: ${leading} !important;
      font-family: ${fontName === "kai" ? "KaiTi, STKaiti, serif" : fontName === "song" ? '"Songti SC", SimSun, serif' : 'system-ui, "PingFang SC", sans-serif'} !important;
    }
    img, svg, video { max-width: 100% !important; height: auto !important; }
    p, li, blockquote { text-align: justify; widows: 2; orphans: 2; }
  `;
}

let foliateLoaded: Promise<void> | null = null;
function ensureFoliate(): Promise<void> {
  if (!foliateLoaded) {
    foliateLoaded = (async () => {
      if (!customElements.get("foliate-view")) {
        const modUrl = new URL("/book-reader/view.js", window.location.origin).href;
        await import(/* @vite-ignore */ modUrl);
      }
    })().catch((err) => {
      foliateLoaded = null;
      throw err;
    });
  }
  return foliateLoaded;
}

export function FoliateReader({
  book,
  onSwitchPlain,
}: {
  book: Item;
  onSwitchPlain?: () => void;
}) {
  const base = "/books/" + book.id;
  const progress = useResource<Progress>(base + "/progress");
  const marks = usePages<Mark>(base + "/highlights");
  const work = useWork();
  const [font, resize] = usePreference("reading.font", 18);
  const [fontName, setFontName] = usePreference("reading.richFont","sans");
  const [leading, setLeading] = usePreference("reading.leading",1.85);
  const [excerpt, setExcerpt] = useState<{cfi:string;quote:string}>();
  const [chapterText, setChapterText] = useState("");
  const [theme, setTheme] = usePreference<ThemeKey>("reading.theme", "auto");
  const [layout, setLayout] = usePreference<LayoutKey>("reading.layout", "paginated");

  const hostRef = useRef<HTMLDivElement>(null);
  const viewRef = useRef<FoliateViewEl | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadErr, setLoadErr] = useState("");
  const [toc, setToc] = useState<{ label: string; href: string; depth: number }[]>([]);
  const [immersive, focus] = useState(false);
  const [panel, setPanel] = useState<"" | "toc" | "marks" | "search">("");
  const [loc, setLoc] = useState<{ cfi: string; index: number; fraction: number; label: string }>({
    cfi: "",
    index: 0,
    fraction: 0,
    label: "",
  });
  const [searchQ, setSearchQ] = useState("");
  const [searching, setSearching] = useState(false);
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [noteColor, setNoteColor] = useState("yellow");
  const [ready, setReady] = useState(false);

  const format = (book.format || "epub").toLowerCase();

  useEffect(() => {
    if (!book.fileId || progress.isLoading) return;
    const ac = new AbortController();
    let mounted = true;
    let el: FoliateViewEl | null = null;

    setLoading(true);
    setLoadErr("");
    setReady(false);

    void (async () => {
      try {
        await ensureFoliate();
        const data = await blob(content(book.fileId!), ac.signal);
        if (!mounted || ac.signal.aborted) return;
        const safeName = (book.title || "book").replace(/[\\/:*?"<>|]+/g, "_") + "." + format;
        const file = new File([data], safeName, { type: data.type || "application/octet-stream" });

        const container = hostRef.current;
        if (!container) return;
        container.innerHTML = "";
        el = document.createElement("foliate-view") as FoliateViewEl;
        el.style.width = "100%";
        el.style.height = "100%";
        el.style.display = "block";
        container.appendChild(el);
        viewRef.current = el;

        el.addEventListener("load", (event:Event) => {
          const {doc, index} = (event as CustomEvent<{doc:Document;index:number}>).detail;
          doc.addEventListener("selectionchange", () => {
            const selected = doc.getSelection();
            if (!selected || !selected.rangeCount || selected.isCollapsed) return;
            const quote = selected.toString().trim();
            if (!quote || quote.length > 10000 || !el) return;
            const cfi = el.getCFI(index, selected.getRangeAt(0));
            if (cfi?.startsWith("epubcfi(")) setExcerpt({cfi,quote});
          }, {signal:ac.signal});
          doc.addEventListener("keydown", e => {
            if (e.key === "Escape") { e.preventDefault(); focus(false); }
          }, {signal:ac.signal});
        });
        el.addEventListener("relocate", (ev: Event) => {
          const detail = (ev as CustomEvent).detail as {
            cfi?: string;
            fraction?: number;
            index?: number;
            tocItem?: { label?: string };
          };
          if (!detail) return;
          const section = el?.renderer?.getContents?.().find(c => c.index === detail.index);
          setChapterText(section?.doc?.body?.textContent || "");
          setExcerpt(undefined);
          setLoc({
            cfi: detail.cfi || "",
            index: typeof detail.index === "number" ? detail.index : 0,
            fraction: typeof detail.fraction === "number" ? detail.fraction : 0,
            label: detail.tocItem?.label?.trim() || "",
          });
        });

        el.addEventListener("draw-annotation", (ev: Event) => {
          const detail = (ev as CustomEvent).detail as {
            draw?: (fn: unknown, opts: { color: string }) => void;
            annotation?: { color?: string };
          };
          const color = COLORS[detail?.annotation?.color || "yellow"] || COLORS.yellow;
          if (detail?.draw && el?.renderer) {
            detail.draw(
              (rects: DOMRect[]) => {
                const g = document.createElementNS("http://www.w3.org/2000/svg", "g");
                g.setAttribute("fill", color);
                g.setAttribute("fill-opacity", "0.28");
                for (const { left, top, width, height } of rects) {
                  const rect = document.createElementNS("http://www.w3.org/2000/svg", "rect");
                  rect.setAttribute("x", String(left));
                  rect.setAttribute("y", String(top));
                  rect.setAttribute("width", String(width));
                  rect.setAttribute("height", String(height));
                  g.appendChild(rect);
                }
                return g;
              },
              { color },
            );
          }
        });

        await el.open(file);
        if (!mounted || ac.signal.aborted) return;
        setToc(flattenToc(el.book?.toc));

        const savedCfi = progress.data?.cfi;
        const savedChapter = progress.data?.chapterId;
        if (savedCfi) {
          try {
            await el.init({ lastLocation: savedCfi });
          } catch {
            await el.init({ showTextStart: true });
          }
        } else if (savedChapter && /^\d+$/.test(savedChapter)) {
          await el.init({ showTextStart: true });
          const idx = Math.max(0, Number(savedChapter) - 1);
          if (idx > 0) await el.goTo(idx).catch(() => {});
        } else {
          await el.init({ showTextStart: true });
        }

        if (!mounted || ac.signal.aborted) return;
        setReady(true);
        setLoading(false);
      } catch (e) {
        if (!mounted || ac.signal.aborted) return;
        setLoadErr(message(e) || "电子书加载失败");
        setLoading(false);
      }
    })();

    return () => {
      mounted = false;
      ac.abort();
      if (el) {
        try {
          el.close();
        } catch {}
        el.remove();
      }
      if (viewRef.current === el) viewRef.current = null;
    };
  }, [book.id, book.fileId, format, progress.isLoading]);

  // Apply typography, theme & layout changes dynamically without reloading the book.
  useEffect(() => {
    const el = viewRef.current;
    if (!ready || !el?.renderer) return;
    el.renderer.setAttribute("flow", layout === "scrolled" ? "scrolled" : "paginated");
    el.renderer.setAttribute("max-column-count", layout === "double" ? "2" : "1");
    el.renderer.setStyles?.(buildReaderCSS(font, theme, fontName, leading));
  }, [ready, font, theme, layout, fontName, leading]);

  // Paint saved CFI annotations onto the rendered pages.
  useEffect(() => {
    const el = viewRef.current;
    if (!ready || !el) return;
    for (const m of marks.items) {
      if (m.cfi) {
        void el.addAnnotation({ value: m.cfi, color: m.color || "yellow" }).catch(() => {});
      }
    }
  }, [ready, marks.items]);

  // Keyboard page navigation when not typing inside an input.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (immersive && e.key === "Escape") { e.preventDefault(); focus(false); return; }
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
      if (e.key === "ArrowLeft") void viewRef.current?.prev();
      if (e.key === "ArrowRight") void viewRef.current?.next();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [immersive]);

  const saveProgress = () =>
    work.run(async () => {
      const payload: Record<string, unknown> = {
        chapterId: String(loc.index + 1),
        offset: Math.round(loc.fraction * 10000),
        completed: loc.fraction >= 0.99,
      };
      if (loc.cfi && loc.cfi.startsWith("epubcfi(")) {
        payload.cfi = loc.cfi;
      }
      await write(base + "/progress", payload, "PUT", progress.data?.rev ?? "0");
      await progress.refetch();
    }, "已保存阅读进度");

  async function runSearch(query: string) {
    const q = query.trim();
    const el = viewRef.current;
    if (!q || !el) return;
    setSearching(true);
    setHits([]);
    const found: SearchHit[] = [];
    try {
      for await (const res of el.search({ query: q })) {
        if (res.subitems?.length) {
          for (const sub of res.subitems) {
            const ex = sub.excerpt;
            const excerpt = ex ? `${ex.pre ?? ""}${ex.match ?? ""}${ex.post ?? ""}`.trim() : "";
            if (sub.cfi) found.push({ cfi: sub.cfi, excerpt, label: res.label });
            if (found.length >= 60) break;
          }
        } else if (res.cfi) {
          const ex = res.excerpt;
          const excerpt = ex ? `${ex.pre ?? ""}${ex.match ?? ""}${ex.post ?? ""}`.trim() : "";
          found.push({ cfi: res.cfi, excerpt, label: res.label });
        }
        if (found.length >= 60) break;
      }
      setHits(found);
    } finally {
      setSearching(false);
    }
  }

  function jumpToMark(m: Mark) {
    const el = viewRef.current;
    if (!el) return;
    if (m.cfi) {
      void el.goTo(m.cfi).catch(() => {
        if (m.chapterId && /^\d+$/.test(m.chapterId)) void el.goTo(Math.max(0, Number(m.chapterId) - 1));
      });
    } else if (m.chapterId && /^\d+$/.test(m.chapterId)) {
      void el.goTo(Math.max(0, Number(m.chapterId) - 1));
    }
    setPanel("");
  }

  const stageStyle =
    theme !== "auto" ? { background: THEMES[theme].bg, color: THEMES[theme].fg } : undefined;

  return (
    <div className={immersive ? "foliate-shell is-focus" : "foliate-shell"} data-ready={ready ? "true" : "false"}>
      <div className="work-actions flex-wrap">
        <button className="btn primary" onClick={() => { setPanel(""); focus(!immersive); }}>{immersive ? "退出沉浸" : "沉浸阅读"}</button>
        <IconButton
          label="上一页"
          icon={ChevronLeft}
          disabled={!ready}
          onClick={() => void viewRef.current?.prev()}
        />
        <IconButton
          label="下一页"
          icon={ChevronRight}
          disabled={!ready}
          onClick={() => void viewRef.current?.next()}
        />
        <button className="btn" disabled={!ready} onClick={() => setPanel(panel === "toc" ? "" : "toc")}>
          <List size={15} />
          目录{toc.length ? ` (${toc.length})` : ""}
        </button>
        <button
          className="btn"
          disabled={!ready}
          onClick={() => setPanel(panel === "search" ? "" : "search")}
        >
          <Search size={15} />
          全文搜索
        </button>
        <button className="btn" onClick={() => setPanel(panel === "marks" ? "" : "marks")}>
          <Bookmark size={15} />
          书签
        </button>
        {excerpt && <button className="btn primary" onClick={() => setPanel("marks")}>批注选区</button>}
        <button className="btn" onClick={() => resize(Math.max(14, font - 2))}>
          A−
        </button>
        <button className="btn" onClick={() => resize(Math.min(34, font + 2))}>
          A+
        </button>
        <select
          aria-label="排版方式"
          value={layout}
          onChange={(e) => setLayout(e.target.value as LayoutKey)}
        >
          <option value="paginated">单栏翻页</option>
          <option value="double">双栏翻页</option>
          <option value="scrolled">连续滚动</option>
        </select>
        <select
          aria-label="阅读主题"
          value={theme}
          onChange={(e) => setTheme(e.target.value as ThemeKey)}
        >
          {(Object.keys(THEMES) as ThemeKey[]).map((k) => (
            <option key={k} value={k}>
              {THEMES[k].label}
            </option>
          ))}
        </select>
        <select aria-label="正文字体" value={fontName} onChange={e => setFontName(e.target.value)}>
          <option value="sans">黑体</option><option value="song">宋体</option><option value="kai">楷体</option>
        </select>
        <select aria-label="行距" value={leading} onChange={e => setLeading(Number(e.target.value))}>
          <option value={1.5}>紧凑</option><option value={1.85}>标准</option><option value={2.2}>宽松</option>
        </select>
        <ReadAloud text={chapterText}/>
        <button className="btn" disabled={!ready || work.busy} onClick={saveProgress}>
          保存进度
        </button>
        {onSwitchPlain && (
          <button className="btn" onClick={onSwitchPlain}>
            纯文本模式
          </button>
        )}
      </div>

      <small className="foliate-meta">
        引擎：foliate-js ({format.toUpperCase()})
        {loc.label ? ` · ${loc.label}` : ""}
        {ready ? ` · ${(loc.fraction * 100).toFixed(1)}%` : ""}
      </small>

      {work.status}

      {panel === "toc" && (
        <div className="work-stack foliate-drawer">
          {toc.length === 0 ? (
            <p>本书未包含结构化目录。</p>
          ) : (
            toc.map((t, idx) => (
              <button
                key={idx}
                className="btn text-left truncate"
                style={{ paddingLeft: 12 + Math.min(t.depth, 4) * 14 }}
                onClick={() => {
                  void viewRef.current?.goTo(t.href);
                  setPanel("");
                }}
              >
                {t.label}
              </button>
            ))
          )}
        </div>
      )}

      {panel === "search" && (
        <div className="work-stack foliate-drawer">
          <div className="work-actions">
            <input
              aria-label="书内检索关键词"
              value={searchQ}
              onChange={(e) => setSearchQ(e.target.value)}
              placeholder="输入正文关键词进行全文检索"
              onKeyDown={(e) => {
                if (e.key === "Enter") void runSearch(searchQ);
              }}
            />
            <button className="btn primary" disabled={searching || !searchQ.trim()} onClick={() => void runSearch(searchQ)}>
              {searching ? "检索中…" : "搜索"}
            </button>
          </div>
          {hits.map((h, idx) => (
            <button
              key={idx}
              className="work-block text-left"
              onClick={() => {
                void viewRef.current?.goTo(h.cfi);
                setPanel("");
              }}
            >
              {h.label && <small>{h.label}</small>}
              <span>{h.excerpt || h.cfi}</span>
            </button>
          ))}
          {!searching && searchQ.trim() && hits.length === 0 && <small>未找到匹配片段。</small>}
        </div>
      )}

      {panel === "marks" && (
        <div className="work-stack foliate-drawer">
          {excerpt && <div className="work-row">
            <span className="truncate flex-1">{excerpt.quote}</span>
            <button className="btn" onClick={()=>setExcerpt(undefined)}>取消选区</button>
          </div>}
          <WorkForm
            busy={!ready || work.busy}
            label={excerpt ? "高亮并保存批注" : "添加当前位置书签"}
            save={(d) =>
              work.run(async () => {
                const payload: Record<string, unknown> = {
                  start: 0,
                  end: 0,
                  quote: excerpt?.quote || loc.label || book.title,
                  note: field(d, "note"),
                  color: noteColor,
                };
                if (excerpt) payload.cfi = excerpt.cfi;
                else if (loc.cfi && loc.cfi.startsWith("epubcfi(")) {
                  payload.cfi = loc.cfi;
                } else {
                  payload.chapterId = String(loc.index + 1);
                }
                await write(base + "/highlights", payload);
                setExcerpt(undefined);
                await marks.refresh();
              }, "已添加书签")
            }
          >
            <input name="note" placeholder="书签或批注（可选）" />
            <select aria-label="批注颜色" value={noteColor} onChange={(e) => setNoteColor(e.target.value)}>
              <option value="yellow">琥珀黄</option>
              <option value="blue">海盐蓝</option>
              <option value="green">青草绿</option>
              <option value="pink">樱花粉</option>
            </select>
          </WorkForm>
          <ExportNotes records={marks.items} />
          {marks.items.map((m) => (
            <div className="work-row" key={m.id}>
              <button className="truncate flex-1 text-left" onClick={() => jumpToMark(m)}>
                {m.note || m.quote || (m.chapterId ? "第 " + m.chapterId + " 章" : "书签")}
              </button>
              <IconButton
                label="删除书签"
                icon={Trash2}
                onClick={() =>
                  work.run(async () => {
                    await write(base + "/highlights/" + m.id, undefined, "DELETE", m.rev);
                    if (m.cfi) await viewRef.current?.addAnnotation({value:m.cfi},true).catch(()=>{});
                    await marks.refresh();
                  })
                }
              />
            </div>
          ))}
          {marks.footer}
        </div>
      )}

      {loadErr ? (
        <Empty error={loadErr} />
      ) : (
        <div className="foliate-stage" style={stageStyle}>
          {loading && (
            <div className="foliate-loading">
              <Spinner />
            </div>
          )}
          <div ref={hostRef} className="foliate-host" />
        </div>
      )}
    </div>
  );
}
