// The overview kept the same on two paired panels: refused without the administrator, asked about
// when the layouts differ, both directions, the look, the devices, copying once, undoing, and what a
// host cannot show. Runs two real panels on this machine's LAN address, as panels only pair over
// HTTPS. Needs bin/owohost, bin/mock-vmrest and a LAN address.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync } from "node:fs";
import { networkInterfaces, tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { accessible, shots } from "./fixture.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const isPrivate = (ip) => /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)/.test(ip);
const lan = Object.values(networkInterfaces())
  .flat()
  .find((a) => a.family === "IPv4" && !a.internal && isPrivate(a.address))?.address;
if (!lan) {
  console.log("Overview sync: skipped, this machine has no LAN address");
  process.exit(0);
}

const password = randomBytes(12).toString("base64url");
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
const mock = spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8871"]);
const errors = [];
const opened = [];

/** A panel with a signed-in page of its own. hidden are programs its host is said to lack. */
async function open(name, port, source, hidden = []) {
  const data = mkdtempSync(path.join(tmpdir(), "owohost-sync-"));
  const helper = await signInHelper(data, password);
  const process = spawn(bin("owohost"), [...source, "-port", String(port), "-listen", lan, "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
  opened.push({ data, helper, process });
  // Each browser context stands for a browser of its own; cookies do not tell ports apart.
  const context = await browser.newContext({ locale: "zh-CN", ignoreHTTPSErrors: true, colorScheme: "light", viewport: { width: 1280, height: 900 } });
  const page = await context.newPage();
  page.setDefaultTimeout(10_000);
  page.on("pageerror", (error) => errors.push(name + ": " + error.message));
  await context.route("**/api/v1/components", async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    body.components = ["vmware", "wireguard"].map((id) => ({ id, installed: !hidden.includes(id), canInstall: false, packages: [] }));
    await route.fulfill({ response, json: body });
  });
  const url = `https://${lan}:${port}`;
  for (let i = 0; ; i++) {
    try {
      await page.goto(url + "/");
      break;
    } catch (error) {
      if (i > 60) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.locator("main#overview").waitFor();
  const api = (method, path, body) =>
    page.evaluate(
      async ([method, path, body]) => {
        const response = await fetch("/api/v1/" + path, { method, body: body && JSON.stringify(body) });
        return { status: response.status, body: await response.json().catch(() => null) };
      },
      [method, path, body],
    );
  assert.equal((await api("POST", "elevate", { password })).status, 200);
  assert.equal((await api("PUT", "title", { title: name })).status, 200);
  return { page, api, url, helper };
}
const layoutOf = async (panel) => (await panel.api("GET", "overview")).body.widgets?.map((w) => w.id) ?? null;
/** Waits for something the panels do between themselves. */
async function until(what, check) {
  for (let i = 0; i < 60; i++) {
    if (await check()) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  assert.fail(what);
}
const openSync = async (page) => {
  await page.getByRole("button", { name: "编辑视图" }).click();
  await page.getByRole("button", { name: "同步", exact: true }).click();
  await page.getByRole("dialog", { name: "同步概览" }).waitFor();
};
const root = (page, name) => page.evaluate((name) => document.documentElement.dataset[name], name);

try {
  const [alpha, beta] = await Promise.all([
    open("alpha", 8870, ["-source", "mock", "-endpoint", "http://127.0.0.1:8871"]),
    open("beta", 8872, [], ["vmware", "wireguard"]),
  ]);
  // Without a paired panel there is nothing to sync with.
  await alpha.page.getByRole("button", { name: "编辑视图" }).click();
  assert.equal(await alpha.page.getByRole("button", { name: "同步", exact: true }).count(), 0);

  const { code } = (await alpha.api("POST", "peers/code")).body;
  const { fingerprint } = (await beta.api("POST", "peers/check", { url: alpha.url })).body;
  assert.equal(fingerprint, (await alpha.api("GET", "peers")).body.self.fingerprint);
  assert.equal((await beta.api("POST", "peers", { url: alpha.url, fingerprint, code })).status, 200);
  const card = (id) => ({ id, size: "half" });
  await alpha.api("PUT", "overview/layout", { widgets: ["figures", "vm-power", "wireguard", "storage"].map(card) });
  await beta.api("PUT", "overview/layout", { widgets: ["storage", "figures"].map(card) });
  await alpha.api("PUT", "overview/devices", { devices: [{ name: "NAS", mac: "aa:bb:cc:dd:ee:01" }] });
  await beta.api("PUT", "overview/devices", { devices: [{ name: "PC", mac: "aa:bb:cc:dd:ee:02" }] });
  await alpha.page.reload();

  // Switched on at one end; the layouts differ, so it asks first and changes nothing before that.
  await openSync(alpha.page);
  const dialog = alpha.page.getByRole("dialog", { name: "同步概览" });
  const auto = dialog.getByRole("checkbox", { name: "自动同步" });
  assert.equal(await dialog.getByRole("checkbox", { name: "外观" }).isChecked(), true);
  assert.equal(await dialog.getByRole("checkbox", { name: "常用唤醒设备" }).isChecked(), false);
  if (shots) await alpha.page.screenshot({ path: path.join(shots, "sync-off.png") });
  await auto.click();
  await dialog.getByRole("group", { name: /beta 和这台的布局或外观不一样/ }).waitFor();
  assert.match(await alpha.page.evaluate(() => document.activeElement.textContent), /^用这台的/);
  assert.deepEqual(await layoutOf(beta), ["storage", "figures"]);
  if (shots) await alpha.page.screenshot({ path: path.join(shots, "sync-differs.png") });
  await dialog.getByRole("button", { name: "取消" }).click();
  assert.equal(await auto.isChecked(), false);
  await auto.click();
  await dialog.getByRole("button", { name: /^用这台的/ }).click();
  await alpha.page.getByText("已和 beta 自动同步。").waitFor();
  assert.equal(await auto.isChecked(), true);
  assert.deepEqual(await layoutOf(beta), ["figures", "vm-power", "wireguard", "storage"]);
  assert.equal((await beta.api("GET", "overview")).body.devices.length, 1, "devices stay apart unless chosen");
  await accessible(alpha.page, "sync-dialog");

  // The devices of both are joined.
  await dialog.getByRole("checkbox", { name: "常用唤醒设备" }).click();
  await alpha.page.getByText("已更新和 beta 的同步内容。").waitFor();
  for (const panel of [alpha, beta]) assert.deepEqual((await panel.api("GET", "overview")).body.devices.map((d) => d.name), ["NAS", "PC"]);
  await dialog.getByRole("button", { name: "关闭" }).click();
  await alpha.page.getByRole("button", { name: "取消" }).click();

  // The other host says which cards it cannot show and why, until told that this is known.
  await beta.page.reload();
  const lost = beta.page.locator(".notice", { hasText: "这台主机缺少服务，下面的组件无法显示" });
  await lost.waitFor();
  assert.match(await lost.innerText(), /没有安装 VMware Workstation：虚拟机/);
  assert.match(await lost.innerText(), /没有安装 WireGuard：/);
  await accessible(beta.page, "sync-lost");
  await lost.getByRole("button", { name: "知道了" }).click();
  await lost.waitFor({ state: "detached" });
  await beta.page.reload();
  await beta.page.locator("main .meters").first().waitFor();
  assert.equal(await lost.count(), 0);
  assert.equal(await alpha.page.locator(".notice", { hasText: "无法显示" }).count(), 0, "this host has everything");

  // Arranged at the other end: it arrives here, with what that host cannot show still in its place.
  await beta.page.getByRole("button", { name: "编辑视图" }).click();
  await beta.page.getByRole("button", { name: "移走 存储" }).click();
  await beta.page.getByRole("button", { name: "移走", exact: true }).last().click();
  await beta.page.getByRole("button", { name: "完成" }).click();
  await until("the change of beta did not reach alpha", async () => JSON.stringify(await layoutOf(alpha)) === '["figures","vm-power","wireguard"]');

  // The look follows, in both directions, also into a language.
  await alpha.page.locator(".user-menu summary").click();
  await alpha.page.locator(".user-menu select").nth(1).selectOption("glass");
  await alpha.page.locator(".user-menu select").nth(0).selectOption("dark");
  await until("the look of alpha did not reach beta", async () => {
    const { look } = (await beta.api("GET", "overview")).body;
    return look.theme === "dark" && look.style === "glass";
  });
  await beta.page.reload();
  await until("beta does not follow the look", async () => (await root(beta.page, "theme")) === "dark" && (await root(beta.page, "interface")) === "glass");
  await beta.page.locator(".user-menu summary").click();
  await beta.page.locator(".user-menu select").nth(2).selectOption("en");
  await beta.page.getByRole("button", { name: "Edit view" }).waitFor();
  await until("the language of beta did not reach alpha", async () => (await alpha.api("GET", "overview")).body.look.lang === "en");
  await alpha.page.reload();
  await alpha.page.getByRole("button", { name: "Edit view" }).waitFor();
  await alpha.page.locator(".user-menu summary").click();
  await alpha.page.locator(".user-menu select").nth(2).selectOption("zh-CN");
  await alpha.page.getByRole("button", { name: "编辑视图" }).waitFor();

  // Switched off here, both keep what they have; from then on only by hand.
  await openSync(alpha.page);
  await auto.click();
  await alpha.page.getByText("已停止和 beta 同步").waitFor();
  assert.equal((await beta.api("GET", "overview")).body.nodes[0].auto, false);
  await beta.api("PUT", "overview/layout", { widgets: ["trend"].map(card) });
  await dialog.getByRole("button", { name: "从 beta 复制" }).click();
  await alpha.page.getByText("已换成 beta 的布局。").waitFor();
  assert.deepEqual(await layoutOf(alpha), ["trend"]);
  await dialog.getByRole("button", { name: "换回原来的布局" }).click();
  await alpha.page.getByText("已换回原来的布局。").waitFor();
  assert.deepEqual(await layoutOf(alpha), ["figures", "vm-power", "wireguard"]);
  await dialog.getByRole("button", { name: "复制到 beta" }).click();
  await alpha.page.getByText("已复制到 beta。").waitFor();
  await dialog.getByText("在线", { exact: true }).waitFor();
  assert.deepEqual(await layoutOf(beta), ["figures", "vm-power", "wireguard"]);

  // Replaced together, the layout and the devices come back together.
  const names = async () => (await alpha.api("GET", "overview")).body.devices.map((d) => d.name);
  await beta.api("PUT", "overview/layout", { widgets: ["trend"].map(card) });
  await beta.api("PUT", "overview/devices", { devices: [{ name: "Printer", mac: "aa:bb:cc:dd:ee:03" }] });
  await dialog.getByRole("checkbox", { name: "常用唤醒设备" }).check();
  await dialog.getByRole("button", { name: "从 beta 复制" }).click();
  await dialog.getByText(/原来的布局和唤醒设备在 .+ 换成了 beta 的。/).waitFor();
  assert.deepEqual(await names(), ["Printer", "NAS", "PC"]);
  if (shots) await alpha.page.screenshot({ path: path.join(shots, "sync-undo-both.png") });
  await dialog.getByRole("button", { name: "换回原来的布局和设备" }).click();
  await alpha.page.getByText("已换回原来的布局和唤醒设备。").waitFor();
  assert.deepEqual(await names(), ["NAS", "PC"]);
  assert.deepEqual(await layoutOf(alpha), ["figures", "vm-power", "wireguard"]);

  // The other host has no such administrator any more: refused, with the reason, nothing changed.
  beta.helper.forget("admin");
  await alpha.api("PUT", "overview/layout", { widgets: ["network"].map(card) });
  await dialog.getByRole("button", { name: "复制到 beta" }).click();
  await dialog.getByRole("alert").filter({ hasText: "beta 上没有和你同名的管理员账户" }).waitFor();
  await auto.click();
  await dialog.getByRole("alert").filter({ hasText: "beta 上没有和你同名的管理员账户" }).waitFor();
  assert.equal(await auto.isChecked(), false);
  if (shots) await alpha.page.screenshot({ path: path.join(shots, "sync-refused.png") });

  // A panel from before this feature.
  await alpha.page.route("**/api/v1/overview/sync/*", (route) => route.fulfill({ status: 409, contentType: "application/json", body: '{"error":"outdated"}' }));
  await auto.click();
  await dialog.getByRole("alert").filter({ hasText: "beta 的面板版本太旧" }).waitFor();

  // An ordinary account has no such button.
  await alpha.api("POST", "logout");
  await alpha.page.goto(alpha.url + "/");
  assert.equal(await alpha.page.getByRole("button", { name: "同步", exact: true }).count(), 0);
  assert.deepEqual(errors, []);
  console.log("Overview sync: PASS");
} catch (error) {
  if (shots) await Promise.all(browser.contexts().map((c, i) => c.pages()[0].screenshot({ path: path.join(shots, `sync-failed-${i}.png`) })));
  throw error;
} finally {
  await browser.close();
  mock.kill();
  for (const { process } of opened) process.kill();
  for (const { helper } of opened) helper.close();
  await new Promise((done) => setTimeout(done, 300));
  for (const { data } of opened) rmSync(data, { recursive: true, force: true });
}
