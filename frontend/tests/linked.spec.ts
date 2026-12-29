import CryptoJS from "crypto-js";
import { test, expect } from "@playwright/test";

test("embedded OpenList, private folder and WebDAV management", async ({
  page: p,
}) => {
  const errors: string[] = [];
  p.on("pageerror", (e) => errors.push(e.message));
  p.on("response", (r) => {
    if (r.status() >= 400)
      errors.push(new URL(r.url()).pathname + " " + r.status());
  });
  const button = (name: string) => p.getByRole("button", { name, exact: true });
  await p.goto("/");
  await expect(p.locator('.entry[aria-label="本机文件"]')).toBeVisible({
    timeout: 15000,
  });
  await button("服务与诊断").click();
  await button("本机存储").click();
  await button("添加 WebDAV").click();
  await p.getByLabel("文件夹名称").fill("临时测试");
  await p.getByLabel("WebDAV 地址").fill("https://127.0.0.1:1");
  await p.getByLabel("用户名").fill("example");
  await p.getByLabel("应用密码").fill("sample-only");
  await button("保存挂载").click();
  await expect(p.getByText("/临时测试", { exact: true })).toBeVisible();
  await p.setViewportSize({ width: 390, height: 844 });
  await button("更新密码").click();
  await p.getByLabel("应用密码").fill("replacement");
  await button("保存新密码").click();
  await expect(p.getByText("密码已更新")).toBeVisible();
  await p.keyboard.press("Escape");
  await p.setViewportSize({ width: 1200, height: 800 });
  await button("资料备份与恢复").click();
  await p.getByLabel("导出密码", {exact:true}).fill("fixture-roundtrip");
  await p.getByLabel("重复导出密码").fill("fixture-roundtrip");
  await p.getByLabel(/加密包含/).check();
  const download = p.waitForEvent("download", {timeout: 10000});
  await button("导出加密备份").click();
  const backup = await (await download).path();
  await expect(p.getByText(/挂载 1 项/)).toBeVisible();
  await p.keyboard.press("Escape");
  await button("本机存储").click();
  await button("移除挂载").click();
  await button("确认移除").click();
  await expect(p.getByText("已移除挂载")).toBeVisible();
  await expect(p.getByText("/临时测试", { exact: true })).toHaveCount(0);
  await button("导入备份").click();
  await p.getByLabel("备份文件").setInputFiles(backup);
  await p.getByLabel(/备份密码/).fill("fixture-roundtrip");
  const preview = p.waitForResponse(r => r.url().endsWith("/profile/mounts") && r.request().method() === "POST");
  await button("预览备份").click();
  const raw = await (await preview).text();
  expect(raw).not.toContain("replacement");
  expect(raw).not.toContain("addition");
  await button("确认导入 1 项").click();
  await expect(p.getByRole("status").filter({hasText:"已加载 1"})).toBeVisible();
  await button("返回存储列表").click();
  await expect(p.getByText("/临时测试", { exact: true })).toBeVisible();
  await button("移除挂载").click();
  await button("确认移除").click();
  await expect(p.getByText("已移除挂载")).toBeVisible();
  expect(errors).toEqual([]);
});

