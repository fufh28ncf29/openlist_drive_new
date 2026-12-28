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
  await button("移除挂载").click();
  await button("确认移除").click();
  await expect(p.getByText("已移除挂载")).toBeVisible();
  await expect(p.getByText("/临时测试", { exact: true })).toHaveCount(0);
  expect(errors).toEqual([]);
});
