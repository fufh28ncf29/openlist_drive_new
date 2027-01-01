import { createServer } from "node:http";
import { photoRows, uniqueItems } from "../src/photoRows";
import { test, expect, type Page } from "@playwright/test";
const button = (p: Page, name: string) =>
  p.getByRole("button", { name, exact: true });
const entry = (p: Page, name: string) =>
  p.locator(`.entry[aria-label="${name}"]`);
const errors = new WeakMap<Page, string[]>();
test.beforeEach(async ({ page: p }) => {
  const list: string[] = [];
  errors.set(p, list);
  p.on("pageerror", (e) => list.push(e.message));
  p.on("response", (r) => {
    if (r.status() >= 400 && !r.url().includes("/thumbnail?"))
      list.push(r.status() + " " + new URL(r.url()).pathname);
  });
  await p.goto("/");
  await expect(entry(p, "我的照片")).toBeVisible();
});
test.afterEach(async ({ page: p }) => {
  expect(errors.get(p)).toEqual([]);
});
async function fits(p: Page) {
  await expect
    .poll(() =>
      p.evaluate(() =>
        [
          document.documentElement,
          ...document.querySelectorAll(
            "main,.tools,.top,.page-title,.scroll,.tabs,dialog[open]",
          ),
        ]
          .filter((el) => el.scrollWidth > el.clientWidth + 2)
          .map((e) => e.className || e.tagName),
      ),
    )
    .toEqual([]);
}
test("responsive, density, context selection, keyboard, search & image preview", async ({
  page: p,
}) => {
  await expect(p.locator(".thumb img").first()).toBeVisible();
  await fits(p);
  const f = entry(p, "我的照片");
  await f.click({ button: "right" });
  await expect(f).toHaveAttribute("aria-pressed", "true");
  await expect(button(p, "打开文件夹")).toBeVisible();
  await p.keyboard.press("Escape");
  await entry(p, "文档资料").click({ modifiers: ["Control"] });
  await f.press("Shift+F10");
  await expect(p.getByRole("dialog")).toHaveAccessibleName("已选 2 项");
  await p.keyboard.press("Escape");
  const w = (await f.boundingBox())!.width;
  await p.getByRole("slider", { name: "缩略图大小" }).first().press("End");
  await expect
    .poll(async () => (await f.boundingBox())!.width)
    .toBeGreaterThan(w);
  await button(p, "列表视图").click();
  await expect(p.locator(".list-mode")).toBeVisible();
  await button(p, "网格视图").click();
  await p.getByRole("slider").first().press("Home");
  await entry(p, "云上雪山.jpg").click();
  await expect(p.locator(".preview img")).toBeVisible();
  await button(p, "放大").click();
  await button(p, "适应窗口").click();
  await p.keyboard.press("ArrowRight");
  await expect(p.locator(".preview header")).toContainText("南方的海");
  await p.keyboard.press("Escape");
  await p.keyboard.press("Control+k");
  await expect(p.getByLabel("搜索文件")).toBeFocused();
  await p.keyboard.type("jpg");
  await p.keyboard.press("Enter");
  await expect(p.locator("h1")).toContainText("jpg");
  await expect(entry(p, "云上雪山.jpg")).toBeVisible();
});
test("254 files append and restore scroll position", async ({ page: p }) => {
  await entry(p, "我的照片").click();
  await expect(entry(p, "IMG_1000.jpg")).toBeVisible();
  const el = p.locator(".scroll");
  for (let n = 0; n < 2; n++) {
    const height = await el.evaluate((e) => e.scrollHeight);
    await el.evaluate((e) => (e.scrollTop = e.scrollHeight));
    await expect
      .poll(() => el.evaluate((e) => e.scrollHeight))
      .toBeGreaterThan(height);
  }
  await el.evaluate((e) => (e.scrollTop = e.scrollHeight));
  await expect(entry(p, "IMG_1253.jpg")).toBeVisible();
  const names = await p
    .locator(".entry")
    .evaluateAll((els) => els.map((e) => e.ariaLabel));
  expect(names).toEqual([...names].sort());
  const y = await el.evaluate((e) => e.scrollTop);
  await button(p, "后退").click();
  await expect(entry(p, "我的照片")).toBeVisible();
  await button(p, "前进").click();
  await expect.poll(() => el.evaluate((e) => e.scrollTop)).toBeCloseTo(y, 0);
  await expect(entry(p, "IMG_1253.jpg")).toBeVisible();
});
test("create, rename, upload and confirm deletion through Go", async ({
  page: p,
}) => {
  await button(p, "新建文件夹").click();
  const dialog = p.getByRole("dialog");
  await dialog.getByLabel("名称").fill("测试目录");
  await dialog.getByRole("button", { name: "新建文件夹" }).click();
  await entry(p, "测试目录").press("F2");
  await dialog.getByLabel("名称").fill("验收目录");
  await dialog.getByRole("button", { name: "重命名" }).click();
  await entry(p, "验收目录").click();
  await p.locator("input[type=file]").setInputFiles({
    name: "测试.txt",
    mimeType: "text/plain",
    buffer: Buffer.from("OpenList Drive"),
  });
  await entry(p, "测试.txt").click();
  await expect(p.locator(".reader")).toContainText("OpenList Drive");
  await p.keyboard.press("Escape");
  await button(p, "后退").click();
  await entry(p, "验收目录").click({ button: "right" });
  await button(p, "永久删除…").click();
  await expect(dialog).toContainText("无法撤销");
  await button(p, "永久删除").click();
  await expect(dialog).toHaveCount(0);
  await expect(entry(p, "验收目录")).toHaveCount(0);
});
test("PDF renders both pages inline", async ({ page: p }) => {
  await entry(p, "文档资料").click();
  await entry(p, "行程.pdf").click();
  await expect(p.locator(".pdf canvas")).toBeVisible();
  await button(p, "下一页").click();
  await expect(p.locator(".pdf")).toContainText("2 / 2");
});
test.describe("touch", () => {
  test.use({
    hasTouch: true,
    isMobile: true,
    viewport: { width: 390, height: 844 },
  });
  test("long press, swipe, fold, landscape and tablet layout", async ({
    page: p,
  }) => {
    const c = await p.context().newCDPSession(p);
    const touch = (
      type: "touchStart" | "touchEnd" | "touchMove",
      x = 0,
      y = 0,
    ) =>
      c.send("Input.dispatchTouchEvent", {
        type,
        touchPoints: type === "touchEnd" ? [] : [{ x, y }],
      });
    const b = (await entry(p, "我的照片").boundingBox())!;
    await touch("touchStart", b.x + b.width / 2, b.y + b.height / 2);
    await expect(button(p, "打开文件夹")).toBeVisible();
    await touch("touchEnd");
    await p.keyboard.press("Escape");
    await entry(p, "云上雪山.jpg").tap();
    await expect(p.locator(".preview img")).toBeVisible();
    await touch("touchStart", 300, 390);
    await touch("touchMove", 90, 390);
    await touch("touchEnd");
    await expect(p.locator(".preview header")).toContainText("南方的海");
    await button(p, "关闭预览").tap();
    for (const [width, height] of [
      [320, 720],
      [390, 844],
      [844, 390],
      [820, 1180],
      [1920, 1080],
    ]) {
      await p.setViewportSize({ width, height });
      await fits(p);
      await expect(entry(p, "我的照片")).toBeVisible();
    }
  });
  test("audio player and tabs never overlap", async ({ page: p }) => {
    await entry(p, "音乐收藏").tap();
    await entry(p, "静音测试.wav").tap();
    const audio = p.locator(".audio-bar");
    await expect(audio).toBeVisible();
    await expect
      .poll(() =>
        p
          .locator("audio")
          .evaluate((el) => (el as HTMLAudioElement).readyState),
      )
      .toBeGreaterThan(1);
    await fits(p);
    const a = (await audio.boundingBox())!,
      tabs = (await p.locator(".tabs").boundingBox())!;
    expect(a.y + a.height).toBeLessThanOrEqual(tabs.y + 1);
  });
});
test("open source management before adding a book directory", async ({page:p}) => {
  await button(p, "图书中心").click();
  await p.locator(".center-empty-actions").getByRole("button", {name:"书源管理"}).click();
  await expect(p.getByText(/加入书架，请先在图书中心添加目录/)).toBeVisible();
  await expect(button(p,"检查书源")).toBeVisible();
  await p.keyboard.press("Escape");
  await expect(button(p,"添加第一个目录")).toBeVisible();
});