test("OpenList official JSON preview, encrypted files, restore and conflict handling", async ({ page }) => {
  const button = (name: string) => page.getByRole("button", {name, exact: true});
  const writes: string[] = [];
  page.on("request", r => {
    if (r.url().endsWith("/sites/local/restore") && r.method() === "POST")
      writes.push(r.postData() || "");
  });
  const row = {
    id: 83, driver: "WebDav", mount_path: "/备份测试", disabled: false,
    addition: JSON.stringify({address:"https://127.0.0.1:1", username:"example", password:"fixture-only", root_folder_path:"/Photos"}),
  };
  const choose = (json: unknown) => page.getByLabel("备份文件").setInputFiles({
    name:"openlist_backup.json", mimeType:"application/json", buffer: Buffer.from(JSON.stringify(json)),
  });
  await page.goto("/");
  await page.setViewportSize({width:390, height:844});
  await button("管理").click();
  await button("OpenList 后台管理").click();
  await button("添加存储").click();
  await expect(page.getByLabel("存储驱动")).toHaveValue("Crypt");
  await expect(page.getByLabel("密文所在的源目录")).toBeVisible();
  await page.getByLabel("存储驱动").selectOption("Quark");
  await expect(page.getByLabel("Cookie")).toHaveAttribute("type", "password");
  await page.getByLabel("存储驱动").selectOption("Crypt");
  await page.getByLabel("挂载路径").fill("/测试密文");
  await page.getByLabel("密文所在的源目录").fill("/本机文件/源");
  await page.getByLabel(/^密码/).fill("test-only");
  await button("添加到本机").click();
  await expect(page.getByText("/测试密文", {exact:true})).toBeVisible();
  await button("移除挂载").click();
  await button("确认移除").click();
  await expect(page.getByText("已移除挂载")).toBeVisible();
  expect(writes).toHaveLength(1);
  expect(JSON.parse(writes[0]).driver).toBe("Crypt");
  writes.length = 0;
  await expect(page.getByText("已加载官方驱动 · 94 个")).toBeVisible();
  await button("导入备份").click();
  await choose({ encrypted:"", settings:[{value:"server-token"}], storages:[
    row,
    {...row, driver:"Local", mount_path:"/本机文件"},
    {...row, driver:"unavailable", mount_path:"/不支持"},
    {...row, driver:"Virtual", mount_path:"/虚拟测试", addition: JSON.stringify({num_file: 0, num_folder: 0})},
    {...row, driver:"WebDav", mount_path:"/内网NAS", addition: JSON.stringify({address:"http://192.168.1.10:5244/dav", username:"nas", password:"lan-secret", root_folder_path:"/"})},
    {...row, mount_path:"/另一挂载"}, row,
    {...row, driver:"Crypt", mount_path:"/孤立", addition: JSON.stringify({password:"p", remote_path:"/不存在/文件"})},
    ...["甲","乙"].map((v,i) => ({...row, driver:"Crypt", mount_path:"/"+v,
      addition: JSON.stringify({password:"p", remote_path:i ? "/甲" : "/乙"})})),
  ] });
  await button("预览备份").click();
  await expect(page.getByText(/路径重复/)).toBeVisible();
  await expect(page.getByText(/\[平台沙盒限制\]/)).toBeVisible();
  await expect(page.getByText(/\[内核未注册驱动\]/)).toBeVisible();
  await expect(page.getByText(/未找到源挂载/)).toBeVisible();
  await expect(page.getByText(/循环依赖/)).toBeVisible();
  await expect(page.getByLabel(/允许导入局域网 HTTP/)).toBeVisible();
  await expect(page.locator("dialog")).not.toContainText("fixture-only");
  await page.getByLabel("选择 /另一挂载").uncheck();
  await page.getByLabel("选择 /虚拟测试").uncheck();
  expect(writes).toHaveLength(0);
  await button("确认导入 1 项").click();
  await expect(page.getByRole("status").filter({hasText:"已加载 1"})).toBeVisible();
  expect(writes).toHaveLength(1);
  expect(writes[0]).not.toContain("server-token");
  expect(JSON.parse(JSON.parse(writes[0]).addition).root_folder_path).toBe("/Photos");
  await button("返回存储列表").click();
  await expect(page.getByText("/备份测试", {exact:true})).toBeVisible();
  await button("重新配置").click();
  await expect(page.getByLabel("存储驱动")).toBeDisabled();
  await expect(page.getByLabel("挂载路径")).toHaveAttribute("readonly", "");
  await expect(page.getByLabel(/^密码/)).toHaveValue("");
  await page.getByLabel("服务地址").fill("https://127.0.0.1:1");
  await page.getByLabel("用户名").fill("example");
  await page.getByLabel(/^密码/).fill("updated-fixture-only");
  await page.getByLabel("根目录路径").fill("/NewPhotos");
  const saved = page.waitForResponse(r => /\/sites\/local\/storages\/\d+$/.test(r.url()) && r.request().method() === "PUT");
  await button("替换驱动配置").click();
  const response = await saved;
  expect(response.status()).toBe(200);
  expect(await response.text()).not.toContain("fixture-only");
  await expect(page.getByText("/备份测试", {exact:true})).toBeVisible();
  await button("停用").click();
  await button("启用").click();
  await button("停用").waitFor();
  await button("导入备份").click();
  const encrypt = (v: unknown) => Buffer.from(CryptoJS.AES.encrypt(JSON.stringify(v), "demo-key").toString()).toString("base64");
  await choose({encrypted:encrypt("encrypted"), storages:[Object.fromEntries(Object.entries(row).map(([k,v]) => [k,encrypt(v)]))]});
  await page.getByLabel(/备份密码/).fill("wrong");
  await button("预览备份").click();
  await expect(page.getByRole("alert")).toContainText("密码错误");
  await page.getByLabel(/备份密码/).fill("demo-key");
  await button("预览备份").click();
  await expect(page.getByText(/路径重复/)).toBeVisible();
  await expect(button("确认导入 0 项")).toBeDisabled();
  await button("返回存储列表").click();
  await button("移除挂载").click();
  await button("确认移除").click();
  await expect(page.getByText("/备份测试", {exact:true})).toHaveCount(0);
});


test("sealed backup, Glass preview, repeat and atomic undo", async ({ page }) => {
  const button = (name: string) => page.getByRole("button", { name, exact: true });
  await page.goto("/");
  await expect(page.locator('.entry[aria-label="本机文件"]')).toBeVisible({timeout: 15000});
  await button("服务与诊断").click();
  await button("资料备份与恢复").click();
  await page.getByLabel("导出密码", {exact:true}).fill("fixture-only-1234");
  await page.getByLabel("重复导出密码").fill("fixture-only-1234");
  const download = page.waitForEvent("download");
  await button("导出加密备份").click();
  const file = page.locator("dialog input[type=file]");
  await file.setInputFiles(await (await download).path());
  await page.getByLabel(/解密密码/).fill("fixture-only-1234");
  await button("预览资料").click();
  await expect(page.getByText("恢复预览")).toBeVisible();
  await button("取消预览").click();
  const inspect = async () => {
    await file.setInputFiles({
      name: "fixture.json", mimeType: "application/json",
      buffer: Buffer.from(JSON.stringify({ format: "glass-profile-v1", profile: {
        source: "fixture", skipped: 0, entries: [
          { scope: "favorites", key: "/example", value: "/example" },
          { scope: "tags", key: "/not-indexed", value: { values: ["x"] } },
        ],
      }})),
    });
    await button("预览资料").click();
  };
  await inspect();
  await expect(page.getByText(/新增 1 项，保留已有或重复 0 项，跳过无效或未索引 1 项/)).toBeVisible();
  await expect(page.getByText("未写入明细：文件未索引 · 1")).toBeVisible();
  await button("确认恢复到当前站点").click();
  await expect(page.getByText(/已恢复资料/)).toBeVisible();
  await inspect();
  await expect(button("确认恢复到当前站点")).toBeDisabled();
  await button("取消预览").click();
  page.once("dialog", d => d.accept());
  await button("撤销最近一次资料恢复").click();
  await expect(page.getByText("已撤销最近一次资料恢复。")).toBeVisible();
});