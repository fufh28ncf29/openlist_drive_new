import { IndexedShelf, PhotoFolders, PickDirectory } from "./centers/SourceTools";
import { BookSearch } from "./centers/BookSearch";
import { Reader, Sources } from "./Books";
import { Playlists, type Player } from "./Music";
import {
  BookOpen,
  CalendarDays,
  CheckSquare,
  Clapperboard,
  HardDrive,
  FolderOpen,
  Folders,
  ListFilter,
  Images,
  ListMusic,
  Music2,
  Plus,
  RefreshCw,
  Settings2,
  Sparkles,
  X,
} from "lucide-react";
import {
  Filters,
  Timeline,
  PhotoActions,
  type Period,
  periodName,
} from "./LibraryTools";
import { FilmDetails, Organize } from "./Cinema";
import { SynologyPhotosPanel } from "./SynologyPhotos";
import { PhotoCenterView } from "./centers/PhotoCenterView";
import { CinemaCenterView } from "./centers/CinemaCenterView";
import { MusicCenterView } from "./centers/MusicCenterView";
import { BooksCenterView } from "./centers/BooksCenterView";
import {
  CenterEmptyCard,
  MediaSlider,
  SegmentedControl,
} from "./components/DesignPrimitives";
import { useState, useEffect, useMemo, useRef } from "react";
import { uniqueItems } from "./photoRows";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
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
import type { Open } from "./main";

