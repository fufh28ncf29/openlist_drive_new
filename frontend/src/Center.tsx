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
import { Fragment, useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import {
  BookOpen,
  ChevronLeft,
  ChevronRight,
  Film,
  Music,
  Plus,
  RefreshCw,
} from "lucide-react";
import {
  cache,
  get,
  write,
  waitJob,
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
function Reader({ book, close }: { book: Item; close: () => void }) {
  const [i, select] = useState(0);
  const path = "/books/" + book.id + "/chapters";
  const chapters = useInfiniteQuery({
    queryKey: ["chapters", book.id],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      get<Page<{ id: string; title: string }>>(
        url(path, { limit: 100, cursor: pageParam || undefined }),
        signal,
      ),
    getNextPageParam: (p) => p.next || undefined,
  });
  const all = chapters.data?.pages.flatMap((p) => p.items) ?? [],
    chapter = all[i];
  const text = useQuery({
    queryKey: ["chapter", book.id, chapter?.id],
    enabled: !!chapter,
    queryFn: ({ signal }) =>
      get<{ text: string }>(path + "/" + chapter.id, signal),
  });
  return (
    <Modal className="book-modal" label={book.title || "阅读"} close={close}>
      {chapters.error || text.error ? (
        <Empty error={chapters.error || text.error} />
      ) : !chapter ? (
        chapters.isLoading ? (
          <Spinner />
        ) : (
          <Empty>暂无可读章节</Empty>
        )
      ) : (
        <>
          <div className="chapters">
            <IconButton
              label="上一章"
              icon={ChevronLeft}
              disabled={!i}
              onClick={() => select(i - 1)}
            />
            <select
              aria-label="章节"
              value={i}
              onChange={(e) => select(Number(e.target.value))}
            >
              {all.map((v, n) => (
                <option key={v.id} value={n}>
                  {v.title}
                </option>
              ))}
            </select>
            <IconButton
              label="下一章"
              icon={ChevronRight}
              disabled={
                chapters.isFetching || (!all[i + 1] && !chapters.hasNextPage)
              }
              onClick={async () => {
                if (
                  !all[i + 1] &&
                  !(await chapters.fetchNextPage()).data?.pages.at(-1)?.items
                    .length
                )
                  return;
                select(i + 1);
              }}
            />
          </div>
          <article key={chapter.id} className="reader">
            {text.data?.text ?? <Spinner />}
          </article>
        </>
      )}
    </Modal>
  );
}
export function Center({
  site,
  kind,
  title,
  open,
  notify,
}: {
  site: string;
  kind: Kind;
  title: string;
  open: Open;
  notify: (s: string) => void;
}) {
  const [chosen, select] = useState(""),
    [adding, add] = useState(false),
    [busy, setBusy] = useState(false),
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
  const items = feed.data?.pages.flatMap((p) => p.items) ?? [];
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
        add(false);
        select(target);
        await libs.refetch();
      }
      await waitJob(
        await write<Job>("/libraries/" + target + "/scans", {
          mode: "incremental",
          refreshMetadata: false,
        }),
      );
      notify("扫描完成");
    } catch (e) {
      notify(message(e));
    } finally {
      setBusy(false);
      void cache.invalidateQueries({ queryKey: ["libraries"] });
      void cache.invalidateQueries({ queryKey: ["center"] });
    }
  }
  const days =
    kind === "photos"
      ? items.map((v) =>
          v.takenAt
            ? new Date(v.takenAt).toLocaleDateString("zh-CN", {
                year: "numeric",
                month: "long",
                day: "numeric",
              })
            : "未标记日期",
        )
      : [];
  const pictures: Picture[] = items.map((v) => ({
    id: v.fileId!,
    kind: v.kind === "video" ? "video" : "photo",
    rev: v.rev,
    name: v.takenAt ? new Date(v.takenAt).toLocaleString() : "照片",
    motionFileId: v.motionFileId,
  }));
  async function play(v: Item) {
    if (
      kind === "books" &&
      ["epub", "md", "txt", "online"].includes(v.format?.toLowerCase() ?? "")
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
  const Cover = kind === "music" ? Music : kind === "books" ? BookOpen : Film;
  return (
    <div className="browser center">
      <section className="page-title">
        <h1>{title}</h1>
        <button
          className="btn primary"
          disabled={busy}
          onClick={() => add(true)}
        >
          <Plus size={17} />
          添加目录
        </button>
      </section>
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
            disabled={busy}
            onClick={() => scan()}
          />
          {busy && <Spinner />}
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
      <div className="scroll" key={id + filter + query + (period?.start || "")}>
        {libs.error || feed.error ? (
          <Empty
            error={libs.error || feed.error}
            retry={() => (id ? feed.refetch() : libs.refetch())}
          />
        ) : libs.isLoading || feed.isLoading || (!items.length && busy) ? (
          <div className="empty">
            <Spinner />
            {busy && "正在扫描"}
          </div>
        ) : !id ? (
          <Empty>添加一个目录，开始整理{title}。</Empty>
        ) : !items.length ? (
          <Empty>此目录暂时没有匹配的内容</Empty>
        ) : (
          <>
            <div className={"collection " + kind}>
              {items.map((v, i) => {
                if (kind === "photos") {
                  const ratio =
                    v.width && v.height
                      ? Math.min(2, Math.max(0.55, v.width / v.height))
                      : 1;
                  return (
                    <Fragment key={v.id}>
                      {days[i] !== days[i - 1] && (
                        <h2 className="photo-date">{days[i]}</h2>
                      )}
                      <button
                        aria-label={pictures[i].name}
                        style={{
                          aspectRatio: ratio,
                          maxHeight: height * 1.35,
                          flexGrow: ratio,
                          flexBasis: height * ratio,
                          maxWidth: "100%",
                        }}
                        aria-pressed={selection.includes(v.id)}
                        onContextMenu={(e) => {
                          e.preventDefault();
                          if (!selection.includes(v.id)) toggle(v.id);
                        }}
                        onClick={() =>
                          picking ? toggle(v.id) : open(pictures, i)
                        }
                      >
                        <LibraryThumb file={pictures[i]} />
                        <PhotoMark v={v} active={selection.includes(v.id)} />
                      </button>
                    </Fragment>
                  );
                }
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
            {feed.hasNextPage && (
              <button
                className="btn mx-auto my-4"
                disabled={feed.isFetching}
                onClick={() => feed.fetchNextPage()}
              >
                加载更多
              </button>
            )}
          </>
        )}
      </div>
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