for (const [title, path] of [
  ["时光相册", "/我的照片"],
  ["视界影院", "/旅行影像"],
  ["图书中心", "/文档资料"],
  ["音乐中心", "/音乐收藏"],
]) {
  test("scan and open " + title, async ({ page: p }) => {
    const reads: string[] = [];
    p.on("request", r => { if (r.method() === "GET") reads.push(r.url()); });
    await button(p, title).click();
    await button(p, "添加目录").click();
    await p.getByPlaceholder("/我的照片").fill(path);
    if (title === "视界影院")
      await p.locator("select[name=kind]").selectOption("movies");
    const started = Date.now();
    await button(p, "添加并扫描").click();
    const first = p.locator(title === "时光相册" ? ".collection [data-photo]" : ".collection button").first();
    await expect(first).toBeVisible({ timeout: 16000 });
    if (title === "时光相册") {
      await expect(first.locator("img")).toBeVisible();
      await first.locator("img").evaluate((img:HTMLImageElement) => img.decode());
      console.log("fixture photo add to first tile decoded ms", Date.now() - started);
      expect(reads.some(u => u.includes("/thumbnail?") && u.includes("load=visible"))).toBeTruthy();
      expect(reads.filter(u => /\/files\/[^/?]+$/.test(u))).toHaveLength(0);
      const grid = p.locator(".collection.photos");
      await expect(grid).toHaveAttribute("data-count", "100");
      const initial = await first.getAttribute("data-photo");
      expect(await grid.locator("[data-photo]").count()).toBeLessThan(100);
      await grid.evaluate(el => el.parentElement!.scrollTop = el.scrollHeight);
      await expect(grid).toHaveAttribute("data-count", "200");
      await expect(first).not.toHaveAttribute("data-photo", initial!);
      const initialURL = reads.find(u=>u.includes("/thumbnail?"));
      const before = reads.filter(u=>u===initialURL).length;
      const returning = Date.now();
      await grid.evaluate(el => el.parentElement!.scrollTop = 0);
      await expect(first).toHaveAttribute("data-photo", initial!);
      await first.locator("img").evaluate((img:HTMLImageElement) => img.decode());
      console.log("fixture warm return to decoded tile ms", Date.now()-returning);
      expect(reads.filter(u=>u===initialURL)).toHaveLength(before);
      expect(
        (await p.locator(".collection [data-photo]").nth(4).boundingBox())!.y,
      ).toEqual((await first.boundingBox())!.y);
    }
    if (title === "时光相册") {
      const group = p.locator(".photo-pick-group").first();
      await group.click();
      await expect(group).toHaveAttribute("aria-pressed", "true");
      await expect(first).toHaveAttribute("aria-pressed", "true");
      await button(p, "取消选择").click();
      await expect(first).toHaveAttribute("aria-pressed", "false");
      await button(p, "按月查看").click();
      await p.locator("dialog .action").nth(1).click();
      await button(p, "选择照片").click();
      await first.click();
      await button(p, "收藏").click();
      await expect(button(p, "选择照片")).toBeVisible();
      await p.getByLabel("内容筛选").selectOption("favorite");
      await expect(p.locator(".collection.photos [data-photo]")).toHaveCount(1);
    }
    if (title === "视界影院") {
      await expect(first.locator("img")).toBeVisible();
      await button(p, "命名与刮削").click();
      await button(p, "按已保存策略预览本目录").click();
      await expect(button(p, "返回策略")).toBeVisible();
      await expect(p.locator(".cinema-plan-row").first()).toContainText("本地 NFO");
      await button(p, "只更新资料，不改名或写回").click();
      await expect(button(p, "返回策略")).toHaveCount(0);
      await p.locator(".library-card>.icon").first().click();
      await button(p, "标记已看").click();
      await expect(button(p, "取消已看")).toBeVisible();
      await p.keyboard.press("Escape");
    }
    if (title === "图书中心") {
      await p.getByText("旅行笔记", { exact: true }).click();
      await expect(p.locator(".reader")).toContainText("山谷");
      const reader = p.locator(".reader");
      await button(p, "沉浸阅读").click();
      await expect(reader).toHaveClass(/is-focus/);
      await button(p, "下一页").click();
      await expect.poll(() => reader.evaluate(el => el.scrollLeft)).toBeGreaterThan(0);
      await p.keyboard.press("ArrowLeft");
      await expect.poll(() => reader.evaluate(el => el.scrollLeft)).toBe(0);
      await p.keyboard.press("ArrowRight");
      await button(p, "退出沉浸").click();
      await button(p, "切换滚动").click();
      await expect.poll(() => reader.evaluate(el => el.scrollTop)).toBeGreaterThan(0);
      await button(p, "切换分页").click();
      await expect.poll(() => reader.evaluate(el => el.scrollLeft)).toBeGreaterThan(0);
      const saving = p.waitForRequest(r => r.method() === "PUT" && r.url().endsWith("/progress"));
      await button(p, "保存进度").click();
      expect((await saving).postDataJSON().offset).toBeGreaterThan(0);
      await expect(p.getByText("已保存进度")).toBeVisible();
      await button(p, "书签").click();
      await p.getByPlaceholder("备注（可选）").fill("沿途记录");
      await button(p, "添加书签").click();
      await expect(button(p, "沿途记录")).toBeVisible();
      await p.keyboard.press("Escape");
      await button(p, "书源管理").click();
      await p.locator("dialog input[type=file]").setInputFiles({
        name: "demo.json",
        mimeType: "application/json",
        buffer: Buffer.from(
          JSON.stringify([
            {
              name: "不完整示例",
              baseUrl: "https://example.org",
              enabled: true,
              rules: {},
            },
          ]),
        ),
      });
      await button(p, "检查书源").click();
      await expect(button(p, "导入书源")).toBeDisabled();
      await p.getByLabel("选择书源 不完整示例").check();
      await button(p, "导入书源").click();
      await expect(p.locator(".source-inspections")).toHaveCount(0);
      await expect(p.getByText(/不支持的规则 ·/)).toBeVisible();
      await p.keyboard.press("Escape");
      await p.getByText("旅行笔记", { exact: true }).click();
      await expect.poll(() => reader.evaluate(el => el.scrollLeft)).toBeGreaterThan(0);
    } else {
      if (title === "音乐中心") await expect(first.locator(".music-cover img")).toBeVisible();
      await first.click();
    }
    if (title === "时光相册")
      await expect(p.locator(".preview img")).toBeVisible();
    if (title === "图书中心")
      await expect(p.locator(".reader,.pdf canvas").first()).toBeVisible();
    if (title === "音乐中心") {
      await expect(p.locator(".audio-bar")).toBeVisible();
      await expect(p.locator(".mini-art img")).toBeVisible();
      await button(p, "当前播放队列").click();
      await button(p, "顺序播放").click();
      await expect(button(p, "列表循环")).toBeVisible();
      await p.keyboard.press("Escape");
      await button(p, "歌词").click();
      await expect(p.getByText("暂无歌词")).toBeVisible();
      expect(reads.some(u => u.includes("lyrics?source=online"))).toBeFalsy();
      await p.route("**/lyrics?source=online", route => route.fulfill({json:{data:{
        source:"lrclib", lines:[{startMs:0,text:"湖面"},{startMs:5000,text:"远山"}]
      }}}));
      p.once("dialog", d => d.accept());
      await p.getByLabel("自动联网补词").check();
      await expect(button(p,"湖面")).toBeVisible();
      await p.locator(".audio-bar audio").evaluate((audio:HTMLAudioElement) => {
        audio.pause();
        Object.defineProperty(audio,"currentTime",{value:6,configurable:true});
        audio.dispatchEvent(new Event("timeupdate"));
      });
      await expect(button(p,"远山")).toHaveAttribute("aria-current","true");
      await p.getByLabel("自动联网补词").uncheck();
      await p.keyboard.press("Escape");
      await p.locator(".library-card>.icon").first().click();
      await p.getByPlaceholder("歌单名称").fill("旅行");
      await button(p, "新建歌单").click();
      await expect(p.getByText("旅行 · 1")).toBeVisible();
      await p.keyboard.press("Escape");
      await p.setViewportSize({ width: 390, height: 844 });
      await fits(p);
    }
    if (title === "视界影院") {
      const video = p.locator("video");
      await expect
        .poll(() => video.evaluate((v) => (v as HTMLVideoElement).readyState))
        .toBeGreaterThan(1);
      await video.evaluate((v) => {
        (v as HTMLVideoElement).currentTime = 4;
      });
      await expect
        .poll(() => video.evaluate((v) => (v as HTMLVideoElement).currentTime))
        .toBeGreaterThanOrEqual(4);
    }
  });
}

test("source preview handles mixed Legado input without writing or requesting a site", async ({page:p}) => {
  const calls: string[] = [];
  p.on("request", req => {
    if (/example\.org|book-sources\/import/.test(req.url())) calls.push(req.url());
  });
  await button(p, "图书中心").click();
  await button(p, "书源管理").click();
  await button(p, "粘贴 JSON").click();
  const source = {
    bookSourceName: "示例甲", bookSourceUrl: "https://books.example.org", enabled: true,
    searchUrl: "/search?q={{key}}",
    ruleSearch: { bookList: "$.items[*]", name: "$.title##前缀", bookUrl: "$.url" },
    ruleToc: { chapterList: "$.rows", chapterName: "$.name", chapterUrl: "$.url" },
    ruleContent: { content: "$.body" },
  };
  await p.getByLabel("书源 JSON 内容").fill(JSON.stringify([source,
    {...source, bookSourceName: "示例乙"},
    {...source, bookSourceName: "脚本示例", bookSourceUrl: "https://other.example.org", jsLib: "blocked"},
  ]));
  await button(p,"检查书源").click();
  await expect(p.getByText("共 3 个 · 规则兼容 2 个")).toBeVisible();
  await expect(p.getByLabel("选择书源 示例甲")).toBeChecked();
  await expect(p.getByLabel("选择书源 示例乙")).toBeDisabled();
  await expect(p.getByLabel("选择书源 脚本示例")).not.toBeChecked();
  await p.setViewportSize({width: 390, height: 844});
  await fits(p);
  await p.getByLabel("书源 JSON 内容").fill("[]");
  await expect(button(p,"导入书源")).toHaveCount(0);
  expect(calls).toHaveLength(0);
});

test("choose an edition after comparing source samples without subscribing", async ({page:p}) => {
  const sources = ["a","b"].map(id => ({
    id, rev:"1", name:"书站" + id, enabled:true, unsupported:[], baseUrl:"https://"+id+".example.org",
  }));
  let samples = 0, subscriptions = 0;
  p.on("request",r=>{ if (r.url().endsWith("/subscribe")) subscriptions++; });
  await p.route("**/book-sources?*", route=>route.fulfill({json:{data:{items:sources}}}));
  await p.route("**/book-sources/*/search?*", route=>{
    const id = new URL(route.request().url()).pathname.split("/").at(-2);
    return route.fulfill({json:{data:{items:[{key:id,title:"样书",author:"示例作者"}]}}});
  });
  await p.route("**/book-sources/*/sample", route=>{
    samples++;
    const id = route.request().postDataJSON().key;
    return route.fulfill({json:{data:{chapter:"开篇",count:2,latest:"尾声",excerpt:"试读段落"+id}}});
  });
  await button(p,"图书中心").click();
  await button(p,"搜书").click();
  const search = p.getByRole("dialog",{name:"搜书"});
  await search.getByLabel("搜书关键词").fill("样书");
  await search.getByRole("button",{name:"搜书",exact:true}).click();
  await expect(p.locator(".novel-hit")).toHaveCount(1);
  await expect(p.locator(".novel-hit")).toContainText("2 源");
  await p.locator(".novel-hit").click();
  const choice = p.getByLabel("切换试读书源");
  const first = await choice.locator("option").first().innerText();
  await button(p,"试读首章").click();
  await expect(p.locator(".novel-excerpt")).toContainText(first.includes("书站a") ? "试读段落a" : "试读段落b");
  await choice.selectOption("1");
  await expect(p.locator(".novel-excerpt")).toHaveCount(0);
  await button(p,"试读首章").click();
  await expect(p.locator(".novel-excerpt")).toContainText(first.includes("书站a") ? "试读段落b" : "试读段落a");
  await p.setViewportSize({width:390,height:844});
  await fits(p);
  expect(samples).toBe(2);
  expect(subscriptions).toBe(0);
});

