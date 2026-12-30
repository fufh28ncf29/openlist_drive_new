import { Reader, Sources } from "./Books";
import { Playlists, type Player } from "./Music";
import { ListMusic, ListPlus } from "lucide-react";
import { CalendarDays, Settings2, Ellipsis, CheckSquare } from "lucide-react";
import {
  Filters,
  PhotoMark,
  Timeline,
  PhotoActions,
  type Period,
  periodName,
} from "./LibraryTools";
import { FilmDetails, Organize } from "./Cinema";
import { SynologyPhotosPanel } from "./SynologyPhotos";
import { useState, useEffect, useMemo, useLayoutEffect, useRef } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { photoRatio, photoRows, uniqueItems } from "./photoRows";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { BookOpen, Film, Music, Plus, RefreshCw, X } from "lucide-react";
import {
  cache,
  get,
  write,
  message,
  url,
  type Job,
  type Page,
  type Entry,
} from "./api";
import {
  Empty,
  IconButton,
  Modal,
  Spinner,
  usePreference,
  useNarrow,
} from "./ui";
import { LibraryThumb, type Picture } from "./Media";
import type { Open } from "./main";

type Library = {
  id: string;
  kind: string;
  root: { path: string };
  count: string;
};
const feeds = {
  photos: "/photos",
  movies: "/cinema/titles",
  music: "/music/tracks",
  books: "/books",
};
export type Kind = keyof typeof feeds;
export type Item = {
  favorite?: boolean;
  hidden?: boolean;
  summary?: string;
  genres?: string[];
  watched?: boolean;
  id: string;
  rev: string;
  fileId?: string;
  fileIds?: string[];
  name?: string;
  title?: string;
  kind?: string;
  motionFileId?: string;
  artist?: string;
  author?: string;
  format?: string;
  coverId?: string;
  posterId?: string;
  takenAt?: string;
  width?: number;
  height?: number;
  year?: number;
};
const cinema = {
  personal: "个人视频",
  movies: "电影",
  series: "剧集",
  anime: "动漫",
};
const ACTIVE_SCAN_STATES = new Set(["running", "queued", "waiting", "cancelling"]);
function scanPhaseLabel(job: Job, kind: Kind): string {
  if (job.state === "queued") return "已排队，即将开始扫描…";
  if (job.state === "waiting") return "等待站点连接恢复…";
  if (job.state === "cancelling") return "正在取消扫描…";
  switch (job.phase) {
    case "enumerate":
      return "正在扫描目录结构…";
    case "metadata":
      if (kind === "photos") return "正在读取照片与视频信息…";
      if (kind === "music") return "正在解析音频标签与封面…";
      return "正在读取书籍目录与信息…";
    case "catalog":
    case "nfo":
      return "正在整理影片、NFO 与海报…";
    case "preview":
    case "review":
      return "正在检查命名与剧集归类…";
    default:
      return "正在后台扫描，已扫内容将实时展示…";
  }
}
export function Center({
  player,
  site,
  kind,
  title,
  open,
  notify,
}: {
  player: Player;
  site: string;
  kind: Kind;
  title: string;
  open: Open;
  notify: (s: string) => void;
}) {
  const [track, setTrack] = useState<string>();
  const [chosen, select] = useState(""),
    [adding, add] = useState(false),
    [busy, setBusy] = useState(false),
    [cancelling, setCancelling] = useState(false),
    [book, read] = useState<Item>();
  const [saved, change] = usePreference<number | null>("photoHeight", null);
  const narrow = useNarrow();
  const height = saved ?? (narrow ? 80 : 124);
  const libs = useQuery({
    queryKey: ["libraries", site],
    queryFn: ({ signal }) =>
      get<Library[]>(url("/libraries", { siteId: site }), signal),
  });
  const options =
    libs.data?.filter((v) =>
      kind === "movies" ? v.kind in cinema : v.kind === kind,
    ) ?? [];
  const id = options.find((v) => v.id === chosen)?.id ?? options[0]?.id;
  const scanKind = kind === "photos" ? "library.scan" : kind === "movies" ? "cinema.scan" : "collection.scan";
  const scans = useQuery({
    queryKey: ["jobs", "scan", site, scanKind],
    enabled: !!id,
    queryFn: ({ signal }) =>
      get<Page<Job>>(url("/jobs", { siteId: site, kind: scanKind, limit: 100 }), signal),
    refetchInterval: (q) =>
      q.state.data?.items.some((j) => ACTIVE_SCAN_STATES.has(j.state)) ? 1200 : false,
  });
  const recent = scans.data?.items.find((j) => j.libraryId === id);
  const active = recent && ACTIVE_SCAN_STATES.has(recent.state) ? recent : undefined;
  const lastLiveRefresh = useRef(0);
  useEffect(() => {
    if (!active || !id) return;
    const now = Date.now();
    if (now - lastLiveRefresh.current < 1400) return;
    lastLiveRefresh.current = now;
    void cache.invalidateQueries({ queryKey: ["center", kind, site, id] });
    void cache.invalidateQueries({ queryKey: ["libraries", site] });
  }, [id, kind, site, active?.id, active?.phase, active?.progress?.done, active?.progress?.total]);
  useEffect(() => {
    // Recover even when the completion event raced the initial feed request
    // or the view was suspended while another center was open.
    if (!recent || !["succeeded", "partial", "cancelled", "failed"].includes(recent.state)) return;
    void cache.invalidateQueries({ queryKey: ["center", kind, site, id] });
    void cache.invalidateQueries({ queryKey: ["libraries", site] });
  }, [id, kind, site, recent?.id, recent?.state]);
  async function cancelScan() {
    if (!active || cancelling || !active.actions?.includes("cancel")) return;
    setCancelling(true);
    try {
      await write("/jobs/" + active.id + "/actions", {
        action: "cancel",
        rev: active.rev,
      });
      void cache.invalidateQueries({ queryKey: ["jobs"] });
      notify("已请求取消扫描");
    } catch (e) {
      notify(message(e));
    } finally {
      setCancelling(false);
    }
  }
  const [filter, filterBy] = useState(""),
    [query, search] = useState(""),
    [period, choose] = useState<Period>(),
    [panel, show] = useState(""),
    [film, detail] = useState<Item>(),
    [selection, mark] = useState<string[]>([]),
    [picking, pick] = useState(false);
  const filters = {
    q: query || undefined,
    kind: ["still", "live", "video"].includes(filter) ? filter : undefined,
    favorite: filter === "favorite" ? "true" : undefined,
    hidden: filter === "hidden" ? "true" : undefined,
    watched:
      filter === "seen" ? "true" : filter === "new" ? "false" : undefined,
  };
  const personal = options.find((v) => v.id === id)?.kind === "personal";
  const clear = () => {
    mark([]);
    pick(false);
  };
  const toggle = (id: string) => {
    pick(true);
    mark((prev) =>
      prev.includes(id) ? prev.filter((k) => k !== id) : [...prev, id],
    );
  };
  const feed = useInfiniteQuery({
    queryKey: ["center", kind, site, id, filters, period?.start],
    enabled: !!id,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      get<Page<Item>>(
        url(feeds[kind], {
          libraryId: id,
          ...filters,
          from: period?.start,
          to: period?.end,
          limit: 100,
          cursor: pageParam || undefined,
        }),
        signal,
      ),
    getNextPageParam: (p) => p.next || undefined,
  });
  const items = useMemo(() => uniqueItems<Item>(feed.data?.pages ?? []), [feed.data]);
  async function scan(form?: FormData) {
    if (busy) return;
    setBusy(true);
    try {
      let target = id;
      if (form) {
        const lib = await write<Library>("/libraries", {
          root: { siteId: site, path: String(form.get("path")).trim() },
          kind: form.get("kind") || kind,
          recursive: true,
          exclude: [],
        });
        target = lib.id;
        clear();
        filterBy("");
        search("");
        choose(undefined);
        add(false);
        select(target);
        await libs.refetch();
      }
      await write<Job>("/libraries/" + target + "/scans", {
        mode: "incremental",
        refreshMetadata: false,
      });
      void cache.invalidateQueries({ queryKey: ["jobs"] });
      notify("已在后台扫描，可继续添加目录或切换中心");
    } catch (e) {
      notify(message(e));
    } finally {
      setBusy(false);
      void cache.invalidateQueries({ queryKey: ["libraries"] });
      void cache.invalidateQueries({ queryKey: ["center"] });
    }
  }
  async function play(v: Item) {
    if (kind === "music") {
      player.play(items.slice(items.indexOf(v)).map((t) => t.id));
      return;
    }
    if (
      kind === "books" &&
      ["epub", "mobi", "azw3", "kf8", "fb2", "cbz", "md", "txt", "online"].includes(
        v.format?.toLowerCase() ?? "",
      )
    ) {
      read(v);
      return;
    }
    const file = v.fileId || v.fileIds?.[0];
    if (!file) return notify("未找到关联文件");
    try {
      open([await get<Entry>("/files/" + file)], 0);
    } catch (e) {
      notify(message(e));
    }
  }
  const [synoService, setSynoService] = useState<{ id: string; name: string } | null>(null);
  const nasDevices = useQuery({
    queryKey: ["nas-photos-sources"],
    enabled: kind === "photos",
    queryFn: ({ signal }) =>
      get<
        {
          id: string;
          name: string;
          services: { id: string; kind: string }[];
          routes: { serviceId: string; online: boolean; authenticated?: boolean; hasSavedCreds?: boolean }[];
        }[]
      >("/nas/devices", signal),
  });
  const onlineDsmServices = useMemo(() => {
    if (kind !== "photos" || !nasDevices.data) return [];
    const out: { id: string; name: string }[] = [];
    for (const d of nasDevices.data) {
      for (const s of d.services) {
        if (
          s.kind === "dsm" &&
          d.routes?.some(
            (r) =>
              r.serviceId === s.id &&
              (r.authenticated || r.hasSavedCreds || r.online),
          )
        ) {
          out.push({ id: s.id, name: d.name });
        }
      }
    }
    return out;
  }, [kind, nasDevices.data]);
  const Cover = kind === "music" ? Music : kind === "books" ? BookOpen : Film;
  return (
    <div className="browser center">
      <section className="page-title">
        <h1>{title}</h1>
        {!synoService && (
          <button
            className="btn primary"
            disabled={busy}
            onClick={() => add(true)}
          >
            <Plus size={17} />
            添加目录
          </button>
        )}
      </section>
      {kind === "photos" && onlineDsmServices.length > 0 && (
        <div className="tools">
          <button
            className={!synoService ? "btn primary" : "btn"}
            onClick={() => setSynoService(null)}
          >
            OpenList 目录库
          </button>
          {onlineDsmServices.map((svc) => (
            <button
              key={svc.id}
              className={synoService?.id === svc.id ? "btn primary" : "btn"}
              onClick={() => setSynoService(svc)}
            >
              群晖 Photos · {svc.name}
            </button>
          ))}
        </div>
      )}
      {kind === "photos" && synoService ? (
        <div className="scroll p-3">
          <SynologyPhotosPanel serviceId={synoService.id} deviceName={synoService.name} />
        </div>
      ) : (
      <>
      {id && (
        <div className="tools">
          <select
            value={id}
            aria-label="媒体目录"
            onChange={(e) => {
              select(e.target.value);
              clear();
              choose(undefined);
              filterBy("");
              search("");
            }}
          >
            {options.map((v) => (
              <option value={v.id} key={v.id}>
                {v.root.path} · {v.count}
              </option>
            ))}
          </select>
          <IconButton
            icon={RefreshCw}
            label="重新扫描"
            disabled={busy || !!active}
            onClick={() => scan()}
          />
          {(busy || active) && <Spinner />}
          <div className="spacer" />
          {kind === "photos" && (
            <input
              type="range"
              min="64"
              max="300"
              aria-label="相册缩略图大小"
              value={height}
              onChange={(e) => change(Number(e.target.value))}
            />
          )}
        </div>
      )}
      {id && (
        <div className="filters">
          {picking && selection.length ? (
            <PhotoActions
              items={items.filter((v) => selection.includes(v.id))}
              clear={clear}
            />
          ) : (
            <>
              <Filters
                kind={kind}
                key={id}
                filter={filter}
                change={(f) => {
                  filterBy(f);
                  choose(undefined);
                  clear();
                }}
                query={query}
                search={(v) => {
                  search(v);
                  choose(undefined);
                  clear();
                }}
              />
              {kind === "photos" && (
                <>
                  <IconButton
                    label="按月查看"
                    icon={CalendarDays}
                    onClick={() => show("month")}
                  />
                  <IconButton
                    className={picking ? "accent" : ""}
                    label="选择照片"
                    aria-pressed={picking}
                    icon={CheckSquare}
                    onClick={() => pick(!picking)}
                  />
                  {period && (
                    <button className="btn" onClick={() => choose(undefined)}>
                      {periodName(period)} ×
                    </button>
                  )}
                </>
              )}
              {kind === "books" && (
                <button className="btn" onClick={() => show("sources")}>
                  书源管理
                </button>
              )}
              {kind === "music" && (
                <>
                  <IconButton
                    icon={ListMusic}
                    label="播放队列"
                    onClick={async () => {
                      await player.send("open");
                      player.view("queue");
                    }}
                  />
                  <button
                    className="btn"
                    onClick={() => {
                      setTrack(undefined);
                      show("lists");
                    }}
                  >
                    歌单
                  </button>
                </>
              )}
              {kind === "movies" && items.length > 0 && (
                <button
                  className="btn"
                  disabled={busy}
                  onClick={async () => {
                    const missing = items
                      .filter((v) => !v.posterId)
                      .flatMap((v) => v.fileIds ?? (v.fileId ? [v.fileId] : []));
                    const targets = (
                      missing.length
                        ? missing
                        : items.flatMap((v) => v.fileIds ?? (v.fileId ? [v.fileId] : []))
                    ).slice(0, 200);
                    if (!targets.length) return;
                    setBusy(true);
                    try {
                      await write<Job>("/cinema/writeback", {
                        fileIds: targets,
                        kinds: ["nfo", "poster"],
                        overwrite: false,
                      });
                      void cache.invalidateQueries({ queryKey: ["jobs"] });
                      notify(`已在后台为 ${targets.length} 个视频补齐缺失 NFO 与海报`);
                    } catch (e) {
                      notify(message(e));
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  补齐 NFO 与海报
                </button>
              )}
              {kind === "movies" && !personal && (
                <button className="btn" onClick={() => show("organize")}>
                  <Settings2 size={16} />
                  命名与刮削
                </button>
              )}
            </>
          )}
        </div>
      )}
      {panel === "sources" && <Sources library={id} close={() => show("")} />}
      {panel === "lists" && (
        <Playlists
          site={site}
          player={player}
          track={track}
          close={() => show("")}
        />
      )}
      {film && (
        <FilmDetails
          item={film}
          site={site}
          personal={personal}
          open={open}
          close={() => detail(undefined)}
        />
      )}
      {panel === "organize" && (
        <Organize site={site} library={id} close={() => show("")} />
      )}
      {panel === "month" && (
        <Timeline
          library={id}
          filters={filters}
          close={() => show("")}
          choose={(v) => {
            choose(v);
            show("");
          }}
        />
      )}
      {active && (() => {
        const done = Number(active.progress?.done ?? 0);
        const total = Number(active.progress?.total ?? 0);
        const pct = total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
        const unit = active.phase === "enumerate" ? "目录" : "项";
        return (
          <div className="scan-banner" role="status" aria-live="polite">
            <div className="scan-banner-head">
              <div className="scan-banner-meta">
                <Spinner />
                <strong>{scanPhaseLabel(active, kind)}</strong>
                {total > 0 && (
                  <span className="scan-pill">
                    {done} / {total} {unit} · {pct}%
                  </span>
                )}
                {items.length > 0 && (
                  <span className="scan-pill accent">已展示 {items.length} 项</span>
                )}
              </div>
              {active.actions?.includes("cancel") && (
                <button
                  className="btn"
                  disabled={cancelling}
                  onClick={() => void cancelScan()}
                >
                  <X size={14} />
                  取消扫描
                </button>
              )}
            </div>
            <div className="scan-track" aria-hidden="true">
              <div
                className={"scan-fill" + (total > 0 ? "" : " indeterminate")}
                style={total > 0 ? { width: `${Math.max(4, pct)}%` } : undefined}
              />
            </div>
          </div>
        );
      })()}
      <div className="scroll" key={id + filter + query + (period?.start || "")}>
        {libs.error || (feed.error && !items.length) ? (
          <Empty
            error={libs.error || feed.error}
            retry={() => (id ? feed.refetch() : libs.refetch())}
          />
        ) : libs.isLoading || feed.isLoading || (!items.length && (busy || active)) ? (
          <div className="empty">
            <Spinner />
            {(busy || active) && (active ? scanPhaseLabel(active, kind) : "正在启动扫描…")}
          </div>
        ) : !id ? (
          <Empty>添加一个目录，开始整理{title}。</Empty>
        ) : !items.length ? (
          <Empty>
            {recent?.state === "failed" ? "扫描失败，请在传输任务中查看详情或重试" :
              recent?.state === "cancelled" ? "扫描已取消，可随时重新扫描" :
              recent?.state === "waiting" ? "正在等待站点连接，可继续添加其他目录" :
              "此目录暂时没有匹配的内容"}
          </Empty>
        ) : (
          <>
            {kind === "photos" ? (
              <PhotoGrid items={items} target={height} zoom={change} selection={selection}
                click={(pictures, index) => picking ? toggle(items[index].id) : open(pictures, index)}
                toggle={toggle}
                more={feed.hasNextPage && !feed.isFetching && !feed.isFetchNextPageError}
                next={() => void feed.fetchNextPage()}
              />
            ) : (
            <div className={"collection " + kind}>
              {items.map((v) => {
                const cover = v.posterId || v.coverId,
                  name = v.name || v.title || "未命名";
                return (
                  <div key={v.id} className="library-card">
                    <button
                      className="w-full"
                      onClick={() =>
                        kind === "movies" && (v.fileIds?.length ?? 0) > 1
                          ? detail(v)
                          : play(v)
                      }
                    >
                      <span className="cover">
                        {cover ? (
                          <LibraryThumb
                            file={{ id: cover, kind: "photo", name }}
                          />
                        ) : (
                          <Cover size={32} />
                        )}
                      </span>
                      <span className="block min-w-0 py-2">
                        <strong className="block truncate">{name}</strong>
                        <small className="block truncate">
                          {v.watched ? "已看 · " : ""}
                          {v.author || v.artist || v.year || v.format}
                        </small>
                      </span>
                    </button>
                    {kind === "music" && (
                      <IconButton
                        label={"添加到歌单 " + name}
                        icon={ListPlus}
                        onClick={() => {
                          setTrack(v.id);
                          show("lists");
                        }}
                      />
                    )}
                    {kind === "movies" && (
                      <IconButton
                        icon={Ellipsis}
                        label={"影片详情 " + v.name}
                        onClick={() => detail(v)}
                      />
                    )}
                  </div>
                );
              })}
            </div>
            )}
            {feed.hasNextPage && (
              <button
                className="btn mx-auto my-4"
                disabled={feed.isFetching}
                onClick={() => feed.fetchNextPage()}
              >
                {feed.isFetchNextPageError ? "重试加载" : "加载更多"}
              </button>
            )}
          </>
        )}
      </div>
      </>
      )}
      {adding && (
        <Modal label="添加目录" close={() => add(false)}>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              void scan(new FormData(e.currentTarget));
            }}
          >
            <label>
              站点内路径
              <input
                name="path"
                required
                pattern="/.*"
                placeholder="/我的照片"
                autoFocus
              />
            </label>
            {kind === "movies" && (
              <label>
                分类
                <select name="kind">
                  {Object.entries(cinema).map(([k, v]) => (
                    <option key={k} value={k}>
                      {v}
                    </option>
                  ))}
                </select>
              </label>
            )}
            <p>包含子目录，不会改动源文件。</p>
            <footer>
              <button className="btn primary" disabled={busy}>
                添加并扫描
              </button>
            </footer>
          </form>
        </Modal>
      )}
      {book && <Reader book={book} close={() => read(undefined)} />}
    </div>
  );
}


function PhotoGrid({ items, target, zoom, selection, click, toggle, more, next }: {
  items: Item[];
  target: number;
  zoom: (height: number) => void;
  selection: string[];
  click: (pictures: Picture[], index: number) => void;
  toggle: (id: string) => void;
  more: boolean;
  next: () => void;
}) {
  const root = useRef<HTMLDivElement>(null);
  const [width, resize] = useState(0);
  const pinch = useRef<{ distance: number; start: number } | null>(null);
  const selected = useMemo(() => new Set(selection), [selection]);
  const { days, pictures } = useMemo(() => {
    const date = new Intl.DateTimeFormat("zh-CN", { year: "numeric", month: "long", day: "numeric" });
    const days = items.map((v) => v.takenAt ? date.format(new Date(v.takenAt)) : "未标记日期");
    const pictures: Picture[] = items.map((v) => ({
      id: v.fileId!, kind: v.kind === "video" ? "video" : "photo",
      rev: v.rev, name: v.takenAt ? new Date(v.takenAt).toLocaleString() : "照片",
      motionFileId: v.motionFileId,
    }));
    return { days, pictures };
  }, [items]);
  const rows = useMemo(() => photoRows(items, days, width, target), [items, days, width, target]);
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => root.current?.parentElement ?? null,
    estimateSize: (i) => rows[i].height,
    overscan: 3,
  });
  useLayoutEffect(() => {
    const el = root.current!;
    const observer = new ResizeObserver(() => resize(el.clientWidth));
    observer.observe(el);
    resize(el.clientWidth);
    return () => observer.disconnect();
  }, []);
  const previous = useRef(rows);
  useLayoutEffect(() => {
    const before = previous.current;
    previous.current = rows;
    const y = root.current!.parentElement!.scrollTop;
    let offset = 0;
    const anchor = before.find((r) => (offset += r.height) > y);
    virtual.measure();
    if (!anchor || !y) return;
    let top = 0;
    for (const row of rows) {
      if (row.end > anchor.start) {
        const scroll = top + Math.min(row.height - 1, y - offset + anchor.height);
        if (Math.abs(scroll - y) > 1) virtual.scrollToOffset(scroll);
        break;
      }
      top += row.height;
    }
  }, [virtual, rows]);
  const visible = virtual.getVirtualItems();
  const last = visible.at(-1)?.index ?? -1;
  const requested = useRef(-1);
  useEffect(() => {
    if (more && last >= 0 && last >= rows.length - 2 && requested.current !== items.length) {
      requested.current = items.length;
      next();
    }
  }, [last, more, next, rows.length, items.length]);
  return (
    <div ref={root} className="collection photos" data-count={items.length}
      onTouchStart={e => {
        if (e.touches.length !== 2) return;
        const [a,b] = [e.touches[0], e.touches[1]];
        const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
        if (distance > 8) pinch.current = { distance, start: target };
      }}
      onTouchMove={e => {
        if (e.touches.length !== 2 || !pinch.current) return;
        const [a,b] = [e.touches[0], e.touches[1]];
        const distance = Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY);
        zoom(Math.min(300, Math.max(64, Math.round(pinch.current.start * distance / pinch.current.distance))));
      }}
      onTouchEnd={() => { pinch.current = null; }}
      onTouchCancel={() => { pinch.current = null; }}
      style={{ display: "block", position: "relative", height: virtual.getTotalSize(), padding: 0, touchAction: "pan-y" }}>
      {visible.map((slot) => {
        const r = rows[slot.index], h = r.height - r.header - 3;
        return (
          <div key={items[r.start].id}
            style={{ position: "absolute", width: "100%", top: slot.start, height: r.height }}>
            {!!r.header && <h2 className="photo-date" style={{ height: r.header }}>{days[r.start]}</h2>}
            <div style={{ display: "flex", gap: 3, height: h }}>
              {items.slice(r.start, r.end).map((v, n) => {
                const i = r.start + n;
                return (
                  <button key={v.id} data-photo={v.id} aria-label={pictures[i].name}
                    style={{ width: photoRatio(v) * h, height: h }}
                    aria-pressed={selected.has(v.id)}
                    onContextMenu={(e) => {
                      e.preventDefault();
                      if (!selected.has(v.id)) toggle(v.id);
                    }}
                    onClick={() => click(pictures, i)}>
                    <LibraryThumb file={pictures[i]} />
                    <PhotoMark v={v} active={selected.has(v.id)} />
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
    </div>
  );
}