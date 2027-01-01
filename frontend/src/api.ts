import { convertFileSrc, invoke, isTauri } from "@tauri-apps/api/core";
import { QueryClient } from "@tanstack/react-query";

export interface Bootstrap {
  verifyStartup?: boolean;
  baseUrl: string;
  wsUrl: string;
  instanceId: string;
  token: string;
  apiVersion: string;
}
export type Site = {
  id: string;
  rev: string;
  name: string;
  authenticated: boolean;
  kind: "remote" | "embedded" | "webdav";
  readOnlyPaths?: string;
  baseUrl?: string;
};
export type Kind =
  "folder" | "photo" | "video" | "audio" | "document" | "book" | "other";
export type Entry = {
  poster?: { id: string; rev: string; name: string; size: string | null };
  id: string;
  rev: string;
  name: string;
  siteId: string;
  path: string;
  kind: Kind;
  size: string | null;
  modifiedAt: string | null;
  favorite: boolean;
  mime?: string;
};
export type Page<T> = { items: T[]; next: string | null; snapshot: string };
export type Job = {
  libraryId?: string;
  folder?: string;
  plan?: { planId: string; rev: string };
  id: string;
  rev: string;
  kind: string;
  state: string;
  phase?: string;
  progress: { done: string; total: string | null; unit: string; bytesPerSecond?: string };
  actions: string[];
  createdAt: string;
  updatedAt?: string;
  problem?: { code: string; message: string };
  artifact?: { id: string; name: string };
};
export type Status = {
  ready: boolean;
  kernel: { state: string; stage?: string };
  capabilities: Record<string, boolean>;
};
export const cache = new QueryClient({
  defaultOptions: {
    queries: { retry: false, staleTime: 20000, refetchOnWindowFocus: false },
  },
});
let boot: Bootstrap;
export class Failure extends Error {
  constructor(
    public code: string,
    public status = 0,
  ) {
    super(
      (
        {
          forbidden: "请重新登录，或检查当前账号的操作权限",
          unauthorized: "连接已失效，请重新启动应用",
          offline: "站点暂时离线",
          not_found: "找不到该项目，请刷新目录",
          validation_failed: "请检查输入内容",
          invalid_request: "请求格式有误",
          upstream_failed: "无法读取上游数据，请检查站点连接",
          revision_mismatch: "内容已有变化，请刷新后重新确认",
          cursor_expired: "目录已更新，请重新载入",
          source_unavailable: "依赖的源挂载尚未加载，请先检查源盘启用状态与授权",
          driver_not_registered: "当前 OpenList 内核未注册该驱动（可能来自旧版或第三方魔改备份）",
          platform_sandbox_restricted: "该驱动受当前平台沙盒安全边界限制，无法通过后台或备份直接挂载任意本地路径",
          auth_required: "驱动已注册但缺少有效授权或令牌已失效，请补充授权后重试",
          invalid_config: "驱动配置参数校验失败（请检查必填项、地址协议或依赖路径）",
          client_feature_pending: "内核已支持该驱动，但客户端尚未内置交互式授权辅助流程，请手动填入令牌或 Cookie",
          data_safety_risk: "为避免覆盖现有数据或系统托管目录已暂停操作",
          config_restored: "新配置加载失败，已核对并恢复原配置",
          rollback_unknown: "未能确认原配置已恢复，请返回列表检查授权和目录，暂勿重复写入",
          conflict: "已存在同名项目或操作冲突",
          capability_unavailable: "当前环境不支持这项操作",
          invalid_range: "站点不支持分段读取",
          expired: "文件已过期",
        } as Record<string, string>
      )[code] ?? "请求未完成，请稍后重试",
    );
  }
}
export function message(e: unknown) {
  return e instanceof TypeError
    ? "无法连接服务，请检查网络后重试"
    : e instanceof Error
      ? e.message
      : "操作未完成";
}
export async function initialize() {
  if (isTauri()) boot = await invoke<Bootstrap>("bootstrap");
  else if (import.meta.env.DEV && location.hostname === "127.0.0.1") {
    const r = await fetch("/__drive/bootstrap", {
      method: "POST",
      headers: { "X-Drive-Demo": "1" },
    });
    if (!r.ok)
      throw Error("请通过 Tauri 启动，或运行 npm run demo 连接本地示例空间。");
    boot = await r.json();
  } else throw Error("请从 OpenList Drive 应用启动。");
  if (
    boot.apiVersion !== "v1" ||
    !/^http:\/\/127\.0\.0\.1:\d+\/v1$/.test(boot.baseUrl) ||
    boot.wsUrl !== boot.baseUrl.replace("http:", "ws:") + "/events" ||
    !boot.token
  )
    throw Error("本地服务启动信息无效");
  if (boot.verifyStartup && isTauri()) {
    const observer = new MutationObserver(() => {
      const entry = document.querySelector('.entry[aria-label="本机文件"]');
      if (!entry || !entry.getBoundingClientRect().width) return;
      observer.disconnect();
      requestAnimationFrame(() => void invoke("startup_verified"));
    });
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
    });
  }
  return get<Status>("/status");
}
export function url(
  path: string,
  params: Record<string, string | number | undefined>,
) {
  const q = new URLSearchParams();
  for (const [key, v] of Object.entries(params))
    if (v !== undefined) q.set(key, String(v));
  return path + "?" + q.toString();
}
async function request(path: string, opts: RequestInit = {}) {
  if (!/^\/[a-z]/.test(path)) throw Error("无效的请求地址");
  const headers = new Headers(opts.headers);
  headers.set("Authorization", "Bearer " + boot.token);
  if (opts.method === "POST" && !headers.has("Idempotency-Key"))
    headers.set("Idempotency-Key", crypto.randomUUID());
  const r = await fetch(boot.baseUrl + path, {
    ...opts,
    headers,
    credentials: "omit",
    redirect: "error",
    referrerPolicy: "no-referrer",
  });
  if (!r.ok) {
    const problem = await r.json().catch(() => null);
    throw new Failure(problem?.error?.code || "failed", r.status);
  }
  return r;
}
export async function get<T>(
  path: string,
  signal?: AbortSignal,
  refresh = false,
): Promise<T> {
  const r = await request(path, {
    signal,
    headers: refresh ? { "Cache-Control": "no-cache" } : {},
  });
  return (await r.json()).data;
}
export async function write<T = unknown>(
  path: string,
  body?: unknown,
  method = "POST",
  rev?: string,
  signal?: AbortSignal,
): Promise<T> {
  const headers = new Headers();
  if (body !== undefined) headers.set("Content-Type", "application/json");
  if (rev !== undefined)
    headers.set(
      rev === "0" ? "If-None-Match" : "If-Match",
      rev === "0" ? "*" : JSON.stringify(rev),
    );
  const r = await request(path, {
    method,
    headers,
    signal,
    body: JSON.stringify(body),
  });
  return (await r.json()).data;
}
export const content = (id: string) => "/files/" + id + "/content";
// PDF.js never receives the loopback token or the upstream URL.
export async function pdfSegment(
  id: string, begin: number, end: number, size: number, signal: AbortSignal,
) {
  if (begin < 0 || end <= begin || end > size || end - begin > 1024 * 1024)
    throw Error("PDF 读取范围无效");
  const r = await request(content(id), {
    signal, headers: { Range: "bytes=" + begin + "-" + (end - 1) },
  });
  const range = "bytes " + begin + "-" + (end - 1) + "/" + size;
  const n = end - begin;
  if (r.status !== 206 || r.headers.get("Content-Range") !== range ||
      (r.headers.has("Content-Length") && Number(r.headers.get("Content-Length")) !== n) ||
      !r.body) {
    await r.body?.cancel();
    throw Error("文档大小或分段响应已变化，请刷新后重试");
  }
  const bytes = new Uint8Array(n);
  const reader = r.body.getReader();
  let offset = 0;
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      if (offset + value.length > n) {
        await reader.cancel();
        throw Error("文档分段超出预期");
      }
      bytes.set(value, offset);
      offset += value.length;
    }
  } finally {
    reader.releaseLock();
  }
  if (offset !== n) throw Error("文档分段不完整，请重试");
  return { bytes, tag: r.headers.get("ETag") };
}