test("reading shelf opens saved text and jumps through a filtered chapter list", async ({page:p}) => {
  await button(p,"图书中心").click();
  await button(p,"在读").click();
  await button(p,"切换列表书架").click();
  await p.locator(".shelf-line").filter({hasText:"旅行笔记"}).click();
  await expect(p.locator("article.reader")).toContainText("山谷");
  await button(p,"目录").click();
  await p.getByLabel("搜索已加载章节").fill("湖畔");
  await expect(p.locator(".toc-jump")).toHaveCount(1);
  const saved = p.waitForResponse(r=>r.request().method()==="PUT" && r.url().endsWith("/progress") &&
    r.request().postDataJSON()?.chapterId==="2", {timeout:8000});
  await p.locator(".toc-jump").click();
  await expect(p.locator("article.reader")).toContainText("帆船");
  expect((await saved).status()).toBe(200);
  await p.keyboard.press("Escape");
  await p.locator(".shelf-line").filter({hasText:"旅行笔记"}).click();
  await expect(p.locator("article.reader")).toContainText("帆船");
});

test("play a folder beyond the loaded group without scrolling", async ({page:p}) => {
  await p.route("**/music/tracks?*", async route => {
    const path = new URL(route.request().url());
    if (!path.searchParams.has("groupKey")) return route.continue();
    path.searchParams.set("limit","1");
    await route.fulfill({response: await route.fetch({url: path.href})});
  });
  await button(p, "音乐中心").click();
  await p.getByRole("tab", { name: /按文件夹/ }).click();
  await p.locator(".music-center-wrap .indexed-row").first().click();
  await expect(p.getByRole("dialog").getByText("加载更多")).toBeVisible();
  const appended = p.waitForResponse(r => r.url().endsWith("/music/queue/actions") &&
    r.request().postDataJSON()?.action === "append");
  await button(p,"播放全部").click();
  expect((await appended).status()).toBe(200);
  await button(p,"当前播放队列").click();
  await expect(p.locator(".playback-queue .work-row")).toHaveCount(2);
  await button(p,"定位当前曲目").click();
  await expect(p.locator(".playback-queue [data-current=true]")).toContainText("静音测试");
  await p.keyboard.press("Escape");
  await expect(p.locator("audio")).toHaveCount(1);
});

test("cinema filters seasons and titles without changing the selected file", async ({page:p}) => {
  await p.route("**/cinema/titles/*/episodes?*", async route => {
    const path = new URL(route.request().url());
    const id = path.pathname.split("/").at(-2);
    const response = await route.fetch();
    const body = await response.json();
    body.data.items = [
      {fileId:id,season:1,number:1,title:"序章",watched:false},
      {fileId:"fixture-b",season:2,number:1,title:"山路",watched:false},
      {fileId:"fixture-c",season:2,number:2,title:"日落",watched:true},
    ];
    await route.fulfill({response,json:body});
  });
  await button(p,"视界影院").click();
  await button(p,"影片详情").click();
  await p.getByLabel("按季筛选").selectOption("2");
  await expect(p.locator(".film-ep-chip")).toHaveCount(2);
  await p.getByLabel("搜索已加载剧集").fill("日落");
  await expect(p.locator(".film-ep-chip")).toHaveCount(1);
  await expect(p.locator(".film-ep-chip")).toHaveAttribute("title",/日落/);
  await expect(p.locator(".film-ep-chip")).toHaveAttribute("aria-pressed","false");
  await p.setViewportSize({width:390,height:844});
  await fits(p);
});

test("music list paints rows past 17 and across cursor pages", async ({ page: p }) => {
  await p.route("**/music/tracks?*", async route => {
    const url = new URL(route.request().url());
    const start = Number(url.searchParams.get("cursor") || 0);
    url.searchParams.delete("cursor");
    const response = await route.fetch({url: url.href});
    const json = await response.json();
    const seed = json.data.items[0];
    if (!seed) return route.fulfill({ response });
    json.data.items = Array.from({length: start ? 45 : 100}, (_, i) => ({
      ...seed, id: "fixture-" + (start+i), title: "曲目 " + (start+i+1), name: "曲目 " + (start+i+1),
    }));
    json.data.next = start ? undefined : "100";
    await route.fulfill({ response, json });
  });
  await button(p, "音乐中心").click();
  const grid = p.locator(".collection.music");
  await expect(grid.getByText("曲目 1", {exact:true})).toBeVisible();
  const viewport = p.locator(".scroll").filter({has:grid}).last();
  const jump = async (n:number) => {
    await viewport.evaluate((el, index) => { el.scrollTop = (index-1)*66; }, n);
    await expect(grid.getByText("曲目 " + n, {exact:true})).toBeInViewport();
    expect(await grid.locator(".music-row").count()).toBeLessThan(55);
  };
  await jump(18);
  await jump(77);
  await jump(98);
  await expect.poll(() => viewport.evaluate(el=>el.scrollHeight)).toBeGreaterThan(140*66);
  await jump(145);
  await p.setViewportSize({ width: 390, height: 844 });
  await jump(104);
  await jump(1);
});

test("reopen playing song without restarting the audio", async ({page:p}) => {
  await button(p,"音乐中心").click();
  const row = p.locator(".music-row-main").first();
  await row.click();
  const audio = p.locator(".mini-player audio");
  await expect.poll(() => audio.evaluate((a:HTMLAudioElement)=>a.readyState)).toBeGreaterThan(0);
  await audio.evaluate((a:HTMLAudioElement)=>{a.pause(); a.currentTime=3; a.dataset.preserved="yes";});
  await row.click();
  const stage = p.getByRole("dialog",{name:"沉浸播放"});
  await expect(stage).toBeVisible();
  await expect(stage.locator(".lyrics-shell")).toBeVisible();
  await p.keyboard.press("Escape");
  await p.locator(".mini-title-btn").click();
  await expect(stage).toBeVisible();
  await expect(audio).toHaveAttribute("data-preserved","yes");
  expect(await audio.evaluate((a:HTMLAudioElement)=>a.currentTime)).toBeCloseTo(3,1);
  await p.setViewportSize({width:390,height:844});
  await fits(p);
  await stage.getByRole("button",{name:"收起播放器"}).click();
  await fits(p);
  await p.locator(".mini-art").click();
  await expect(stage).toBeVisible();
  await stage.getByRole("button",{name:"查看播放队列"}).click();
  await p.getByRole("dialog",{name:"播放队列"}).getByRole("button",{name:/静音测试/}).click();
  await expect(stage).toBeVisible();
  await expect(audio).toHaveAttribute("data-preserved","yes");
  await expect(p.locator("audio")).toHaveCount(1);
});

test("theme, direct diagnostics export, task history", async ({ page: p }) => {
  await p.evaluate(() => {
    Object.defineProperty(window, "showSaveFilePicker", { value: undefined });
  });
  await button(p, "偏好设置").click();
  await button(p, "深色").click();
  await expect(p.locator("html")).toHaveAttribute("data-theme", "dark");
  const saved = p.waitForEvent("download", { timeout: 9000 });
  await button(p, "导出脱敏诊断日志").click();
  const file = await saved;
  expect(file.suggestedFilename()).toMatch(/\.zip$/i);
  expect(await file.failure()).toBeNull();
  await p.keyboard.press("Escape");
  await button(p, "传输任务").click();
  await expect(
    p.locator(".task").filter({ hasText: "导出诊断" }).first(),
  ).toContainText("已完成");
});
test("favorite, copy into directory, open and remove favorite", async ({
  page: p,
}) => {
  const name = "云上雪山.jpg";
  await entry(p, name).click({ button: "right" });
  await button(p, "添加收藏").click();
  await expect(p.getByRole("dialog")).toHaveCount(0);
  await button(p, "我的收藏").click();
  await entry(p, name).click({ button: "right" });
  await button(p, "取消收藏").click();
  await expect(entry(p, name)).toHaveCount(0);
  await button(p, "全部文件").click();
  await entry(p, name).click({ button: "right" });
  await button(p, "复制到…").click();
  await entry(p, "工作项目").click();
  await expect(p.locator("h1")).toHaveText("工作项目");
  await p.getByText(/复制到这里/).click();
  await entry(p, name).click();
  await expect(p.locator(".preview img")).toBeVisible();
});

test("manual sync dry run, conflict list and metadata settings", async ({
  page: p,
}) => {
  await button(p, "同步中心").click();
  await button(p, "新建同步").click();
  await p.getByLabel("规则名称").fill("验收");
  await p.getByLabel("站点目录").fill("/文档资料");
  await button(p, "保存规则").click();
  await button(p, "预演").click();
  await expect(p.getByRole("dialog")).toContainText("行程.pdf");
  await p.keyboard.press("Escape");
  await button(p, "冲突").click();
  await expect(p.getByText("暂无冲突")).toBeVisible();
  await p.keyboard.press("Escape");
  await button(p, "跨设备数据").click();
  await expect(p.getByLabel("设备编号")).toBeVisible();
  await p.keyboard.press("Escape");
  await button(p, "新建传输").click();
  await p.getByLabel("本地文件相对路径").fill("local.txt");
  await p.getByLabel("站点文件完整路径").fill("/文档资料/旅行笔记.txt");
  await button(p, "提交传输").click();
  await button(p, "传输任务").click();
  await expect(
    p.locator(".task").filter({ hasText: "传输文件" }).first(),
  ).toContainText("已完成");
});

