// The English interface: every page without leftover Chinese, and switching the language.
// Runs against a panel someone already started, like the other session tests.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage({ locale: "en-US", viewport: { width: 1280, height: 900 } });
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  await page.goto(base + "/");
  await page.locator("nav.side a").first().waitFor();
  assert.equal(await page.locator("html").getAttribute("lang"), "en");
  const paths = await page.locator("nav.side a").evaluateAll((links) => links.map((a) => a.getAttribute("href")));
  const found = [];
  const parts = ["notices", "vms", "components", "danger"].map((part) => "/settings?part=" + part);
  for (const path of [...paths, ...parts, "/vms/new"]) {
    for (const width of [1280, 390]) {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(new URL(path, base).href);
      await page.locator("main").first().waitFor();
      await page.waitForTimeout(600);
      // The language list names each language in itself; everything else must be English.
      const problems = await page.evaluate(() => {
        const out = [];
        const words = [document.body.innerText, ...[...document.querySelectorAll("[aria-label],[title],[placeholder]")].map((e) => ["aria-label", "title", "placeholder"].map((n) => e.getAttribute(n) ?? "").join(" ")), document.title];
        for (const line of words.join("\n").split("\n")) if (/[\u3000-\u303f\u4e00-\u9fff\uff00-\uffef]/.test(line) && !line.includes("简体中文")) out.push(line.trim().slice(0, 80));
        if (document.documentElement.scrollWidth > innerWidth) out.push("page overflows");
        return [...new Set(out)];
      });
      if (problems.length) found.push({ path, width, problems });
    }
  }
  assert.deepEqual(found, []);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(base + "/");
  await page.locator(".user-menu summary").click();
  await page.getByLabel("Language").selectOption("zh-CN");
  await page.getByRole("heading", { level: 1, name: "宿主机概览" }).waitFor();
  assert.equal(await page.locator("html").getAttribute("lang"), "zh-CN");
  await page.reload();
  await page.getByRole("heading", { level: 1, name: "宿主机概览" }).waitFor();
  assert.deepEqual(errors, [], "errors in the page");
  console.log(`English shows on ${paths.length + parts.length + 1} pages, and the language switch is remembered`);
} finally {
  await browser.close();
}
