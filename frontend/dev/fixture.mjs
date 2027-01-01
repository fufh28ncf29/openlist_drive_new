import { mkdtempSync, rmSync, readFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { createCanvas, PDFDocument } from "@napi-rs/canvas";
import { createServer } from "node:http";
import { spawnSync } from "node:child_process";
import { posix as path } from "node:path";
import { randomUUID } from "node:crypto";

// Small synthetic objects with a distant xref. Serve only requested slices,
// so the fixture itself never needs a 140 MiB allocation.
function sparsePDF() {
  let head = "%PDF-1.4\n";
  const objects = [
    "<< /Type /Catalog /Pages 2 0 R >>",
    "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 240 320] /Resources << >> >>",
    "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 320 240] /Resources << >> >>",
  ];
  let table = "xref\n0 6\n0000000000 65535 f \n";
  for (let i = 0; i < objects.length; i++) {
    table += String(head.length).padStart(10, "0") + " 00000 n \n";
    head += (i + 1) + " 0 obj\n" + objects[i] + "\nendobj\n";
  }
  // An unused binary stream can be skipped via the xref. Whitespace between
  // objects would force the PDF lexer to scan every byte for its next token.
  const payload = 140 * 1024 * 1024;
  table += String(head.length).padStart(10, "0") + " 00000 n \n";
  head += "5 0 obj\n<< /Length " + payload + " >>\nstream\n";
  const at = head.length + payload;
  const suffix = "\nendstream\nendobj\n";
  const tail = suffix + table + "trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n" +
    (at + suffix.length) + "\n%%EOF\n";
  return {
    length: at + tail.length,
    subarray(begin, end) {
      if (end - begin > 1024 * 1024) return Buffer.alloc(0);
      const part = Buffer.alloc(end - begin, 32);
      if (begin < head.length) Buffer.from(head).copy(part, 0, begin);
      if (end > at) Buffer.from(tail).copy(part, Math.max(0, at - begin), Math.max(0, begin - at));
      return part;
    },
  };
}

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
  files.set("/音乐收藏/cover.jpg", pics[1]);
  files.set("/旅行影像/沿途.nfo", Buffer.from("<movie><title>沿途</title></movie>"));
  files.set("/旅行影像/沿途-poster.jpg", pics[0]);
  const pdf = new PDFDocument();
  for (let n = 1; n <= 2; n++) {
    const g = pdf.beginPage(350, 450);
    g.font = "26px sans-serif";
    g.fillText("Drive / " + n, 40, 80);
    pdf.endPage();
  }
  files.set("/文档资料/行程.pdf", Buffer.from(pdf.close()));
  files.set("/电脑备份/大图册.pdf", sparsePDF());
  files.set(
    "/文档资料/旅行笔记.txt",
    Buffer.from("第一章 山间清晨\n出发去山谷。\n" +
      Array.from({length:120}, (_,i) => (i+1) + " 沿着山谷行走，经过桥梁和湖泊。").join("\n") +
      "\n第二章 湖畔\n暮色中的帆船。"),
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
  const sample = files.get("/音乐收藏/静音测试.wav");
  if (sample) files.set("/音乐收藏/静音续曲.wav", sample);
  return files;
}

export async function upstream() {
  const files = seed(),
    token = randomUUID();
  let nextUserId = 3;
  const users = new Map([
    [1, { id: 1, username: "demo", password: "", base_path: "/", role: 2, disabled: false, permission: 65535, otp: false }],
    [2, { id: 2, username: "guest", password: "", base_path: "/", role: 1, disabled: false, permission: 0, otp: false }],
  ]);
  let nextMetaId = 2;
  const metas = new Map([
    [1, { id: 1, path: "/文档资料", password: "initial-meta-secret", p_sub: true, write: false, w_sub: false, hide: "", h_sub: false, readme: "默认文档说明", r_sub: false, header: "", header_sub: false }],
  ]);
  const settings = new Map([
    ["version", { key: "version", value: "v4.0.0-fixture", help: "", type: "string", options: "", group: 1, flag: 2, index: 0 }],
    ["site_title", { key: "site_title", value: "演示网盘", help: "展示在站点标题栏", type: "string", options: "", group: 1, flag: 0, index: 1 }],
    ["announcement", { key: "announcement", value: "欢迎使用", help: "支持 Markdown", type: "text", options: "", group: 1, flag: 0, index: 2 }],
    ["pagination_type", { key: "pagination_type", value: "all", help: "", type: "select", options: "all,pagination,load_more", group: 1, flag: 0, index: 3 }],
    ["package_download", { key: "package_download", value: "true", help: "允许浏览器打包下载", type: "bool", options: "", group: 4, flag: 0, index: 1 }],
    ["token", { key: "token", value: "super-secret-upstream-token", help: "", type: "string", options: "", group: 0, flag: 1, index: 0 }],
    ["customize_head", { key: "customize_head", value: "<script>alert(1)</script>", help: "", type: "text", options: "", group: 4, flag: 1, index: 2 }],
  ]);
  const driverList = {
    Local: { additional: [{ name: "root_folder_path", type: "string", required: true, default: "", options: "", help: "本机路径" }] },
    WebDav: { additional: [{ name: "address", type: "string", required: true, default: "", options: "", help: "以 https:// 开头的 WebDAV 地址" }, { name: "username", type: "string", required: true, default: "", options: "", help: "" }, { name: "password", type: "string", required: true, default: "", options: "", help: "建议使用专用应用密码" }, { name: "root_folder_path", type: "string", required: false, default: "/", options: "", help: "" }] },
    Crypt: { additional: [{ name: "remote_path", type: "string", required: true, default: "", options: "", help: "密文所在的源挂载绝对路径" }, { name: "password", type: "string", required: true, default: "", options: "", help: "rclone 兼容主密码" }] },
    Quark: { additional: [{ name: "cookie", type: "string", required: true, default: "", options: "", help: "夸克网页端会话 Cookie" }, { name: "root_folder_id", type: "string", required: false, default: "0", options: "", help: "" }] },
    ExperimentalCustom: { additional: [{ name: "endpoint", type: "string", required: true, default: "", options: "", help: "" }] },
  };
  const item = (k) => ({
    name: path.basename(k),
    is_dir: files.get(k) === null,
    size: files.get(k)?.length ?? 0,
    modified: "2026-12-10T10:09:00Z",
    mount_details: k === "/文档资料" ? {total_space: 1073741824, used_space: 268435456, free_space: 805306368} : undefined,
  });
  const shares = new Map();
  const server = createServer(async (req, res) => {
    if (req.headers.authorization !== token) return res.writeHead(401).end();
    const u = new URL(req.url, "http://localhost");
    const p = decodeURIComponent(u.pathname);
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
    if (p === "/api/me") {
      const me = users.get(1);
      return send({ id: me.id, username: me.username, role: me.role, base_path: me.base_path, permission: me.permission });
    }
    if (p === "/api/admin/driver/names") return send(Object.keys(driverList));
    if (p === "/api/admin/driver/list") return send(driverList);
    if (p === "/api/public/offline_download_tools") return send(["SimpleHttp", "aria2"]);
    if (p === "/api/public/archive_extensions") return send([".7z", ".gz", ".rar", ".tar", ".zip"]);
    if (p === "/api/admin/index/progress") return send({ obj_count: 274, is_done: true, last_done_time: "2026-12-30T00:00:00Z", error: "" });
    if (p === "/api/admin/index/build" || p === "/api/admin/index/update" || p === "/api/admin/index/stop" || p === "/api/admin/index/clear") return send(null);
    if (p === "/api/admin/storage/list") return send({ content: [], total: 0 });
    if (p === "/api/admin/storage/load_all") return send(null);
    if (p === "/api/admin/user/list") {
      const list = [...users.values()];
      return send({ content: list, total: list.length });
    }
    if (p === "/api/admin/user/get") {
      const found = users.get(Number(u.searchParams.get("id")));
      return found ? send(found) : res.end(JSON.stringify({ code: 404, message: "not found" }));
    }
    if (p === "/api/admin/meta/list") {
      const list = [...metas.values()];
      return send({ content: list, total: list.length });
    }
    if (p === "/api/admin/meta/get") {
      const found = metas.get(Number(u.searchParams.get("id")));
      return found ? send(found) : res.end(JSON.stringify({ code: 404, message: "not found" }));
    }
    if (p === "/api/admin/setting/list") return send([...settings.values()]);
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
      case "/api/share/list":
        return send({ content: [...shares.values()], total: shares.size });
      case "/api/share/create": {
        const link = { id: "test-link", creator: users.get(1).username, files: v.files, expires: v.expires };
        shares.set(link.id, link);
        return send(link);
      }
      case "/api/share/get":
        return send(shares.get(u.searchParams.get("id")));
      case "/api/share/delete":
        shares.delete(u.searchParams.get("id"));
        return send({});
      case "/api/admin/user/create": {
        const id = nextUserId++;
        users.set(id, { ...v, id, role: 0, password: v.password || "" });
        return send({ id });
      }
      case "/api/admin/user/update": {
        const old = users.get(Number(v.id));
        if (!old) return res.end(JSON.stringify({ code: 404, message: "not found" }));
        users.set(old.id, { ...old, ...v, role: old.role, password: v.password || old.password });
        return send({});
      }
      case "/api/admin/user/delete": {
        users.delete(Number(u.searchParams.get("id")));
        return send({});
      }
      case "/api/admin/meta/create": {
        const id = nextMetaId++;
        metas.set(id, { ...v, id });
        return send({ id });
      }
      case "/api/admin/meta/update": {
        const old = metas.get(Number(v.id));
        if (!old) return res.end(JSON.stringify({ code: 404, message: "not found" }));
        metas.set(old.id, { ...old, ...v });
        return send({});
      }
      case "/api/admin/meta/delete": {
        metas.delete(Number(u.searchParams.get("id")));
        return send({});
      }
      case "/api/admin/setting/save": {
        for (const item of Array.isArray(v) ? v : []) {
          const old = settings.get(item.key);
          if (old) settings.set(item.key, { ...old, value: String(item.value ?? "") });
        }
        return send({});
      }
      case "/api/fs/search": {
        const hits = [...files.keys()].filter(k => k.startsWith(v.parent) &&
          path.basename(k).toLowerCase().includes(v.keywords.toLowerCase()));
        return send({
          total: hits.length,
          content: hits.slice((v.page - 1) * v.per_page, v.page * v.per_page)
            .map(k => ({ ...item(k), parent: path.dirname(k) })),
        });
      }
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
        return v.path === "/" ? send({name: "/", is_dir: true}) : files.has(v.path)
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