test("register and unlink a NAS without contacting it, submit local offline task", async ({
  page: p,
}) => {
  await button(p, "NAS 管理").click();
  await button(p, "连接 NAS").click();
  await p.getByLabel("设备名称").fill("测试设备");
  await p.getByLabel("服务地址").fill("https://test.invalid");
  await button(p, "保存设备").click();
  await expect(p.getByText("测试设备")).toBeVisible();
  await button(p, "管理服务").click();
  await expect(p.getByLabel("动态验证码")).toBeVisible();
  await p.keyboard.press("Escape");
  p.once("dialog", (d) => d.accept());
  await button(p, "解绑").click();
  await expect(p.getByText("测试设备")).toHaveCount(0);
  await p.setViewportSize({ width: 390, height: 844 });
  await button(p, "管理").click();
  await button(p, "离线下载").click();
  await button(p, "新建下载").click();
  await p.getByLabel("下载链接，每行一条").fill("https://example.invalid/demo");
  await p.getByLabel("目标站点目录").fill("/test");
  await button(p, "提交下载").click();
  await expect(
    p.locator(".work-block").filter({ hasText: "/test" }),
  ).toContainText("OpenList / aria2");
  await fits(p);
});

test("system health, resource CAS, logs, sites and audit", async ({
  page: p,
}) => {
  await button(p, "服务与诊断").click();
  await expect(p.getByText("内嵌 OpenList")).toBeVisible();
  await button(p, "资源与日志").click();
  await p.getByLabel("并发数").fill("4");
  await button(p, "保存设置").click();
  await expect(p.locator("dialog")).toHaveCount(0);
  await button(p, "资源与日志").click();
  await expect(p.getByLabel("并发数")).toHaveValue("4");
  await p.keyboard.press("Escape");
  for (const label of ["运行日志", "操作审计", "管理站点"]) {
    await button(p, label).click();
    await expect(p.getByRole("dialog")).toHaveAccessibleName(label);
    await fits(p);
    await p.keyboard.press("Escape");
  }
});

test("Windows cloud status uses disk readings and blocks release for edits", async ({ page: p }) => {
  const file = () => entry(p, "云上雪山.jpg");
  await file().click({ button: "right" });
  await expect(button(p, "Windows 按需文件")).toHaveCount(0);
  await p.keyboard.press("Escape");
  let state = "dirty";
  const writes: string[] = [];
  await p.route("**/v1/status", async route => {
    const response = await route.fetch();
    const json = await response.json();
    json.data.capabilities.cloudFiles = true;
    await route.fulfill({ response, json });
  });
  await p.route("**/v1/cloud-files**", async route => {
    const req = route.request();
    if (req.method() === "POST") {
      const body = req.postDataJSON();
      expect(body.confirm).toBe(true);
      expect(body.fileId).toBeTruthy();
      expect(body.rev).toBeTruthy();
      writes.push(body.action);
      if (writes.length === 1) {
        return route.fulfill({ status: 202, json: { data: {
          id: "job", state: "failed", problem: { code: "cloud_conflict", message: "文件版本已变化，请先核对云端文件。" },
        } } });
      }
      state = body.action === "release" ? "online" : "pinned";
      return route.fulfill({ status: 202, json: { data: { id: "job", state: "succeeded" } } });
    }
    return route.fulfill({ json: { data: {
      state, onDiskBytes: state === "online" ? 0 : 8192,
      inSync: state !== "dirty", modifiedBytes: state === "dirty" ? 64 : 0,
      pinned: state === "pinned",
    } } });
  });
  await p.reload();
  await file().click({ button: "right" });
  await button(p, "Windows 按需文件").click();
  await expect(button(p, "释放空间")).toBeDisabled();
  await expect(button(p, "上传编辑副本")).toBeVisible();
  state = "local";
  await button(p, "刷新系统状态").click();
  await expect(button(p, "释放空间")).toBeEnabled();
  p.on("dialog", dialog => dialog.accept());
  await button(p, "释放空间").click();
  await expect(p.getByText("文件版本已变化，请先核对云端文件。")).toBeVisible();
  await expect(p.getByText("已下载到本机", { exact: true })).toBeVisible();
  await button(p, "释放空间").click();
  await expect(p.getByText("仅联机", { exact: true })).toBeVisible();
  await expect(button(p, "释放空间")).toBeDisabled();
  await button(p, "固定离线").click();
  await expect(p.getByText("始终在此设备上保留", { exact: true })).toBeVisible();
  expect(writes).toEqual(["release", "release", "pin"]);
});

test("folder downloads and local art work without a movie probe", async ({ page: p }) => {
  const folder = entry(p, "旅行影像");
  await folder.click({ button: "right" });
  const queued = p.waitForResponse(r => r.url().endsWith("/folder-downloads") && r.status() === 202);
  await button(p, "下载文件夹").click();
  await queued;
  const probes: string[] = [];
  p.on("request", r => {
    if (r.url().includes("/tools/media") || r.url().includes("/thumbnail?")) probes.push(r.url());
  });
  await folder.click();
  await expect(entry(p, "沿途.webm").locator(".with-poster img")).toBeVisible();
  await expect(entry(p, "沿途.nfo")).toHaveCount(0);
  await expect(entry(p, "沿途-poster.jpg")).toHaveCount(0);
  expect(probes).toEqual([]);
  await p.locator('button.plain').filter({ hasText: "名称" }).first().click();
  await button(p, "显示 NFO 和海报文件").click();
  await expect(entry(p, "沿途.nfo")).toBeVisible();
});

test("seek, resume after reopen, and stream an optional compatibility copy", async ({
  page: p,
}) => {
  await p.setViewportSize({ width: 390, height: 844 });
  await entry(p, "旅行影像").click();
  const movie = entry(p, "沿途.webm");
  await expect(movie.locator(".with-poster img")).toBeVisible();
  await movie.click();
  const video = p.locator("video");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).readyState))
    .toBeGreaterThan(1);
  const bar = p.getByRole("group", { name: "播放控制" });
  const rate = p.getByLabel("播放速度");
  expect((await rate.boundingBox())!.width).toBeLessThan(100);
  expect(await bar.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBeTruthy();
  await rate.selectOption("1.5");
  await expect(video).toHaveJSProperty("playbackRate", 1.5);
  const saved = p.waitForResponse(
    (r) =>
      r.request().method() === "PUT" &&
      r.url().endsWith("/progress") &&
      r.status() === 200 &&
      JSON.parse(r.request().postData()!).positionMs === 4000,
  );
  await video.evaluate((v) => {
    const m = v as HTMLVideoElement;
    m.pause();
    m.currentTime = 4;
  });
  await saved;
  await fits(p);
  await button(p, "关闭预览").click();
  await movie.click();
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).currentTime))
    .toBeGreaterThanOrEqual(3.9);
  if (process.env.DRIVE_FFMPEG) {
    await button(p, "兼容播放").click();
    const copy = p.waitForResponse((r) =>
      r.url().includes("/__drive/media/compat-"),
    );
    await button(p, "生成兼容副本").click();
    const result = await copy;
    expect(result.headers()["content-type"]).toBe("video/mp4");
    expect([200, 206]).toContain(result.status());
    if (
      await video.evaluate((v) =>
        (v as HTMLVideoElement).canPlayType('video/mp4; codecs="avc1.42E01E"'),
      )
    )
      await expect
        .poll(() => video.evaluate((v) => (v as HTMLVideoElement).readyState))
        .toBeGreaterThan(1);
    await button(p, "切回原片").click();
    await expect(video).toHaveAttribute("src", /\/media\/[a-f0-9]{64}$/);
  }
});


test.describe("photo layout", () => {
  test("101 overlapping pages preserve all 10001 items across resizes", () => {
    const source = Array.from({ length: 10001 }, (_, i) => ({
      id: String(i), width: i % 2 ? 300 : 140, height: 200,
    }));
    const pages = Array.from({ length: 101 }, (_, i) => ({
      items: source.slice(Math.max(0, i * 100 - 1), i * 100 + 100),
    }));
    const items = uniqueItems(pages);
    expect(items.map(v => v.id)).toEqual(source.map(v => v.id));
    const days = items.map((_, i) => String(Math.floor(i / 37)));
    for (const w of [320, 780, 1440]) {
      const rows = photoRows(items, days, w, 110);
      expect(rows.every((r, i) => r.height > r.header &&
        r.start === (rows[i - 1]?.end ?? 0) && days[r.start] === days[r.end - 1])).toBeTruthy();
      expect(rows.at(-1)?.end).toBe(items.length);
    }
  });
});

