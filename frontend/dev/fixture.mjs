import { mkdtempSync, rmSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createCanvas, PDFDocument } from "@napi-rs/canvas";
import { createServer } from "node:http";
import { spawnSync } from "node:child_process";
import { posix as path } from "node:path";
import { randomUUID } from "node:crypto";

const tones = [
  ["#2675bc", "#c8ecff", "#759bc2", "#345980", "#14354d", "#388d9e"],
  ["#c56450", "#ffdb90", "#e68955", "#ab5542", "#432e40", "#db8052"],
  ["#594c91", "#fcbbce", "#9983ad", "#564b80", "#251c48", "#71628d"],
  ["#218eab", "#ffedc9", "#76afa6", "#33757d", "#104654", "#32b4b4"],
  ["#3f708d", "#e3ebbd", "#a3b79c", "#457b71", "#183f43", "#539180"],
  ["#26375e", "#ed939c", "#a86a84", "#613b66", "#151831", "#8e677d"],
];
function landscape(n) {
  const canvas = createCanvas(840, 600),
    g = canvas.getContext("2d"),
    [sky, haze, far, mid, near, lake] = tones[n % 6];
  let seed = 123 * n + 16;
  const rand = () => (seed = (seed * 16807) % 2147483647) / 2147483647;
  function gradient(y, h, a, b) {
    const gr = g.createLinearGradient(0, y, 0, y + h);
    gr.addColorStop(0, a);
    gr.addColorStop(1, b);
    g.fillStyle = gr;
    g.fillRect(0, y, 840, h);
  }
  gradient(0, 360, sky, haze);
  const sun = 130 + rand() * 580;
  g.fillStyle = "#fff9d9";
  g.beginPath();
  g.arc(sun, 115 + rand() * 80, 30 + rand() * 43, 0, 2 * Math.PI);
  g.fill();
  for (let i = 0; i < 70; i++) {
    g.fillStyle = "#fff5dd22";
    g.fillRect(rand() * 840, rand() * 265, rand() * 160, rand() * 4);
  }
  for (const [i, color] of [far, mid, near].entries()) {
    const phase = rand() * 8;
    let noise = 0;
    g.fillStyle = color;
    for (let x = 0; x < 840; x += 2) {
      noise = noise * 0.97 + rand() * 8 - 4;
      const y =
        225 +
        i * 54 +
        Math.sin(x / 103 + phase) * (90 - i * 27) +
        Math.cos(x / 37 + phase) * 16 +
        noise;
      g.fillRect(x, y, 2, 370 - y);
      if (i === 0 && y < 177) {
        g.fillStyle = "#ffffffac";
        g.fillRect(x, y, 2, (177 - y) * rand() * 0.6);
        g.fillStyle = far;
      }
    }
  }
  gradient(360, 240, lake, near);
  for (let i = 0; i < 2000; i++) {
    let x = rand() * 840;
    g.fillStyle = Math.abs(x - sun) < rand() * 80 ? "#fff1cd99" : "#d9f8ff33";
    g.fillRect(x, 360 + rand() * 240, rand() * 42, rand() * 2);
  }
  g.fillStyle = "#fff8de";
  const bx = 220 + rand() * 430;
  g.beginPath();
  g.moveTo(bx, 432);
  g.lineTo(bx, 375);
  g.lineTo(bx - 28, 432);
  g.fill();
  g.fillRect(bx - 32, 436, 48, 4);
  g.fillStyle = near;
  for (let i = 0; i < 65; i++) {
    const x = rand() * 210,
      h = (1 - x / 250) * rand() * 300 + 40;
    g.save();
    g.translate(n % 2 ? 840 - x : x, 610);
    for (let j = 1; j <= 6; j++) {
      g.beginPath();
      g.moveTo(0, -h + (j * h) / 9);
      g.lineTo((-h * j) / 37, -h + (j * h) / 9 + h * 0.34);
      g.lineTo((h * j) / 37, -h + (j * h) / 9 + h * 0.34);
      g.fill();
    }
    g.restore();
  }
  return canvas.toBuffer("image/jpeg", 83);
}

