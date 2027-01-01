import { PDF } from "./PDF";
import { Video } from "./Video";
import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import {
  ChevronLeft,
  ChevronRight,
  Download,
  File,
  FileText,
  BookOpen,
  Film,
  Music2,
  Image,
  Minus,
  Plus,
  Maximize,
  Pause,
  Play,
  X,
  RotateCw,
  Images,
  BriefcaseBusiness,
  Archive,
  CodeXml,
} from "lucide-react";
import { motion } from "motion/react";
import {
  Failure,
  cache,
  get,
  blob,
  content,
  download,
  mediaURL,
  message,
  write,
  waitJob,
  type Entry,
  type Job,
  type Kind,
} from "./api";
import { IconButton, Layer, Spinner, bytes } from "./ui";
import { MediaSlider, formatClock } from "./components/DesignPrimitives";

function FolderArt({ name }: { name: string }) {
  const Badge = /图|照|相册|摄影|photo/i.test(name)
    ? Images
    : /电影|视频|影像|movie/i.test(name)
      ? Film
      : /音乐|音频|music/i.test(name)
        ? Music2
        : /书|阅读|book/i.test(name)
          ? BookOpen
          : /工作|项目|work/i.test(name)
            ? BriefcaseBusiness
            : /备份|归档|archive/i.test(name)
              ? Archive
              : /代码|code/i.test(name)
                ? CodeXml
                : /文档|资料|文件|doc/i.test(name)
                  ? FileText
                  : null;
  return (
    <div className="folder-art">
      <div className="folder-back" />
      <div className="folder-paper" />
      <div className="folder-face">{Badge && <Badge strokeWidth={2.25} />}</div>
    </div>
  );
}
export const art = {
  document: FileText,
  photo: Image,
  book: BookOpen,
  video: Film,
  audio: Music2,
  other: File,
  folder: Archive,
};
export type Picture = {
  poster?: { id: string; rev: string; name: string; size: string | null };
  id: string;
  kind: Kind;
  name: string;
  rev?: string;
  size?: string | null;
  motionFileId?: string;
  artwork?: boolean;
  lite?: boolean;
  exif?: { model?: string; lens?: string; latitude?: number; longitude?: number };
  takenAt?: string;
};
function useBlobURL(data: Blob | undefined) {
  const [url, set] = useState<string>();
  useEffect(() => {
    if (!data) {
      set(undefined);
      return;
    }
    const src = URL.createObjectURL(data);
    set(src);
    return () => URL.revokeObjectURL(src);
  }, [data]);
  return url;
}
const heic = (name: string) => /\.hei[cf]$/i.test(name);

const MAX_THUMB_CONCURRENCY = 4;
let thumbActive = 0;
const thumbQueue: (() => void)[] = [];
function withThumbSlot<T>(signal: AbortSignal, fn: () => Promise<T>): Promise<T> {
  if (signal.aborted) return Promise.reject(new DOMException("Aborted", "AbortError"));
  const run = () => {
    thumbActive++;
    return fn().finally(() => {
      thumbActive--;
      thumbQueue.shift()?.();
    });
  };
  if (thumbActive < MAX_THUMB_CONCURRENCY) return run();
  return new Promise<T>((resolve, reject) => {
    const start = () => {
      signal.removeEventListener("abort", onAbort);
      if (signal.aborted) {
        reject(new DOMException("Aborted", "AbortError"));
        thumbQueue.shift()?.();
        return;
      }
      run().then(resolve, reject);
    };
    const onAbort = () => {
      const idx = thumbQueue.indexOf(start);
      if (idx >= 0) thumbQueue.splice(idx, 1);
      reject(new DOMException("Aborted", "AbortError"));
    };
    signal.addEventListener("abort", onAbort, { once: true });
    thumbQueue.push(start);
  });
}