function sampleEpub() {
  const crcTable = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    crcTable[i] = c >>> 0;
  }
  const crc32 = (b: Buffer) => {
    let c = 0xffffffff;
    for (let i = 0; i < b.length; i++) c = crcTable[(c ^ b[i]) & 0xff] ^ (c >>> 8);
    return (c ^ 0xffffffff) >>> 0;
  };
  const files: [string, string][] = [
    ["mimetype", "application/epub+zip"],
    [
      "META-INF/container.xml",
      `<?xml version="1.0" encoding="utf-8"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="OPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
    ],
    [
      "OPS/content.opf",
      `<?xml version="1.0" encoding="utf-8"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="uid"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="uid">test-book-1</dc:identifier><dc:title>旅途书稿</dc:title><dc:creator>测试</dc:creator><dc:language>zh-CN</dc:language></metadata><manifest><item id="c1" href="ch1.xhtml" media-type="application/xhtml+xml"/><item id="c2" href="ch2.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref id="sp1" idref="c1"/><itemref id="sp2" idref="c2"/></spine></package>`,
    ],
    [
      "OPS/ch1.xhtml",
      `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>第一章</title></head><body><h1>第一章 启程</h1><p>清晨出发。</p></body></html>`,
    ],
    [
      "OPS/ch2.xhtml",
      `<?xml version="1.0" encoding="utf-8"?><html xmlns="http://www.w3.org/1999/xhtml"><head><title>第二章</title></head><body><h2>第二章 湖畔</h2><p id="intro">山谷里的风吹过湖面，夜色渐浓。</p></body></html>`,
    ],
  ];
  const localParts: Buffer[] = [];
  const centralParts: Buffer[] = [];
  let offset = 0;
  for (const [name, content] of files) {
    const nameBuf = Buffer.from(name, "utf8");
    const dataBuf = Buffer.from(content, "utf8");
    const crc = crc32(dataBuf);
    const local = Buffer.alloc(30);
    local.writeUInt32LE(0x04034b50, 0);
    local.writeUInt16LE(20, 4);
    local.writeUInt32LE(crc, 14);
    local.writeUInt32LE(dataBuf.length, 18);
    local.writeUInt32LE(dataBuf.length, 22);
    local.writeUInt16LE(nameBuf.length, 26);
    localParts.push(local, nameBuf, dataBuf);
    const central = Buffer.alloc(46);
    central.writeUInt32LE(0x02014b50, 0);
    central.writeUInt16LE(20, 4);
    central.writeUInt16LE(20, 6);
    central.writeUInt32LE(crc, 16);
    central.writeUInt32LE(dataBuf.length, 20);
    central.writeUInt32LE(dataBuf.length, 24);
    central.writeUInt16LE(nameBuf.length, 28);
    central.writeUInt32LE(offset, 42);
    centralParts.push(central, nameBuf);
    offset += local.length + nameBuf.length + dataBuf.length;
  }
  const centralSize = centralParts.reduce((s, b) => s + b.length, 0);
  const eocd = Buffer.alloc(22);
  eocd.writeUInt32LE(0x06054b50, 0);
  eocd.writeUInt16LE(files.length, 8);
  eocd.writeUInt16LE(files.length, 10);
  eocd.writeUInt32LE(centralSize, 12);
  eocd.writeUInt32LE(offset, 16);
  return Buffer.concat([...localParts, ...centralParts, eocd]);
}

test("Glass EPUB CFI bookmarks, duplicate scope check, reader restore and atomic undo", async ({
  page: p,
}) => {
  await entry(p, "工作项目").click();
  await p.locator("input[type=file]").setInputFiles({
    name: "旅途.epub",
    mimeType: "application/epub+zip",
    buffer: sampleEpub(),
  });
  await expect(entry(p, "旅途.epub")).toBeVisible({ timeout: 15000 });

  await button(p, "图书中心").click();
  await button(p, "添加目录").click();
  await p.getByPlaceholder("/我的照片").fill("/工作项目");
  await button(p, "添加并扫描").click();
  await expect(p.getByText("旅途书稿", { exact: true })).toBeVisible({ timeout: 16000 });

  await button(p, "服务与诊断").click();
  await button(p, "资料备份与恢复").click();
  const payload = {
    format: "glass-profile-v1",
    profile: {
      source: "Glass legacy",
      skipped: 1,
      entries: [
        {
          scope: "progress",
          key: "/工作项目/旅途.epub",
          value: { cfi: "epubcfi(/6/4[sp2]!/4/4[intro]/1:5)", completed: false },
        },
        {
          scope: "highlights",
          key: "glassbm1:/工作项目/旅途.epub",
          value: {
            cfi: "epubcfi(/6/4[sp2]!/4/4[intro],/1:0,/1:9)",
            quote: "山谷里的风吹过湖面",
            note: "来自Glass的旧书签",
            color: "yellow",
          },
        },
        {
          scope: "highlights",
          key: "badbm:/工作项目/旅途.epub",
          value: { cfi: "epubcfi(/6/198!/4/2/1:0)", note: "不应写入" },
        },
        {
          scope: "libraries",
          key: "dupbooksscope",
          value: { kind: "books", root: { path: "/工作项目" }, recursive: true, exclude: [] },
        },
        {
          scope: "tags",
          key: "/未索引文件.jpg",
          value: { values: ["x"] },
        },
      ],
    },
  };
  await p.locator("dialog input[type=file]").setInputFiles({
    name: "glass-profile.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify(payload)),
  });
  await button(p, "预览资料").click();
  await expect(
    p.getByText(/新增 2 项，保留已有或重复 1 项，跳过无效或未索引 2 项，来源未转换 1 项/),
  ).toBeVisible();
  await expect(p.getByText("未写入明细：CFI 未确认章节 · 1")).toBeVisible();
  await expect(p.getByText("未写入明细：文件未索引 · 1")).toBeVisible();
  await expect(p.getByText("未写入明细：重复媒体目录 · 1")).toBeVisible();
  await button(p, "确认恢复到当前站点").click();
  await expect(p.getByText("已恢复资料，新增 2 项。")).toBeVisible();
  await p.keyboard.press("Escape");

  await button(p, "图书中心").click();
  await p.getByLabel("媒体目录").selectOption({ label: "/工作项目 · 1" });
  await p.getByText("旅途书稿", { exact: true }).click();
  await expect(p.getByText(/引擎：foliate-js \(EPUB\)/)).toBeVisible({ timeout: 15000 });
  await expect(p.locator('.foliate-shell[data-ready="true"]')).toBeVisible({ timeout: 15000 });
  await expect(p.locator("foliate-view")).toBeVisible();
  await button(p, "书签").click();
  await expect(button(p, "来自Glass的旧书签")).toBeVisible();
  await expect(p.getByText("不应写入")).toHaveCount(0);
  await button(p, "纯文本模式").click();
  await expect(p.locator(".reader")).toContainText("山谷里的风吹过湖面");
  await p.keyboard.press("Escape");

  await button(p, "服务与诊断").click();
  await button(p, "资料备份与恢复").click();
  p.once("dialog", (d) => d.accept());
  await button(p, "撤销最近一次资料恢复").click();
  await expect(p.getByText("已撤销最近一次资料恢复。")).toBeVisible();
  await p.keyboard.press("Escape");
});

test("cross-device metadata sync covers all 7 scopes, guards pending scopes and writes deltas", async ({
  page: p,
}) => {
  await button(p, "新建文件夹").click();
  const dialog = p.getByRole("dialog");
  await dialog.getByLabel("名称").fill("DriveMetadata");
  await dialog.getByRole("button", { name: "新建文件夹" }).click();
  await expect(entry(p, "DriveMetadata")).toBeVisible();

  await button(p, "同步中心").click();
  await button(p, "跨设备数据").click();
  await p.getByLabel("设备编号").fill("browser-alpha");
  await p.getByLabel("站点数据目录").fill("/DriveMetadata");
  for (const label of ["收藏", "进度", "歌单", "书签", "已看", "标签", "偏好"]) {
    await p.getByLabel(label, { exact: true }).check();
  }
  await p.getByLabel("启用跨设备同步").check();
  await button(p, "保存同步范围").click();
  await expect(p.getByText("设置已保存")).toBeVisible();
  await p.keyboard.press("Escape");

  // Record a local metadata change (favorite) so pending count increments.
  await button(p, "全部文件").click();
  await entry(p, "文档资料").click();
  await entry(p, "旅行笔记.txt").click({ button: "right" });
  await button(p, "添加收藏").click();
  await expect(p.getByText("已添加到收藏")).toBeVisible();

  await button(p, "同步中心").click();
  await button(p, "跨设备数据").click();
  await expect(button(p, "立即同步 · 待处理 1")).toBeVisible();

  // Attempting to uncheck a scope with pending deltas must be rejected with 409.
  await p.getByLabel("收藏", { exact: true }).uncheck();
  await button(p, "保存同步范围").click();
  await expect(p.locator("dialog")).toContainText(/冲突|失败|conflict/i);
  const recorded = errors.get(p) ?? [];
  expect(recorded).toEqual(["409 /v1/sync/metadata"]);
  recorded.length = 0;

  // Restore scope, sync deltas to cloud directory, and verify pending clears.
  await p.getByLabel("收藏", { exact: true }).check();
  await button(p, "立即同步 · 待处理 1").click();
  await expect(p.getByText("同步完成")).toBeVisible({ timeout: 15000 });
  await expect(button(p, "立即同步 · 待处理 0")).toBeVisible();

  // Disable sync so subsequent tests stay isolated.
  await p.getByLabel("启用跨设备同步").uncheck();
  await button(p, "保存同步范围").click();
  await expect(p.getByText("设置已保存")).toBeVisible();
  await p.keyboard.press("Escape");

  // Verify the immutable sequence delta file was written to /DriveMetadata.
  await button(p, "全部文件").click();
  await button(p, "示例空间").click();
  await entry(p, "DriveMetadata").click();
  await expect(
    entry(p, "drive-meta-browser-alpha-00000000000000000001.json"),
  ).toBeVisible({ timeout: 10000 });
});

