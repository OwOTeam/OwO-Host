// node cover.mjs out_dir   → covers for Xiaohongshu (3:4) and TikTok (9:16; not for xhs), and the SRT subtitles
import { writeFileSync } from "node:fs";
import { lang, launch, open } from "./common.mjs";
const out = process.argv[2], tag = lang === "zh" ? "" : `-${lang}`;
const browser = await launch();
const page = await open(browser, "cover.html", 1440);
await page.screenshot({ path: `${out}/cover-xiaohongshu-3x4${tag}.jpg`, type: "jpeg", quality: 92 });
const v = await open(browser, "comp.html", 1920, "&t=4.2");
if (lang !== "xhs") await v.screenshot({ path: `${out}/cover-tiktok-9x16${tag}.jpg`, type: "jpeg", quality: 92 });
const subs = await v.evaluate(() => window.segs.map((s) => [s.start + TL.lead, s.start + TL.lead + s.voice + 0.3, s.sub]));
const ts = (s) => { const ms = Math.round(s * 1000); const p = (n, w = 2) => String(n).padStart(w, "0"); return `${p(Math.floor(ms / 3600000))}:${p(Math.floor(ms / 60000) % 60)}:${p(Math.floor(ms / 1000) % 60)},${p(ms % 1000, 3)}`; };
writeFileSync(`${out}/owo-host-promo-${lang}.srt`, subs.map(([a, b, text], i) => `${i + 1}\n${ts(a)} --> ${ts(b)}\n${text}\n`).join("\n"));
await browser.close();
