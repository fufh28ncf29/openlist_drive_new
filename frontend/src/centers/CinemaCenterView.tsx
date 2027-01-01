import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { Check, Clapperboard, Ellipsis, Film, Info, Play, Sparkles } from "lucide-react";
import { LibraryThumb } from "../Media";
import { IconButton } from "../ui";
import { scrollOffsetIn } from "../components/DesignPrimitives";
import type { Item } from "../Center";

const KIND_LABELS: Record<string, string> = {
  movies: "电影",
  series: "剧集",
  anime: "动漫",
  personal: "个人视频",
};

/**
 * Apple TV / Infuse inspired Cinema Center with:
 * - Hero Spotlight banner (soft poster background extension + high-contrast gradient + instant Play/Details)
 * - Full @tanstack/react-virtual 60fps virtualized 2:3 poster wall (supports thousands of titles smoothly)
 * - Preserves .collection.movies and .library-card > .icon selectors for keyboard/E2E compatibility
 */
export function CinemaCenterView({
  items,
  libraryKind,
  searching,
  play,
  detail,
  more,
  next,
}: {
  items: Item[];
  libraryKind?: string;
  searching: boolean;
  play: (v: Item) => void;
  detail: (v: Item) => void;
  more: boolean;
  next: () => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [scrollEl, setScrollEl] = useState<HTMLElement | null>(null);
  const [scrollMargin, setScrollMargin] = useState(0);

  // Featured hero item: prefer unwatched item with poster, fallback to first item with poster or first item
  const hero = useMemo(() => {
    if (searching || items.length === 0) return undefined;
    return (
      items.reduce<Item | undefined>((latest, v) =>
        v.resume && !v.watched && (!latest?.resume || v.resume.updatedAt > latest.resume.updatedAt) ? v : latest, undefined) ??
      items.find((v) => !v.watched && (v.posterId || v.coverId)) ??
      items.find((v) => v.posterId || v.coverId) ??
      items[0]
    );
  }, [items, searching]);

  const resume = useMemo(() => items.filter(v => v.resume)
    .sort((a, b) => b.resume!.updatedAt.localeCompare(a.resume!.updatedAt)).slice(0, 12), [items]);
  // Continue / Unwatched quick shelf (only when > 3 items and not filtering)
  const unwatched = useMemo(() => {
    if (searching || items.length < 4) return [];
    const list = items.filter((v) => !v.watched && v.id !== hero?.id).slice(0, 10);
    return list.length >= 2 ? list : [];
  }, [items, hero?.id, searching]);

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
  }, [hero?.id, unwatched.length, resume.length]);

  const gap = width < 600 ? 12 : 18;
  const minCard = width < 480 ? 132 : width < 900 ? 154 : 172;
  const cols = Math.max(2, Math.floor((Math.max(width, 300) + gap) / (minCard + gap)));
  const cardWidth = Math.max(120, (Math.max(width, 300) - gap * (cols - 1)) / cols);
  const coverHeight = Math.round(cardWidth * 1.5);
  const rowHeight = coverHeight + 58 + gap;
  const rowCount = Math.ceil(items.length / cols);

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
    if (more && last >= 0 && last >= rowCount - 2 && requested.current !== items.length) {
      requested.current = items.length;
      next();
    }
  }, [last, more, next, rowCount, items.length]);

  const heroCover = hero?.posterId || hero?.coverId;
  const heroTitle = hero?.name || hero?.title || "未命名影片";
  const heroEpCount = hero?.fileIds?.length ?? 0;

  return (
    <div className="cinema-center-wrap">
      {hero && (
        <section className="cinema-hero" aria-label="精选推荐">
          {heroCover && (
            <div className="cinema-hero-backdrop" aria-hidden="true">
              <LibraryThumb
                file={{ id: heroCover, kind: "photo", name: heroTitle }}
                edge={800}
              />
            </div>
          )}
          <div className="cinema-hero-scrim" aria-hidden="true" />
          <div className="cinema-hero-body">
            <div className="cinema-hero-copy">
              <div className="cinema-hero-badges">
                <span className="cinema-pill accent">
                  <Sparkles size={12} aria-hidden="true" />
                  {hero.resume ? "继续观看" : KIND_LABELS[libraryKind ?? ""] ?? "精选"}
                </span>
                {hero.year && <span className="cinema-pill">{hero.year}</span>}
                {heroEpCount > 1 && <span className="cinema-pill">{heroEpCount} 集</span>}
                {hero.watched && (
                  <span className="cinema-pill ok">
                    <Check size={12} aria-hidden="true" />
                    已看
                  </span>
                )}
              </div>
              <h2 className="cinema-hero-title">{heroTitle}</h2>
              {hero.resume && <div className="cinema-resume-line">
                <span>上次看到 {Math.floor(hero.resume.positionMs / 60000)} 分 {Math.floor(hero.resume.positionMs / 1000) % 60} 秒</span>
                {hero.resume.durationMs > 0 && <progress aria-label="已播放进度" max={hero.resume.durationMs} value={hero.resume.positionMs}/>}
              </div>}
              {hero.summary ? (
                <p className="cinema-hero-summary">{hero.summary}</p>
              ) : (
                <p className="cinema-hero-summary">
                  {hero.genres?.length
                    ? hero.genres.join(" · ")
                    : libraryKind === "personal"
                      ? hero.fileName || "个人视频"
                      : hero.fileName || (heroEpCount > 1 ? "共 " + heroEpCount + " 集" : "")}
                </p>
              )}
              <div className="cinema-hero-actions">
                <button
                  type="button"
                  className="btn primary cinema-play-cta"
                  onClick={() => hero.resume ? play({ ...hero, fileId: hero.resume.fileId }) : heroEpCount > 1 ? detail(hero) : play(hero)}
                >
                  <Play size={15} fill="currentColor" aria-hidden="true" />
                  {hero.resume ? "接着播放" : heroEpCount > 1 ? "选集与播放" : "立即播放"}
                </button>
                <button
                  type="button"
                  className="btn cinema-glass-btn"
                  onClick={() => detail(hero)}
                >
                  <Info size={15} aria-hidden="true" />
                  影片详情
                </button>
              </div>
            </div>
            {heroCover && (
              <div className="cinema-hero-poster" aria-hidden="true">
                <LibraryThumb
                  file={{ id: heroCover, kind: "photo", name: heroTitle }}
                  edge={512}
                />
              </div>
            )}
          </div>
        </section>
      )}

      {resume.length > 0 && (
        <section className="cinema-shelf" aria-label="继续观看">
          <div className="cinema-shelf-head"><h3>继续观看</h3></div>
          <div className="cinema-shelf-row">
            {resume.map(v => <button key={v.id} className="cinema-shelf-card"
              onClick={() => play({ ...v, fileId: v.resume!.fileId })}>
              <span className="cinema-shelf-art">
                {v.posterId ? <LibraryThumb file={{ id:v.posterId, kind:"photo", name:v.name || "海报" }} edge={256} /> : <Clapperboard size={24} />}
              </span>
              <strong className="truncate block">{v.name}</strong>
              <small>播放至 {Math.floor(v.resume!.positionMs/60000)} 分 {Math.floor(v.resume!.positionMs/1000)%60} 秒</small>
              {!!v.resume!.durationMs && <progress max={v.resume!.durationMs} value={v.resume!.positionMs} />}
            </button>)}
          </div>
        </section>
      )}
      {unwatched.length > 0 && (
        <section className="cinema-shelf" aria-label="待看片单">
          <div className="cinema-shelf-head">
            <h3>待看精选</h3>
            <small>{unwatched.length} 部未看</small>
          </div>
          <div className="cinema-shelf-row">
            {unwatched.map((v) => {
              const cover = v.posterId || v.coverId;
              const name = v.name || v.title || "未命名";
              return (
                <button
                  key={v.id}
                  type="button"
                  className="cinema-shelf-card"
                  onClick={() => ((v.fileIds?.length ?? 0) > 1 ? detail(v) : play(v))}
                >
                  <span className="cinema-shelf-art">
                    {cover ? (
                      <LibraryThumb file={{ id: cover, kind: "photo", name }} edge={400} />
                    ) : (
                      <Clapperboard size={26} aria-hidden="true" />
                    )}
                    <span className="cinema-hover-play" aria-hidden="true">
                      <Play size={14} fill="currentColor" />
                    </span>
                  </span>
                  <strong className="truncate block">{name}</strong>
                  <small className="truncate block">
                    {[v.year, v.fileIds && v.fileIds.length > 1 ? `${v.fileIds.length} 集` : ""]
                      .filter(Boolean)
                      .join(" · ") || "点击播放"}
                  </small>
                </button>
              );
            })}
          </div>
        </section>
      )}

      <div className="cinema-wall-head">
        <h3>全部影片</h3>
        <small>{items.length} 部</small>
      </div>

      {/* Virtualized Poster Wall Grid (.collection.movies) */}
      <div
        ref={root}
        className="collection movies virtual-grid"
        style={{ height: virtual.getTotalSize(), position: "relative", display: "block", padding: 0 }}
      >
        {visible.map((slot) => {
          const start = slot.index * cols;
          const rowItems = items.slice(start, start + cols);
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
                const name = v.name || v.title || "未命名";
                const epCount = v.fileIds?.length ?? 0;
                return (
                  <div key={v.id} className="library-card cinema-card">
                    <button
                      type="button"
                      className="w-full"
                      onClick={() => (epCount > 1 ? detail(v) : play(v))}
                    >
                      <span className="cover cinema-cover">
                        {cover ? (
                          <LibraryThumb file={{ id: cover, kind: "photo", name }} />
                        ) : (
                          <span className="cinema-cover-placeholder" aria-hidden="true">
                            <Film size={32} strokeWidth={1.55} />
                          </span>
                        )}
                        <span className="cinema-card-badges" aria-hidden="true">
                          {v.watched && (
                            <span className="card-badge ok">
                              <Check size={11} />
                              已看
                            </span>
                          )}
                          {epCount > 1 && <span className="card-badge">{epCount} 集</span>}
                        </span>
                        <span className="cinema-hover-play" aria-hidden="true">
                          <Play size={16} fill="currentColor" />
                        </span>
                      </span>
                      <span className="cinema-card-meta">
                        <strong className="block truncate">{name}</strong>
                        <small className="block truncate">
                          {[v.watched ? "已看" : "", v.year, ...(v.genres ?? []).slice(0, 2)]
                            .filter(Boolean)
                            .join(" · ") || (libraryKind === "personal" ? "个人视频" : "影片")}
                        </small>
                      </span>
                    </button>
                    <IconButton
                      icon={Ellipsis}
                      label={"影片详情 " + name}
                      onClick={() => detail(v)}
                    />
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
