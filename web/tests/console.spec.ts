import { test, expect } from "@playwright/test";
test("管理员访问控制台、插件状态与移动端导航", async ({ page }) => {
  const {
    ADMIN_EMAIL,
    ADMIN_PASSWORD,
    APP_URL = "http://localhost:8080",
  } = process.env;
  test.skip(!ADMIN_EMAIL || !ADMIN_PASSWORD, "需提供测试管理员账号");
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(APP_URL);
  await page.locator("input[type=email]").fill(ADMIN_EMAIL!);
  await page.locator("input[type=password]").fill(ADMIN_PASSWORD!);
  await page.getByRole("button", { name: "登录" }).click();
  await expect(page.getByText("今日投递")).toBeVisible();
  await page.getByRole("link", { name: "插件管理" }).click();
  await expect(page.getByText("运行正常").first()).toBeVisible();
  for (const name of [
    "我的凭证",
    "推送渠道",
    "API Keys",
    "在线调试",
    "消息记录",
    "接入文档",
    "用户管理",
    "系统设置",
  ]) {
    await page.getByRole("link", { name, exact: true }).click();
    await expect(page.locator(".heading h1")).toHaveText(name);
    if (name === "接入文档")
      await expect(
        page.getByText("UniPush API", { exact: false }).first(),
      ).toBeVisible();
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("button", { name: "切换导航" }).click();
  await page.getByRole("link", { name: "工作台", exact: true }).click();
  await expect(page.getByText("今日投递")).toBeVisible();
  expect(
    await page.locator("body").evaluate((el) => el.scrollWidth),
  ).toBeLessThanOrEqual(390);
  expect(errors).toEqual([]);
  await page.getByTitle("退出登录").click();
  await expect(page.getByRole("button", { name: "登录" })).toBeVisible();
});