test("OpenList admin console: remote distinction, driver guides, permission diff review, metas and site settings", async ({
  page: p,
}) => {
  await button(p, "服务与诊断").click();
  await button(p, "远端站点后台").click();

  const dialog = p.getByRole("dialog", { name: "OpenList 后台管理" });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('[data-scope="remote"]')).toBeVisible();
  await expect(dialog).toContainText("远端站点 · 示例空间");

  // Remote admin now exposes full storage & dynamic driver management + sandbox restriction on Local.
  await dialog.getByRole("tab", { name: "存储与驱动" }).click();
  await expect(dialog).toContainText("远端站点存储");
  await expect(dialog).toContainText("已加载官方驱动");
  await dialog.getByText(/平台受限驱动及原因/).click();
  await expect(dialog).toContainText("Local");
  await expect(dialog).toContainText("平台沙盒限制");
  await expect(dialog).toContainText("/本机文件");
  await dialog.getByRole("button", { name: "添加存储" }).click();
  await dialog.getByLabel("存储驱动").selectOption("Quark");
  await expect(dialog).toContainText("Quark 授权与配置向导");
  await expect(dialog).toContainText("网页会话 Cookie");
  await dialog.getByLabel("存储驱动").selectOption("ExperimentalCustom");
  await expect(dialog).toContainText("ExperimentalCustom 授权与配置向导");
  await dialog.getByRole("button", { name: "返回存储列表" }).click();

  // Users & permissions: admin anti-lockout guard + create + permission diff review + delete.
  await dialog.getByRole("tab", { name: "用户与权限" }).click();
  await expect(dialog).toContainText("demo（当前登录）");
  const adminCard = dialog.locator(".work-block", { hasText: "demo（当前登录）" });
  await expect(adminCard.getByRole("button", { name: "删除用户" })).toHaveCount(0);
  await adminCard.getByRole("button", { name: "编辑权限" }).click();
  await expect(dialog).toContainText("为防止锁死管理员后台");
  await expect(dialog.getByLabel("停用该账号")).toBeDisabled();
  await expect(dialog.getByLabel("基础路径")).toHaveAttribute("readonly", "");
  await dialog.getByRole("button", { name: "返回用户列表" }).click();

  await dialog.getByRole("button", { name: "新建用户" }).click();
  await dialog.getByLabel("用户名").fill("family-member");
  await dialog.getByLabel("初始密码（至少 6 位）").fill("member-secret-99");
  await dialog.getByLabel("基础路径").fill("/文档资料");
  await dialog.getByRole("button", { name: "创建普通用户" }).click();
  await expect(dialog).toContainText("family-member");
  await expect(dialog).not.toContainText("member-secret-99");

  const memberCard = dialog.locator(".work-block", { hasText: "family-member" });
  await memberCard.getByRole("button", { name: "编辑权限" }).click();
  await dialog.getByLabel("新建与上传").check();
  await dialog.getByLabel("分享文件").check();
  await dialog.getByRole("button", { name: "复查权限变更" }).click();
  await expect(dialog).toContainText("权限变更复查");
  await expect(dialog).toContainText("新增权限：新建与上传、分享文件");
  await dialog.getByRole("button", { name: "确认保存变更" }).click();
  await expect(dialog).toContainText("用户权限与配置已更新");
  await expect(memberCard).toContainText("分享文件");

  // Verify 390px mobile layout has zero horizontal overflow inside admin modal.
  await p.setViewportSize({ width: 390, height: 844 });
  await fits(p);
  await p.setViewportSize({ width: 1200, height: 800 });

  await memberCard.getByRole("button", { name: "删除用户" }).click();
  await dialog.getByRole("button", { name: "确认删除用户" }).click();
  await expect(dialog).toContainText("用户已删除");
  await expect(dialog.locator(".work-block", { hasText: "family-member" })).toHaveCount(0);

  // Path metadata CRUD without exposing passwords.
  await dialog.getByRole("tab", { name: "路径元信息" }).click();
  await expect(dialog).toContainText("/文档资料");
  await expect(dialog).toContainText("已设密码");
  await expect(dialog).not.toContainText("initial-meta-secret");
  await dialog.getByRole("button", { name: "新建元信息" }).click();
  await dialog.getByLabel("目标路径").fill("/共享笔记");
  await dialog.getByLabel("访问密码（可选）").fill("notes-pass-123");
  await dialog.getByLabel("目录说明 (README)").fill("请先阅读目录说明");
  await dialog.getByRole("button", { name: "创建元信息" }).click();
  await expect(dialog).toContainText("/共享笔记");
  await expect(dialog).not.toContainText("notes-pass-123");
  const noteCard = dialog.locator(".work-block", { hasText: "/共享笔记" });
  await noteCard.getByRole("button", { name: "编辑元信息" }).click();
  await dialog.getByLabel("清除已有访问密码").check();
  await dialog.getByRole("button", { name: "保存元信息" }).click();
  await expect(noteCard).toContainText("无密码");
  await noteCard.getByRole("button", { name: "删除元信息" }).click();
  await dialog.getByRole("button", { name: "确认删除元信息" }).click();
  await expect(dialog.locator(".work-block", { hasText: "/共享笔记" })).toHaveCount(0);

  // Site settings: secret redaction, OpenList Bleve index control, archive engine & safe allowlist write.
  await dialog.getByRole("tab", { name: "站点设置" }).click();
  await expect(dialog).toContainText("全站搜索索引与压缩包能力");
  await expect(dialog).toContainText("已索引 274 项");
  await expect(dialog).toContainText("内核压缩包引擎已就绪（5 种格式）");
  await dialog.getByRole("button", { name: "增量更新" }).click();
  await expect(dialog).toContainText("已启动索引增量更新");
  await expect(dialog).not.toContainText("super-secret-upstream-token");
  await expect(dialog).not.toContainText("<script>alert(1)</script>");
  await dialog.getByText(/只读与脱敏保护项/).click();
  await expect(dialog).toContainText("全局 API 令牌");
  await expect(dialog).toContainText("已脱敏隐藏");
  await dialog.getByLabel("站点标题").fill("我的家庭网盘");
  await dialog.getByRole("button", { name: /保存站点设置/ }).click();
  await expect(dialog).toContainText("站点设置已保存");
  await expect(dialog.getByLabel("站点标题")).toHaveValue("我的家庭网盘");
  await p.keyboard.press("Escape");
});

test("OpenList admin console blocks non-admin users in UI without firing admin requests", async ({
  page: p,
}) => {
  const adminHits: string[] = [];
  p.on("request", (req) => {
    const pathname = new URL(req.url()).pathname;
    if (/\/v1\/sites\/[^/]+\/(users|metas|site-settings|drivers|storages)/.test(pathname)) {
      adminHits.push(pathname);
    }
  });
  await p.route("**/v1/sites/*/me", async (route) => {
    await route.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({
        requestId: "nonadmin-ui-check",
        data: {
          id: "3",
          username: "viewer",
          role: "general",
          admin: false,
          basePath: "/文档资料",
          permissions: [],
        },
      }),
    });
  });

  await button(p, "服务与诊断").click();
  await button(p, "远端站点后台").click();
  const dialog = p.getByRole("dialog", { name: "OpenList 后台管理" });
  await expect(dialog).toContainText("普通用户无权操作 OpenList 后台");
  await expect(dialog).toContainText("viewer（普通用户）");
  await expect(dialog.getByRole("tab")).toHaveCount(0);
  expect(adminHits).toEqual([]);
  await p.keyboard.press("Escape");
});

test("switch between indexed and station-wide results and resolve an unseen file", async ({ page: p }) => {
  await entry(p, "文档资料").click();
  await button(p, "查看挂载容量").click();
  await expect(p.getByRole("dialog")).toContainText("可用 768 MB");
  await p.keyboard.press("Escape");
  const search = p.getByLabel("搜索文件");
  await search.fill("IMG_");
  await search.press("Enter");
  await expect(button(p, "目录索引")).toHaveAttribute("aria-pressed", "true");
  await expect(p.getByText("没有匹配的文件")).toBeVisible();
  await button(p, "站点全局").click();
  await expect(p.getByText(/已显示 60 \/ 254/)).toBeVisible();
  await button(p, "更多站点结果").click();
  await expect(p.getByText(/已显示 120 \/ 254/)).toBeVisible();
  await p.setViewportSize({ width: 390, height: 844 });
  await fits(p);
  await button(p, "打开 /我的照片/IMG_1080.jpg").click();
  await expect(p.locator(".preview img")).toBeVisible();
  await button(p, "关闭预览").click();
  await button(p, "目录索引").click();
  await expect(p.getByText("没有匹配的文件")).toBeVisible();
});

test("140 MiB PDF uses bounded ranges and keeps a single document across page turns", async ({page: p}) => {
  await entry(p, "电脑备份").click();
  await expect(entry(p, "大图册.pdf")).toBeVisible();
  const ranges: string[] = [];
  p.on("request", r => {
    if (r.method() === "GET" && new URL(r.url()).pathname.endsWith("/content"))
      ranges.push(r.headers().range ?? "full");
  });
  await entry(p, "大图册.pdf").click();
  const canvas = p.locator(".pdf canvas");
  try {
    await expect(canvas).toBeVisible({ timeout: 15000 });
  } finally {
    console.log("PDF preview requests", ranges.length, ranges.slice(0, 8), ranges.slice(-2));
  }
  await expect(canvas).toHaveAttribute("width", "720");
  await button(p, "下一页").click();
  await expect(canvas).toHaveAttribute("width", "960");
  await button(p, "上一页").click();
  await expect(canvas).toHaveAttribute("width", "720");
  expect(ranges.filter(r => r.startsWith("bytes=0-"))).toHaveLength(1);
  expect(ranges.length).toBeGreaterThan(1);
  expect(ranges.length).toBeLessThan(12);
  for (const range of ranges) {
    expect(range).toMatch(/^bytes=\d+-\d+$/);
    const [a,b] = range.slice(6).split("-").map(Number);
    expect(b-a+1).toBeLessThanOrEqual(256*1024);
  }
});

test("a server ignoring PDF ranges stops preview without retrying a whole download", async ({ page: p }) => {
  await entry(p, "电脑备份").click();
  await expect(entry(p, "大图册.pdf")).toBeVisible();
  const requests: string[] = [];
  await p.route(/\/content(?:\?.*)?$/, async route => {
    requests.push(route.request().headers().range ?? "full");
    await route.fulfill({ status: 200, contentType: "application/pdf", body: "%PDF-1.7" });
  });
  await entry(p, "大图册.pdf").click();
  await expect(p.getByRole("alert").filter({ hasText: "文档读取失败" })).toBeVisible();
  expect(requests).toEqual(["bytes=0-262143"]);
  await expect(p.locator(".pdf canvas")).toHaveCount(0);
});

