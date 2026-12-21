// node render.mjs stills t1 t2 …   → frames/still-<t>.jpg
// node render.mjs video out.mp4    → 60 s at 30 fps, H.264 + silent AAC
import { createRequire } from "node:module";
import { spawn } from "node:child_process";
import { mkdirSync } from "node:fs";
const repo = new URL("../../", import.meta.url).pathname; // promo/source → repository root
const require = createRequire(repo + "web/package.json");
const { chromium } = require("playwright");
const FF = process.env.FFMPEG || "ffmpeg";
const dir = new URL(".", import.meta.url).pathname;
const [mode, ...rest] = process.argv.slice(2);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined, args: ["--allow-file-access-from-files"] });
const page = await browser.newPage({ viewport: { width: 1080, height: 1920 }, deviceScaleFactor: 1 });
page.on("pageerror", (e) => console.error("page error:", e.message));
await page.goto("file://" + dir + "comp.html");
await page.waitForLoadState("networkidle");
await page.evaluate(() => Promise.all([...document.images].map((i) => i.decode().catch(() => {}))));
await page.evaluate(() => document.fonts.ready);
if (mode === "stills") {
  mkdirSync(dir + "frames", { recursive: true });
  for (const t of rest) {
    await page.evaluate((t) => window.render(t), Number(t));
    await page.screenshot({ path: `${dir}frames/still-${t}.jpg`, type: "jpeg", quality: 85 });
  }
} else {
  const fps = 30, total = Math.ceil((await page.evaluate(() => TL.total)) * fps);
  const ff = spawn(FF, ["-loglevel", "error", "-y", "-f", "image2pipe", "-framerate", String(fps), "-c:v", "mjpeg", "-i", "-",
    "-c:v", "libx264", "-preset", "slow", "-crf", "18", "-vf", "scale=in_range=full:out_range=tv,format=yuv420p", "-color_range", "tv", "-profile:v", "high", "-r", String(fps),
    "-an", rest[0]], { stdio: ["pipe", "inherit", "inherit"] });
  for (let i = 0; i < total; i++) {
    await page.evaluate((t) => window.render(t), i / fps);
    const buf = await page.screenshot({ type: "jpeg", quality: 95 });
    if (!ff.stdin.write(buf)) await new Promise((r) => ff.stdin.once("drain", r));
    if (i % 150 === 0) console.log("frame", i);
  }
  ff.stdin.end();
  await new Promise((r) => ff.on("close", r));
}
await browser.close();
