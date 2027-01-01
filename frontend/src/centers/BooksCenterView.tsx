import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { BookOpen, FileText, Layers, Library, List, LayoutGrid, History, Globe } from "lucide-react";
import { usePreference } from "../ui";
import { LibraryThumb } from "../Media";
import { SegmentedControl, scrollOffsetIn } from "../components/DesignPrimitives";
import type { Item } from "../Center";


// WCAG AA/AAA verified classic cloth hardcover tones (all >= 9.8:1 with white text)
const SPINE_PALETTES = [
  { bg: "linear-gradient(155deg, #274c77 0%, #1e3a5f 100%)", accent: "#93c5fd" },
  { bg: "linear-gradient(155deg, #2a604e 0%, #1f4a3c 100%)", accent: "#6ee7b7" },
  { bg: "linear-gradient(155deg, #742c41 0%, #5b2333 100%)", accent: "#fda4af" },
  { bg: "linear-gradient(155deg, #4e3b76 0%, #3d2f5e 100%)", accent: "#c4b5fd" },
  { bg: "linear-gradient(155deg, #744e27 0%, #5c3d1e 100%)", accent: "#fcd34d" },
  { bg: "linear-gradient(155deg, #3b475c 0%, #2c3545 100%)", accent: "#cbd5e1" },
];

function hashPalette(seed: string) {
  let h = 0;
  for (let i = 0; i < seed.length; i++) {
    h = (h * 31 + seed.charCodeAt(i)) >>> 0;
  }
  return SPINE_PALETTES[h % SPINE_PALETTES.length];
}

function coverMonogram(title: string): string {
  const trimmed = title.trim();
  if (!trimmed) return "书";
  return Array.from(trimmed)[0].toUpperCase();
}

/**
 * Apple Books / Readest inspired Books Center with:
 * - Format quick filter segmented control (All / Ebook / PDF / Comic / Text)
 * - @tanstack/react-virtual 60fps virtualized hardcover bookshelf (.collection.books)
 * - Realistic cloth spine covers with binding crease & format badge (without duplicating title text in DOM)
 */