test("create a scoped link and revoke it without exposing the passcode", async ({ page: p }) => {
  await entry(p, "文档资料").click();
  await entry(p, "旅行笔记.txt").click({ button: "right" });
  await button(p, "分享链接").click();
  const dialog = p.getByRole("dialog", { name: "我的分享" });
  await dialog.getByLabel("提取码", { exact: true }).fill("test-pass");
  await dialog.getByRole("checkbox").check();
  await button(p, "创建分享").click();
  await expect(dialog.getByLabel("分享链接")).toHaveValue(/\/@s\/test-link$/);
  await expect(dialog).not.toContainText("test-pass");
  await button(p, "撤销分享").click();
  await button(p, "确认撤销").click();
  await expect(dialog.getByText("已撤销分享")).toBeVisible();
  await expect(dialog.getByLabel("分享链接")).toHaveCount(0);
});

test("protect a folder and remove protection in site settings", async ({ page: p }) => {
  for (const protect of [true, false]) {
    await button(p, "服务与诊断").click();
    await button(p, "管理站点").click();
    const site = p.getByRole("dialog").locator(".work-block").filter({ hasText: "示例空间" });
    const roots = site.getByLabel("只读目录");
    await expect(roots).toHaveValue(protect ? "" : "/文档资料");
    const value = protect ? "/文档资料" : "";
    await roots.fill(value);
    await expect(roots).toHaveValue(value);
    const saved = p.waitForResponse(r => r.request().method() === "PATCH" && r.url().includes("/sites/"));
    await site.getByRole("button", { name: "保存只读策略" }).click();
    expect((await (await saved).json()).data.readOnlyPaths).toBe(value);
    await expect(p.locator("dialog")).toHaveCount(0);
    await button(p, "全部文件").click();
    await entry(p, "文档资料").click();
    if (protect) await expect(button(p, "新建文件夹")).toBeDisabled();
    else await expect(button(p, "新建文件夹")).toBeEnabled();
  }
});

test("Wave 2: PDF text layer/zoom, desktop mounts planner, and Synology DSM/Photos integration", async ({
  page: p,
}) => {
  // 1. PDF selectable text layer & zoom controls
  await entry(p, "文档资料").click();
  await entry(p, "行程.pdf").click();
  await expect(p.locator(".pdf canvas")).toBeVisible();
  await expect(p.locator(".pdf-text-layer")).toBeVisible();
  await button(p, "放大").click();
  await expect(p.locator(".pdf")).toContainText("125%");
  await p.keyboard.press("Escape");

  // 2. Desktop mount manager & VFS auto-tuner dialog
  await button(p, "服务与诊断").click();
  await button(p, "系统盘挂载").click();
  const mountDialog = p.getByRole("dialog", { name: "桌面虚拟盘与 Finder 挂载" });
  await expect(mountDialog).toBeVisible();
  await expect(mountDialog).toContainText("新建系统盘挂载");
  await expect(mountDialog).toContainText("RcloneAutoTuner");
  await p.keyboard.press("Escape");

  // 3. Synology DSM 7 full ecosystem + Photos (Personal & Shared) + 时光相册 unified switcher
  const png1x1 = Buffer.from(
    "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8/5+hHgAHggJ/PchI7wAAAABJRU5ErkJggg==",
    "base64",
  );
  const dsm = createServer((req, res) => {
    const u = new URL(req.url || "/", "http://127.0.0.1");
    let body = "";
    req.on("data", (c) => {
      body += c.toString();
    });
    req.on("end", () => {
      const q = new URLSearchParams(u.searchParams);
      if (body) {
        for (const [k, v] of new URLSearchParams(body)) q.set(k, v);
      }
      const api = q.get("api") || "";
      const method = q.get("method") || "";
      const sendJSON = (data: unknown) => {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ success: true, data }));
      };
      if (api === "SYNO.API.Info") {
        return sendJSON({
          "SYNO.API.Auth": { path: "entry.cgi", minVersion: 1, maxVersion: 7 },
          "SYNO.Docker.Container": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.Docker.Container.Log": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.Docker.Image": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.Docker.Network": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.Docker.Project": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.FileStation.List": { path: "entry.cgi", minVersion: 1, maxVersion: 2 },
          "SYNO.Foto.Browse.Item": { path: "entry.cgi", minVersion: 1, maxVersion: 4 },
          "SYNO.FotoTeam.Browse.Item": { path: "entry.cgi", minVersion: 1, maxVersion: 4 },
          "SYNO.Foto.Setting.TeamSpace": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
          "SYNO.Foto.Thumbnail": { path: "entry.cgi", minVersion: 1, maxVersion: 2 },
          "SYNO.FotoTeam.Thumbnail": { path: "entry.cgi", minVersion: 1, maxVersion: 2 },
        });
      }
      if (api === "SYNO.API.Auth" && method === "login") {
        return sendJSON({ sid: "sid-w2", synotoken: "syno-token-w2" });
      }
      if (api === "SYNO.API.Auth" && method === "logout") {
        return sendJSON({});
      }
      if (api === "SYNO.Core.System" || api === "SYNO.Core.System.Utilization") {
        return sendJSON({ model: "DS923+", firmware_ver: "DSM 7.2.2" });
      }
      if (api === "SYNO.Storage.CGI.Storage") {
        return sendJSON({ volumes: [{ id: "volume_1", status: "normal", size: { total: "1000", used: "400" } }] });
      }
      if (api === "SYNO.Docker.Container") {
        return sendJSON({
          containers: [{ id: "c1", name: "openlist-nas", image: "openlistteam/openlist:latest", state: "running", status: "Up 2 hours" }],
        });
      }
      if (api === "SYNO.Docker.Container.Log") {
        return sendJSON({ logs: [{ created: "2026-12-30 12:00:00", stream: "stdout", text: "openlist server started" }] });
      }
      if (api === "SYNO.Docker.Image") {
        return sendJSON({ images: [{ id: "img1", repository: "nginx", tags: ["latest"], size: 65000000 }] });
      }
      if (api === "SYNO.Docker.Network") {
        return sendJSON({ network: [{ id: "net1", name: "bridge", driver: "bridge", subnet: "172.17.0.0/16" }] });
      }
      if (api === "SYNO.Docker.Project") {
        return sendJSON([{ id: "p1", name: "media-stack", state: "running", path: "/docker/media" }]);
      }
      if (api === "SYNO.FileStation.List") {
        return sendJSON({
          shares: [{ name: "photo", path: "/photo", isdir: true, additional: { owner: { user: "admin" } } }],
          files: [],
        });
      }
      if (api === "SYNO.Foto.Setting.TeamSpace") {
        return sendJSON({ enabled: true });
      }
      if (api === "SYNO.Foto.Browse.Item") {
        return sendJSON({
          list: [{ id: 101, filename: "IMG_2026.jpg", filesize: 2048, time: 1767000000, type: "photo", additional: { thumbnail: { cache_key: "ck1" } } }],
        });
      }
      if (api === "SYNO.FotoTeam.Browse.Item") {
        return sendJSON({
          list: [{ id: 202, filename: "TEAM_01.jpg", filesize: 4096, time: 1767000100, type: "photo", additional: { thumbnail: { cache_key: "ck2" } } }],
        });
      }
      if (api === "SYNO.Foto.Thumbnail" || api === "SYNO.FotoTeam.Thumbnail") {
        res.writeHead(200, { "Content-Type": "image/png" });
        res.end(png1x1);
        return;
      }
      return sendJSON({});
    });
  });
  await new Promise<void>((resolve) => dsm.listen(0, "127.0.0.1", resolve));
  try {
    const addr = dsm.address();
    if (!addr || typeof addr === "string") throw Error("missing mock DSM port");
    await button(p, "NAS 管理").click();
    await button(p, "连接 NAS").click();
    await expect(p.getByLabel("QuickConnect ID")).toBeVisible();
    await expect(button(p, "解析 QuickConnect")).toBeVisible();
    await p.getByLabel("设备名称").fill("群晖演示机");
    await p.getByLabel("服务地址").fill("http://127.0.0.1:" + addr.port);
    await button(p, "保存设备").click();
    await expect(p.getByText("群晖演示机")).toBeVisible();

    await button(p, "管理服务").click();
    const nasDialog = p.getByRole("dialog");
    await nasDialog.getByLabel("账号").fill("admin");
    await nasDialog.getByLabel("密码", { exact: true }).fill("secret");
    await button(p, "连接服务").click();

    await nasDialog.getByRole("button", { name: "容器", exact: true }).click();
    await expect(nasDialog).toContainText("openlist-nas");
    await nasDialog.getByRole("button", { name: "日志", exact: true }).click();
    await expect(nasDialog).toContainText("openlist server started");

    await nasDialog.getByRole("button", { name: "镜像与网络" }).click();
    await expect(nasDialog).toContainText("nginx:latest");
    await expect(nasDialog).toContainText("media-stack");

    await nasDialog.getByRole("button", { name: "File Station" }).click();
    await expect(nasDialog).toContainText("photo");

    await nasDialog.getByRole("button", { name: "群晖 Photos" }).click();
    await expect(nasDialog).toContainText("IMG_2026.jpg");
    await nasDialog.getByRole("button", { name: "共享空间" }).click();
    await expect(nasDialog).toContainText("TEAM_01.jpg");
    await p.keyboard.press("Escape");

    // Verify unified 时光相册 source switcher
    await button(p, "时光相册").click();
    const photosBtn = p.getByRole("button", { name: "群晖 Photos · 群晖演示机" });
    await expect(photosBtn).toBeVisible();
    await photosBtn.click();
    await expect(p.getByText("IMG_2026.jpg").first()).toBeVisible();

    // Clean up NAS service
    await button(p, "NAS 管理").click();
    p.once("dialog", (d) => d.accept());
    await button(p, "解绑").click();
    await expect(p.getByText("群晖演示机")).toHaveCount(0);
  } finally {
    dsm.closeAllConnections();
    dsm.close();
  }
});

