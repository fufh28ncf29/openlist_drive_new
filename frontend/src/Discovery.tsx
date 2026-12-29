import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { File, FileSearch, Folder, FolderOpen, RefreshCw } from "lucide-react";
import { Failure, get, message, url, type Entry } from "./api";
import { bytes, Empty, IconButton, Modal, parent, Spinner } from "./ui";
import type { Place } from "./FileBrowser";
import type { Open } from "./main";

type Navigation = { place: Place; navigate: (next: Partial<Place>) => void };
type Hit = Pick<Entry, "path" | "name" | "kind" | "size">;
type Hits = { items: Hit[]; total: number; next: string | null };
type Capacity = { totalBytes: string; usedBytes: string; freeBytes: string };

export function Scope({ place, navigate }: Navigation) {
  return (
    <div className="switch" role="group" aria-label="搜索范围">
      {(["index", "remote"] as const).map(scope => (
        <button key={scope} aria-pressed={(place.scope ?? "index") === scope}
          onClick={() => {
            if ((place.scope ?? "index") !== scope)
              navigate({ path: place.path, search: place.search, scope });
          }}>
          {scope === "index" ? "目录索引" : "站点全局"}
        </button>
      ))}
    </div>
  );
}

export function CapacityDialog({ site, path, close }: {
  site: string; path: string; close: () => void;
}) {
  const q = useQuery({
    queryKey: ["capacity", site, path],
    queryFn: ({ signal }) => get<Capacity | null>(url("/capacity", { siteId: site, path }), signal),
    staleTime: 0,
  });
  const v = q.data;
  return (
    <Modal label="挂载容量" close={close}>
      <div className="work-stack">
        <strong className="break-all">{path}</strong>
        {q.isPending ? <Spinner /> : q.error ? (
          <Empty error={q.error} retry={() => void q.refetch()} />
        ) : v ? (
          <>
            <progress className="w-full" aria-label="已用容量"
              value={Number(v.usedBytes)} max={Number(v.totalBytes)} />
            <p>已用 {bytes(v.usedBytes)} / 共 {bytes(v.totalBytes)}</p>
            <p>可用 {bytes(v.freeBytes)}</p>
          </>
        ) : <p>此目录没有可用的容量信息。可进入具体挂载的根目录重试。</p>}
        <small>只显示站点为当前路径返回的容量，不合并多个挂载。</small>
        <button className="btn" disabled={q.isFetching} onClick={() => void q.refetch()}>刷新容量</button>
      </div>
    </Modal>
  );
}

export function RemoteResults({ site, place, navigate, open }: Navigation & { site: string; open: Open }) {
  const [busy, setBusy] = useState("");
  const [error, warn] = useState("");
  const active = useRef<AbortController | null>(null);
  const scroll = useRef<HTMLDivElement>(null);
  const restored = useRef(false);
  const q = useInfiniteQuery({
    queryKey: ["remote-search", site, place.search],
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) => get<Hits>(url("/search", {
      siteId: site, scope: "remote", path: "/", q: place.search, limit: 60,
      cursor: pageParam || undefined,
    }), signal),
    getNextPageParam: p => p.next || undefined,
    staleTime: 0,
  });
  const items = new Map<string, Hit>();
  for (const page of q.data?.pages ?? [])
    for (const item of page.items) if (!items.has(item.path)) items.set(item.path, item);
  useLayoutEffect(() => {
    if (!restored.current && scroll.current && items.size) {
      scroll.current.scrollTop = place.scroll;
      restored.current = true;
    }
  }, [items.size, place]);
  useEffect(() => () => active.current?.abort(), []);
  async function enter(hit: Hit) {
    if (active.current) return;
    warn("");
    const ac = new AbortController();
    active.current = ac;
    setBusy(hit.path);
    try {
      const f = await get<Entry>(url("/search/resolve", { siteId: site, path: hit.path }), ac.signal);
      if (ac.signal.aborted) return;
      if (f.path !== hit.path || f.kind !== hit.kind) throw Error("项目已变化，请刷新搜索。");
      if (f.kind === "folder") navigate({ path: f.path });
      else open([f], 0);
    } catch (e) {
      if (!ac.signal.aborted) warn(message(e));
    } finally {
      active.current = null;
      if (!ac.signal.aborted) setBusy("");
    }
  }
  const unavailable = q.error instanceof Failure &&
    ["capability_unavailable", "upstream_failed"].includes(q.error.code);
  return (
    <div className="browser">
      <section className="page-title">
        <h1 className="truncate">搜索结果 · {place.search}</h1>
        <Scope place={place} navigate={navigate} />
      </section>
      <section className="tools">
        <small>当前账号可见的站点目录{q.data && " · 已显示 " + items.size + " / " + q.data.pages[0].total}</small>
        <div className="spacer" />
        <IconButton label="刷新站点搜索" icon={RefreshCw} disabled={q.isFetching}
          onClick={() => { warn(""); void q.refetch(); }} />
      </section>
      {error && <p role="alert">{error}</p>}
      <div className="scroll" ref={scroll} onScroll={e => { place.scroll = e.currentTarget.scrollTop; }}>
        {q.isPending ? <Spinner /> : !q.error && !items.size ? (
          <Empty icon={FileSearch}>站点未返回匹配项，请检查服务器索引是否已建立。</Empty>
        ) : null}
        {Array.from(items.values()).map(v => (
          <div className="remote-hit" key={v.path}>
            <button disabled={!!busy} aria-label={"打开 " + v.path} onClick={() => void enter(v)}>
              {v.kind === "folder" ? <Folder size={22} /> : <File size={22} />}
              <span className="min-w-0 flex-1">
                <strong className="block truncate">{v.name}</strong>
                <small className="block truncate">{parent(v.path)}</small>
              </span>
              {busy === v.path ? <Spinner /> : v.size !== null && <small>{bytes(v.size)}</small>}
            </button>
            <IconButton label={"前往所在目录 " + v.path} icon={FolderOpen}
              onClick={() => navigate({ path: parent(v.path) })} />
          </div>
        ))}
        {q.error ? <Empty error={unavailable ? Error("站点搜索不可用，请检查服务端搜索设置，或切回目录索引。") : q.error}
          retry={() => void q.refetch()} /> : q.hasNextPage && (
          <button className="btn mx-auto my-4" disabled={q.isFetching}
            onClick={() => void q.fetchNextPage()}>更多站点结果</button>
        )}
      </div>
    </div>
  );
}