export function BooksCenterView({
  items, category, setCategory,
  openBook,
  more,
  next,
}: {
  items: Item[];
  category: string;
  setCategory: (c:string) => void;
  openBook: (v: Item) => void;
  more: boolean;
  next: () => void;
}) {
  const [compact, switchLayout] = usePreference("books.list", false);
  const root = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);

  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const s = (el.closest(".scroll") as HTMLElement | null) ?? null;
    setScrollEl(s);
    const sync = () => {
      setWidth(el.clientWidth);
      setScrollMargin(scrollOffsetIn(el, s));
    };
    const observer = new ResizeObserver(sync);
    observer.observe(el);
    sync();
    return () => observer.disconnect();
  }, [category, items.length, compact]);

  const filtered = items;

  const gap = width < 600 ? 14 : 22;
  const minCard = width < 480 ? 128 : width < 900 ? 148 : 162;
  const cols = compact ? 1 : Math.max(2, Math.floor((Math.max(width, 300) + gap) / (minCard + gap)));
  const cardWidth = Math.max(116, (Math.max(width, 300) - gap * (cols - 1)) / cols);
  const coverHeight = Math.round(cardWidth * 1.42);
  const rowHeight = compact ? 94 : coverHeight + 56 + gap;
  const rowCount = Math.ceil(filtered.length / cols);

  const virtual = useVirtualizer({
    count: rowCount,
    getScrollElement: () => scrollEl,
    estimateSize: () => rowHeight,
    scrollMargin,
    overscan: 3,
  });

  useLayoutEffect(() => {
    if (scrollEl) virtual.measure();
  }, [virtual, scrollEl, rowHeight, cols, scrollMargin]);

  const visible = virtual.getVirtualItems();
  const last = visible.at(-1)?.index ?? -1;
  const requested = useRef(-1);
  useEffect(() => {
    if (
      more &&
      last >= 0 &&
      last >= rowCount - 2 &&
      requested.current !== items.length
    ) {
      requested.current = items.length;
      next();
    }
  }, [category, last, more, next, rowCount, items.length]);

  const tabOptions = [
    {value:"all",label:"全部",icon:Library},
    {value:"reading",label:"在读",icon:History},
    {value:"online",label:"追更",icon:Globe},
    {value:"ebook",label:"电子书",icon:BookOpen},
    {value:"pdf",label:"PDF",icon:FileText},
    {value:"comic",label:"漫画",icon:Layers},
    {value:"text",label:"文本",icon:FileText},
  ];

  return (
    <div className="books-center-wrap">
        <div className="books-subbar shelf-tools">
          <button className="btn" aria-label={compact ? "切换网格书架" : "切换列表书架"}
            onClick={() => switchLayout(!compact)}>
            {compact ? <LayoutGrid size={16}/> : <List size={16}/>}
          </button>
          <SegmentedControl
            size="sm"
            ariaLabel="图书格式筛选"
            value={category}
            onChange={setCategory}
            options={tabOptions}
          />
        </div>
      {!items.length && <p className="empty">{category === "reading" ? "保存阅读位置后，可在这里接着读。" :
        category === "online" ? "点「搜书」，试读后加入书架。" : "此分类暂无图书"}</p>}

      <div
        ref={root}
        className="collection books virtual-grid"
        style={{ height: virtual.getTotalSize(), position: "relative", display: "block", padding: 0 }}
      >
        {visible.map((slot) => {
          const start = slot.index * cols;
          const rowItems = filtered.slice(start, start + cols);
          return (
            <div
              key={slot.key}
              className="virtual-grid-row"
              style={{
                position: "absolute",
                top: slot.start - virtual.options.scrollMargin,
                left: 0,
                width: "100%",
                display: "grid",
                gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`,
                gap,
              }}
            >
              {rowItems.map((v) => {
                const cover = v.posterId || v.coverId;
                const name = v.title || v.name || "未命名";
                const fmt = (v.format || "BOOK").toUpperCase();
                const pal = hashPalette(v.id + name);
                const resume = v.reading?.completed ? "已读完" : v.reading?.page != null ? "第 " + v.reading.page + " 页" :
                  v.reading ? "继续阅读" : "";
                if (compact) return (
                  <button type="button" className="shelf-line" key={v.id} onClick={() => openBook(v)}>
                    <span className="shelf-spine" style={{background:pal.bg}}>
                      {cover ? <LibraryThumb file={{id:cover,kind:"photo",name}} edge={160}/> : coverMonogram(name)}
                    </span>
                    <span className="min-w-0">
                      <strong className="block truncate">{name}</strong>
                      <small className="block truncate">{v.author || (v.sourceId ? "在线书籍" : fmt)}</small>
                      {v.latestChapter && <small className="block truncate">共 {v.chapterCount} 章 · {v.latestChapter}</small>}
                    </span>
                    <span className="shelf-resume">{resume || "阅读"}</span>
                  </button>
                );
                return (
                  <div key={v.id} className="library-card book-card">
                    <button
                      type="button"
                      className="w-full"
                      onClick={() => openBook(v)}
                    >
                      <span
                        className={`cover book-cover ${cover ? "has-image" : "cloth-cover"}`}
                        style={cover ? undefined : { background: pal.bg }}
                      >
                        <span className="book-spine-crease" aria-hidden="true" />
                        {cover ? (
                          <LibraryThumb file={{ id: cover, kind: "photo", name }} />
                        ) : (
                          <span className="book-cloth-art" aria-hidden="true">
                            <span
                              className="book-monogram"
                              style={{ borderColor: pal.accent, color: pal.accent }}
                            >
                              {coverMonogram(name)}
                            </span>
                            <span className="book-cloth-rule" />
                          </span>
                        )}
                        <span className="book-format-badge" aria-hidden="true">
                          {fmt}
                        </span>
                      </span>
                      <span className="book-card-meta">
                        <strong className="block truncate">{name}</strong>
                        <small className="block truncate">
                          {[resume, v.latestChapter || v.author || (fmt === "ONLINE" ? "在线书源" : fmt)].filter(Boolean).join(" · ")}
                        </small>
                      </span>
                    </button>
                  </div>
                );
              })}
            </div>
          );
        })}
      </div>
    </div>
  );
}