test("NAS Add dialog supports direct password login, remember-me, and immediate DSM management", async ({
  page: p,
}) => {
  let authed = false;
  const dsm = createServer((req, res) => {
    const u = new URL(req.url || "/", "http://127.0.0.1");
    const sendJSON = (data: unknown) => {
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ success: true, data }));
    };
    if (u.pathname === "/webapi/query.cgi") {
      return sendJSON({
        "SYNO.API.Auth": { path: "entry.cgi", minVersion: 1, maxVersion: 7 },
        "SYNO.Storage.CGI.Storage": { path: "entry.cgi", minVersion: 1, maxVersion: 1 },
      });
    }
    let body = "";
    req.on("data", (chunk) => (body += chunk));
    req.on("end", () => {
      const form = new URLSearchParams(body);
      const method = form.get("method") || "";
      if (method === "login") {
        if (form.get("account") !== "syno_admin" || form.get("passwd") !== "pw123456") {
          res.writeHead(200, { "Content-Type": "application/json" });
          res.end(JSON.stringify({ success: false, error: { code: 400 } }));
          return;
        }
        authed = true;
        return sendJSON({ sid: "direct-sid", synotoken: "tok-direct" });
      }
      if (!authed) {
        res.writeHead(403).end();
        return;
      }
      if (method === "load_info") {
        return sendJSON({
          volumes: [{ id: "volume1", size: { total: "1000000", used: 250000 }, status: "normal" }],
          disks: [{ id: "disk1", model: "IronWolf", status: "normal", temp: "34" }],
        });
      }
      return sendJSON({});
    });
  });
  await new Promise<void>((resolve) => dsm.listen(0, "127.0.0.1", resolve));
  try {
    const addr = dsm.address();
    if (!addr || typeof addr === "string") throw Error("missing mock DSM port");
    await button(p, "NAS 管理").click();
    await button(p, "连接 NAS").click();
    const dlg = p.getByRole("dialog", { name: "连接 NAS" });
    await dlg.getByLabel("设备名称").fill("群晖直连机");
    await dlg.getByLabel("服务地址").fill("http://127.0.0.1:" + addr.port);
    await dlg.getByLabel("登录账号（可选）").fill("syno_admin");
    await dlg.getByLabel("登录密码（可选）").fill("pw123456");
    await button(p, "保存设备").click();

    await expect(p.getByText("群晖直连机")).toBeVisible();
    await expect(p.getByText("已登录 · syno_admin")).toBeVisible();

    // Clicking 管理服务 on an already-authenticated DSM opens directly onto 卷与硬盘.
    await button(p, "管理服务").click();
    const inspect = p.getByRole("dialog");
    await expect(inspect).toContainText("IronWolf");
    await p.keyboard.press("Escape");

    // Cleanup
    p.once("dialog", (d) => d.accept());
    await button(p, "解绑").click();
    await expect(p.getByText("群晖直连机")).toHaveCount(0);
  } finally {
    dsm.closeAllConnections();
    dsm.close();
  }
});

test("unified 4-platform media centers UI, command palette & responsive layouts", async ({
  page: p,
}) => {
  // 1. cmdk Command Palette (Ctrl+J) navigates to Music Center without disturbing Ctrl+K search
  await p.keyboard.press("Control+j");
  const palette = p.getByRole("dialog", { name: "快捷命令" });
  await expect(palette).toBeVisible();
  await palette.getByText("音乐中心", { exact: true }).click();
  await expect(p.locator(".music-center-wrap")).toBeVisible();

  // 2. Music Center: virtualized track list -> mini-player -> Radix tabs (Immersive / Albums / Artists / Songs)
  await expect(p.locator(".collection.music .music-row").first()).toBeVisible();
  await p.locator(".collection.music .music-row-main").first().click();
  await expect(p.locator(".audio-bar.mini-player")).toBeVisible();
  await expect(p.getByRole("slider", { name: "曲目进度" })).toBeVisible();

  await p.getByRole("tab", { name: /沉浸歌词/ }).click();
  await expect(p.locator(".music-stage")).toBeVisible();
  await expect(p.locator(".lyrics-shell.immersive")).toBeVisible();

  await p.getByRole("tab", { name: /专辑/ }).click();
  await expect(p.locator(".music-album-card").first()).toBeVisible();

  await p.getByRole("tab", { name: /歌手/ }).click();
  await expect(p.locator(".music-artist-card").first()).toBeVisible();

  await p.getByRole("tab", { name: /全部歌曲/ }).click();
  await expect(p.locator(".collection.music .music-row").first()).toBeVisible();

  await p.getByRole("tab", { name: /按文件夹/ }).click();
  await p.locator(".music-center-wrap .indexed-row").first().click();
  await expect(button(p,"播放全部")).toBeVisible();
  await p.keyboard.press("Escape");

  // 3. Cinema Center: Spotlight hero, virtualized poster wall & poster-hero details sheet
  await button(p, "视界影院").click();
  await expect(p.locator(".cinema-hero")).toBeVisible();
  await expect(p.locator(".collection.movies .library-card").first()).toBeVisible();
  await button(p, "影片详情").click();
  await expect(p.locator(".film-detail-hero")).toBeVisible();
  await p.keyboard.press("Escape");
  await p.getByLabel("媒体目录").selectOption("category:all");
  await expect(p.locator(".collection.movies .library-card").first()).toBeVisible();

  // 4. Photos Center: granularity segmented control (Day / Month / Year) + Radix density slider
  await button(p, "时光相册").click();
  await expect(p.locator(".collection.photos")).toBeVisible();
  await expect(p.getByRole("slider", { name: "相册缩略图大小" })).toBeVisible();
  await button(p, "按月").click();
  await expect(button(p, "按月")).toHaveAttribute("aria-pressed", "true");
  await button(p, "按年").click();
  await expect(button(p, "按年")).toHaveAttribute("aria-pressed", "true");
  await button(p, "按日").click();
  await expect(button(p, "按日")).toHaveAttribute("aria-pressed", "true");

  await button(p, "相册文件夹").click();
  await expect(p.getByRole("dialog").locator(".indexed-row").first()).toBeVisible();
  await p.keyboard.press("Escape");
  await button(p,"管理目录").click();
  await expect(p.getByLabel(/相册省流浏览/)).toBeVisible();
  await p.keyboard.press("Escape");

  // 5. Books Center: virtualized cloth hardcover spines & 3-theme PlainReader
  await button(p, "图书中心").click();
  const docsLib = p
    .getByLabel("媒体目录")
    .locator("option")
    .filter({ hasText: "/文档资料" })
    .first();
  await expect(docsLib).toBeAttached();
  const docsVal = await docsLib.getAttribute("value");
  if (docsVal) await p.getByLabel("媒体目录").selectOption(docsVal);
  await button(p,"文本").click();
  await expect(button(p,"文本")).toHaveAttribute("aria-pressed","true");
  await expect(p.locator(".collection.books .book-cover").first()).toBeVisible();
  await p.getByText("旅行笔记", { exact: true }).click();
  await expect(p.locator(".reader")).toBeVisible();
  await button(p, "羊皮纸").click();
  await expect(p.locator(".reader.reader-paper-sepia")).toBeVisible();
  await button(p, "深墨").click();
  await expect(p.locator(".reader.reader-paper-night")).toBeVisible();
  await button(p, "纸白").click();
  await expect(p.locator(".reader.reader-paper-paper")).toBeVisible();
  await p.keyboard.press("Escape");

  // 6. Mobile responsive overflow check (390x844) across all 4 redesigned centers
  await p.setViewportSize({ width: 390, height: 844 });
  await fits(p);
  await button(p, "媒体").click();
  await p.getByRole("dialog").getByRole("button", { name: "视界影院" }).click();
  await expect(p.locator(".cinema-hero")).toBeVisible();
  await fits(p);
  await button(p, "媒体").click();
  await p.getByRole("dialog").getByRole("button", { name: "音乐中心" }).click();
  await p.getByRole("tab", { name: /沉浸歌词/ }).click();
  await expect(p.locator(".music-stage")).toBeVisible();
  await fits(p);
  await button(p, "媒体").click();
  await p.getByRole("dialog").getByRole("button", { name: "时光相册" }).click();
  await expect(p.locator(".collection.photos")).toBeVisible();
  await fits(p);
});

test("direct WebDAV login and browsing do not require OpenList management", async ({ page: p }) => {
  const dav = createServer((req, res) => {
    if (req.method !== "PROPFIND" || req.url !== "/dav/" ||
        req.headers.authorization !== "Basic " + Buffer.from("reader:fixture-pass").toString("base64")) {
      res.writeHead(403).end();
      return;
    }
    res.writeHead(207, { "Content-Type": "application/xml" });
    res.write('<multistatus xmlns="DAV:"><response><href>/dav/</href><propstat><status>HTTP/1.1 200 OK</status><prop><resourcetype><collection/></resourcetype></prop></propstat></response>');
    if (req.headers.depth === "1")
      res.write('<response><href>/dav/standalone.txt</href><propstat><status>HTTP/1.1 200 OK</status><prop><resourcetype/><getcontentlength>24</getcontentlength></prop></propstat></response>');
    res.end("</multistatus>");
  });
  await new Promise<void>(resolve => dav.listen(0, "127.0.0.1", resolve));
  try {
    const address = dav.address();
    if (!address || typeof address === "string") throw Error("missing fixture endpoint");
    await p.getByTitle("切换站点", { exact: true }).first().click();
    await button(p, "添加 WebDAV 站点").click();
    const dialog = p.getByRole("dialog", { name: "连接 WebDAV" });
    await dialog.getByLabel("站点地址").fill("http://127.0.0.1:" + address.port + "/dav/");
    await dialog.getByLabel("显示名称").fill("直接连接");
    await dialog.getByLabel("用户名").fill("reader");
    await dialog.getByLabel("密码", { exact: true }).fill("fixture-pass");
    await dialog.getByLabel("以只读方式连接").check();
    await button(p, "连接站点").click();
    await expect(entry(p, "standalone.txt")).toBeVisible();
    await expect(button(p, "新建文件夹")).toBeDisabled();
    await p.locator("button.account").click();
    await p.getByRole("dialog").getByText("示例空间", { exact: true }).click();
    await expect(entry(p, "我的照片")).toBeVisible();
  } finally {
    dav.closeAllConnections();
    dav.close();
  }
});
