// The login entry: without it every path is a plain 404; through it the login page appears, and
// changing it on the settings page sends everyone, this browser included, to the new address.
// Starts its own panel. Needs bin/owohost.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-entry-"));
const helper = await signInHelper(data, password);
writeFileSync(path.join(data, "entry.json"), JSON.stringify({ path: "first-door-1", key: randomBytes(32).toString("base64url") }));
const panel = spawn(bin("owohost"), ["-port", "8836", "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
const base = "http://127.0.0.1:8836";
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await browser.newPage({ locale: "zh-CN" });
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  for (let i = 0; ; i++) {
    try {
      const response = await page.goto(base + "/");
      assert.equal(response.status(), 404);
      break;
    } catch (error) {
      if (i > 40) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  assert.equal((await page.content()).includes("404 page not found"), true);
  for (const p of ["/vms", "/api/v1/session", "/api/v1/title", "/first-door-2"]) {
    assert.equal((await page.request.get(base + p)).status(), 404, p);
  }

  await page.goto(base + "/first-door-1");
  assert.equal(new URL(page.url()).pathname, "/");
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.locator("main#overview").waitFor();

  await page.goto(base + "/settings?part=danger");
  const card = page.getByRole("region", { name: "登录入口" });
  await card.getByText(base + "/first-door-1").waitFor();
  const field = card.getByLabel("新入口");
  await field.fill("no");
  assert.equal(await field.getAttribute("aria-invalid"), "true");
  assert(await card.getByRole("button", { name: "更换入口" }).isDisabled());
  await card.getByRole("button", { name: "随机生成" }).click();
  assert.match(await field.inputValue(), /^[a-z0-9]{10}$/);
  await field.fill("second-door-2");
  await card.getByRole("button", { name: "更换入口" }).click();
  const confirm = page.getByRole("dialog", { name: "更换登录入口？" });
  await confirm.getByText(base + "/second-door-2").waitFor();
  await confirm.getByRole("button", { name: "更换入口" }).click();
  const ask = page.getByRole("dialog", { name: "再次输入密码" });
  await ask.getByLabel("密码", { exact: true }).fill(password);
  await ask.getByRole("button", { name: "确认" }).click();
  // Straight to the new address, signed out.
  await page.waitForURL(base + "/");
  await page.getByRole("button", { name: "登录" }).waitFor();
  const stranger = await browser.newPage({ locale: "zh-CN" });
  assert.equal((await stranger.goto(base + "/first-door-1")).status(), 404, "the old entry is gone");
  assert.equal((await stranger.goto(base + "/second-door-2")).ok(), true);
  await stranger.getByRole("button", { name: "登录" }).waitFor();
  assert.deepEqual(errors, []);
  console.log("Login entry: 404 without it, login through it, change with confirmation and password, everyone moved to the new address");
} finally {
  await browser.close();
  panel.kill();
  helper.close();
  await new Promise((done) => setTimeout(done, 300));
  rmSync(data, { recursive: true, force: true });
}
