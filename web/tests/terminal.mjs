// Terminal, connections and keys end to end. Starts its own panel with a password and -terminal,
// with a temporary home folder so the real authorized_keys is never touched. Needs bin/owohost.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { generateKeyPairSync } from "node:crypto";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const windows = process.platform === "win32";

const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-term-"));
const home = mkdtempSync(path.join(tmpdir(), "owohost-home-"));
const helper = await signInHelper(data, password);
const panel = spawn(bin("owohost"), ["-port", "8794", "-listen", "127.0.0.1", "-update-check=false", "-terminal", "-data", data, "-admin-socket", helper.socket], {
  env: { ...process.env, HOME: home, USERPROFILE: home, OWOHOST_VMREST_PASSWORD: "must-not-leak" },
});
const base = "http://127.0.0.1:8794";
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(base + "/api/v1/session")).ok) break;
    } catch (error) {
      if (i > 50) throw error;
    }
    await new Promise((done) => setTimeout(done, 100));
  }
  const context = await browser.newContext({ locale: "zh-CN", acceptDownloads: true });
  await context.grantPermissions(["clipboard-read", "clipboard-write"], { origin: base });
  const page = await context.newPage();
  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 1024]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), label + " overflow " + width);
      }
      await loadAxe(page);
      const result = await page.evaluate(() =>
        window.axe.run(document, {
          runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] },
          exclude: [[".xterm-helper-textarea"], [".xterm-accessibility"]],
        }),
      );
      assert.deepEqual(result.violations.map((v) => label + " " + v.id + " " + v.nodes.map((n) => n.target)), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  await page.goto(base + "/terminal");
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("heading", { level: 1, name: "终端" }).waitFor();
  const nav = page.locator("nav.side");
  await nav.getByRole("link", { name: "终端" }).waitFor();
  await nav.getByRole("link", { name: "连接与密钥" }).waitFor();

  // Opening asks for the password again; a wrong one is refused in the dialog.
  await page.getByRole("button", { name: "新建终端" }).click();
  const elevate = page.getByRole("dialog", { name: "再次输入密码" });
  await elevate.getByLabel("密码", { exact: true }).fill("wrong");
  await elevate.getByRole("button", { name: "确认" }).click();
  await elevate.getByText("密码不正确").or(elevate.getByText("密码错误")).first().waitFor();
  await elevate.getByLabel("密码", { exact: true }).fill(password);
  await elevate.getByRole("button", { name: "确认" }).click();
  await elevate.waitFor({ state: "hidden" });
  const status = page.locator(".term-status");
  await status.getByText(/已连接 · 本机/).waitFor();
  const tab = page.getByRole("tab").first();
  assert.equal(await tab.getAttribute("aria-selected"), "true");

  // Colours arrive as ANSI and are drawn in the theme's colours; the panel's secrets are not there.
  const screen = page.locator(".term-panel:not([hidden]) .term-screen");
  await screen.click();
  const red = windows ? "Write-Host -ForegroundColor Red owo-red; echo \"[$env:OWOHOST_VMREST_PASSWORD]\"" : "printf '\\033[31mowo-red\\033[0m\\n'; echo \"[$OWOHOST_VMREST_PASSWORD]\"";
  await page.keyboard.type(red);
  await page.keyboard.press("Enter");
  const coloured = screen.locator(".xterm-rows span", { hasText: "owo-red" }).filter({ has: page.locator(":scope") });
  await page.waitForFunction(() =>
    [...document.querySelectorAll(".term-panel:not([hidden]) .xterm-rows span")].some(
      (s) => s.textContent?.includes("owo-red") && /xterm-fg-(1|9)\b/.test(s.className),
    ),
  );
  void coloured;
  await page.waitForFunction(() => document.querySelector(".term-panel:not([hidden]) .xterm-rows")?.textContent?.includes("[]"));
  assert(!(await screen.innerText()).includes("must-not-leak"), "the panel's environment must not reach the shell");
  const colourOf = () =>
    page.evaluate(() => {
      const span = [...document.querySelectorAll(".term-panel:not([hidden]) .xterm-rows span")].find((s) => s.textContent?.includes("owo-red") && /xterm-fg-/.test(s.className));
      return getComputedStyle(span).color;
    });
  await page.emulateMedia({ colorScheme: "light" });
  const light = await colourOf();
  await page.emulateMedia({ colorScheme: "dark" });
  await page.waitForFunction((before) => {
    const span = [...document.querySelectorAll(".term-panel:not([hidden]) .xterm-rows span")].find((s) => s.textContent?.includes("owo-red") && /xterm-fg-/.test(s.className));
    return getComputedStyle(span).color !== before;
  }, light);
  await page.emulateMedia({ colorScheme: "light" });

  // A second terminal gets a tab; arrow keys move between tabs.
  await page.getByRole("button", { name: "新建终端" }).click();
  await page.getByRole("tab").nth(1).waitFor();
  assert.equal(await page.getByRole("tab").nth(1).getAttribute("aria-selected"), "true", "no second password within five minutes");
  await page.getByRole("tab").nth(1).focus();
  await page.keyboard.press("ArrowLeft");
  assert.equal(await page.getByRole("tab").first().getAttribute("aria-selected"), "true");
  await page.getByRole("tab").first().press("Delete");
  assert.equal(await page.getByRole("tab").first().getAttribute("aria-selected"), "true", "the remaining tab is selected");
  assert.equal(await page.getByRole("tab").count(), 1);

  // Ending the shell says so and offers to reconnect.
  await screen.click();
  await page.keyboard.type("exit");
  await page.keyboard.press("Enter");
  await status.getByText("已结束 · 程序已退出").waitFor({ timeout: 10000 });
  await status.getByRole("button", { name: "重新连接" }).waitFor();
  await accessible("terminal");
  // Reconnecting replaces the ended tab, also when no more could be opened.
  for (let n = 2; n <= 4; n++) {
    await page.getByRole("button", { name: "新建终端" }).click();
    await page.getByRole("tab").nth(n - 1).waitFor();
  }
  await page.getByRole("tab").first().click();
  await status.getByRole("button", { name: "重新连接" }).click();
  await page.locator(".term-bar").getByRole("button", { name: "新建终端", disabled: true }).waitFor();
  await page.getByRole("tab").nth(3).waitFor();
  await status.getByText(/已连接 · 本机/).waitFor();

  // Keys: generate one, download its private key once, and put it in authorized_keys.
  await nav.getByRole("link", { name: "连接与密钥" }).click();
  await page.getByRole("heading", { level: 1, name: "连接与密钥" }).waitFor();
  const pairs = page.locator("section", { has: page.getByRole("heading", { name: "面板的密钥对" }) });
  await pairs.getByLabel("名称").fill("browser test");
  await pairs.getByLabel("同时加入本机 authorized_keys").check();
  await pairs.getByLabel("生成后下载私钥").check();
  await pairs.getByLabel("私钥口令（可选）").fill("open sesame");
  const downloaded = page.waitForEvent("download");
  await pairs.getByRole("button", { name: "生成密钥对" }).click();
  const file = await downloaded;
  const pem = readFileSync(await file.path(), "utf8");
  assert(pem.startsWith("-----BEGIN OPENSSH PRIVATE KEY-----"), pem.slice(0, 40));
  await pairs.getByText("私钥只提供这一次").waitFor();
  await pairs.getByRole("cell", { name: "browser test", exact: true }).waitFor();
  const authorized = page.locator("section", { has: page.getByRole("heading", { name: "本机 authorized_keys" }) });
  await authorized.getByRole("cell", { name: "browser test", exact: true }).waitFor();
  const keyFile = path.join(home, ".ssh", "authorized_keys");
  assert(readFileSync(keyFile, "utf8").includes(" browser test"), "the public key is in the temporary home's file");
  const keys = await page.evaluate(async () => (await fetch("/api/v1/keys")).text());
  assert(!keys.includes("PRIVATE KEY"), "the private key is never served again");

  // Copy the public key.
  await pairs.getByRole("button", { name: "复制 browser test 的公钥" }).click();
  assert((await page.evaluate(() => navigator.clipboard.readText())).startsWith("ssh-ed25519 "));

  // A pasted line must be a key; removing one asks first and keeps a backup.
  await authorized.getByLabel("添加公钥").fill("not a key");
  await authorized.getByRole("button", { name: "添加公钥" }).click();
  await authorized.getByText("这不是一行有效的公钥。").waitFor();
  await authorized.getByRole("button", { name: "删除" }).click();
  const confirm = page.getByRole("dialog");
  await confirm.getByText("这是最后一把公钥").waitFor();
  await confirm.getByRole("button", { name: "删除" }).click();
  await page.locator(".toasts").getByText("已删除，原文件备份为 authorized_keys.owohost.bak。").waitFor();
  assert(existsSync(keyFile + ".owohost.bak"));
  await authorized.getByText("文件里还没有公钥。").waitFor();

  // Save an SSH connection that uses the key; the terminal offers it.
  const saved = page.locator("section", { has: page.getByRole("heading", { name: "已保存的连接" }) });
  await saved.getByLabel("名称").fill("test vm");
  await saved.getByLabel("主机").fill("192.0.2.10");
  await saved.getByLabel("用户名").fill("admin");
  await saved.getByRole("button", { name: "保存连接" }).click();
  await page.locator(".toasts").getByText("连接已保存。").waitFor();
  await saved.getByRole("cell", { name: "admin@192.0.2.10:22" }).waitFor();
  // A private key already in ~/.ssh is listed after a reload and can be chosen; it is never served.
  mkdirSync(path.join(home, ".ssh"), { recursive: true });
  const hostKey = generateKeyPairSync("rsa", { modulusLength: 2048, privateKeyEncoding: { type: "pkcs8", format: "pem" }, publicKeyEncoding: { type: "spki", format: "pem" } });
  writeFileSync(path.join(home, ".ssh", "host_key"), hostKey.privateKey, { mode: 0o600 });
  await page.reload();
  await page.getByRole("heading", { name: "主机上的密钥" }).waitFor();
  await page.getByRole("cell", { name: "host_key", exact: true }).waitFor();
  await saved.getByLabel("密钥", { exact: true }).selectOption("host:host_key");
  const listed = await page.evaluate(async () => (await fetch("/api/v1/keys")).text());
  assert(listed.includes("host:host_key") && !listed.includes("PRIVATE KEY"), "host keys are listed without their private half");
  await accessible("connections");
  await nav.getByRole("link", { name: "终端" }).click();
  await page.getByRole("option", { name: "test vm（admin@192.0.2.10）" }).waitFor({ state: "attached" });

  // The journal says who opened what, never what was typed.
  const journal = await page.evaluate(async () => (await fetch("/api/v1/operations?limit=200")).text());
  assert(journal.includes('"kind":"terminal"') && journal.includes('"action":"open"') && journal.includes('"kind":"keys"'), journal);
  assert(!journal.includes("owo-red") && !journal.includes("open sesame"), "no typed text or passphrase in the journal");

  console.log("Terminal: password again, ANSI colours in theme, tabs, exit, keys, authorized_keys, connections, journal and axe passed");
} finally {
  await browser.close();
  panel.kill();
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
  rmSync(home, { recursive: true, force: true });
}
