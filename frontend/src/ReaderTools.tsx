import { useEffect, useRef, useState } from "react";

// The server stores Unicode character offsets. DOM ranges use UTF-16.
function point(p: Element, index: number) {
  const range = document.createRange();
  const node = p.firstChild!;
  range.setStart(node, index);
  range.setEnd(node, Math.min(index + 1, node.textContent!.length));
  return range.getBoundingClientRect();
}

export function readingPosition(el: HTMLElement, paged: boolean) {
  const frame = el.getBoundingClientRect();
  function before(rect: DOMRect) {
    return paged ? rect.right <= frame.left + 1 : rect.bottom <= frame.top + 1;
  }
  // A paragraph's padding may spill into a second column even when its last
  // character is on the previous page. Search by text, not the box edge.
  const lines = el.querySelectorAll("p[data-start]");
  let lo = 0, hi = lines.length;
  while (lo < hi) {
    const m = (lo + hi) >>> 1;
    const last = Math.max(0,(lines[m].textContent?.length || 0) - 1);
    if (before(point(lines[m], last))) lo = m + 1;
    else hi = m;
  }
  const p = lines[lo];
  if (!p) return { start: 0, quote: "" };
  const line = p.textContent || "";
  let a = 0, b = line.length;
  while (a < b) {
    const m = (a + b) >>> 1;
    if (before(point(p, m))) a = m + 1;
    else b = m;
  }
  return { start: Number(p.getAttribute("data-start")) + Array.from(line.slice(0,a)).length, quote: line.slice(a,a+70) };
}

export function restorePosition(el: HTMLElement, paged: boolean, offset: number) {
  const p = Array.from(el.querySelectorAll("p[data-start]")).reverse().find(n => Number(n.getAttribute("data-start")) <= offset);
  if (!p?.firstChild || !el.clientWidth) return;
  const at = offset - Number(p.getAttribute("data-start"));
  const line = Array.from(p.textContent || "");
  const rect = point(p, line.slice(0,Math.min(at,Math.max(0,line.length-1))).join("").length);
  const frame = el.getBoundingClientRect();
  el.scrollTo(paged ? {
    top: 0, left: Math.floor((rect.left - frame.left + el.scrollLeft) / el.clientWidth) * el.clientWidth,
  } : { left: 0, top: rect.top - frame.top + el.scrollTop - 12 });
}

export function ReadAloud({ text }: { text: string }) {
  const generation = useRef(0);
  const [speaking, toggle] = useState(false);
  const [voices, setVoices] = useState<SpeechSynthesisVoice[]>([]);
  useEffect(() => {
    if (!window.speechSynthesis) return;
    const update = () => setVoices(speechSynthesis.getVoices().filter(v => v.localService));
    update();
    speechSynthesis.addEventListener("voiceschanged",update);
    return () => speechSynthesis.removeEventListener("voiceschanged",update);
  }, []);
  useEffect(() => { toggle(false); return () => { generation.current++; window.speechSynthesis?.cancel(); }; }, [text]);
  return <button className="btn" disabled={!voices.length || !text} title={!voices.length ? "当前设备未提供本地语音" : "使用设备本地语音"}
    onClick={() => {
      const session = ++generation.current;
      if (speaking) { speechSynthesis.cancel(); toggle(false); return; }
      const voice = voices.find(v => /^zh/i.test(v.lang)) ?? voices[0];
      const parts = text.match(/[\s\S]{1,160}/gu) || [];
      function read(index:number) {
        if (generation.current !== session) return;
        if (!parts[index]) { toggle(false); return; }
        const chunk = new SpeechSynthesisUtterance(parts[index]);
        chunk.voice = voice;
        chunk.onend = () => read(index+1);
        chunk.onerror = () => { if (generation.current === session) toggle(false); };
        speechSynthesis.speak(chunk);
      }
      toggle(true);
      read(0);
    }}>{speaking ? "停止朗读" : "朗读本章"}</button>;
}

export function ExportNotes({ records }: { records: {note?: string; quote?: string}[] }) {
  const [status, tell] = useState("");
  const markdown = () => records.map(m => [m.quote && "> " + m.quote.replaceAll("\n","\n> "), m.note].filter(Boolean).join("\n\n")).join("\n\n---\n\n");
  return <div className="work-actions">
    <button className="btn" disabled={!records.length} onClick={() => {
      const link = document.createElement("a");
      link.download = "阅读笔记.md";
      link.href = URL.createObjectURL(new Blob([markdown()],{type:"text/markdown;charset=utf-8"}));
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(link.href),30000);
    }}>导出已加载笔记</button>
    <button className="btn" disabled={!records.length} onClick={async () => {
      try { await navigator.clipboard.writeText(markdown()); tell("已复制"); }
      catch { tell("无法访问剪贴板，请使用导出"); }
    }}>复制 Markdown</button><small role="status">{status}</small>
  </div>;
}
