// Shared by the scripts here: the version (PROMO_LANG: zh, en, or xhs for Xiaohongshu), file paths and the browser.
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";
export const lang = process.env.PROMO_LANG || "zh";
export const repo = fileURLToPath(new URL("../../", import.meta.url));
export const dir = fileURLToPath(new URL("./", import.meta.url));
const { chromium } = createRequire(repo + "web/package.json")("playwright");
export const launch = () => chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined, args: ["--allow-file-access-from-files"] });
/** Opens comp.html or cover.html in this language, with its fonts and images loaded. */
export async function open(browser, file, height, query = "") {
  const page = await browser.newPage({ viewport: { width: 1080, height }, deviceScaleFactor: 1 });
  page.on("pageerror", (e) => console.error("page error:", e.message));
  await page.goto(`${pathToFileURL(dir + file)}?lang=${lang}${query}`);
  await page.waitForLoadState("networkidle");
  await page.evaluate(() => Promise.all([...document.images].map((i) => i.decode().catch(() => {}))));
  await page.evaluate(() => document.fonts.ready);
  return page;
}
