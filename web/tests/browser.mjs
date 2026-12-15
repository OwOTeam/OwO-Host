import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
const require = createRequire(import.meta.url);
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  const page = await browser.newPage();
  const base = process.env.OWOHOST_TEST_URL || "http://127.0.0.1:8780";
  await page.goto(new URL("/vms",base).href);
  await page.getByText("Atlas Linux", { exact: true }).waitFor();
  await page.getByText("数据来源 · 模拟 vmrest").waitFor();
  const power = page
    .getByRole("row")
    .filter({ hasText: "Atlas Linux" })
    .locator(".pill");
  const initial = await power.innerText();
  await page.waitForFunction(
    (text) => document.querySelector("tbody tr .pill")?.textContent !== text,
    initial,
    { timeout: 24000 },
  );
  await page.keyboard.press("Tab");
  assert.equal(await page.locator(":focus").innerText(), "跳到虚拟机清单");
  await page.keyboard.press("Enter");
  assert.equal(await page.locator(":focus").getAttribute("id"), "inventory");
  const fixture = {
    schemaVersion: 1,
    source: "mock",
    status: "connected",
    updatedAt: new Date().toISOString(),
    vms: [
      {
        id: "vm",
        name: "很长的名称".repeat(30),
        path: "/test/" + "directory/".repeat(50),
        power: "paused",
        cpu: 2,
        memoryMiB: 4096,
        partial: false,
      },
    ],
  };
  await page.route("**/api/v1/inventory", (route) =>
    route.fulfill({ json: fixture }),
  );
  await page.reload();
  await page.getByText("已暂停").waitFor();
  for (const theme of ["light", "dark"]) {
    // Appearance lives in the user menu.
    if (!(await page.locator(".user-menu").evaluate((menu) => menu.open))) await page.locator(".user-menu summary").click();
    await page.getByLabel("外观").selectOption(theme);
    await page.keyboard.press("Escape");
    for (const width of [320, 390, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        "overflow " + width,
      );
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() =>
      window.axe.run(document, {
        runOnly: {
          type: "tag",
          values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"],
        },
      }),
    );
    assert.deepEqual(
      result.violations.map((v) => v.id),
      [],
    );
  }
  for (const [status, label] of [
    ["partial", "部分虚拟机信息不可用"],
    ["offline", "显示上次成功读取的清单"],
    ["unauthorized", "vmrest 认证失败"],
    ["unconfigured", "尚未配置 VMware 数据源"],
    ["loading", "正在获取清单"],
  ]) {
    fixture.status = status;
    if (["unconfigured", "loading"].includes(status)) {
      fixture.updatedAt = null;
      fixture.vms = [];
    }
    await page.reload();
    await page.getByRole("status").filter({ hasText: label }).waitFor();
  }
  fixture.status = "connected";
  fixture.updatedAt = new Date().toISOString();
  await page.reload();
  await page.getByText("清单为空").waitFor();
  console.log(
    "Live state change, keyboard, states, five widths and two axe theme checks passed",
  );
} finally {
  await browser.close();
}
