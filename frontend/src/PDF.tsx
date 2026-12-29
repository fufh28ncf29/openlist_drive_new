import { useEffect, useRef, useState } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import type { PDFDocumentProxy, PDFDocumentLoadingTask, RenderTask } from "pdfjs-dist";
import { blob, content, Failure, message, pdfSegment } from "./api";
import type { Picture } from "./Media";
import { IconButton, Spinner } from "./ui";

const chunk = 256 * 1024;
const maxBytes = 512 * 1024 * 1024;

export function PDF({ file }: { file: Picture }) {
  const [page, setPage] = useState(1);
  const [doc, loaded] = useState<PDFDocumentProxy>();
  const [error, fail] = useState("");
  const [painted, paint] = useState(0);
  const canvas = useRef<HTMLCanvasElement>(null);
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
      if (!signal.aborted) loaded(document);
    }
    void load().catch(stop);
    return destroy;
  }, [id, size]);

  useEffect(() => {
    if (!doc) return;
    let cancelled = false;
    let render: RenderTask | undefined;
    const el = canvas.current!;
    async function draw(document: PDFDocumentProxy) {
      const sheet = await document.getPage(page);
      if (cancelled) return;
      const box = sheet.getViewport({ scale: 1 });
      const viewport = sheet.getViewport({
        scale: Math.min(3, 3000 / Math.max(box.width, box.height)),
      });
      el.width = viewport.width;
      el.height = viewport.height;
      render = sheet.render({ canvas: el, viewport });
      await render.promise;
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
    };
  }, [doc, page]);
  if (error) return <p role="alert">{error}</p>;
  return (
    <div className="pdf">
      {painted !== page && <Spinner />}
      <canvas ref={canvas} hidden={painted !== page} />
      <div className="preview-controls">
        <IconButton label="上一页" icon={ChevronLeft} disabled={page === 1}
          onClick={() => setPage(page - 1)} />
        {page} / {doc?.numPages ?? "…"}
        <IconButton label="下一页" icon={ChevronRight} disabled={!doc || page >= doc.numPages}
          onClick={() => setPage(page + 1)} />
      </div>
    </div>
  );
}