export async function blob(path: string, signal?: AbortSignal) {
  return (await request(path, { signal })).blob();
}
export const mediaURL = (id: string) =>
  isTauri() ? convertFileSrc(id, "drive-media") : "/__drive/media/" + id;
export async function download(path: string, name: string) {
  const r = await request(path);
  const picker = (
    window as Window & {
      showSaveFilePicker?: (o: {
        suggestedName: string;
      }) => Promise<{ createWritable(): Promise<WritableStream> }>;
    }
  ).showSaveFilePicker;
  if (picker && r.body) {
    const h = await picker.call(window, { suggestedName: name });
    await r.body.pipeTo(await h.createWritable());
    return;
  }
  if (Number(r.headers.get("content-length")) > 256 * 1024 * 1024) {
    await r.body?.cancel();
    throw Error("文件超过 256 MB，请使用支持直接写入磁盘的客户端");
  }
  const a = document.createElement("a");
  a.href = URL.createObjectURL(await r.blob());
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}
export const sleep = (ms: number) =>
  new Promise((resolve) => setTimeout(resolve, ms));
export async function waitJob(job: Job, signal?: AbortSignal) {
  for (let i = 0; i < 180; i++) {
    if (job.state === "succeeded") return job;
    if (job.state === "failed" && job.problem?.code.startsWith("cloud_"))
      throw Error(job.problem.message);
    if (["partial", "cancelled", "failed"].includes(job.state))
      throw Error(
        job.state === "partial"
          ? "仅部分项目已完成，请查看任务记录"
          : "任务未完成，请检查站点权限或同名文件",
      );
    if (job.state === "waiting" || job.state === "paused") break;
    signal?.throwIfAborted();
    await sleep(Math.min(100 + i * 50, 950));
    job = await get<Job>("/jobs/" + job.id, signal);
  }
  throw Error("任务仍在等待或处理中，请到传输任务查看");
}
export async function upload(
  siteId: string,
  path: string,
  file: File,
  progress: (n: number) => void,
  signal: AbortSignal,
) {
  type Upload = { id: string; offset: string; maxChunkBytes: number };
  const u = await write<Upload>("/uploads", {
    destination: { siteId, path },
    size: String(file.size),
    collision: "fail",
  });
  let offset = Number(u.offset);
  const base = "/uploads/" + u.id;
  try {
    while (offset < file.size) {
      const data = await file
        .slice(offset, offset + u.maxChunkBytes)
        .arrayBuffer();
      const digest = new Uint8Array(
        await crypto.subtle.digest("SHA-256", data),
      );
      const hash = Array.from(digest, (n) =>
        n.toString(16).padStart(2, "0"),
      ).join("");
      const r = await request(base + "/chunks/" + offset, {
        method: "PUT",
        signal,
        headers: {
          "Content-Type": "application/octet-stream",
          "X-Chunk-SHA256": hash,
        },
        body: data,
      });
      const next = Number((await r.json()).data.offset);
      if (next !== offset + data.byteLength) throw Error("上传位置不一致");
      offset = next;
      progress(offset / file.size);
    }
    signal.throwIfAborted();
  } catch (e) {
    await write(base, undefined, "DELETE").catch(() => {});
    throw e;
  }
  return waitJob(
    await write<Job>(base + "/complete", {
      size: String(file.size),
      checksum: "",
    }),
  );
}
export function subscribe(onStatus: (online: boolean) => void) {
  let closed = false,
    ws: WebSocket | undefined,
    after: string | undefined,
    timer: number | undefined,
    failures = 0;
  const refresh = new Map<string, number>();
  function retry() {
    onStatus(false);
    if (!closed)
      timer = window.setTimeout(
        connect,
        Math.min(20000, 800 * 2 ** failures++),
      );
  }
  async function connect() {
    try {
      const { ticket } = await write<{ ticket: string }>("/events/tickets");
      if (closed) return;
      const socket = (ws = new WebSocket(boot.wsUrl));
      socket.onopen = () =>
        socket.send(
          JSON.stringify({
            type: "hello",
            instanceId: boot.instanceId,
            ticket,
            after,
          }),
        );
      socket.onclose = () => {
        if (!closed) retry();
      };
      socket.onmessage = ({ data }) => {
        const e = JSON.parse(data);
        if (e.type === "reset" || e.instanceId !== boot.instanceId) {
          after = undefined;
          socket.close();
          return;
        }
        if (e.type === "ready") {
          if (!after)
            void cache.invalidateQueries({
              predicate: (q) => q.queryKey[0] !== "bootstrap",
            });
          after ??= e.head;
          onStatus(true);
          failures = 0;
          return;
        }
        if (after && BigInt(e.seq) <= BigInt(after)) return;
        if (after && BigInt(e.seq) !== BigInt(after) + 1n) {
          after = undefined;
          socket.close();
          return;
        }
        after = e.seq;
        const scope = e.type.split(".")[0];
        const library = scope === "library" ? e.data?.id : e.data?.libraryId;
        if ((scope === "photos" || scope === "library") && library && e.data.siteId) {
          const site = e.data.siteId;
          const key = site + "/" + library;
          if (!refresh.has(key)) refresh.set(key, window.setTimeout(() => {
            refresh.delete(key);
            void cache.invalidateQueries({ predicate: q => {
              const k = q.queryKey;
              return (k[0] === "libraries" && k[1] === site) ||
                (k[0] === "center" && k[2] === site && k[3] === library) ||
                (k[0] === "photos-timeline-rail" && k[1] === library);
            } }, { cancelRefetch: false });
          }, 550));
          return;
        }
        if (scope === "download")
          void cache.invalidateQueries(
            { queryKey: ["pages", "/downloads"] },
            { cancelRefetch: false },
          );
        if (scope === "nas") {
          void cache.invalidateQueries(
            { queryKey: ["resource", "/nas/devices"] },
            { cancelRefetch: false },
          );
          void cache.invalidateQueries(
            { queryKey: ["nas-photos-sources"] },
            { cancelRefetch: false },
          );
        }
        if (scope === "desktop")
          void cache.invalidateQueries(
            { queryKey: ["resource", "/desktop/mounts"] },
            { cancelRefetch: false },
          );
        if (
          scope === "sync" ||
          scope === "files" ||
          scope === "settings" ||
          scope === "music" ||
          scope === "books" ||
          scope === "cinema" ||
          scope === "media" ||
          scope === "progress"
        ) {
          void cache.invalidateQueries(
            { queryKey: ["resource", "/sync/metadata"] },
            { cancelRefetch: false },
          );
          if (scope === "sync")
            void cache.invalidateQueries(
              { queryKey: ["resource", "/sync/peers"] },
              { cancelRefetch: false },
            );
        }
        const keys: Record<string, string[]> = {
          job: ["jobs"],
          cloud: ["cloud-files"],
          files: ["files", "favorites"],
          index: ["files", "dir-status"],
          library: ["libraries", "center"],
          photos: ["center", "libraries"],
          media: ["center", "libraries"],
          site: ["sites"],
          kernel: ["status"],
          music: e.type === "music.queue.changed" ? [] : ["center", "libraries"],
          books: ["center", "libraries"],
          cinema: ["center", "libraries"],
        };
        for (const k of keys[scope] ?? [])
          void cache.invalidateQueries(
            { queryKey: [k], refetchType: "active" },
            { cancelRefetch: false },
          );
      };
    } catch {
      if (!closed) retry();
    }
  }
  void connect();
  return () => {
    for (const handle of refresh.values()) window.clearTimeout(handle);
    refresh.clear();
    closed = true;
    clearTimeout(timer);
    ws?.close();
  };
}
