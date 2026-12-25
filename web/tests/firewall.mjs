// The firewall page: rules, default drop, the trial and its confirmation. Starts its own panel with a
// password; the privileged helper is replaced by an in-page fake, so this machine's firewall is never
// touched (the helper's rules are covered by the Go tests). Needs bin/owohost.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-firewall-"));
const helper = await signInHelper(data, password);
const port = 8826;
const panel = spawn(bin("owohost"), ["-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
const base = `http://127.0.0.1:${port}`;

const state = {
  off: false,
  policy: { defaultInbound: "accept", rules: [{ id: "web1", action: "allow", protocol: "tcp", ports: "443", source: "", comment: "网页", enabled: true }] },
  trial: null,
  trialSeconds: 90,
  status: {},
  revision: 1,
};
const protectedList = [
  { label: "ICMP", protocol: "icmp" },
  { label: "OwO! Host 面板", protocol: "tcp", port: 8780 },
  { label: "SSH", protocol: "tcp", port: 2045 },
];
const sent = [];
const fake = async (route) => {
  const request = route.request();
  const p = new URL(request.url()).pathname.replace("/api/v1/admin", "");
  const method = request.method();
  const body = request.postData() ? JSON.parse(request.postData()) : {};
  const ok = (json) => route.fulfill({ json });
  if (p === "") return ok({ schemaVersion: 1, supported: true, running: !state.off, features: ["firewall"] });
  if (state.off) return route.fulfill({ status: 503, json: { error: "agentOff" } });
  if (method === "GET") {
    if (state.trial?.until < Date.now()) state.trial = null;
    return ok({
      backend: "nftables", status: { available: true, others: ["ufw"], systemDefault: "accept", ...state.status }, policy: state.policy,
      protected: protectedList, trial: state.trial, trialSeconds: 90, revision: "r" + state.revision,
    });
  }
  sent.push({ method, path: p, body });
  if (p === "/firewall" && method === "PUT") {
    if (body.revision !== "r" + state.revision) return route.fulfill({ status: 409, json: { error: "changed" } });
    if (body.rules.some((r) => r.action === "deny" && r.ports === "2045" && !r.source) && !body.acceptRisk) {
      return route.fulfill({ status: 409, json: { error: "risky", detail: "SSH" } });
    }
    state.trial = { policy: { defaultInbound: body.defaultInbound, rules: body.rules.map((r, n) => ({ ...r, id: r.id || "R" + n })) }, seconds: state.trialSeconds };
    return ok({ seconds: 90 });
  }
  if (p === "/firewall/confirm") {
    state.policy = state.trial.policy;
    state.revision++;
    state.trial = null;
    return ok({ result: "ok" });
  }
  if (p === "/firewall/revert") {
    state.trial = null;
    return ok({ result: "reverted" });
  }
  return route.fulfill({ status: 404, json: { error: "notFound" } });
};

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await browser.newPage({ locale: "zh-CN" });
  page.on("pageerror", (error) => console.error("page error:", error.message));
  for (let i = 0; ; i++) {
    try {
      await page.goto(base + "/firewall");
      break;
    } catch (error) {
      if (i > 40) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  // Changes go through the panel's real elevation: the first one asks for the password again.
  let elevated = false;
  await page.route(/\/api\/v1\/admin(\/|$)/, (route) => {
    if (route.request().method() !== "GET" && !elevated) return route.fulfill({ status: 403, json: { error: "elevationRequired" } });
    return fake(route);
  });
  await page.route("**/api/v1/elevate", async (route) => {
    const response = await route.fetch();
    elevated = response.ok();
    await route.fulfill({ response });
  });
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("heading", { level: 1, name: "防火墙" }).waitFor();

  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 390, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${label} overflows at ${width} (${theme})`);
      }
      await loadAxe(page);
      const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
      assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  // On a system that offers only the firewall, the other host access pages stay out of the menu.
  const nav = page.getByRole("navigation", { name: "导航" });
  await nav.getByRole("link", { name: "防火墙" }).waitFor();
  assert.equal(await nav.getByRole("link", { name: "WireGuard" }).count(), 0);
  await page.getByText("ufw 也在运行").waitFor();
  await accessible("firewall");

  // A preset fills the form; the rule waits on the page until it is applied.
  const form = page.locator("form", { has: page.getByRole("heading", { name: "添加规则" }) });
  await form.getByRole("button", { name: "SSH" }).click();
  assert.equal(await form.getByLabel("端口", { exact: true }).inputValue(), "22");
  await form.getByLabel("端口", { exact: true }).fill("2045");
  await form.getByLabel("动作").selectOption("deny");
  await form.getByRole("button", { name: "添加规则" }).click();
  await page.getByRole("row", { name: /2045/ }).getByText("拒绝").waitFor();
  await page.getByLabel("拒绝，只放行规则和保留入口").check();
  await page.getByText("保留入口", { exact: true }).waitFor();
  await page.getByText("TCP 8780").waitFor();
  await page.getByText("有尚未应用的修改。").waitFor();
  await accessible("draft");

  // A deny rule that closes SSH for everyone asks first; the change then goes on trial.
  await page.getByRole("button", { name: "应用并试用 90 秒" }).click();
  const dialog = page.getByRole("dialog", { name: "再次输入密码" });
  await dialog.getByLabel("密码", { exact: true }).fill(password);
  await dialog.getByRole("button", { name: "确认" }).click();
  const risky = page.getByRole("dialog", { name: "这些规则会挡住保留入口" });
  await risky.getByText("对所有来源关闭：SSH").waitFor();
  await risky.getByRole("button", { name: "仍然应用" }).click();
  await page.getByRole("heading", { name: "正在试用新的规则" }).waitFor();
  const last = sent.at(-1).body;
  assert.equal(last.acceptRisk, true);
  assert.equal(last.defaultInbound, "drop");
  assert.deepEqual(last.rules.map((r) => [r.id, r.action, r.ports]), [["web1", "allow", "443"], ["", "deny", "2045"]]);
  await page.getByText("试用期间不能修改").waitFor();
  assert(await page.getByRole("button", { name: "应用并试用 90 秒" }).isDisabled());
  await accessible("trial");

  await page.getByRole("button", { name: "保留" }).click();
  await page.getByRole("heading", { name: "正在试用新的规则" }).waitFor({ state: "detached" });
  await page.locator(".listHead").getByText("默认拒绝").waitFor();
  assert.equal(sent.at(-1).path, "/firewall/confirm");

  // Nobody confirms: the helper goes back a little after the count ends, and the page notices.
  state.trialSeconds = 1;
  await page.getByLabel("放行（默认）").check();
  await page.getByRole("button", { name: "应用并试用 90 秒" }).click();
  await page.getByRole("dialog", { name: "这些规则会挡住保留入口" }).getByRole("button", { name: "仍然应用" }).click();
  await page.getByRole("heading", { name: "正在试用新的规则" }).waitFor();
  Object.assign(state.trial, { seconds: 0, until: Date.now() + 3500 });
  await page.getByText("时间到，正在换回原来的规则").waitFor();
  assert(await page.getByRole("button", { name: "保留" }).isDisabled());
  await page.getByRole("heading", { name: "正在试用新的规则" }).waitFor({ state: "detached", timeout: 8000 });
  assert(await page.getByRole("button", { name: "应用并试用 90 秒" }).isEnabled(), "the draft can be edited again");

  // Rules that are not in force are not shown as if they were.
  state.status = { missing: true, off: ["Public", "Domain"] };
  await page.reload();
  await page.getByText("sudo systemctl restart owohost-firewall").waitFor();
  await page.getByText("Public、Domain").waitFor();
  await accessible("not in force");

  // The helper off: the page says how to turn it on.
  state.off = true;
  await page.reload();
  await page.getByText("sudo owohostctl admin on").waitFor();
  console.log("Firewall: rules, presets, default drop, risky consent, trial, keep, expiry, rules not in force and axe passed");
} finally {
  await browser.close();
  panel.kill();
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
