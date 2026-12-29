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
  id: string;
  kind: Kind;
  name: string;
  rev?: string;
  size?: string | null;
  motionFileId?: string;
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
export function LibraryThumb({ file }: { file: Picture }) {
  const el = useRef<HTMLSpanElement>(null);
  const [active, show] = useState(false);
  useEffect(() => {
    const observer = new IntersectionObserver(([e]) => show(e.isIntersecting), {
      rootMargin: "240px",
    });
    observer.observe(el.current!);
    return () => observer.disconnect();
  }, []);
  const { data, error } = useEntry(file, active);
  return (
    <span ref={el} className="thumb">
      {active && (data || error) ? <Thumb file={{ ...file, ...data }} /> : null}
    </span>
  );
}
export function Thumb({ file, edge = 512 }: { file: Picture; edge?: number }) {
  const { id, kind, name, rev } = file;
  const Icon = art[kind];
  const image = useQuery({
    queryKey: ["thumb", id, rev, edge],
    enabled: kind === "photo" || kind === "video",
    staleTime: Infinity,
    gcTime: 60000,
    queryFn: async ({ signal }) => {
      if (
        kind === "photo" &&
        Number(file.size) > 0 &&
        Number(file.size) <= 650000 &&
        !heic(name)
      )
        return blob(content(id), signal);
      const path = "/files/" + id + "/thumbnail?edge=" + edge;
      try {
        return await blob(path, signal);
      } catch (e) {
        if (!(e instanceof Failure) || ![404, 410].includes(e.status)) throw e;
        if (
          kind === "video" &&
          (file.size == null || Number(file.size) > 64 * 1024 * 1024)
        )
          return null;
        return generate(id, edge, signal);
      }
    },
  });
  const src = useBlobURL(image.data ?? undefined);
  if (kind === "folder") return <FolderArt name={name} />;
  return (
    <div className={"thumb " + kind}>
      {src ? (
        <img draggable={false} src={src} alt="" />
      ) : (
        <Icon size={39} strokeWidth={1.65} />
      )}
      {kind === "video" && (
        <span className="play-mark">
          <Play size={12} fill="currentColor" />
        </span>
      )}
      {file.motionFileId && <span className="live-mark">实况</span>}
    </div>
  );
}
function PDF({ data }: { data: Blob }) {
  const [page, setPage] = useState(1),
    [count, total] = useState(0),
    [error, setError] = useState(false);
  const canvas = useRef<HTMLCanvasElement>(null);
  useEffect(() => {
    let cancelled = false,
      cleanup = () => {};
    void (async () => {
      const [pdf, worker] = await Promise.all([
        import("pdfjs-dist"),
        import("pdfjs-dist/build/pdf.worker.min.mjs?url"),
      ]);
      pdf.GlobalWorkerOptions.workerSrc = worker.default;
      const buf = await data.arrayBuffer();
      if (cancelled) return;
      const task = pdf.getDocument({ data: buf });
      cleanup = () => {
        void task.destroy();
      };
      const doc = await task.promise;
      if (cancelled) return;
      total(doc.numPages);
      const sheet = await doc.getPage(page);
      if (cancelled) return;
      const el = canvas.current!,
        box = sheet.getViewport({ scale: 1 });
      const viewport = sheet.getViewport({
        scale: Math.min(3, 3000 / Math.max(box.width, box.height)),
      });
      el.width = viewport.width;
      el.height = viewport.height;
      await sheet.render({ canvas: el, viewport }).promise;
    })().catch(() => {
      if (!cancelled) setError(true);
    });
    return () => {
      cancelled = true;
      cleanup();
    };
  }, [data, page]);
  if (error) return <p>无法显示此 PDF，请检查文档是否加密。</p>;
  return (
    <div className="pdf">
      <canvas ref={canvas} />
      <div className="preview-controls">
        <IconButton
          label="上一页"
          icon={ChevronLeft}
          disabled={page === 1}
          onClick={() => setPage(page - 1)}
        />
        {page} / {count}
        <IconButton
          label="下一页"
          icon={ChevronRight}
          disabled={page >= count}
          onClick={() => setPage(page + 1)}
        />
      </div>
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
  const [error, set] = useState(false);
  return (
    <div className="audio-bar">
      <Music2 size={21} />
      <b className="truncate">{file.name}</b>
      {error ? (
        <span>当前格式无法播放</span>
      ) : (
        <audio
          controls
          autoPlay
          src={mediaURL(file.id)}
          onError={() => set(true)}
        />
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
  const pdf = /\.pdf$/i.test(name),
    text = /\.(md|txt|lrc|json|srt|log|nfo)$/i.test(name);
  const readable = pdf || text || kind === "photo";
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
  if (!readable)
    return (
      <div className="preview-info">
        <File size={60} />
        <p>{name}</p>
        <p>暂不支持此格式的在线预览</p>
      </div>
    );
  if (!data.data || !url) return <Spinner />;
  if (pdf) return <PDF data={data.data} />;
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
        <button onClick={() => adjust(1)}>{Math.round(scale * 100)}%</button>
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
        <IconButton
          label="下载原件"
          icon={Download}
          onClick={() =>
            download(content(f.id), f.name).catch((e) => warn(message(e)))
          }
        />
      </header>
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
