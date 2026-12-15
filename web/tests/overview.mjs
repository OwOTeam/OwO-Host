import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
const require = createRequire(import.meta.url);
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  const page = await browser.newPage();
  const base = process.env.OWOHOST_TEST_URL ?? "http://127.0.0.1:8780";
  const errors = [];
  page.on("pageerror", (err) => errors.push(err.message));
  await page.goto(base);
  await page.getByRole("heading", { name: "宿主机概览" }).waitFor();
  await page.getByText("实时更新", { exact: true }).waitFor();
  await page.getByText(/尚未配置 VMware 数据源/).waitFor();
  // The header links to the project on GitHub, in a new tab; on a phone only the mark shows.
  const repo = page.getByRole("link", { name: /OwOTeam\/OwO-Host/ });
  assert.equal(await repo.getAttribute("href"), "https://github.com/OwOTeam/OwO-Host");
  assert.equal(await repo.getAttribute("target"), "_blank");
  assert.match(await repo.getAttribute("rel"), /noopener/);
  // The host line names the release and kernel, not just linux / amd64.
  const { host } = await (await page.request.get(base + "/api/v1/host")).json();
  const meta = await page.locator(".overview > .meta").innerText();
  assert(host.system && meta.includes(host.system) && meta.includes(host.kernel), meta);
  const readings = page.locator(".panel").first().locator(".heading small");
  const first = await readings.innerText();
  await page.waitForFunction(
    (stamp) =>
      document.querySelector(".panel .heading small")?.textContent !== stamp,
    first,
  );
  const link = page.getByLabel("网卡");
  if ((await link.locator("option").count()) > 1) {
    await link.selectOption({ index: 1 });
    assert(
      (await page.locator(".meters").innerText()).includes(
        await link.inputValue(),
      ),
    );
  }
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
        "overflow at " + width,
      );
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const audit = await page.evaluate(() =>
      window.axe.run(document, {
        runOnly: {
          type: "tag",
          values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"],
        },
      }),
    );
    assert.deepEqual(
      audit.violations.map((v) => v.id),
      [],
    );
  }
  await page.getByRole("link", { name: "虚拟机", exact: true }).click();
  await page
    .getByRole("status")
    .filter({ hasText: "尚未配置 VMware 数据源" })
    .waitFor();
  await page.goBack();
  await page.getByText("实时更新", { exact: true }).waitFor();
  assert.deepEqual(errors, []);
  console.log(
    "Live overview, interface selection, navigation, responsive layout and accessibility passed.",
  );
} finally {
  await browser.close();
}