function seed() {
  const files = new Map(
    [
      "工作项目",
      "我的照片",
      "文档资料",
      "旅行影像",
      "电脑备份",
      "音乐收藏",
    ].map((v) => ["/" + v, null]),
  );
  const pics =
    "云上雪山 日落时分 暮色山谷 南方的海 青山如黛 湖畔晚霞 山间清晨 西岸落日 月光之下 海风与帆 林间小径 夜幕降临"
      .split(" ")
      .map((v, n) => {
        const data = landscape(n);
        files.set("/" + v + ".jpg", data);
        return data;
      });
  for (let i = 0; i < 254; i++)
    files.set("/我的照片/IMG_" + (1000 + i) + ".jpg", pics[i % 12]);
  const pdf = new PDFDocument();
  for (let n = 1; n <= 2; n++) {
    const g = pdf.beginPage(350, 450);
    g.font = "26px sans-serif";
    g.fillText("Drive / " + n, 40, 80);
    pdf.endPage();
  }
  files.set("/文档资料/行程.pdf", Buffer.from(pdf.close()));
  files.set(
    "/文档资料/旅行笔记.txt",
    Buffer.from("第一章 山间清晨\n出发去山谷。\n第二章 湖畔\n暮色中的帆船。"),
  );
  for (const [key, params] of [
    [
      "旅行影像/沿途.webm",
      [
        "testsrc2=size=480x320:rate=15",
        "-an",
        "-c:v",
        "libvpx",
        "-deadline",
        "realtime",
        "-f",
        "webm",
      ],
    ],
    ["音乐收藏/静音测试.wav", ["anullsrc", "-f", "wav"]],
  ]) {
    const [input, ...args] = params;
    const dir = mkdtempSync(join(tmpdir(), "drive-sample-"));
    const file = join(dir, "sample");
    try {
      const out = spawnSync(
        "ffmpeg",
        ["-v", "error", "-f", "lavfi", "-i", input, "-t", "9", ...args, file],
        { maxBuffer: 10 << 20 },
      );
      if (out.status === 0) files.set("/" + key, readFileSync(file));
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  }
  return files;
}

export async function upstream() {
  const files = seed(),
    token = randomUUID();
  const item = (k) => ({
    name: path.basename(k),
    is_dir: files.get(k) === null,
    size: files.get(k)?.length ?? 0,
    modified: "2026-12-10T10:09:00Z",
  });
  const server = createServer(async (req, res) => {
    if (req.headers.authorization !== token) return res.writeHead(401).end();
    const p = decodeURIComponent(new URL(req.url, "http://localhost").pathname);
    const send = (data) => res.end(JSON.stringify({ code: 200, data }));
    if (p === "/api/fs/add_offline_download")
      return send({ tasks: [{ id: "demo-task" }] });
    if (p === "/api/task/offline_download/info")
      return send({
        id: "demo-task",
        state: 2,
        progress: 100,
        total_bytes: 120,
      });
    if (p === "/api/me") return send({ id: 1, username: "demo" });
    if (p.startsWith("/p/")) {
      const b = files.get(p.slice(2));
      if (!b) return res.writeHead(404).end();
      const range = /^bytes=(\d+)-(\d*)$/.exec(req.headers.range ?? "");
      const start = Number(range?.[1] || 0),
        end = Math.min(b.length - 1, Number(range?.[2] || b.length - 1));
      if (start > end) return res.writeHead(416).end();
      res.setHeader("Accept-Ranges", "bytes");
      if (range) {
        res.statusCode = 206;
        res.setHeader("Content-Range", `bytes ${start}-${end}/${b.length}`);
      }
      res.setHeader("Content-Length", end - start + 1);
      return res.end(b.subarray(start, end + 1));
    }
    const chunks = [];
    for await (const c of req) chunks.push(c);
    const buf = Buffer.concat(chunks);
    if (p === "/api/fs/put") {
      files.set(decodeURIComponent(req.headers["file-path"]), buf);
      return send({});
    }
    const v = JSON.parse(buf.toString() || "{}");
    function change(src, dst, copy = false) {
      for (const [key, b] of [...files])
        if (key === src || key.startsWith(src + "/")) {
          if (!copy) files.delete(key);
          if (dst) files.set(dst + key.slice(src.length), b);
        }
    }
    switch (p) {
      case "/api/fs/list": {
        const list = [...files.keys()]
          .filter((k) => path.dirname(k) === v.path)
          .map(item);
        return send({
          content: list.slice((v.page - 1) * v.per_page, v.page * v.per_page),
          total: list.length,
        });
      }
      case "/api/fs/get":
        return files.has(v.path)
          ? send(item(v.path))
          : res.end(JSON.stringify({ code: 404, message: "not found" }));
      case "/api/fs/mkdir":
        files.set(v.path, null);
        break;
      case "/api/fs/rename":
        change(v.path, path.join(path.dirname(v.path), v.name));
        break;
      case "/api/fs/move":
      case "/api/fs/copy":
        for (const name of v.names)
          change(
            path.join(v.src_dir, name),
            path.join(v.dst_dir, name),
            p.endsWith("copy"),
          );
        break;
      case "/api/fs/remove":
        for (const name of v.names) change(path.join(v.dir, name));
        break;
      default:
        return res.writeHead(404).end();
    }
    send({});
  });
  await new Promise((resolve) => server.listen(0, "127.0.0.1", resolve));
  return {
    server,
    token,
    baseUrl: "http://127.0.0.1:" + server.address().port,
  };
}