async function generate(id: string, edge: number, signal: AbortSignal) {
  const task = await write<Job>("/tools/media", {
    fileId: id,
    action: "thumbnail",
    edge,
  });
  const job = await waitJob(task, signal);
  return blob("/artifacts/" + job.artifact!.id, signal);
}
// Library assets point at a file ID. Resolve the original filename, size
// and revision only near the viewport, sharing this request with Preview.
function useEntry(file: Picture, visible: boolean) {
  return useQuery({
    queryKey: ["entry", file.id, file.rev],
    enabled: visible && file.size === undefined,
    staleTime: 60000,
    queryFn: ({ signal }) => get<Entry>("/files/" + file.id, signal),
  });
}
// Share visibility tracking across rows. Unmounts and offscreen transitions
// cancel cold starts, and hot cache hits can render on the first paint.
const visibility = new WeakMap<Element, (visible: boolean) => void>();
let tileObserver: IntersectionObserver | undefined;

export function LibraryThumb({
  file,
  edge = 512,
  className = "",
  scrolling = false,
}: {
  file: Picture;
  scrolling?: boolean;
  edge?: number;
  className?: string;
}) {
  const el = useRef<HTMLSpanElement>(null);
  const key = file.poster || file;
  const isCached = () => !!cache.getQueryData(["thumb", key.id, key.rev, edge, !!file.artwork, !!file.lite]);
  const [active, show] = useState(isCached);
  // Do not start a cold fetch for every row that flashes past during a fling.
  // An already visible image stays mounted, including while a pinch starts.
  const moving = useRef(scrolling);
  moving.current = scrolling;
  useEffect(() => {
    let delay = 0;
    const target = el.current!;
    const observer = tileObserver ??= new IntersectionObserver(entries => {
      for (const entry of entries) visibility.get(entry.target)?.(entry.isIntersecting);
    }, { rootMargin: "96px" });
    visibility.set(target, visible => {
      window.clearTimeout(delay);
      if (!visible) show(false);
      else if (isCached()) show(true);
      else delay = window.setTimeout(() => show(true), moving.current ? 110 : 32);
    });
    observer.observe(target);
    return () => {
      window.clearTimeout(delay);
      visibility.delete(target);
      observer.unobserve(target);
    };
  }, [key.id, key.rev, edge, file.artwork, file.lite]);
  // Album pages include file identity. Do not issue an extra /files request per tile.
  const ready = file.size !== undefined || file.lite || file.artwork || file.kind === "photo";
  const { data, error } = useEntry(file, active && !ready);
  return (
    <span ref={el} className={`thumb ${!active || (!ready && !data && !error) ? "thumb-shimmer " : ""}${className}`}>
      {active && (ready || data || error) ? (
        <Thumb file={{ ...file, ...data }} edge={edge} />
      ) : null}
    </span>
  );
}
export function Thumb({ file, edge = 512 }: { file: Picture; edge?: number }) {
  const { id, kind, rev, size } = file.poster
    ? { ...file.poster, kind: "photo" as const }
    : file;
  const Icon = art[file.kind];
  const image = useQuery({
    queryKey: ["thumb", id, rev, edge, !!file.artwork, !!file.lite],
    enabled: kind === "photo" || (kind === "video" && !file.lite) || file.artwork === true,
    staleTime: 300000,
    gcTime: 120000,
    queryFn: ({ signal }) =>
      withThumbSlot(signal, async () => {
        // A small sidecar is already a thumbnail. Never probe the movie for it.
        if (file.poster && size != null && Number(size) <= 8 * 1024 * 1024 && !heic(file.poster.name)) {
          return blob(content(id), signal);
        }
        const path = "/files/" + id + "/thumbnail?edge=" + edge;
        if (kind === "photo" || file.artwork) {
          try {
            return await blob(path + (file.lite ? "&load=lite" : "&load=visible"), signal);
          } catch (err) {
            if (!(err instanceof Failure) || err.status !== 404) throw err;
            return null;
          }
        }
        try {
          return await blob(path, signal);
        } catch (e) {
          if (!(e instanceof Failure) || ![404, 410].includes(e.status)) throw e;
          if (
            kind === "video" &&
            (size == null || Number(size) > 64 * 1024 * 1024)
          )
            return null;
          return generate(id, edge, signal);
        }
      }),
  });
  const src = useBlobURL(image.data ?? undefined);
  if (kind === "folder") return <FolderArt name={file.name} />;
  const loading = (kind === "photo" || kind === "video" || file.artwork) && image.isLoading && !src;
  return (
    <div
      className={
        "thumb " +
        file.kind +
        (file.poster ? " with-poster" : "") +
        (loading ? " thumb-shimmer" : "")
      }
    >
      {src ? (
        <img draggable={false} decoding="async" src={src} alt="" className="thumb-fade" />
      ) : (
        <Icon size={34} strokeWidth={1.6} aria-hidden="true" />
      )}
      {file.kind === "video" && (
        <span className="play-mark" aria-hidden="true">
          <Play size={11} fill="currentColor" />
        </span>
      )}
      {file.motionFileId && <span className="live-mark">实况</span>}
    </div>
  );
}
function TextFile({ data }: { data: Blob }) {
  const [text, set] = useState("");
  useEffect(() => {
    void data.text().then(set);
  }, [data]);
  return <pre className="reader">{text}</pre>;
}
export function AudioBar({
  file,
  close,
}: {
  file: Picture;
  close: () => void;
}) {
  const ref = useRef<HTMLAudioElement>(null);
  const [error, setError] = useState(false);
  const [playing, setPlaying] = useState(false);
  const [current, setCurrent] = useState(0);
  const [duration, setDuration] = useState(0);

  const toggle = () => {
    const el = ref.current;
    if (!el) return;
    if (el.paused) void el.play().catch(() => {});
    else el.pause();
  };

  return (
    <div className="audio-bar mini-player">
      <div className="mini-art" aria-hidden="true">
        <Music2 size={18} />
      </div>
      <div className="mini-meta">
        <b className="truncate block">{file.name}</b>
        {error ? (
          <small className="mini-err">当前格式无法播放</small>
        ) : (
          <small className="mini-time">
            {formatClock(current)} / {formatClock(duration)}
          </small>
        )}
      </div>
      {!error && (
        <>
          <audio
            ref={ref}
            className="sr-only"
            preload="auto"
            autoPlay
            src={mediaURL(file.id)}
            onPlay={() => setPlaying(true)}
            onPause={() => setPlaying(false)}
            onEnded={() => setPlaying(false)}
            onLoadedMetadata={(e) => setDuration(e.currentTarget.duration || 0)}
            onDurationChange={(e) => setDuration(e.currentTarget.duration || 0)}
            onTimeUpdate={(e) => setCurrent(e.currentTarget.currentTime || 0)}
            onError={() => setError(true)}
          />
          <div className="mini-scrubber">
            <MediaSlider
              compact
              label="播放进度"
              value={current}
              min={0}
              max={duration > 0 ? duration : 1}
              step={0.5}
              disabled={!duration}
              onChange={(v) => {
                setCurrent(v);
                if (ref.current) ref.current.currentTime = v;
              }}
            />
          </div>
          <IconButton
            icon={playing ? Pause : Play}
            label={playing ? "暂停" : "播放"}
            className="mini-play-btn"
            onClick={toggle}
          />
        </>
      )}
      <IconButton label="关闭播放" icon={X} onClick={close} />
    </div>
  );
}
function Slide({ file, next }: { file: Picture; next: (n: number) => void }) {
  const { name, kind, id } = file;
  const [scale, zoom] = useState(1),
    [rotate, turn] = useState(0),
    [error, setError] = useState(""),
    [live, setLive] = useState(false);
  const [offset, pan] = useState({ x: 0, y: 0 });
  const fingers = useRef(new Map<number, { x: number; y: number }>()),
    origin = useRef({
      x: 0,
      y: 0,
      px: 0,
      py: 0,
      distance: 0,
      scale: 1,
      single: true,
    });
  const dist = () => {
    const [a, b] = [...fingers.current.values()];
    return Math.hypot(a.x - b.x, a.y - b.y);
  };
  const adjust = (n: number) => {
    zoom(Math.min(6, Math.max(1, n)));
    if (n <= 1) pan({ x: 0, y: 0 });
  };
  useEffect(() => {
    if (kind !== "photo" || live) return;
    const key = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key === "+" || e.key === "=") adjust(scale * 1.3);
      if (e.key === "-") adjust(scale / 1.3);
      if (e.key === "0") { adjust(1); turn(0); }
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, [kind, live, scale]);
  const pdf = /\.pdf$/i.test(name),
    text = /\.(md|txt|lrc|json|srt|log|nfo)$/i.test(name);
  const readable = !pdf && (text || kind === "photo");
  const data = useQuery({
    queryKey: ["preview", id, file.rev],
    enabled: readable,
    staleTime: Infinity,
    gcTime: 10000,
    queryFn: async ({ signal }) => {
      if (kind === "photo" && heic(name)) return generate(id, 2048, signal);
      if (Number(file.size) > (text ? 4 : 128) * 1024 * 1024)
        throw Error("文件太大，无法直接预览");
      return blob(content(id), signal);
    },
  });
  const url = useBlobURL(data.data);
  if (data.error || error)
    return <p role="alert">{error || message(data.error)}</p>;
  if (kind === "video" || live)
    return (
      <Video
        key={live ? file.motionFileId! : id}
        id={live ? file.motionFileId! : id}
        size={file.size}
        live={live}
        stop={() => setLive(false)}
      />
    );
  if (pdf) return <PDF key={file.id + ":" + file.rev} file={file} />;
  if (!readable)
    return (
      <div className="preview-info">
        <File size={60} />
        <p>{name}</p>
        <p>暂不支持此格式的在线预览</p>
      </div>
    );
  if (!data.data || !url) return <Spinner />;
  if (text) return <TextFile data={data.data} />;
  return (
    <>
      <div
        className="canvas"
        onDoubleClick={() => adjust(scale === 1 ? 2 : 1)}
        onWheel={(e) => adjust(scale * Math.exp(-e.deltaY * 0.002))}
        onPointerDown={(e) => {
          e.currentTarget.setPointerCapture(e.pointerId);
          const pts = fingers.current;
          pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
          origin.current = {
            x: e.clientX,
            y: e.clientY,
            px: offset.x,
            py: offset.y,
            distance: pts.size === 2 ? dist() : 0,
            scale,
            single: pts.size === 1,
          };
        }}
        onPointerMove={(e) => {
          const pts = fingers.current;
          if (!pts.has(e.pointerId)) return;
          pts.set(e.pointerId, { x: e.clientX, y: e.clientY });
          const o = origin.current;
          if (pts.size === 2 && o.distance)
            adjust((o.scale * dist()) / o.distance);
          else if (o.single && scale > 1)
            pan({ x: o.px + e.clientX - o.x, y: o.py + e.clientY - o.y });
        }}
        onPointerUp={(e) => {
          fingers.current.delete(e.pointerId);
          const o = origin.current,
            dx = e.clientX - o.x;
          if (
            o.single &&
            scale === 1 &&
            Math.abs(dx) > 60 &&
            Math.abs(dx) > Math.abs(e.clientY - o.y) * 1.4
          )
            next(dx < 0 ? 1 : -1);
        }}
        onPointerCancel={() => fingers.current.clear()}
      >
        <img
          alt={name}
          src={url}
          draggable={false}
          onError={() => setError("无法解码图片")}
          style={{
            transform: `translate(${offset.x}px,${offset.y}px) rotate(${rotate}deg) scale(${scale})`,
          }}
        />
      </div>
      <div className="preview-controls">
        {file.motionFileId && (
          <button className="btn" onClick={() => setLive(true)}>
            播放实况
          </button>
        )}
        <IconButton
          label="缩小"
          icon={Minus}
          onClick={() => adjust(scale / 1.3)}
        />
        <button aria-label="重置缩放" onClick={() => adjust(1)}>{Math.round(scale * 100)}%</button>
        <IconButton
          label="放大"
          icon={Plus}
          onClick={() => adjust(scale * 1.3)}
        />
        <IconButton
          label="适应窗口"
          icon={Maximize}
          onClick={() => {
            adjust(1);
            turn(0);
          }}
        />
        <IconButton
          label="旋转"
          icon={RotateCw}
          onClick={() => turn(rotate + 90)}
        />
      </div>
    </>
  );
}
export function Preview({
  files,
  index,
  close,
}: {
  files: Picture[];
  index: number;
  close: () => void;
}) {
  const [i, set] = useState(index),
    [error, warn] = useState("");
  const [info, showInfo] = useState(false);
  const meta = useEntry(files[i], true);
  const f = { ...files[i], ...meta.data };
  const next = (n: number) => {
    set((j) => Math.min(files.length - 1, Math.max(0, j + n)));
    warn("");
  };
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (
        e.target instanceof HTMLVideoElement ||
        e.target instanceof HTMLSelectElement ||
        document.querySelector(".movie-player")
      )
        return;
      if (e.key === "ArrowLeft") next(-1);
      if (e.key === "ArrowRight") next(1);
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);
  return (
    <Layer label="媒体预览" close={close} className="preview">
      <header>
        <IconButton label="关闭预览" icon={X} onClick={close} />
        <div className="truncate flex-1">{f.name}</div>
        <span>
          {i + 1} / {files.length}
        </span>
        {f.kind === "photo" && <button className="btn" aria-pressed={info} onClick={() => showInfo(!info)}>EXIF 信息</button>}
        <IconButton
          label="下载原件"
          icon={Download}
          onClick={() =>
            download(content(f.id), f.name).catch((e) => warn(message(e)))
          }
        />
      </header>
      {info && f.kind === "photo" && <aside className="photo-info">
        <strong>{f.name}</strong>
        {f.takenAt && <span>{new Date(f.takenAt).toLocaleString()}</span>}
        <span>{[f.exif?.model, f.exif?.lens].filter(Boolean).join(" · ") || "尚无相机信息，可在相册选择照片后读取 EXIF"}</span>
        {f.exif?.latitude != null && f.exif.longitude != null && <>
          <span>拍摄位置　{f.exif.latitude.toFixed(5)}, {f.exif.longitude.toFixed(5)}</span>
          <a className="underline" target="_blank" rel="noopener noreferrer" href={`https://www.openstreetmap.org/?mlat=${f.exif.latitude}&mlon=${f.exif.longitude}#map=16/${f.exif.latitude}/${f.exif.longitude}`}
            onClick={e => { if (!confirm("将拍摄坐标发送给 OpenStreetMap 并打开地图？")) e.preventDefault(); }}>在地图中查看拍摄位置</a>
        </>}
      </aside>}
      {error && <p role="alert">{error}</p>}
      <motion.div
        key={f.id}
        className="slide"
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
      >
        {meta.isLoading ? (
          <Spinner />
        ) : meta.error ? (
          <p role="alert">{message(meta.error)}</p>
        ) : (
          <Slide file={f} next={next} />
        )}
      </motion.div>
      {i > 0 && (
        <IconButton
          className="prev"
          label="上一项"
          icon={ChevronLeft}
          onClick={() => next(-1)}
        />
      )}
      {i < files.length - 1 && (
        <IconButton
          className="next"
          label="下一项"
          icon={ChevronRight}
          onClick={() => next(1)}
        />
      )}
    </Layer>
  );
}
export function Info({ file, close }: { file: Entry; close: () => void }) {
  return (
    <Layer label="详细信息" close={close}>
      <div className="modal-title">
        <h2>详细信息</h2>
        <IconButton label="关闭" icon={X} onClick={close} />
      </div>
      <div className="info">
        <Thumb file={file} />
        <strong>{file.name}</strong>
        <p>{bytes(file.size)}</p>
        <p>{file.path}</p>
        {file.modifiedAt && <p>{new Date(file.modifiedAt).toLocaleString()}</p>}
      </div>
    </Layer>
  );
}
