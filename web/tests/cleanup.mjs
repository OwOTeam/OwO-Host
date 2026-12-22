// Storage cleanup page with the privileged helper stood in by the page's routes, so nothing on this
// machine is removed. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const items = [
    { id: "aptCache", bytes: 64 << 20, count: 31, names: ["libegl1_1.7.0-1+b2_amd64.deb"] },
    { id: "autoremove", bytes: 410 << 20, count: 2, names: ["linux-image-6.12.100-amd64", "libold1"] },
    { id: "journal", bytes: 0, count: 0 },
    { id: "crash", bytes: 7, count: 1, names: ["x.crash"] },
  ];
  const posts = [];
  let elevated = false;
  await page.route(/\/api\/v1\/(admin|elevate)/, async (route) => {
    const url = new URL(route.request().url());
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (url.pathname === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (url.pathname === "/api/v1/admin") return ok({ schemaVersion: 1, supported: true, running: true, features: ["cleanup"] });
    if (url.pathname === "/api/v1/admin/cleanup") return ok({ items });
    const m = url.pathname.match(/^\/api\/v1\/admin\/cleanup\/(\w+)$/);
    if (m && route.request().method() === "POST") {
      if (!elevated) return ok({ error: "elevationRequired" }, 403);
      posts.push(m[1]);
      const item = items.find((i) => i.id === m[1]);
      if (m[1] === "crash") return ok({ error: "cleanupFailed", detail: "Permission denied" }, 502);
      Object.assign(item, { bytes: 0, count: 0, names: [] });
      return ok(item);
    }
    return route.continue();
  });
  await page.goto(base + "/cleanup");
  await page.getByRole("heading", { level: 1, name: "存储清理" }).waitFor();
  await page.getByRole("heading", { name: "可释放约 474 MiB" }).waitFor();
  const row = (name) => page.locator("main tr", { hasText: name });
  assert(await row("旧系统日志").getByRole("button", { name: "清理" }).isDisabled(), "nothing to clean is disabled");

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  await page.setViewportSize({ width: 1280, height: 900 });

  // Cleaning asks first, lists what goes, then the password; a cancel removes nothing.
  await row("不再需要的软件包").getByRole("button", { name: "清理" }).click();
  const confirm = page.getByRole("dialog", { name: "清理不再需要的软件包？" });
  await confirm.getByText("linux-image-6.12.100-amd64").waitFor();
  await confirm.getByRole("button", { name: "取消" }).click();
  assert.deepEqual(posts, []);
  await row("不再需要的软件包").getByRole("button", { name: "清理" }).click();
  await confirm.getByRole("button", { name: "清理" }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("已清理不再需要的软件包，释放约 410 MiB。").waitFor();
  assert.deepEqual(posts, ["autoremove"]);
  await row("不再需要的软件包").getByText("没有可清理的").waitFor();

  // A failure says what the system said.
  await row("崩溃报告").getByRole("button", { name: "清理" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "清理" }).click();
  await page.getByText("清理没有完成（Permission denied）").waitFor();
  console.log("Cleanup: list, total, confirm, cancel, password, clean, failure, widths and axe passed");
} finally {
  await browser.close();
}
