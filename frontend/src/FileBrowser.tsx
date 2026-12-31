import { CloudDialog, hasCloudFiles } from "./CloudFiles";
import { Shares } from "./Shares";
import { CapacityDialog, RemoteResults, Scope } from "./Discovery";
import {
  useState,
  useRef,
  useEffect,
  useLayoutEffect,
  useMemo,
  type MouseEvent,
  type PointerEvent,
  type KeyboardEvent,
} from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useVirtualizer } from "@tanstack/react-virtual";
import {
  ArrowDownWideNarrow,
  ArrowUpNarrowWide,
  CloudUpload,
  Share2,
  FolderPlus,
  FolderDown,
  Check,
  Star,
  FolderOpen,
  HardDrive,
  Download,
  Info as InfoIcon,
  Trash2,
  Copy,
  FolderInput,
  PenLine,
  Ellipsis,
  LayoutGrid,
  List,
  CheckSquare,
  ClipboardPaste,
  RefreshCw,
  FileSearch,
  X,
  Folder,
} from "lucide-react";
import {
  get,
  url,
  write,
  waitJob,
  cache,
  type Page,
  type Site,
  type Entry,
  type Job,
  download,
  content,
  upload,
  Failure,
  message,
} from "./api";
import {
  IconButton,
  Action,
  Menu,
  Modal,
  Spinner,
  Empty,
  validName,
  join,
  parent,
  bytes,
  date,
  usePreference,
} from "./ui";
import { Info, Thumb } from "./Media";
import type { Open } from "./main";
type Sort = "name" | "modified" | "size";
type Tool = "cloud" | "rename" | "delete" | "create" | "info" | "sort" | "selection";
type Overlay = { tool: Tool; items: Entry[]; x: number; y: number };
export type Place = {
  path: string;
  view: string;
  search: string;
  scope?: "index" | "remote";
  scroll: number;
  focus?: string;
};
export type Clipboard = { items: Entry[]; action: "copy" | "move" };
type Props = {
  policy: Site;
  site: string;
  place: Place;
  navigate: (p: Partial<Place>) => void;
  open: Open;
  notify: (s: string) => void;
  clipboard: Clipboard | null;
  clip: (v: Clipboard | null) => void;
  uploading: boolean;
  progress: (v?: { name: string; n: number; abort: AbortController }) => void;
};
const sortNames = { name: "名称", modified: "修改时间", size: "大小" };
function point(e: MouseEvent | KeyboardEvent) {
  const r = e.currentTarget.getBoundingClientRect();
  return { x: r.left, y: r.bottom };
}
export function FileBrowser(props: Props) {
  if (props.place.search && props.place.scope === "remote")
    return <RemoteResults {...props} />;
  return <IndexedBrowser {...props} />;
}

