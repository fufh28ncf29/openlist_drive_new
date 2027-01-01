import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { useQuery } from "@tanstack/react-query";
import { CalendarDays, Sparkles, X } from "lucide-react";
import { get, url, type Page } from "../api";
import { LibraryThumb, type Picture } from "../Media";
import { PhotoMark, periodName, type Period } from "../LibraryTools";
import { photoRatio, photoRows } from "../photoRows";
import { SegmentedControl, scrollOffsetIn } from "../components/DesignPrimitives";
import { usePreference } from "../ui";
import type { Item } from "../Center";

export type PhotoGranularity = "day" | "month" | "year";

const noPeriods: Period[] = [];
const dayLabel = new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "long", day: "numeric" });

function formatBucket(raw: string | undefined, granularity: PhotoGranularity): string {
  if (!raw) return "未标记日期";
  const d = new Date(raw);
  if (Number.isNaN(d.getTime())) return "未标记日期";
  if (granularity === "year") {
    return `${d.getFullYear()}年`;
  }
  if (granularity === "month") {
    return `${d.getFullYear()}年${d.getMonth() + 1}月`;
  }
  return dayLabel.format(d);
}

/**
 * High-performance Photos Center combining:
 * - New's @tanstack/react-virtual justified row layout, ResizeObserver scroll anchor & pinch zoom
 * - Glass / Immich's Day/Month/Year granularity, Quick Timeline Memories strip, and right-edge Date Scrubber Rail
 */
