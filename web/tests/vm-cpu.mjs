// CPU panel in the VM detail row, with the cpu endpoint faked. Needs a mock panel on :8780.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";

const require = createRequire(import.meta.url);
const base = process.env.OWOVM_TEST_URL ?? "http://127.0.0.1:8780";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const series = (cpu) => ({
  schemaVersion: 1,
  available: true,
  vcpus: 4,
  points: cpu.map((value, i) => ({
    at: new Date(Date.now() - (cpu.length - 1 - i) * 2000).toISOString(),
    cpu: value,
  })),
});
try {
  const page = await browser.newPage();
  let body = series([10, 20, 80, 42.5]);
  const asked = [];
  await page.route("**/api/v1/vms/*/cpu", (route) => {
    asked.push(route.request().url());
    return route.fulfill({ json: body });
  });
  await page.goto(base + "/vms");
  await page.getByRole("button", { name: "Atlas Linux · 虚拟机详情" }).click();
  const panel = page.locator(".vm-cpu");
  await panel.getByText("当前 42.5% · 峰值 80.0%").waitFor();
  assert.match(asked[0], /vm-01\/cpu$/);
  assert.equal(await panel.locator(".donut text").innerHTML(), "43%");

  // Stopped VMs have no panel and no requests.
  const before = asked.length;
  await page.getByRole("button", { name: "Windows Studio · 虚拟机详情" }).click();
  await page.waitForTimeout(300);
  assert.equal(await page.locator(".vm-cpu").count(), 0);
  assert.equal(asked.length, before);
  await page.getByRole("button", { name: "Atlas Linux · 虚拟机详情" }).click();

  // The reason is shown instead of a gauge, and readings come back on their own.
  body = { schemaVersion: 1, available: false, reason: "notRunning", vcpus: 4, points: [] };
  await panel.getByText("没有找到这台虚拟机的运行进程").waitFor({ timeout: 6000 });
  assert.equal(await panel.locator(".donut").count(), 0);
  body = series([5, 95]);
  await panel.getByText("当前 95.0%").waitFor({ timeout: 6000 });
  assert.equal(await panel.locator(".donut.full").count(), 1);

  for (const theme of ["light", "dark"]) {
    // Appearance lives in the user menu.
    if (!(await page.locator(".user-menu").evaluate((menu) => menu.open))) await page.locator(".user-menu summary").click();
    await page.getByLabel("外观").selectOption(theme);
    await page.keyboard.press("Escape");
    for (const width of [320, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert(
        await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
        "overflow " + width,
      );
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() =>
      window.axe.run(document, {
        runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] },
      }),
    );
    assert.deepEqual(result.violations.map((v) => v.id), []);
  }
  console.log("CPU panel readout, stopped VM, reasons, recovery, widths and axe passed");
} finally {
  await browser.close();
}
