// Shared by tests that start their own password-protected panel with the mock vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { pbkdf2Sync, randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const require = createRequire(import.meta.url);
const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
export const shots = process.env.SHOTS; // a folder for screenshots to look at

/** Runs body with a signed-in page; everything is stopped and removed afterwards. */
export async function withPanel(port, body) {
  const password = randomBytes(12).toString("base64url");
  const salt = randomBytes(16);
  const encode = (b) => b.toString("base64").replace(/=+$/, "");
  const data = mkdtempSync(path.join(tmpdir(), "owohost-test-"));
  writeFileSync(path.join(data, "password"), `pbkdf2-sha256$1000$${encode(salt)}$${encode(pbkdf2Sync(password, salt, 1000, 32, "sha256"))}\n`);
  const servers = [
    spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", String(port + 1)]),
    spawn(bin("owohost"), ["-source", "mock", "-endpoint", `http://127.0.0.1:${port + 1}`, "-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", path.join(data, "none.sock"), "-vm-dir", path.join(data, "vms")]),
  ];
  const base = "http://127.0.0.1:" + port;
  let browser;
  try {
    browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
    const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
    const errors = [];
    page.on("pageerror", (error) => errors.push(error.message));
    for (let i = 0; ; i++) {
      try {
        await page.goto(base + "/");
        break;
      } catch (error) {
        if (i > 40) throw error;
        await new Promise((done) => setTimeout(done, 250));
      }
    }
    await page.getByLabel("管理员密码").fill(password);
    await page.getByRole("button", { name: "登录" }).click();
    await page.locator("main#overview").waitFor();
    await body({ page, base, password });
    assert.deepEqual(errors, [], "errors in the page");
  } finally {
    await browser?.close();
    servers.forEach((s) => s.kill());
    await new Promise((done) => setTimeout(done, 300));
    rmSync(data, { recursive: true, force: true });
  }
}

/** Widths, themes and axe for the page as it is now. Labels must not fold into towers. */
export async function accessible(page, label) {
  const size = page.viewportSize();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [320, 390, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      const found = await page.evaluate(() => {
        const bad = [];
        if (document.documentElement.scrollWidth > innerWidth) bad.push("page overflows");
        for (const c of document.querySelectorAll("main .card, main .vm-usage")) if (c.scrollWidth > c.clientWidth + 1) bad.push("spills: " + (c.getAttribute("aria-labelledby") ?? c.className));
        for (const e of document.querySelectorAll("main :is(.pill, .scope-tag)")) if (e.getBoundingClientRect().height > 30) bad.push("folds: " + e.textContent);
        return bad;
      });
      assert.deepEqual(found, [], `${label} at ${width} (${theme})`);
      if (shots) {
        await page.waitForTimeout(250);
        await page.screenshot({ path: path.join(shots, `${label}-${theme}-${width}.png`), fullPage: true });
      }
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  await page.emulateMedia({ colorScheme: "light" });
  await page.setViewportSize(size);
}