type Library = {
  rev: string;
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
  libraryId?: string;
  favorite?: boolean;
  hidden?: boolean;
  summary?: string;
  genres?: string[];
  watched?: boolean;
  resume?: { fileId: string; positionMs: number; durationMs: number; updatedAt: string };
  id: string;
  rev: string;
  fileId?: string;
  fileName?: string;
  fileRev?: string;
  fileSize?: string | null;
  folder?: string;
  album?: string;
  exif?: { model?: string; lens?: string; latitude?: number; longitude?: number };
  fileIds?: string[];
  name?: string;
  title?: string;
  kind?: string;
  motionFileId?: string;
  artist?: string;
  author?: string;
  sourceId?: string;
  latestChapter?: string;
  chapterCount?: number;
  reading?: { chapterId?: string; page?: number; completed: boolean; updatedAt: string };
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
const CENTER_META: Record<
  Kind,
  {
    icon: typeof Images;
    unit: string;
    subtitle: string;
    emptyDesc: string;
  }
> = {
  photos: {
    icon: Images,
    unit: "项",
    subtitle: "按年/月/日时间轴、实况照片与群晖 Photos 统一浏览",
    emptyDesc:
      "添加你在 OpenList 中挂载的网盘或本地照片目录，按时间轴、EXIF 与实况照片流畅浏览全部云端回忆。",
  },
  movies: {
    icon: Clapperboard,
    unit: "部",
    subtitle: "本地 NFO 与海报直出 · 影视目录支持 TMDB / Bangumi 刮削与选集",
    emptyDesc:
      "添加电影、剧集、动漫或个人视频目录。个人视频仅在本地提取封面与 NFO，绝不上传外网。",
  },
  music: {
    icon: Music2,
    unit: "首",
    subtitle: "无损串流 · 流光双语同步歌词 · 专辑与歌手归类",
    emptyDesc:
      "添加云端或本机音乐目录，支持 FLAC / MP3 / M4A 音频标签读取与本地/在线双语同步歌词。",
  },
  books: {
    icon: BookOpen,
    unit: "本",
    subtitle: "内置 foliate-js 跨端排版引擎 · EPUB / MOBI / AZW3 / PDF / CBZ",
    emptyDesc:
      "添加电子书或漫画目录，也可以先导入书源、搜索在线书籍。加入书架前需要选择图书目录。",
  },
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
  const [rootPath, setRootPath] = useState("");
  const [browsing, browse] = useState(false);
  const [track, setTrack] = useState<string>();
  const [chosen, select] = useState(""),
    [adding, add] = useState(false),
    [busy, setBusy] = useState(false),
    [cancelling, setCancelling] = useState(false),
    [book, read] = useState<Item>();
  const [lite, conserve] = usePreference("photos.lite",false);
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
  const currentLib = options.find((v) => v.id === chosen) ?? options[0];
  const id = currentLib?.id;
  const scanKind =
    kind === "photos"
      ? "library.scan"
      : kind === "movies"
        ? "cinema.scan"
        : "collection.scan";
  const scans = useQuery({
    queryKey: ["jobs", "scan", site, scanKind],
    enabled: !!id,
    queryFn: ({ signal }) =>
      get<Page<Job>>(
        url("/jobs", { siteId: site, kind: scanKind, limit: 100 }),
        signal,
      ),
    refetchInterval: (q) =>
      q.state.data?.items.some((j) => ACTIVE_SCAN_STATES.has(j.state))
        ? 1200
        : false,
  });
  const recent = scans.data?.items.find((j) => j.libraryId === id);
  const active =
    recent && ACTIVE_SCAN_STATES.has(recent.state) ? recent : undefined;
  const lastLiveRefresh = useRef(0);
  useEffect(() => {
    if (!active || !id) return;
    const now = Date.now();
    if (now - lastLiveRefresh.current < 1400) return;
    lastLiveRefresh.current = now;
    void cache.invalidateQueries({ queryKey: ["center", kind, site, id] }, { cancelRefetch: false });
    void cache.invalidateQueries({ queryKey: ["libraries", site] });
  }, [
    id,
    kind,
    site,
    active?.id,
    active?.phase,
    active?.progress?.done,
    active?.progress?.total,
  ]);
  useEffect(() => {
    if (
      !recent ||
      !["succeeded", "partial", "cancelled", "failed"].includes(recent.state)
    )
      return;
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

  const [category, setCategory] = useState("");
  const [folder, setFolder] = useState("");
  const day = new Date();
  const anniversary = filter === "anniversary" ? [day.getFullYear(), String(day.getMonth()+1).padStart(2,"0"), String(day.getDate()).padStart(2,"0")].join("-") : undefined;
  const filters = useMemo(
    () => ({
      q: query || undefined,
      anniversary,
      zone: anniversary ? Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC" : undefined,
      category: kind === "movies" ? category || undefined : kind === "books" && filter ? filter : undefined,
      folder: kind === "photos" && folder ? folder : undefined,
      located: filter === "located" ? "true" : undefined,
      kind: ["still", "live", "video"].includes(filter) ? filter : undefined,
      favorite: filter === "favorite" ? "true" : undefined,
      hidden: filter === "hidden" ? "true" : undefined,
      resume: filter === "resume" ? "true" : undefined,
      watched:
        filter === "seen" ? "true" : filter === "new" ? "false" : undefined,
    }),
    [query, filter, folder, kind, anniversary, category],
  );
  const personal = currentLib?.kind === "personal";
  const clear = () => {
    mark([]);
    pick(false);
  };
  const selected = useMemo(() => new Set(selection), [selection]);
  function toggleGroup(ids: string[]) {
    const next = new Set(selected);
    const remove = ids.every(id => next.has(id));
    for (const id of ids) {
      if (remove) next.delete(id);
      else next.add(id);
    }
    if (next.size > 1000) {
      notify("一次最多选择 1000 项，请切换到按日或分批选择。");
      return;
    }
    pick(true);
    mark([...next]);
  }
  const toggle = (itemId: string) => toggleGroup([itemId]);

  const feed = useInfiniteQuery<Page<Item>, Error, { pages: Page<Item>[] }, readonly unknown[], string>({
    queryKey: ["center", kind, site, id, filters, period?.start],
    enabled: !!id,
    initialPageParam: "",
    refetchInterval: (q) => active && !q.state.data?.pages[0]?.items.length ? 700 : false,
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
  const items = useMemo(
    () => uniqueItems<Item>(feed.data?.pages ?? []),
    [feed.data],
  );

  useEffect(() => {
    if (feed.isFetchNextPageError && (feed.error as { status?: number })?.status === 410)
      void feed.refetch();
  }, [feed.isFetchNextPageError, feed.error]);

  async function scan(form?: FormData, deep = false) {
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
        setRootPath("");
        setCategory("");
        select(target);
        setFolder("");
        await libs.refetch();
      }
      await write<Job>("/libraries/" + target + "/scans", {
        mode: deep ? "full" : "incremental",
        refreshMetadata: deep,
      });
      void cache.invalidateQueries({ queryKey: ["jobs"] });
      notify("已在后台扫描，可继续添加目录或切换中心");
    } catch (e) {
      notify(message(e));
    } finally {
      setBusy(false);
      void cache.invalidateQueries({ queryKey: ["libraries"] });
      void cache.invalidateQueries({ queryKey: ["center", kind, site] });
    }
  }

  async function play(v: Item) {
    if (kind === "music") {
      const idx = items.indexOf(v);
      const cursor = feed.data?.pages.at(-1)?.next;
      player.play(items.slice(Math.max(0, idx)).map((t) => t.id),
        cursor ? { path: url(feeds.music, { libraryId: id, ...filters, limit: 100 }), cursor } : undefined);
      return;
    }
    if (
      kind === "books" &&
      [
        "epub",
        "mobi",
        "azw",
        "markdown",
        "azw3",
        "kf8",
        "fb2",
        "cbz",
        "md",
        "txt",
        "online",
      ].includes(v.format?.toLowerCase() ?? "")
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

  const [synoService, setSynoService] = useState<{
    id: string;
    name: string;
  } | null>(null);
  const nasDevices = useQuery({
    queryKey: ["nas-photos-sources"],
    enabled: kind === "photos",
    queryFn: ({ signal }) =>
      get<
        {
          id: string;
          name: string;
          services: { id: string; kind: string }[];
          routes: {
            serviceId: string;
            online: boolean;
            authenticated?: boolean;
            hasSavedCreds?: boolean;
          }[];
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

  const meta = CENTER_META[kind];
  const CenterIcon = meta.icon;
  const count = category ? options.filter(v => category === "all" || v.kind === category).reduce((n,v)=>n+Number(v.count),0) : Math.max(Number(currentLib?.count || 0), items.length);
  const totalLabel = currentLib ? (!count && (busy || active) ? "正在查找" : (active ? "已发现 " : "") + count.toLocaleString() + " " + meta.unit) : undefined;

  return (
    <div className={`browser center center-${kind}`}>
      <section className="page-title center-head">
        <div className="center-title-group">
          <div className={`center-badge-icon ${kind}`} aria-hidden="true">
            <CenterIcon size={20} strokeWidth={2} />
          </div>
          <div className="min-w-0">
            <div className="center-title-row">
              <h1>{title}</h1>
              {!synoService && totalLabel && (
                <span className={`center-count-pill ${kind}`}>{totalLabel}</span>
              )}
            </div>

          </div>
        </div>
        {!synoService && (
          <div className="source-buttons">
          <IconButton icon={ListFilter} label="显示全盘索引" onClick={() => show("index")} />
          {!!id && <IconButton icon={Folders} label="管理目录" onClick={() => show("manage")} />}
          <button
            className="btn primary"
            disabled={busy}
            onClick={() => add(true)}
          >
            <Plus size={17} aria-hidden="true" />
            添加目录
          </button>
          </div>
        )}
      </section>

      {panel === "index" && <IndexedShelf site={site} kind={kind} open={open} readFile={v => void play(v)} close={() => show("")}/>}
      {panel === "manage" && <Modal label="管理目录" className="wide" close={() => show("")}>
        <div className="work-stack">
          {options.map(lib => <div key={lib.id} className="work-row">
            <button className="plain truncate flex-1" onClick={() => {
              setCategory(""); select(lib.id); clear(); setFolder(""); search(""); filterBy(""); choose(undefined); show("");
            }}>{lib.root.path} · {lib.count}</button>
            <button className="btn" onClick={async () => {
              if (!window.confirm("移除此目录的中心索引及关联记录？网盘原文件保留。")) return;
              try {
                await write("/libraries/" + lib.id, undefined, "DELETE", lib.rev);
                if (lib.id === id) { select(""); setFolder(""); clear(); choose(undefined); filterBy(""); search(""); }
                await libs.refetch();
                show("");
              } catch (err) { notify(message(err)); }
            }}>移除目录</button>
          </div>)}
          {kind === "photos" && <label className="lite-mode">
            <input type="checkbox" checked={lite} onChange={e=>conserve(e.target.checked)}/>
            <span>相册省流浏览<small className="block">每张最多读取 128 KiB 预览，不自动截取视频帧。缺图可点开原件查看。</small></span>
          </label>}
          {kind === "photos" && <button className="btn" disabled={busy || !!active} onClick={() => {
            if (!window.confirm("从当前目录逐件读取 EXIF 和视频信息？可能产生较大流量。")) return;
            show(""); void scan(undefined, true);
          }}>完整读取当前目录元数据</button>}
        </div>
      </Modal>}
      {id && panel === "folders" && <PhotoFolders id={id} lite={lite} close={() => show("")}
        choose={p => { setFolder(p); clear(); choose(undefined); filterBy(""); search(""); show(""); }}/>}
      {kind === "photos" && onlineDsmServices.length > 0 && (
        <div className="tools center-source-bar">
          <SegmentedControl
            size="sm"
            ariaLabel="相册数据源切换"
            value={synoService?.id ?? "openlist"}
            onChange={(val) => {
              if (val === "openlist") setSynoService(null);
              else {
                const hit = onlineDsmServices.find((s) => s.id === val);
                if (hit) setSynoService(hit);
              }
            }}
            options={[
              { value: "openlist", label: "OpenList 目录库", icon: Images },
              ...onlineDsmServices.map((svc) => ({
                value: svc.id,
                label: `群晖 Photos · ${svc.name}`,
                icon: HardDrive,
              })),
            ]}
          />
        </div>
      )}

      {kind === "photos" && synoService ? (
        <div className="scroll">
          <SynologyPhotosPanel
            serviceId={synoService.id}
            deviceName={synoService.name}
          />
        </div>
      ) : (
        <>
          {id && (
            <div className="tools center-tools">
              <select
                value={category ? "category:" + category : id}
                aria-label="媒体目录"
                onChange={(e) => {
                  if (e.target.value.startsWith("category:")) setCategory(e.target.value.slice(9));
                  else { setCategory(""); select(e.target.value); }
                  setFolder("");
                  clear();
                  choose(undefined);
                  filterBy("");
                  search("");
                }}
              >
                {kind === "movies" && <optgroup label="跨目录浏览">
                  <option value="category:all">全部媒体</option>
                  {Object.entries(cinema).map(([k,v]) => <option key={k} value={"category:"+k}>{v}</option>)}
                </optgroup>}
                {options.map((v) => (
                  <option value={v.id} key={v.id}>
                    {v.root.path} · {v.id === id && active && !count ? "扫描中" : v.id === id && !category ? count : v.count}
                  </option>
                ))}
              </select>
              <IconButton
                icon={RefreshCw}
                label="重新扫描"
                disabled={busy || !!active || !!category}
                onClick={() => scan()}
              />
              {kind === "photos" && <IconButton icon={FolderOpen} label="相册文件夹" onClick={() => show("folders")} />}
              {(busy || active) && <Spinner />}
              <div className="spacer" />
              {kind === "photos" && (
                <div className="photo-density-slider">
                  <MediaSlider
                    compact
                    label="相册缩略图大小"
                    min={64}
                    max={300}
                    step={4}
                    value={height}
                    onChange={(v) => change(v)}
                  />
                </div>
              )}
            </div>
          )}

          {id && (
            <div className="filters center-filters">
              {picking && selection.length ? (
                <PhotoActions
                  items={items.filter((v) => selected.has(v.id))}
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
                      {folder && <button className="btn truncate" onClick={() => setFolder("")}>{folder} ×</button>}
                      {period && (
                        <button
                          className="btn"
                          onClick={() => choose(undefined)}
                        >
                          {periodName(period)} ×
                        </button>
                      )}
                    </>
                  )}
                  {kind === "books" && (
                    <>
                      <button className="btn primary" onClick={() => show("searchBooks")}>搜书</button>
                      <button className="btn" onClick={() => show("sources")}>书源管理</button>
                    </>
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
                  {kind === "movies" && !category && items.length > 0 && (
                    <button
                      className="btn"
                      disabled={busy}
                      onClick={async () => {
                        const missing = items
                          .filter((v) => !v.posterId)
                          .flatMap(
                            (v) => v.fileIds ?? (v.fileId ? [v.fileId] : []),
                          );
                        const targets = (
                          missing.length
                            ? missing
                            : items.flatMap(
                                (v) =>
                                  v.fileIds ?? (v.fileId ? [v.fileId] : []),
                              )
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
                          notify(
                            `已在后台为 ${targets.length} 个视频补齐缺失 NFO 与海报`,
                          );
                        } catch (e) {
                          notify(message(e));
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      <Sparkles size={15} aria-hidden="true" />
                      补齐 NFO 与海报
                    </button>
                  )}
                  {kind === "movies" && !category && !personal && (
                    <button className="btn" onClick={() => show("organize")}>
                      <Settings2 size={16} aria-hidden="true" />
                      命名与刮削
                    </button>
                  )}
                </>
              )}
            </div>
          )}

          {panel === "searchBooks" && (
            <BookSearch library={id} close={() => show("")} manage={() => show("sources")} />
          )}
          {panel === "sources" && (
            <Sources library={id} close={() => show("")} />
          )}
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
              personal={category ? (options.find(lib => lib.id === film.libraryId)?.kind ?? "personal") === "personal" : personal}
              open={open}
              close={() => detail(undefined)}
            />
          )}
          {panel === "organize" && (
            <Organize site={site} library={id!} close={() => show("")} />
          )}
          {panel === "month" && (
            <Timeline
              library={id!}
              filters={filters}
              close={() => show("")}
              choose={(v) => {
                clear();
                choose(v);
                show("");
              }}
            />
          )}

          {active &&
            (() => {
              const done = Number(active.progress?.done ?? 0);
              const total = Number(active.progress?.total ?? 0);
              const pct =
                total > 0 ? Math.min(100, Math.round((done / total) * 100)) : 0;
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
                        <span className="scan-pill accent">
                          已展示 {items.length} 项
                        </span>
                      )}
                    </div>
                    {active.actions?.includes("cancel") && (
                      <button
                        className="btn"
                        disabled={cancelling}
                        onClick={() => void cancelScan()}
                      >
                        <X size={14} aria-hidden="true" />
                        取消扫描
                      </button>
                    )}
                  </div>
                  <div className="scan-track" aria-hidden="true">
                    <div
                      className={
                        "scan-fill" + (total > 0 ? "" : " indeterminate")
                      }
                      style={
                        total > 0 ? { width: `${Math.max(4, pct)}%` } : undefined
                      }
                    />
                  </div>
                </div>
              );
            })()}

          <div
            className="scroll"
            key={id + category + filter + query + folder + (period?.start || "")}
          >
            {libs.error || (feed.error && !items.length) ? (
              <Empty
                error={libs.error || feed.error}
                retry={() => (id ? feed.refetch() : libs.refetch())}
              />
            ) : libs.isLoading ||
              feed.isLoading ||
              (!items.length && (busy || active)) ? (
              <div className="empty">
                <Spinner />
                {(busy || active) &&
                  (active ? scanPhaseLabel(active, kind) : "正在启动扫描…")}
              </div>
            ) : !id ? (
              <CenterEmptyCard
                icon={CenterIcon}
                accent={kind}
                title={`开始构建你的${title}`}
                description={meta.emptyDesc}
                actions={
                  <>
                  <button
                    className="btn primary"
                    disabled={busy}
                    onClick={() => add(true)}
                  >
                    <Plus size={16} aria-hidden="true" />
                    添加第一个目录
                  </button>
                  {kind === "books" && (
                    <>
                      <button type="button" className="btn" onClick={() => show("searchBooks")}>搜书</button>
                      <button type="button" className="btn" onClick={() => show("sources")}>书源管理</button>
                    </>
                  )}
                  </>
                }
              />
            ) : !items.length && !(kind === "books" && filter) ? (
              <Empty icon={CenterIcon}>
                {recent?.state === "failed"
                  ? "扫描失败，请在传输任务中查看详情或重试"
                  : recent?.state === "cancelled"
                    ? "扫描已取消，可随时重新扫描"
                    : recent?.state === "waiting"
                      ? "正在等待站点连接，可继续添加其他目录"
                      : "此目录暂时没有匹配的内容"}
              </Empty>
            ) : (
              <>
                {kind === "photos" ? (
                  <PhotoCenterView
                    libraryId={id}
                    lite={lite}
                    items={items}
                    filters={filters}
                    target={height}
                    zoom={change}
                    selection={selection}
                    period={period}
                    choosePeriod={v => { clear(); choose(v); }}
                    toggleGroup={toggleGroup}
                    click={(pictures, index) =>
                      picking
                        ? toggle(items[index].id)
                        : open(pictures, index)
                    }
                    toggle={toggle}
                    more={
                      feed.hasNextPage &&
                      !feed.isFetching &&
                      !feed.isFetchNextPageError
                    }
                    next={() => void feed.fetchNextPage()}
                  />
                ) : kind === "movies" ? (
                  <CinemaCenterView
                    items={items}
                    libraryKind={category || currentLib?.kind}
                    searching={Boolean(query || filter)}
                    play={(v) => void play(v)}
                    detail={(v) => detail(v)}
                    more={
                      feed.hasNextPage &&
                      !feed.isFetching &&
                      !feed.isFetchNextPageError
                    }
                    next={() => void feed.fetchNextPage()}
                  />
                ) : kind === "music" ? (
                  <MusicCenterView
                    libraryId={id} query={query}
                    items={items}
                    player={player}
                    onPlayTrack={(v) => void play(v)}
                    onAddToPlaylist={(trackId) => {
                      setTrack(trackId);
                      show("lists");
                    }}
                    more={
                      feed.hasNextPage &&
                      !feed.isFetching &&
                      !feed.isFetchNextPageError
                    }
                    next={() => void feed.fetchNextPage()}
                  />
                ) : (
                  <BooksCenterView
                    category={filter || "all"} setCategory={c => filterBy(c === "all" ? "" : c)}
                    items={items}
                    openBook={(v) => void play(v)}
                    more={
                      feed.hasNextPage &&
                      !feed.isFetching &&
                      !feed.isFetchNextPageError
                    }
                    next={() => void feed.fetchNextPage()}
                  />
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
                value={rootPath}
                onChange={e => setRootPath(e.target.value)}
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
            <button type="button" className="btn" onClick={() => browse(true)}><FolderOpen size={16}/>浏览云端目录</button>
            <p>包含子目录，不会改动源文件。{kind === "photos" ? "默认只建立文件索引，按需加载预览。" : ""}</p>
            <footer>
              <button className="btn primary" disabled={busy}>
                添加并扫描
              </button>
            </footer>
          </form>
        </Modal>
      )}
      {browsing && <PickDirectory site={site} close={() => browse(false)} choose={p => { setRootPath(p); browse(false); }}/>}
      {book && <Reader book={book} close={() => read(undefined)} />}
    </div>
  );
}