function IndexedBrowser({
  site,
  policy,
  place,
  navigate,
  open,
  notify,
  clipboard,
  clip,
  progress,
  uploading,
}: Props) {
  const [share, manage] = useState<Entry | true>();
  const roots = policy.readOnlyPaths?.split("\n").filter(Boolean) ?? [];
  const locked = (p: string, tree = false) => roots.some(root =>
    root === "/" || root === p || p.startsWith(root + "/") || (tree && root.startsWith(p + "/")));
  const readOnly = locked(place.path);
  const [capacity, showCapacity] = useState(false);
  const { path, view, search } = place,
    starred = view === "favorites",
    plain = !search && !starred;
  const [sort, setSort] = usePreference<Sort>("drive.sort", "name"),
    [asc, direction] = usePreference("drive.asc", true);
  const [groupMedia, groupArt] = usePreference("drive.groupMedia", true);
  const [preferred, resize] = usePreference<number | null>("drive.size", null),
    [grid, setGrid] = usePreference("drive.grid", true);
  const [ids, select] = useState<string[]>([]),
    [choosing, multi] = useState(false);
  const [overlay, show] = useState<Overlay | null>(null),
    [error, warn] = useState(""),
    [busy, lock] = useState(false),
    [drag, dragging] = useState(false);
  const [width, measure] = useState(0);
  const input = useRef<HTMLInputElement>(null),
    scroller = useRef<HTMLDivElement>(null),
    anchor = useRef(-1);
  const pointer = useRef<{
    x: number;
    y: number;
    timer: number;
    fired: boolean;
  } | null>(null);
  const queryKey = [
    starred ? "favorites" : "files",
    site,
    path,
    search,
    sort,
    asc,
    groupMedia,
  ];
  const query = useInfiniteQuery({
    queryKey,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) => {
      const args = { siteId: site, limit: 120, cursor: pageParam || undefined };
      return get<Page<Entry>>(
        starred
          ? url("/favorites", args)
          : search
            ? url("/search", { ...args, path, q: search })
            : url("/files", {
                ...args,
                path,
                sort,
                order: asc ? "asc" : "desc",
                foldersFirst: "true",
                groupMedia: String(groupMedia),
              }),
        signal,
      );
    },
    getNextPageParam: (p) => p.next ?? undefined,
  });
  const dirStatus = useQuery({
    queryKey: ["dir-status", site, path],
    enabled: plain && !query.isPending && !query.error,
    queryFn: ({ signal }) =>
      get<{ complete?: boolean }>(url("/index/status", { siteId: site, path }), signal),
    refetchInterval: (q) => (q.state.data?.complete === false ? 1500 : false),
  });
  const wasIncomplete = useRef(false);
  useEffect(() => {
    const incomplete = dirStatus.data?.complete === false;
    if (incomplete) {
      wasIncomplete.current = true;
      void cache.invalidateQueries({ queryKey: ["files", site, path] });
    } else if (wasIncomplete.current) {
      wasIncomplete.current = false;
      void cache.invalidateQueries({ queryKey: ["files", site, path] });
    }
  }, [dirStatus.data?.complete, site, path]);
  const files = useMemo(() => {
    const all = query.data?.pages.flatMap((v) => v.items) ?? [];
    if (!plain)
      all.sort(
        (a, b) =>
          Number(b.kind === "folder") - Number(a.kind === "folder") ||
          (asc ? 1 : -1) *
            (sort === "size"
              ? Number(a.size) - Number(b.size)
              : (sort === "name" ? a.name : (a.modifiedAt ?? "")).localeCompare(
                  sort === "name" ? b.name : (b.modifiedAt ?? ""),
                  "zh-CN",
                  { numeric: true },
                )),
      );
    return all;
  }, [query.data, plain, asc, sort]);
  const selected = new Set(ids),
    chosen = files.filter((f) => selected.has(f.id));
  const folders = files.filter((f) => f.kind === "folder").length;
  const size = preferred ?? (width < 540 ? 106 : 142);
  const gap = width < 540 ? 12 : 20,
    cols = grid ? Math.max(1, Math.floor((width + gap) / (size + gap))) : 1;
  const tile = (width - (cols - 1) * gap) / cols;
  type Row = { label?: string; start: number; count: number; height: number };
  const rows: Row[] = [];
  function group(label: string, first: number, count: number, folder: boolean) {
    if (!count) return;
    rows.push({ label, start: first, count, height: 44 });
    for (let n = 0; n < count; n += cols)
      rows.push({
        start: first + n,
        count: Math.min(cols, count - n),
        height: grid
          ? Math.round(tile * (folder ? 0.61 : 0.74)) + (folder ? 48 : 70)
          : 62,
      });
  }
  group("文件夹", 0, folders, true);
  group("文件", folders, files.length - folders, false);
  const virtual = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scroller.current,
    estimateSize: (i) => rows[i].height,
    overscan: 3,
  });
  const last = virtual.getVirtualItems().at(-1)?.index ?? -1;
  useLayoutEffect(() => {
    const el = scroller.current!;
    const observer = new ResizeObserver(() => measure(el.clientWidth));
    observer.observe(el);
    measure(el.clientWidth);
    return () => observer.disconnect();
  }, []);
  useLayoutEffect(() => {
    virtual.measure();
  }, [virtual, grid, width, folders, files.length, size]);
  const restored = useRef(false);
  useLayoutEffect(() => {
    if (!width || !files.length || restored.current) return;
    restored.current = true;
    const el = scroller.current!;
    el.scrollTop = place.scroll;
    requestAnimationFrame(() => {
      if (place.focus)
        el.querySelector<HTMLElement>('[data-id="' + place.focus + '"]')?.focus(
          { preventScroll: true },
        );
    });
  }, [width, files.length, place]);
  useEffect(() => {
    if (
      last >= rows.length - 3 &&
      query.hasNextPage &&
      !query.isFetching &&
      !query.error
    )
      void query.fetchNextPage();
  }, [last, rows.length, query]);
  useEffect(() => {
    if (query.error instanceof Failure && query.error.status === 410)
      void cache.resetQueries({ queryKey, exact: true });
  }, [query.error]);
  useEffect(() => () => clearTimeout(pointer.current?.timer), []);
  const reset = () => {
    select([]);
    multi(false);
    anchor.current = -1;
  };
  function close() {
    show(null);
    warn("");
  }
  function menu(f: Entry, xy: { x: number; y: number }) {
    const items = selected.has(f.id) ? chosen : [f];
    select(items.map((i) => i.id));
    show({ tool: "selection", items, ...xy });
  }
  function touch(e: PointerEvent, f: Entry) {
    clearTimeout(pointer.current?.timer);
    pointer.current = null;
    if (e.pointerType === "mouse" || !e.isPrimary) return;
    const x = e.clientX,
      y = e.clientY;
    const timer = window.setTimeout(() => {
      if (pointer.current) {
        pointer.current.fired = true;
        menu(f, { x, y });
      }
    }, 480);
    pointer.current = { x, y, timer, fired: false };
  }
  function choose(f: Entry, i: number, range = false) {
    if (range && anchor.current >= 0)
      select(
        files
          .slice(Math.min(i, anchor.current), Math.max(i, anchor.current) + 1)
          .map((f) => f.id),
      );
    else {
      anchor.current = i;
      select((prev) =>
        prev.includes(f.id) ? prev.filter((v) => v !== f.id) : [...prev, f.id],
      );
    }
  }
  function enter(f: Entry) {
    place.focus = f.id;
    if (f.kind === "folder") {
      navigate({ view: "files", path: f.path, search: "" });
      return;
    }
    const preview = files.filter((v) => v.kind === f.kind);
    open(
      preview,
      preview.findIndex((v) => v.id === f.id),
    );
  }
  function keyboard(e: KeyboardEvent, f: Entry, i: number) {
    if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
      e.preventDefault();
      menu(f, point(e));
      return;
    }
    if (e.key === " ") {
      e.preventDefault();
      choose(f, i, e.shiftKey);
      return;
    }
    if (e.key === "F2") {
      e.preventDefault();
      show({ tool: "rename", items: [f], ...point(e) });
      return;
    }
    const delta = (
      {
        ArrowLeft: -1,
        ArrowRight: 1,
        ArrowDown: cols,
        ArrowUp: -cols,
      } as Record<string, number>
    )[e.key];
    if (!delta) return;
    e.preventDefault();
    const dest = i + delta;
    if (!files[dest]) return;
    const n = rows.findIndex(
      (r) => !r.label && dest >= r.start && dest < r.start + r.count,
    );
    virtual.scrollToIndex(n, { align: "auto" });
    requestAnimationFrame(() =>
      scroller.current
        ?.querySelector<HTMLElement>('[data-id="' + files[dest].id + '"]')
        ?.focus(),
    );
  }
  async function refresh() {
    try {
      if (plain)
        await get(
          url("/files", { path, siteId: site, limit: 1 }),
          undefined,
          true,
        );
      await cache.resetQueries({ queryKey, exact: true });
    } catch (e) {
      notify(message(e));
    }
  }
  function invalidate() {
    for (const k of ["files", "favorites", "jobs"])
      void cache.invalidateQueries({ queryKey: [k] });
  }
  async function run(fn: () => Promise<unknown>, done: string) {
    if (busy) return;
    lock(true);
    warn("");
    try {
      await fn();
      close();
      reset();
      invalidate();
      if (done) notify(done);
    } catch (e) {
      if (overlay) warn(message(e));
      else notify(message(e));
      invalidate();
    } finally {
      lock(false);
    }
  }
  async function operation(action: string, items: Entry[], name?: string) {
    const job = await write<Job>("/files/operations", {
      action,
      items: items.map((f) => ({
        source: { id: f.id, rev: f.rev },
        destination:
          action === "delete"
            ? undefined
            : {
                siteId: site,
                path: join(
                  action === "rename" ? parent(f.path) : path,
                  name ?? f.name,
                ),
              },
      })),
      collision: "fail",
      confirmPermanent: action === "delete",
    });
    return waitJob(job);
  }
  async function put(all: File[]) {
    if (!all.length || !plain || uploading || readOnly) return;
    const abort = new AbortController();
    try {
      for (const file of all) {
        if (!validName(file.name)) throw Error("文件名无效");
        const update = (n: number) => progress({ name: file.name, n, abort });
        update(0);
        await upload(site, join(path, file.name), file, update, abort.signal);
      }
      notify("已上传 " + all.length + " 个文件");
    } catch (e) {
      notify(abort.signal.aborted ? "上传已取消" : message(e));
    } finally {
      progress();
      invalidate();
    }
  }
  function cell(f: Entry, i: number) {
    const active = selected.has(f.id);
    return (
      <div
        className={
          "cell " +
          (f.kind === "folder" ? "folder " : "") +
          (active ? "chosen" : "")
        }
        key={f.id}
        onContextMenu={(e) => {
          e.preventDefault();
          clearTimeout(pointer.current?.timer);
          menu(f, { x: e.clientX, y: e.clientY });
        }}
        onPointerDown={(e) => touch(e, f)}
        onPointerMove={(e) => {
          const p = pointer.current;
          if (p && Math.hypot(p.x - e.clientX, p.y - e.clientY) > 9)
            clearTimeout(p.timer);
        }}
        onPointerUp={() => clearTimeout(pointer.current?.timer)}
        onPointerCancel={() => clearTimeout(pointer.current?.timer)}
      >
        <button
          className="entry"
          data-id={f.id}
          aria-label={f.name}
          aria-pressed={active}
          title={f.name}
          onKeyDown={(e) => keyboard(e, f, i)}
          onClick={(e) => {
            if (pointer.current?.fired) {
              pointer.current = null;
              return;
            }
            if (choosing || e.ctrlKey || e.metaKey || e.shiftKey)
              choose(f, i, e.shiftKey);
            else {
              reset();
              enter(f);
            }
          }}
        >
          <div className="visual">
            <Thumb file={f} edge={tile > 290 ? 1024 : 512} />
          </div>
          <div className="caption">
            <span className="filename truncate">
              {f.favorite && <Star size={13} fill="currentColor" />}
              {f.name}
            </span>
            {(!grid || f.kind !== "folder") && (
              <div className="meta">{bytes(f.size)}</div>
            )}
          </div>
          {!grid && <time>{date(f.modifiedAt)}</time>}
        </button>
        <button
          className="select-box"
          aria-label={(active ? "取消选择 " : "选择 ") + f.name}
          onClick={(e) => choose(f, i, e.shiftKey)}
        >
          {active && <Check size={14} strokeWidth={3} />}
        </button>
        <IconButton
          className="dots"
          icon={Ellipsis}
          label={"更多操作 " + f.name}
          onClick={(e) => menu(f, point(e))}
        />
      </div>
    );
  }
  const title = search
    ? "搜索结果 · " + search
    : starred
      ? "我的收藏"
      : path === "/"
        ? "全部文件"
        : path.split("/").pop();
  const first = overlay?.items[0];
  const protectedSelection = overlay?.items.some(f => locked(f.path, true));
  const confirm =
    overlay?.tool === "create"
      ? "新建文件夹"
      : overlay?.tool === "rename"
        ? "重命名"
        : overlay?.tool === "delete"
          ? "永久删除"
          : "";
  const zoom = (
    <input
      type="range"
      aria-label="缩略图大小"
      min="106"
      max="324"
      step="2"
      value={size}
      onChange={(e) => resize(Number(e.target.value))}
    />
  );
  return (
    <div
      className={"browser " + (drag ? "drop" : "")}
      onKeyDown={(e) => {
        if (overlay) return;
        if (e.key === "Escape") reset();
        if ((e.ctrlKey || e.metaKey) && e.key === "a") {
          e.preventDefault();
          select(files.map((f) => f.id));
        }
      }}
      onDragOver={(e) => {
        e.preventDefault();
        if (plain && !readOnly) dragging(true);
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node)) dragging(false);
      }}
      onDrop={(e) => {
        e.preventDefault();
        dragging(false);
        void put(Array.from(e.dataTransfer.files));
      }}
    >
      {share && <Shares site={site} file={share === true ? undefined : share} close={() => manage(undefined)} />}
      {capacity && <CapacityDialog site={site} path={path} close={() => showCapacity(false)} />}
      <section className="page-title">
        <h1 className="truncate">{readOnly ? "只读 · " : ""}{title}</h1>
        <div className="flex items-center gap-2">
          {search && policy.kind !== "webdav" && <Scope place={place} navigate={navigate} />}
          {plain && (
            <>
              <IconButton icon={HardDrive} label="查看挂载容量" onClick={() => showCapacity(true)} />
              <input
                type="file"
                hidden
                multiple
                ref={input}
                onChange={(e) => {
                  void put(Array.from(e.target.files ?? []));
                  e.target.value = "";
                }}
              />
              <button
                className="btn create"
                disabled={readOnly}
                title="新建文件夹"
                aria-label="新建文件夹"
                onClick={(e) =>
                  show({ tool: "create", items: [], ...point(e) })
                }
              >
                <FolderPlus size={18} />
                <span>新建文件夹</span>
              </button>
              <button
                className="btn primary"
                disabled={uploading || readOnly}
                onClick={() => input.current?.click()}
              >
                <CloudUpload size={18} />
                上传
              </button>
            </>
          )}
        </div>
      </section>
      <section className="tools">
        {chosen.length || choosing ? (
          <>
            <button className="plain" onClick={reset}>
              <X size={16} />
              已选 {chosen.length} 项
            </button>
            <button
              className="plain"
              onClick={() => select(files.map((v) => v.id))}
            >
              {query.hasNextPage ? "选本批" : "全选"}
            </button>
            <button
              className="plain"
              disabled={!chosen.length}
              onClick={(e) =>
                show({ tool: "selection", items: chosen, ...point(e) })
              }
            >
              操作
              <Ellipsis size={16} />
            </button>
          </>
        ) : clipboard && plain ? (
          <>
            <button
              className="plain accent"
              disabled={
                busy || readOnly ||
                clipboard.items.some(
                  (f) =>
                    f.kind === "folder" &&
                    (path === f.path || path.startsWith(f.path + "/")),
                )
              }
              onClick={() =>
                run(async () => {
                  await operation(clipboard.action, clipboard.items);
                  clip(null);
                }, "操作已完成")
              }
            >
              <ClipboardPaste size={16} />
              {clipboard.action === "copy" ? "复制" : "移动"}到这里 (
              {clipboard.items.length})
            </button>
            <IconButton icon={X} label="取消粘贴" onClick={() => clip(null)} />
          </>
        ) : (
          <>
            <button
              className="plain"
              onClick={(e) => show({ tool: "sort", items: [], ...point(e) })}
            >
              {asc ? (
                <ArrowUpNarrowWide size={17} />
              ) : (
                <ArrowDownWideNarrow size={17} />
              )}
              {sortNames[sort]}
              <span className="order">{asc ? "升序" : "降序"}</span>
            </button>
            <IconButton label="刷新" icon={RefreshCw} onClick={refresh} />
            <IconButton
              label="多选"
              icon={CheckSquare}
              onClick={() => multi(true)}
            />
          </>
        )}
        <div className="spacer" />
        {grid && (
          <label className="density">
            <LayoutGrid size={13} />
            {zoom}
            <LayoutGrid size={19} />
          </label>
        )}
        <div className="switch">
          <IconButton
            label="网格视图"
            icon={LayoutGrid}
            aria-pressed={grid}
            onClick={() => setGrid(true)}
          />
          <IconButton
            label="列表视图"
            icon={List}
            aria-pressed={!grid}
            onClick={() => setGrid(false)}
          />
        </div>
      </section>
      {plain && dirStatus.data?.complete === false && (
        <div className="scan-banner compact" role="status" aria-live="polite">
          <div className="scan-banner-head">
            <div className="scan-banner-meta">
              <Spinner />
              <span>大目录后台加载中，已显示 {files.length} 项…</span>
            </div>
          </div>
        </div>
      )}
      <div
        className={
          "scroll " +
          (grid ? "grid-mode" : "list-mode") +
          (choosing ? " picking" : "")
        }
        ref={scroller}
        onScroll={(e) => {
          place.scroll = e.currentTarget.scrollTop;
        }}
        onClick={(e) => {
          if (e.target === e.currentTarget) reset();
        }}
      >
        {query.isPending ? (
          <div className="empty">
            <Spinner />
          </div>
        ) : !files.length && !query.error ? (
          <Empty icon={search ? FileSearch : starred ? Star : Folder}>
            <strong>
              {search ? "没有匹配的文件" : starred ? "尚无收藏" : "文件夹为空"}
            </strong>
            <p>
              {search
                ? "搜索范围为当前目录下已索引的项目"
                : starred
                  ? "在文件菜单中选择“添加收藏”"
                  : "上传文件或新建文件夹"}
            </p>
          </Empty>
        ) : null}
        <div style={{ height: virtual.getTotalSize(), position: "relative" }}>
          {virtual.getVirtualItems().map((r) => {
            const row = rows[r.index];
            return (
              <div
                key={r.key}
                className="file-row"
                style={{
                  transform: "translateY(" + r.start + "px)",
                  height: r.size,
                  gridTemplateColumns: `repeat(${cols},minmax(0,1fr))`,
                  gap,
                }}
              >
                {row.label ? (
                  <h2>
                    {row.label}
                    <small>
                      {row.count}
                      {query.hasNextPage &&
                      row.start + row.count === files.length
                        ? "+"
                        : ""}
                    </small>
                  </h2>
                ) : (
                  files
                    .slice(row.start, row.start + row.count)
                    .map((f, i) => cell(f, row.start + i))
                )}
              </div>
            );
          })}
        </div>
        {query.isFetchingNextPage && <Spinner />}
        {query.error && <Empty error={query.error} retry={refresh} />}
      </div>
      {drag && (
        <div className="drop-target">
          <CloudUpload size={36} />
          松开以上传到当前文件夹
        </div>
      )}
      {overlay?.tool === "sort" && (
        <Menu label="排序与显示" {...overlay} close={close}>
          {policy.kind === "remote" && <Action icon={Share2} onClick={() => {close(); manage(true);}}>我的分享</Action>}
          {(Object.keys(sortNames) as Sort[]).map((k) => (
            <Action
              key={k}
              icon={sort === k ? Check : List}
              onClick={() => {
                setSort(k);
                if (k === sort) direction(!asc);
                close();
              }}
            >
              {sortNames[k]}
            </Action>
          ))}
          <hr />
          <Action
            icon={asc ? ArrowDownWideNarrow : ArrowUpNarrowWide}
            onClick={() => {
              direction(!asc);
              close();
            }}
          >
            切换为{asc ? "降序" : "升序"}
          </Action>
          {plain && (
            <Action
              icon={groupMedia ? List : Check}
              onClick={() => {
                groupArt(!groupMedia);
                close();
              }}
            >
              {groupMedia ? "显示 NFO 和海报文件" : "合并 NFO 和海报文件"}
            </Action>
          )}
          {grid && <label className="zoom-control">缩略图大小{zoom}</label>}
        </Menu>
      )}
      {overlay?.tool === "selection" && first && (
        <Menu
          {...overlay}
          label={
            overlay.items.length === 1
              ? first.name
              : `已选 ${overlay.items.length} 项`
          }
          close={close}
        >
          {overlay.items.length === 1 && (
            <>
              <Action
                icon={FolderOpen}
                onClick={() => {
                  close();
                  reset();
                  enter(first);
                }}
              >
                {first.kind === "folder" ? "打开文件夹" : "打开"}
              </Action>
              <Action
                icon={Star}
                onClick={() =>
                  run(
                    () =>
                      write(
                        "/favorites/" + first.id,
                        undefined,
                        first.favorite ? "DELETE" : "PUT",
                      ),
                    first.favorite ? "已取消收藏" : "已添加到收藏",
                  )
                }
              >
                {first.favorite ? "取消收藏" : "添加收藏"}
              </Action>
              {hasCloudFiles() && (
                <Action icon={HardDrive} onClick={() => show({ ...overlay, tool: "cloud" })}>
                  Windows 按需文件
                </Action>
              )}
              {first.kind === "folder" ? (
                <Action
                  icon={FolderDown}
                  onClick={() =>
                    run(async () => {
                      const job = await write<Job>("/folder-downloads", {
                        fileId: first.id, rev: first.rev,
                      });
                      notify("已加入下载任务 · " + (job.folder ?? first.name));
                    }, "")
                  }
                >
                  下载文件夹
                </Action>
              ) : (
                <Action
                  icon={Download}
                  onClick={() =>
                    run(() => download(content(first.id), first.name), "")
                  }
                >
                  下载
                </Action>
              )}
              {policy.kind === "remote" && !protectedSelection &&
                <Action icon={Share2} onClick={() => {close(); manage(first);}}>分享链接</Action>}
              {!protectedSelection && <Action
                icon={PenLine}
                onClick={() => show({ ...overlay, tool: "rename" })}
              >
                重命名
              </Action>}
            </>
          )}
          <hr />
          {(["copy", "move"] as const).filter(action => !protectedSelection || action === "copy").map((action) => (
            <Action
              key={action}
              icon={action === "copy" ? Copy : FolderInput}
              onClick={() => {
                clip({ action, items: overlay.items });
                close();
                reset();
                if (!plain) navigate({});
                notify("打开目标文件夹后，点击工具栏确认");
              }}
            >
              {action === "copy" ? "复制到…" : "移动到…"}
            </Action>
          ))}
          {overlay.items.length === 1 && (
            <Action
              icon={InfoIcon}
              onClick={() => show({ ...overlay, tool: "info" })}
            >
              详细信息
            </Action>
          )}
          <hr />
          {protectedSelection ? <small>只读保护已生效</small> : <Action
            icon={Trash2}
            danger
            onClick={() => show({ ...overlay, tool: "delete" })}
          >
            永久删除…
          </Action>}
          {error && <p role="alert">{error}</p>}
        </Menu>
      )}
      {overlay?.tool === "cloud" && first && <CloudDialog site={site} file={first} close={close} />}
      {overlay?.tool === "info" && <Info file={first!} close={close} />}
      {overlay && confirm && (
        <Modal label={confirm} close={close}>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              const name = String(
                new FormData(e.currentTarget).get("name") ?? "",
              ).trim();
              if (overlay.tool !== "delete" && !validName(name)) {
                warn("请输入有效名称");
                return;
              }
              void run(
                () =>
                  overlay.tool === "create"
                    ? write("/directories", {
                        siteId: site,
                        path: join(path, name),
                      })
                    : operation(
                        overlay.tool,
                        overlay.items,
                        overlay.tool === "rename" ? name : undefined,
                      ),
                "操作已完成",
              );
            }}
          >
            {overlay.tool === "delete" ? (
              <p>
                确定永久删除
                {overlay.items.length === 1
                  ? "“" + first!.name + "”"
                  : overlay.items.length + " 个项目"}
                {overlay.items.some((f) => f.kind === "folder")
                  ? "及其全部内容"
                  : ""}
                ？此操作无法撤销。
              </p>
            ) : (
              <input
                autoFocus
                name="name"
                aria-label="名称"
                defaultValue={first?.name}
                onFocus={(e) => e.target.select()}
                placeholder="文件夹名称"
                required
              />
            )}
            {error && <p role="alert">{error}</p>}
            <footer>
              <button type="button" className="btn" onClick={close}>
                取消
              </button>
              <button
                disabled={busy}
                className={
                  "btn " +
                  (overlay.tool === "delete" ? "destructive" : "primary")
                }
              >
                {busy ? <Spinner /> : confirm}
              </button>
            </footer>
          </form>
        </Modal>
      )}
    </div>
  );
}
