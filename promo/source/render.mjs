// node render.mjs stills t1 t2 …   → frames/<lang>-<t>.jpg
// node render.mjs video out.mp4    → the whole timeline at 30 fps, H.264, no sound; four browsers share the work
import { execFileSync, spawn } from "node:child_process";
import { mkdirSync, rmSync, writeFileSync } from "node:fs";
import { dir, lang, launch, open } from "./common.mjs";
const FF = process.env.FFMPEG || "ffmpeg", fps = 30, workers = 4;
const [mode, ...rest] = process.argv.slice(2);

async function frames(from, to, out) {
  const browser = await launch(), page = await open(browser, "comp.html", 1920);
  const ff = spawn(FF, ["-loglevel", "error", "-y", "-f", "image2pipe", "-framerate", String(fps), "-c:v", "mjpeg", "-i", "-",
    "-c:v", "libx264", "-preset", "slow", "-crf", "18", "-vf", "scale=in_range=full:out_range=tv,format=yuv420p", "-color_range", "tv", "-profile:v", "high", "-r", String(fps),
    "-an", out], { stdio: ["pipe", "inherit", "inherit"] });
  const closed = new Promise((ok, fail) => ff.on("close", (code) => (code ? fail(new Error(`ffmpeg ${code}`)) : ok())));
  for (let i = from; i < to; i++) {
    await page.evaluate((t) => window.render(t), i / fps);
    const buf = await page.screenshot({ type: "jpeg", quality: 95 });
    if (!ff.stdin.write(buf)) await new Promise((r) => ff.stdin.once("drain", r));
    if (i % 150 === 0) console.log("frame", i);
  }
  ff.stdin.end();
  await closed;
  await browser.close();
}

const browser = await launch(), page = await open(browser, "comp.html", 1920);
if (mode === "stills") {
  mkdirSync(dir + "frames", { recursive: true });
  for (const t of rest) {
    await page.evaluate((t) => window.render(t), Number(t));
    await page.screenshot({ path: `${dir}frames/${lang}-${t}.jpg`, type: "jpeg", quality: 85 });
  }
  await browser.close();
} else {
  const total = Math.ceil((await page.evaluate(() => TL.total)) * fps);
  await browser.close();
  const cut = (k) => Math.round((total * k) / workers);
  const parts = Array.from({ length: workers }, (_, k) => `part-${lang}-${k}.mp4`), list = `parts-${lang}.txt`;
  await Promise.all(parts.map((p, k) => frames(cut(k), cut(k + 1), dir + p)));
  writeFileSync(dir + list, parts.map((p) => `file ${p}\n`).join(""));
  execFileSync(FF, ["-loglevel", "error", "-y", "-f", "concat", "-i", dir + list, "-c", "copy", rest[0]], { stdio: "inherit" });
  for (const f of [...parts, list]) rmSync(dir + f);
}
