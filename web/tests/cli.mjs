// 命令行手册: the same table `owohostctl help` prints, searchable, with commands to copy.
// Needs a panel on :8780 (any source).
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const session = await signedIn(browser);
  const context = await session.newContext({ locale: "zh-CN" });
  await context.grantPermissions(["clipboard-read", "clipboard-write"], { origin: base });
  const page = await context.newPage();
  const manual = await (await fetch(base + "/api/v1/cli", { headers: { cookie: session.cookie } })).json();
  const total = manual.sections.reduce((n, s) => n + s.commands.length, 0);

  await page.goto(base + "/cli");
  await page.getByRole("heading", { level: 1, name: "命令行手册" }).waitFor();
  assert.equal(await page.locator("nav.side a[aria-current=page]").innerText(), "命令行手册");
  await page.getByText(total + " 条命令").waitFor();
  assert.equal(await page.locator(".cli-command").count(), total, "every command is shown");
  assert.equal(await page.locator("table.cli-settings tbody tr").count(), manual.settings.length);
  for (const section of manual.sections) {
    await page.getByRole("heading", { level: 2, name: section.title, exact: true }).waitFor();
  }

  // The contents jump to a section.
  await page.getByRole("navigation", { name: "目录" }).getByRole("link", { name: "配置项" }).click();
  assert(page.url().endsWith("#cli-settings"));

  // Search narrows the list, says how many are left and keeps the platform and root marks.
  const search = page.getByLabel("搜索命令");
  await search.fill("autoapply");
  await page.getByText("1 条命令").waitFor();
  const item = page.locator(".cli-command");
  assert.equal(await item.count(), 1);
  await item.getByText("仅 Linux").waitFor();
  await item.getByText("需要 root").waitFor();
  assert.equal(await page.getByRole("navigation", { name: "目录" }).count(), 0, "the contents hide while searching");
  await search.fill("没有这样的命令");
  await page.getByText("没有找到相关的命令。").waitFor();
  await search.fill("alert add");
  await page.getByText("1 条命令").waitFor();

  // Copying an example puts exactly that command on the clipboard and says so.
  const example = item.locator(".cli-examples li").first();
  const text = await example.locator("code").innerText();
  await example.getByRole("button", { name: "复制命令 " + text }).click();
  await example.getByRole("button", { name: "复制命令 " + text }).getByText("已复制").waitFor();
  assert.equal(await page.evaluate(() => navigator.clipboard.readText()), text);
  await search.fill("");

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [320, 390, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "overflow at " + width);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() =>
      window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }),
    );
    assert.deepEqual(result.violations.map((v) => theme + " " + v.id + " " + v.nodes.map((n) => n.target)), []);
  }
  console.log("Manual from the shared table, contents, search, badges, copy, five widths and axe passed");
} finally {
  await browser.close();
}
