import { useRef, useState, type ReactNode } from "react";
import { useQuery, useInfiniteQuery } from "@tanstack/react-query";
import {
  cache,
  get,
  write,
  message,
  waitJob,
  type Job,
  type Page,
} from "./api";
import { Spinner, Empty } from "./ui";

export function useResource<T>(path: string) {
  return useQuery({
    queryKey: ["resource", path],
    enabled: !!path,
    queryFn: ({ signal }) => get<T>(path, signal),
  });
}
export function usePages<T>(path: string) {
  const q = useInfiniteQuery({
    queryKey: ["pages", path],
    enabled: !!path,
    initialPageParam: "",
    queryFn: ({ pageParam, signal }) =>
      get<Page<T>>(
        path +
          (path.includes("?") ? "&" : "?") +
          "limit=100" +
          (pageParam ? "&cursor=" + encodeURIComponent(pageParam) : ""),
        signal,
      ),
    getNextPageParam: (p) => p.next || undefined,
  });
  return {
    items: q.data?.pages.flatMap((p) => p.items) ?? [],
    refresh: q.refetch,
    refreshNext: q.fetchNextPage,
    error: q.error,
    ready: q.isSuccess,
    more: q.hasNextPage,
    cursor: q.data?.pages.at(-1)?.next,
    footer: q.error ? (
      <Empty error={q.error} retry={() => q.refetch()} />
    ) : q.isFetching ? (
      <Spinner />
    ) : q.hasNextPage ? (
      <button className="btn mx-auto" onClick={() => q.fetchNextPage()}>
        加载更多
      </button>
    ) : null,
  };
}
export function refresh(...keys: string[]) {
  for (const key of keys) void cache.invalidateQueries({ queryKey: [key] });
}
export async function submit(path: string, body?: unknown) {
  return waitJob(await write<Job>(path, body));
}
export function useWork() {
  const guard = useRef(false),
    [busy, set] = useState(false),
    [err, warn] = useState(""),
    [ok, tell] = useState("");
  async function run(fn: () => Promise<unknown>, done = "") {
    if (guard.current) return;
    guard.current = true;
    set(true);
    warn("");
    tell("");
    try {
      await fn();
      tell(done);
    } catch (e) {
      warn(message(e));
    } finally {
      guard.current = false;
      set(false);
    }
  }
  return {
    busy,
    run,
    status: err ? (
      <p role="alert">{err}</p>
    ) : busy ? (
      <Spinner />
    ) : ok ? (
      <p className="accent" role="status">
        {ok}
      </p>
    ) : null,
  };
}
export const field = (data: FormData, key: string) =>
  String(data.get(key) ?? "").trim();
export function WorkForm({
  children,
  save,
  label,
  busy,
}: {
  children: ReactNode;
  save: (data: FormData) => void;
  label: string;
  busy: boolean;
}) {
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        save(new FormData(e.currentTarget));
      }}
    >
      {children}
      <footer>
        <button disabled={busy} className="btn primary">
          {label}
        </button>
      </footer>
    </form>
  );
}