export function PhotoCenterView({
  libraryId,
  lite,
  items,
  filters,
  target,
  zoom,
  selection,
  period,
  choosePeriod,
  click,
  toggle,
  toggleGroup,
  more,
  next,
}: {
  libraryId: string;
  lite: boolean;
  items: Item[];
  filters: Record<string, string | undefined>;
  target: number;
  zoom: (height: number) => void;
  selection: string[];
  period?: Period;
  choosePeriod: (p?: Period) => void;
  click: (pictures: Picture[], index: number) => void;
  toggle: (id: string) => void;
  toggleGroup: (ids: string[]) => void;
  more: boolean;
  next: () => void;
}) {
  const [granularity, setGranularity] = usePreference<PhotoGranularity>("photos.granularity", "day");
  const [scrubberActive, setScrubberActive] = useState<Period | null>(null);
  const [scrubberY, setScrubberY] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const railRef = useRef<HTMLDivElement>(null);
  const [width, resize] = useState(0);
  const pinch = useRef<{ distance: number; start: number } | null>(null);
  const selected = useMemo(() => new Set(selection), [selection]);

  const zone = useMemo(() => Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC", []);
  // Lightweight monthly timeline index for Immich-style Scrubber Rail & Memories strip
  const timeline = useQuery({
    queryKey: ["photos-timeline-rail", libraryId, filters, zone],
    enabled: !!libraryId,
    staleTime: 10000,
    queryFn: ({ signal }) =>
      get<Page<Period>>(
        url("/photos/timeline", {
          ...filters,
          libraryId,
          group: "month",
          limit: 120,
          timezone: zone,
        }),
        signal,
      ),
  });
  const months = timeline.data?.items ?? noPeriods;
  const today = new Date();
  const anniversary = [today.getFullYear(),String(today.getMonth()+1).padStart(2,"0"),String(today.getDate()).padStart(2,"0")].join("-");
  const memories = useQuery({
    queryKey: ["photos-timeline-rail",libraryId,"memories",anniversary,zone],
    enabled: !!libraryId && !period && !Object.values(filters).some(Boolean),
    staleTime: 60000,
    queryFn: ({signal}) => get<Page<Period>>(url("/photos/timeline",{
      libraryId, anniversary, zone, timezone:zone, group:"day", limit:6,
    }), signal),
  });
  const daysPast = Object.values(filters).some(Boolean) ? noPeriods : memories.data?.items ?? noPeriods;

  function memoryCover(m: Period) {
    const prefix = libraryId + ".";
    if (!m.firstId?.startsWith(prefix)) return null;
    const id = m.firstId.slice(prefix.length);
    const picture = coverPictures.get(id);
    if (picture?.kind === "video") return null;
    return <span className="memory-cover">
      <LibraryThumb file={picture || {id, kind:"photo", name:"回忆", lite:true}} edge={target <= 90 ? 160 : target <= 170 ? 256 : 512}/>
    </span>;
  }

  // Group months by year for compact scrubber markers
  const yearMarkers = useMemo(() => {
    const out: { year: number; index: number; period: Period }[] = [];
    const seen = new Set<number>();
    months.forEach((m, idx) => {
      const y = new Date(m.start).getFullYear();
      if (!Number.isNaN(y) && !seen.has(y)) {
        seen.add(y);
        out.push({ year: y, index: idx, period: m });
      }
    });
    return out;
  }, [months]);

  // React Query structurally shares unchanged records across page appends.
  // Reuse their formatted labels and preview props without retaining evicted pages.
  const labels = useMemo(() => new WeakMap<Item, string>(), [granularity]);
  const days = useMemo(() => items.map(v => {
    let label = labels.get(v);
    if (label === undefined) {
      label = formatBucket(v.takenAt, granularity);
      labels.set(v, label);
    }
    return label;
  }), [items, granularity, labels]);
  const buckets = useMemo(() => {
    const result = new Map<number, {end: number; checked: boolean}>();
    for (let start = 0; start < days.length;) {
      let end = start;
      let checked = true;
      while (end < days.length && days[end] === days[start]) {
        if (!selected.has(items[end].id)) checked = false;
        end++;
      }
      result.set(start, {end, checked});
      start = end;
    }
    return result;
  }, [days, items, selected]);
  const previews = useMemo(() => new WeakMap<Item, Picture>(), [lite]);
  const pictures = useMemo(() => items.map(v => {
    let picture = previews.get(v);
    if (!picture) {
      picture = {
        id: v.fileId!,
        lite,
        kind: v.kind === "video" ? "video" : "photo",
        rev: v.fileRev ?? v.rev,
        size: v.fileSize,
        name: v.fileName ?? formatBucket(v.takenAt, "day"),
        exif: v.exif,
        takenAt: v.takenAt,
        motionFileId: v.motionFileId,
      };
      previews.set(v, picture);
    }
    return picture;
  }), [items, lite, previews]);

  // A scrub gesture can trigger dozens of renders per second. Only look up
  // the few visible strip covers when the page or timeline actually changes.
  const coverPictures = useMemo(() => {
    const ids = new Set([...daysPast, ...months.slice(0, 6)]
      .map(p => p.firstId?.slice(libraryId.length + 1)));
    const covers = new Map<string, Picture>();
    if (ids.size) {
      for (const picture of pictures) {
        if (ids.has(picture.id)) covers.set(picture.id, picture);
        if (covers.size === ids.size) break;
      }
    }
    return covers;
  }, [pictures, libraryId, daysPast, months]);

  const rows = useMemo(
    () => photoRows(items, days, width, target),
    [items, days, width, target],
  );

  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);

  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollEl,
    estimateSize: (i) => rows[i].height,
    scrollMargin,
    overscan: 3,
  });

  useLayoutEffect(() => {
    const el = root.current;
    if (!el) return;
    const s = (el.closest(".scroll") as HTMLElement | null) ?? null;
    setScrollEl(s);
    const sync = () => {
      resize(el.clientWidth);
      setScrollMargin(scrollOffsetIn(el, s));
    };
    const observer = new ResizeObserver(sync);
    observer.observe(el);
    sync();
    return () => observer.disconnect();
  }, [months.length, period?.start]);

  const previous = useRef(rows);
  const previousItems = useRef(items);
  useLayoutEffect(() => {
    const before = previous.current;
    previous.current = rows;
    const prior = previousItems.current;
    previousItems.current = items;
    if (!scrollEl) return;
    const y = Math.max(0, scrollEl.scrollTop - scrollMargin);
    let offset = 0;
    const anchor = before.find((r) => (offset += r.height) > y);
    virtual.measure();
    if (!anchor || !y) return;
    const index = items.findIndex(item => item.id === prior[anchor.start]?.id);
    if (index === -1) return;
    let top = 0;
    for (const row of rows) {
      if (row.end > index) {
        const scroll = scrollMargin + top + Math.min(row.height - 1, y - offset + anchor.height);
        if (Math.abs(scroll - scrollEl.scrollTop) > 1) virtual.scrollToOffset(scroll);
        break;
      }
      top += row.height;
    }
  }, [virtual, rows, scrollEl, scrollMargin]);

  const visible = virtual.getVirtualItems();
  const last = visible.at(-1)?.index ?? -1;
  const requested = useRef(-1);
  useEffect(() => {
    if (more && last >= 0 && last >= rows.length - 2 && requested.current !== items.length) {
      requested.current = items.length;
      next();
    }
  }, [last, more, next, rows.length, items.length]);

  const pickScrubberAt = (clientY: number) => {
    const el = railRef.current;
    if (!el || !months.length) return null;
    const rect = el.getBoundingClientRect();
    const ratio = Math.min(1, Math.max(0, (clientY - rect.top) / Math.max(1, rect.height)));
    const idx = Math.min(months.length - 1, Math.floor(ratio * months.length));
    setScrubberY(Math.min(rect.height - 18, Math.max(18, clientY - rect.top)));
    return months[idx];
  };

  return (
    <>
      {/* Compact Granularity & Timeline Memories Strip */}
      <div className="photo-subbar">
        <SegmentedControl
          size="sm"
          ariaLabel="时间轴粒度"
          value={granularity}
          onChange={setGranularity}
          options={[
            { value: "day", label: "按日" },
            { value: "month", label: "按月" },
            { value: "year", label: "按年" },
          ]}
        />
        {(daysPast.length > 0 || months.length > 1) && !period && (
          <div className="memories-strip" aria-label="时间足迹快捷跳转">
            <span className="memories-label">
              <Sparkles size={13} aria-hidden="true" />
              足迹
            </span>
            {daysPast.map(m => (
              <button key={"day"+m.start} className="memory-chip anniversary" onClick={() => choosePeriod(m)}>
                {memoryCover(m)}<span>{new Date(m.start).getFullYear()} 年今日</span>
                <small>{m.count} 项</small>
              </button>
            ))}
            {months.slice(0, daysPast.length >= 3 ? 0 : 6).map((m) => (
              <button
                key={m.start}
                type="button"
                className="memory-chip"
                onClick={() => choosePeriod(m)}
              >
                {memoryCover(m)}
                <span>{periodName(m)}精选</span>
                <small>{m.count}</small>
              </button>
            ))}
          </div>
        )}
        {period && (
          <button
            type="button"
            className="memory-chip active"
            onClick={() => choosePeriod(undefined)}
          >
            <CalendarDays size={12} aria-hidden="true" />
            <span>{periodName(period)}</span>
            <X size={12} aria-hidden="true" />
          </button>
        )}
      </div>

      {/* Justified Virtualized Photo Grid (direct child of .scroll, keeps data-count & data-photo contracts) */}
      <div
        ref={root}
        className="collection photos"
        data-count={items.length}
        onTouchStart={(e) => {
          if (e.touches.length !== 2) return;
          const [a, b] = [e.touches[0], e.touches[1]];
          const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
          if (distance > 8) pinch.current = { distance, start: target };
        }}
        onTouchMove={(e) => {
          if (e.touches.length !== 2 || !pinch.current) return;
          const [a, b] = [e.touches[0], e.touches[1]];
          const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
          zoom(
            Math.min(
              300,
              Math.max(64, Math.round((pinch.current.start * distance) / pinch.current.distance)),
            ),
          );
        }}
        onTouchEnd={() => {
          pinch.current = null;
        }}
        onTouchCancel={() => {
          pinch.current = null;
        }}
        style={{
          display: "block",
          position: "relative",
          height: virtual.getTotalSize(),
          padding: 0,
          touchAction: "pan-y",
        }}
      >
        {visible.map((slot) => {
          const group = buckets.get(rows[slot.index].start);
          const r = rows[slot.index],
            h = r.height - r.header - 3;
          return (
            <div
              key={items[r.start].id}
              style={{
                position: "absolute",
                width: "100%",
                top: slot.start - virtual.options.scrollMargin,
                height: r.height,
              }}
            >
              {!!r.header && (
                <div className="photo-date-row" style={{ height: r.header }}>
                  <h2 className="photo-date">{days[r.start]}</h2>
                  {group && <button type="button" className="photo-pick-group"
                    aria-pressed={group.checked}
                    aria-label={(group.checked ? "取消选择 " : "选择 ") + days[r.start] + " 已加载的 " + (group.end - r.start) + " 项"}
                    onClick={() => toggleGroup(items.slice(r.start, group.end).map(v => v.id))}>
                    {group.checked ? "取消选择" : "选择"} · {group.end - r.start}{more && group.end === items.length ? "+" : ""}
                  </button>}
                </div>
              )}
              <div style={{ display: "flex", gap: 3, height: h }}>
                {items.slice(r.start, r.end).map((v, n) => {
                  const i = r.start + n;
                  const isSelected = selected.has(v.id);
                  return (
                    <button
                      key={v.id}
                      data-photo={v.id}
                      className="photo-tile"
                      aria-label={pictures[i].name}
                      style={{ width: photoRatio(v) * h, height: h }}
                      aria-pressed={isSelected}
                      onContextMenu={(e) => {
                        e.preventDefault();
                        if (!isSelected) toggle(v.id);
                      }}
                      onClick={() => click(pictures, i)}
                    >
                      <LibraryThumb file={pictures[i]} scrolling={virtual.isScrolling} edge={target <= 90 ? 160 : target <= 170 ? 256 : 512} />
                      <PhotoMark v={v} active={isSelected} />
                    </button>
                  );
                })}
              </div>
            </div>
          );
        })}
      </div>

      {/* Immich / Apple Photos Floating Right-Edge Timeline Scrubber Rail */}
      {months.length > 2 && width > 0 && (
        <div
          ref={railRef}
          className="photo-scrubber"
          aria-label="时间轴快速定位"
          onPointerDown={(e) => {
            if ((e.target as Element).closest("button")) return;
            e.currentTarget.setPointerCapture(e.pointerId);
            const hit = pickScrubberAt(e.clientY);
            if (hit) setScrubberActive(hit);
          }}
          onPointerMove={(e) => {
            if (!e.currentTarget.hasPointerCapture(e.pointerId) && (e.target as Element).closest("button")) {
              setScrubberActive(null);
              return;
            }
            const hit = pickScrubberAt(e.clientY);
            if (hit) setScrubberActive(hit);
          }}
          onPointerUp={(e) => {
            if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
            const hit = pickScrubberAt(e.clientY);
            setScrubberActive(null);
            if (hit) choosePeriod(hit);
          }}
          onPointerCancel={() => setScrubberActive(null)}
          onPointerLeave={() => setScrubberActive(null)}
        >
          <div className="photo-scrubber-track">
            {yearMarkers.slice(0, 8).map((ym) => (
              <button
                key={ym.year}
                type="button"
                className="photo-scrubber-year"
                onClick={(e) => {
                  e.stopPropagation();
                  setScrubberActive(null);
                  choosePeriod(ym.period);
                }}
              >
                {ym.year}
              </button>
            ))}
          </div>
          {scrubberActive && (
            <div
              className="photo-scrubber-pill"
              style={{ top: scrubberY }}
              aria-hidden="true"
            >
              <strong>{periodName(scrubberActive)}</strong>
              <small>{scrubberActive.count} 项</small>
            </div>
          )}
        </div>
      )}
    </>
  );
}
