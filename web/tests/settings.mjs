// Listen address and vmrest account on the settings page. Starts its own panel and mock vmrest, with
// a temporary home so no real account is touched, and supervises the panel like owohostctl does: it
// exits with 75 to be started again. Needs bin/owohost, bin/mock-vmrest and a LAN address.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { networkInterfaces, tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const isPrivate = (ip) => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(ip);
const lan = Object.values(networkInterfaces())
  .flat()
  .find((a) => a.family === "IPv4" && !a.internal && isPrivate(a.address))?.address;
if (!lan) {
  console.log("Settings: skipped, this machine has no LAN address");
  process.exit(0);
}

const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-settings-"));
const home = mkdtempSync(path.join(tmpdir(), "owohost-settings-home-"));
const helper = await signInHelper(data, password);

const mock = spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8821"]);
let panel;
let stopping = false;
const start = () => {
  panel = spawn(bin("owohost"), ["-source", "vmware", "-endpoint", "http://127.0.0.1:8821", "-port", "8822", "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket], {
    env: { ...process.env, HOME: home, USERPROFILE: home, OWOHOST_SUPERVISED: "1" },
  });
  panel.on("exit", (code) => code === 75 && !stopping && start());
};
start();
const local = "http://127.0.0.1:8822";
const moved = `https://${lan}:8822`;
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
const up = async (page, url) => {
  for (let i = 0; ; i++) {
    try {
      await page.goto(url);
      return;
    } catch (error) {
      if (i > 60) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
};
try {
  const context = await browser.newContext({ locale: "zh-CN", ignoreHTTPSErrors: true });
  const page = await context.newPage();
  const signIn = async () => {
    await fillLogin(page, password);
    await page.getByRole("button", { name: "登录" }).click();
    await page.getByRole("heading", { level: 1 }).first().waitFor();
  };
  const elevate = async () => {
    const dialog = page.getByRole("dialog", { name: "再次输入密码" });
    await dialog.getByLabel("密码", { exact: true }).fill(password);
    await dialog.getByRole("button", { name: "确认" }).click();
    await dialog.waitFor({ state: "hidden" });
  };
  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 1024]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), label + " overflow " + width);
      }
      await loadAxe(page);
      const result = await page.evaluate(() =>
        window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }),
      );
      assert.deepEqual(result.violations.map((v) => label + " " + v.id + " " + v.nodes.map((n) => n.target)), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  await up(page, local + "/settings");
  await signIn();

  // Panel title: named first in the browser tab, in the top bar and on the overview; a browser that
  // has not signed in reads it too, so the login page says which machine it is.
  const naming = page.locator("section", { has: page.getByRole("heading", { name: "面板标题" }) });
  const titleField = naming.getByLabel("标题", { exact: true });
  await titleField.fill("x".repeat(41));
  assert.equal((await titleField.inputValue()).length, 40, "the field stops at 40 characters");
  await titleField.fill("  测试机 · 机房 A  ");
  await naming.getByRole("button", { name: "保存标题" }).click();
  await page.locator(".toasts").getByText("已保存面板标题").waitFor();
  await page.waitForFunction(() => document.title === "测试机 · 机房 A · 设置 · OwO! Host");
  assert.equal(await titleField.inputValue(), "测试机 · 机房 A");
  assert.equal(await page.locator(".brand .panel-name").innerText(), "测试机 · 机房 A");
  await page.getByRole("link", { name: "宿主机概览" }).click();
  await page.getByRole("heading", { level: 1, name: "测试机 · 机房 A" }).waitFor();
  const stranger = await browser.newContext({ locale: "zh-CN", ignoreHTTPSErrors: true });
  const login = await stranger.newPage();
  await login.goto(local + "/");
  await login.getByLabel("密码", { exact: true }).waitFor();
  await login.waitForFunction(() => document.title.startsWith("测试机 · 机房 A · "));
  await stranger.close();
  await page.goto(local + "/settings");
  await titleField.fill("");
  await naming.getByRole("button", { name: "保存标题" }).click();
  await page.locator(".toasts").getByText("已清除面板标题").waitFor();
  await page.waitForFunction(() => document.title === "设置 · OwO! Host");
  assert.equal(await page.locator(".brand .panel-name").count(), 0);

  // Changing parts keeps what was typed; the address names the part.
  await titleField.fill("draft");
  await page.getByRole("link", { name: "危险区域" }).click();
  await page.waitForURL(local + "/settings?part=danger");
  await titleField.waitFor({ state: "hidden" });
  await page.goBack();
  assert.equal(await titleField.inputValue(), "draft");
  await page.getByRole("link", { name: "危险区域" }).click();

  // vmrest account: the rules are checked while typing, saving asks for the password again.
  const vmrest = page.locator("section", { has: page.getByRole("heading", { name: "vmrest 账号" }) });
  await vmrest.getByText("8 到 12 位").waitFor();
  await vmrest.getByLabel("用户名").fill("panel");
  await vmrest.getByLabel("密码", { exact: true }).fill("short");
  assert(await vmrest.getByRole("button", { name: "创建账号" }).isDisabled());
  await vmrest.getByLabel("使用已有账号").check();
  await vmrest.getByLabel("密码", { exact: true }).fill("Probe-pw1x");
  await vmrest.getByRole("button", { name: "保存" }).click();
  await elevate();
  await page.locator(".toasts").getByText("已连接 vmrest").waitFor();
  assert.equal(await vmrest.getByLabel("密码", { exact: true }).inputValue(), "", "the password is not kept in the page");
  await accessible("settings");

  // Move to the LAN address: confirmed only after asking, and the panel restarts there.
  const listen = page.locator("section", { has: page.getByRole("heading", { name: "监听地址与端口" }) });
  // Tick only this address.
  const only = async (ip) => {
    for (const box of await listen.getByRole("checkbox").all()) {
      const address = await box.evaluate((el) => el.closest("label").querySelector(".listen-ip").textContent);
      await box.setChecked(address === ip);
    }
  };
  await only(lan);
  await listen.getByRole("button", { name: "更改" }).click();
  await page.getByRole("dialog").getByText("自动换回现在的").waitFor();
  await page.getByRole("dialog").getByRole("button", { name: "更改" }).click();
  await listen.getByRole("link", { name: moved }).waitFor();

  await up(page, moved + "/settings?part=danger");
  await signIn();
  const trial = page.locator(".trial");
  await trial.getByText(new RegExp("正在试用 " + lan.replace(/\./g, "\\.") + ":8822")).waitFor();
  await accessible("trial");
  await trial.getByRole("button", { name: "保留" }).click();
  await trial.waitFor({ state: "detached" });
  await page.reload();
  await listen.waitFor();
  assert.equal(await trial.count(), 0, "a kept address is not on trial again");
  await vmrest.getByText("已连接 vmrest").first().waitFor();

  // Back to this machine only, then take it back from the trial: the LAN address stays.
  await only("127.0.0.1");
  await listen.getByRole("button", { name: "更改" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "更改" }).click();
  await elevate();
  await listen.getByRole("link", { name: local }).waitFor();
  await up(page, local + "/settings?part=danger");
  await signIn();
  await trial.getByRole("button", { name: "换回原来的" }).click();
  await up(page, moved + "/settings?part=danger");
  await signIn();
  assert.equal(await trial.count(), 0);

  // A new port goes on trial the same way: refused below 1024, then tried and taken back.
  const portField = listen.getByLabel("端口");
  await portField.fill("80");
  assert(await listen.getByRole("button", { name: "更改" }).isDisabled(), "a low port is refused before asking");
  await portField.fill("8823");
  await listen.getByRole("button", { name: "更改" }).click();
  await page.getByRole("dialog", { name: `改到 ${lan}:8823？` }).getByRole("button", { name: "更改" }).click();
  await elevate();
  const movedPort = moved.replace(":8822", ":8823");
  await listen.getByRole("link", { name: movedPort }).waitFor();
  await up(page, movedPort + "/settings?part=danger");
  await signIn();
  await trial.getByText(`正在试用 ${lan}:8823`).waitFor();
  await trial.getByRole("button", { name: "换回原来的" }).click();
  await up(page, moved + "/settings?part=danger");
  await signIn();
  assert.equal(await trial.count(), 0);
  assert.equal(await listen.getByLabel("端口").inputValue(), "8822");

  const journal = await page.evaluate(async () => (await fetch("/api/v1/operations?limit=200")).text());
  assert(journal.includes('"action":"listen"') && journal.includes('"action":"vmrest"') && journal.includes(":8823"), journal);
  assert(!journal.includes("Probe-pw1x"), "no password in the journal");
  // A chosen address that is missing, such as one of a network that is down: the card says so, and
  // staying on the current one can be chosen.
  await page.route("**/api/v1/settings/listen", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), waiting: ["192.0.2.10"] } });
  });
  await page.reload();
  await listen.getByText("192.0.2.10 现在打不开").waitFor();
  assert(await listen.getByRole("button", { name: "更改" }).isEnabled(), "the current address can be kept for good");
  await accessible("waiting for an address");

  console.log("Settings: vmrest account, listen address and port trials, keep, revert, missing address and axe passed");
} finally {
  stopping = true;
  await browser.close();
  panel.kill();
  mock.kill();
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
  rmSync(home, { recursive: true, force: true });
}
