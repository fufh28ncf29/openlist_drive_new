import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight, List, ZoomIn, ZoomOut } from "lucide-react";
import type { PDFDocumentProxy, PDFDocumentLoadingTask, RenderTask } from "pdfjs-dist";
import { blob, content, Failure, message, pdfSegment } from "./api";
import type { Picture } from "./Media";
import { IconButton, Spinner } from "./ui";

const chunk = 256 * 1024;
const maxBytes = 512 * 1024 * 1024;

type OutlineNode = {
  title: string;
  dest: string | unknown[] | null;
  items?: OutlineNode[];
};

type FlatOutline = {
  title: string;
  dest: string | unknown[] | null;
  depth: number;
};

function flattenOutline(nodes: OutlineNode[] | null | undefined, depth = 0): FlatOutline[] {
  if (!nodes?.length) return [];
  const out: FlatOutline[] = [];
  for (const n of nodes) {
    if (n.title) out.push({ title: n.title.trim(), dest: n.dest, depth });
    if (n.items?.length) out.push(...flattenOutline(n.items, depth + 1));
  }
  return out;
}

export function PDF({ file }: { file: Picture }) {
  const [page, setPage] = useState(1);
  const [zoom, setZoom] = useState(1);
  const [doc, loaded] = useState<PDFDocumentProxy>();
  const [outline, setOutline] = useState<FlatOutline[]>([]);
  const [showOutline, setShowOutline] = useState(false);
  const [error, fail] = useState("");
  const [painted, paint] = useState(0);
  const canvas = useRef<HTMLCanvasElement>(null);
  const textLayerRef = useRef<HTMLDivElement>(null);
  const pdfModRef = useRef<typeof import("pdfjs-dist") | null>(null);
  const size = Number(file.size);
  const { id } = file;

  useEffect(() => {
    const ac = new AbortController();
    const { signal } = ac;
    let task: PDFDocumentLoadingTask | undefined;
    function destroy() {
      ac.abort();
      const old = task;
      task = undefined;
      if (old) void old.destroy().catch(() => {});
    }
    function stop(e: unknown) {
      if (signal.aborted) return;
      fail(e instanceof Failure && e.status === 416
        ? "此站点不支持分段读取，请下载原件后阅读。"
        : e instanceof Failure ? message(e) : "文档读取失败，请核对文件版本、加密状态或网络。");
      destroy();
    }
    async function load() {
      if (!Number.isSafeInteger(size) || size <= 0 || size > maxBytes) {
        fail("文档大小未知、为空或超过 512 MiB，请下载原件后阅读。");
        return;
      }
      const [pdf, worker] = await Promise.all([
        import("pdfjs-dist"),
        import("pdfjs-dist/build/pdf.worker.min.mjs?url"),
      ]);
      if (signal.aborted) return;
      pdfModRef.current = pdf;
      pdf.GlobalWorkerOptions.workerSrc = worker.default;
      const common = { maxImageSize: 16_777_216, isEvalSupported: false };
      if (size <= 4 * 1024 * 1024) {
        const data = await (await blob(content(id), signal)).arrayBuffer();
        if (signal.aborted) return;
        task = pdf.getDocument({ ...common, data });
      } else {
        const first = await pdfSegment(id, 0, chunk, size, signal);
        if (signal.aborted) return;
        const transport = new pdf.PDFDataRangeTransport(size, first.bytes, true);
        transport.requestDataRange = (begin: number, end: number) => {
          void (async () => {
            // A single request by PDF.js may span several adjacent chunks.
            if (end <= begin || end > size || end - begin > 16 * 1024 * 1024)
              throw Error("过大的文档分段");
            const response = new Uint8Array(end - begin);
            for (let start = begin; start < end && !signal.aborted; start += chunk) {
              const result = await pdfSegment(id, start, Math.min(start + chunk, end), size, signal);
              if (signal.aborted) return;
              if (result.tag !== first.tag) throw Error("文档版本已改变");
              response.set(result.bytes, start - begin);
            }
            if (!signal.aborted) transport.onDataRange(begin, response);
          })().catch(stop);
        };
        task = pdf.getDocument({
          ...common, range: transport, length: size, rangeChunkSize: chunk,
          disableStream: true, disableAutoFetch: true,
        });
      }
      const document = await task.promise;
      if (signal.aborted) return;
      loaded(document);
      void document
        .getOutline()
        .then((nodes) => {
          if (!signal.aborted) setOutline(flattenOutline(nodes as OutlineNode[] | null));
        })
        .catch(() => {});
    }
    void load().catch(stop);
    return destroy;
  }, [id, size]);

  useEffect(() => {
    if (!doc) return;
    let cancelled = false;
    let render: RenderTask | undefined;
    let textLayer: { cancel: () => void } | undefined;
    const el = canvas.current!;
    const layer = textLayerRef.current;

    async function draw(document: PDFDocumentProxy) {
      const sheet = await document.getPage(page);
      if (cancelled) return;
      const box = sheet.getViewport({ scale: 1 });
      const baseScale = Math.min(3, 3000 / Math.max(box.width, box.height));
      const viewport = sheet.getViewport({ scale: baseScale });
      el.width = viewport.width;
      el.height = viewport.height;
      render = sheet.render({ canvas: el, viewport });
      await render.promise;
      if (cancelled) return;

      if (layer && pdfModRef.current?.TextLayer) {
        layer.innerHTML = "";
        layer.style.setProperty("--scale-factor", String(baseScale));
        try {
          const textContent = await sheet.getTextContent();
          if (!cancelled) {
            const tl = new pdfModRef.current.TextLayer({
              textContentSource: textContent,
              container: layer,
              viewport,
            });
            textLayer = tl;
            await tl.render();
          }
        } catch {
          // Non-fatal: canvas rendering still succeeds even if text layer extraction fails.
        }
      }

      if (!cancelled) {
        paint(page);
        sheet.cleanup();
      }
    }
    void draw(doc).catch(() => {
      if (!cancelled) fail(prev => prev || "此页无法显示，请下载原件后阅读。");
    });
    return () => {
      cancelled = true;
      render?.cancel();
      textLayer?.cancel();
    };
  }, [doc, page]);

  async function jumpOutline(item: FlatOutline) {
    if (!doc || !item.dest) return;
    try {
      const dest =
        typeof item.dest === "string"
          ? await doc.getDestination(item.dest)
          : item.dest;
      if (Array.isArray(dest) && dest[0]) {
        const idx = await doc.getPageIndex(dest[0] as Parameters<PDFDocumentProxy["getPageIndex"]>[0]);
        setPage(idx + 1);
        setShowOutline(false);
      }
    } catch {}
  }

  if (error) return <p role="alert">{error}</p>;
  return (
    <div className="pdf">
      {showOutline && outline.length > 0 && (
        <aside className="pdf-outline" aria-label="文档目录">
          <div className="work-row">
            <strong>文档大纲</strong>
            <button className="btn" onClick={() => setShowOutline(false)}>
              关闭
            </button>
          </div>
          <div className="work-stack">
            {outline.map((item, idx) => (
              <button
                key={idx}
                className="btn text-left truncate"
                style={{ paddingLeft: 10 + Math.min(item.depth, 4) * 12 }}
                onClick={() => void jumpOutline(item)}
              >
                {item.title}
              </button>
            ))}
          </div>
        </aside>
      )}
      {painted !== page && <Spinner />}
      <div
        className="pdf-page"
        hidden={painted !== page}
        style={zoom !== 1 ? { transform: `scale(${zoom})`, transformOrigin: "top center" } : undefined}
      >
        <canvas ref={canvas} />
        <div ref={textLayerRef} className="pdf-text-layer" aria-label="文档文本层" />
      </div>
      <div className="preview-controls">
        {outline.length > 0 && (
          <IconButton
            label="文档目录"
            icon={List}
            onClick={() => setShowOutline((v) => !v)}
          />
        )}
        <IconButton
          label="上一页"
          icon={ChevronLeft}
          disabled={page === 1}
          onClick={() => setPage(page - 1)}
        />
        <span>
          {page} / {doc?.numPages ?? "…"}
        </span>
        <IconButton
          label="下一页"
          icon={ChevronRight}
          disabled={!doc || page >= doc.numPages}
          onClick={() => setPage(page + 1)}
        />
        <IconButton
          label="缩小"
          icon={ZoomOut}
          disabled={zoom <= 0.5}
          onClick={() => setZoom((z) => Math.max(0.5, Math.round((z - 0.25) * 100) / 100))}
        />
        <button
          className="btn"
          title="重置缩放"
          onClick={() => setZoom(1)}
        >
          {Math.round(zoom * 100)}%
        </button>
        <IconButton
          label="放大"
          icon={ZoomIn}
          disabled={zoom >= 2.5}
          onClick={() => setZoom((z) => Math.min(2.5, Math.round((z + 0.25) * 100) / 100))}
        />
      </div>
    </div>
  );
}