// The internal DNS page: turning it on for WireGuard interfaces, what is left to do on each device,
// adding, importing, changing and deleting names, looking one up, failures that say what is wrong,
// and turning it off. Starts its own panel with a password; the privileged helper is replaced by an
// in-page fake, so nothing on this machine changes. Needs bin/owohost.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { wrappedCells } from "./oneline.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const require = createRequire(import.meta.url);
const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-dns-"));
const helper = await signInHelper(data, password);
const port = 8829;
const panel = spawn(bin("owohost"), ["-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
const base = `http://127.0.0.1:${port}`;

const peer = (name, extra = {}) => ({ id: name, name, publicKey: "k" + name, address: "10.8.0.9", disabled: false, hasKey: true, lastHandshake: null, received: 0, sent: 0, ...extra });
const wire = [
  { name: "wg0", managed: true, address: "10.8.0.1/24", dns: [], routes: [], extra: [], gateway: null, active: true, enabled: true, peers: [peer("手机"), peer("server", { hasKey: false }), peer("old", { disabled: true })] },
  { name: "wg1", managed: true, address: "10.9.0.1/24", dns: [], routes: [], extra: [], gateway: null, active: true, enabled: true, peers: [] },
  { name: "byhand", managed: false, dns: [], routes: [], extra: [], gateway: null, active: true, enabled: true, peers: [] },
];
const state = { installed: true, wire: [], fail: null, dns: { enabled: false, active: false, interfaces: [], suffix: "home.arpa", upstreams: ["192.168.0.1"], records: [], health: null } };
const record = (r) => {
  const given = r.name.toLowerCase();
  const name = given.includes(".") ? given : given + "." + state.dns.suffix;
  return { ...r, name, public: !name.endsWith("." + state.dns.suffix), unreachable: r.address === "172.16.0.9", thisHost: r.address === "192.168.0.15" };
};
const sent = [];
const fake = async (route) => {
  const request = route.request();
  const url = new URL(request.url());
  const p = url.pathname.replace("/api/v1/admin", "");
  const method = request.method();
  const ok = (json = { result: "ok" }) => route.fulfill({ json });
  if (p === "") return ok({ schemaVersion: 1, supported: true, running: true, features: ["wireguard", "dns", "firewall"] });
  if (method === "GET") {
    if (p === "/dns") return ok({ schemaVersion: 1, installed: true, ...state.dns });
    if (p === "/wireguard") return ok({ installed: true, qr: true, resolvconf: true, interfaces: state.wire, clients: [] });
    if (p === "/dns/diagnose" && url.searchParams.has("name")) {
      const name = url.searchParams.get("name");
      if (name === "a b") return route.fulfill({ status: 400, json: { error: "name", detail: name } });
      return ok({ lookup: name === "nas" ? { name: "nas.home.arpa", addresses: ["192.168.0.20"], source: "record", record: "nas.home.arpa" } : { name: name + ".home.arpa", addresses: [], source: "suffix" } });
    }
    if (p === "/dns/diagnose")
      return ok({ checks: [{ id: "running", ok: true }, { id: "upstream", ok: true, detail: "192.168.0.1" }, { id: "upstream", ok: false, detail: "192.168.0.2" }, { id: "firewall", ok: true }], logs: "dnsmasq[1]: started, version 2.92" });
    return route.fulfill({ status: 404, json: { error: "notFound" } });
  }
  const body = request.postData() ? JSON.parse(request.postData()) : {};
  sent.push({ method, path: p, body });
  if (state.fail) {
    const json = state.fail;
    state.fail = null;
    return route.fulfill({ status: 409, json });
  }
  const d = state.dns;
  if (p === "/dns" && !body.enabled) Object.assign(d, { enabled: false, active: false, health: null });
  else if (p === "/dns") Object.assign(d, { enabled: true, active: true, suffix: body.suffix, upstreams: body.upstreams, health: { answers: true, upstream: true }, interfaces: body.interfaces.map((i) => ({ ...i, address: "10.8.0.1" })) });
  else if (p === "/dns/groups") d.records.forEach((r) => body.names.includes(r.name) && (r.group = body.name));
  else if (p.startsWith("/dns/groups/")) {
    const group = decodeURIComponent(p.replace("/dns/groups/", ""));
    const members = d.records.filter((r) => r.group === group);
    if (method === "DELETE") members.forEach((r) => (r.group = ""));
    else if (body.names) {
      members.forEach((r) => (r.group = ""));
      d.records.forEach((r) => body.names.includes(r.name) && (r.group = body.name));
    } else members.forEach((r) => (r.enabled = body.enabled));
  } else if (p === "/dns/records") d.records.push(...body.records.map(record));
  else {
    const at = d.records.findIndex((r) => r.name === decodeURIComponent(p.replace("/dns/records/", "")));
    if (method === "DELETE") d.records.splice(at, 1);
    else d.records[at] = record(body);
  }
  return ok();
};

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await browser.newPage({ locale: "zh-CN" });
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  page.on("console", (m) => /unique "key"|same key/.test(m.text()) && errors.push(m.text()));
  for (let i = 0; ; i++) {
    try {
      await page.goto(base + "/dns");
      break;
    } catch (error) {
      if (i > 40) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  let elevated = false;
  await page.route(/\/api\/v1\/admin(\/|$)/, (route) => {
    if (route.request().method() !== "GET" && !elevated) return route.fulfill({ status: 403, json: { error: "elevationRequired" } });
    return fake(route);
  });
  await page.route("**/api/v1/elevate", (route) => {
    elevated = true;
    return route.fulfill({ json: { result: "ok" } });
  });
  await page.route("**/api/v1/components", (route) =>
    route.fulfill({ json: { schemaVersion: 1, components: [{ id: "dnsmasq", installed: state.installed, canInstall: true, packages: ["dnsmasq-base"] }] } }),
  );
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("heading", { level: 1, name: "内网 DNS" }).waitFor();

  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 390, 768, 1024, 1280, 1440, 1920]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${label} overflows at ${width} (${theme})`);
        if (width >= 768) assert.deepEqual(await page.evaluate(wrappedCells), [], `${label} at ${width} (${theme})`);
      }
      await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
      const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
      assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };
  const solid = () => page.locator("#dns button.primary").evaluateAll((list) => list.filter((b) => b.getClientRects().length && !b.closest("dialog")).map((b) => b.textContent.trim()));
  const toast = (text) => page.locator(".toasts").getByText(text).first().waitFor();
  const shot = async (name) => process.env.SHOTS && (await page.screenshot({ path: path.join(process.env.SHOTS, name + ".png"), fullPage: true }));

  // Without a managed WireGuard interface there is nothing to turn on; the page says where to go.
  await page.getByText("它只在面板管理的 WireGuard 接口上应答").waitFor();
  assert.deepEqual(await solid(), []);
  state.wire = wire;
  await page.reload();
  await page.getByRole("button", { name: "启用内网 DNS" }).waitFor();
  assert.deepEqual(await solid(), ["启用内网 DNS"]);
  await accessible("off");

  // Turning it on: only managed interfaces are offered. A failure keeps the form and names the program.
  await page.getByRole("button", { name: "启用内网 DNS" }).click();
  const on = page.getByRole("dialog", { name: "启用内网 DNS" });
  assert.equal(await on.getByRole("checkbox").count(), 4);
  await on.getByRole("checkbox", { name: /^wg1/ }).uncheck();
  assert.equal(await on.getByLabel("上游服务器").inputValue(), "192.168.0.1");
  await accessible("turn on window");
  state.fail = { error: "dnsPortTaken", detail: "named" };
  await on.getByRole("button", { name: "启用内网 DNS" }).click();
  const elevate = page.getByRole("dialog", { name: "再次输入密码" });
  await elevate.getByLabel("密码", { exact: true }).fill(password);
  await elevate.getByRole("button", { name: "确认" }).click();
  await on.getByText(/其他程序占用了这里的 53 端口.*named/).waitFor();
  await on.getByRole("button", { name: "启用内网 DNS" }).click();
  await on.waitFor({ state: "detached" });
  assert.deepEqual(sent.at(-1), { method: "PUT", path: "/dns", body: { enabled: true, interfaces: [{ name: "wg0", clientDns: true }], suffix: "home.arpa", upstreams: ["192.168.0.1"] } });

  // It then lists what to do per user: import again, or the line for a key the panel does not have.
  const devices = page.getByRole("dialog", { name: "让设备用上内网 DNS" });
  await devices.getByRole("listitem").filter({ hasText: "手机" }).getByText("重新导入或扫码").waitFor();
  await devices.getByRole("listitem").filter({ hasText: "server" }).getByText("DNS = 10.8.0.1").waitFor();
  assert.equal(await devices.getByRole("listitem").count(), 2, "disabled users are left out");
  await accessible("devices window");
  await devices.getByRole("button", { name: "关闭" }).click();
  await page.getByText("正常", { exact: true }).waitFor();
  assert.deepEqual(await solid(), ["添加记录"]);

  // Adding: the full name shows while typing, and a public name says what it does.
  await page.getByRole("button", { name: "添加记录" }).click();
  const add = page.getByRole("dialog", { name: "添加记录" });
  await add.getByLabel("域名", { exact: true }).fill("www.example.com");
  await add.getByText("连着的设备会用你填的地址，不再用公网地址").waitFor();
  await add.getByLabel("域名", { exact: true }).fill("NAS");
  await add.getByText("完整域名：nas.home.arpa").waitFor();
  const before = sent.length;
  await add.getByRole("button", { name: "添加记录" }).click();
  await add.getByText("请填 IPv4 或 IPv6 地址").waitFor();
  assert.equal(sent.length, before);
  await add.getByLabel("IPv4 地址").fill("127.0.0.1");
  state.fail = { error: "address", detail: "nas.home.arpa" };
  await add.getByRole("button", { name: "添加记录" }).click();
  await add.getByText(/请填其他设备能访问的地址/).waitFor();
  await add.getByLabel("IPv4 地址").fill("192.168.0.20");
  await add.getByLabel(/同时包含它的子域名/).check();
  await accessible("add window");
  await add.getByRole("button", { name: "添加记录" }).click();
  await toast("已添加 nas.home.arpa");
  assert.equal(sent.at(-1).body.records[0].below, true);

  // Import shows what will be added and what is left out before anything is sent.
  await page.getByRole("button", { name: "导入 hosts" }).click();
  const imp = page.getByRole("dialog", { name: "从 hosts 导入" });
  await imp.getByLabel("hosts 内容").fill(
    ["127.0.0.1 localhost", "::1 ip6-localhost", "# only a comment", "192.168.0.20 nas", "192.168.0.21 git gitlab.example.com # 代码仓库", "fd00::21 git", "172.16.0.9 far", "192.168.0.15 panel", "300.1.1.1 bad", "192.168.0.8 名字"].join("\n"),
  );
  await imp.getByText("将添加 4 条，跳过 5 条").waitFor();
  await accessible("import window");
  await shot("import");
  await imp.getByRole("button", { name: "添加 4 条" }).click();
  await toast("已添加 4 条记录");
  const git = sent.at(-1).body.records.find((r) => r.name === "git.home.arpa");
  assert.deepEqual(git, { name: "git.home.arpa", address: "192.168.0.21", address6: "fd00::21", below: false, comment: "代码仓库", group: "", enabled: true });

  // The table says which names the devices cannot reach and which replace a public one.
  const row = (name) => page.getByRole("row", { name: new RegExp(name) });
  await row("far.home.arpa").getByText("连不到").waitFor();
  await row("gitlab.example.com").getByText("替换公网域名 · 代码仓库").waitFor();
  await page.getByText("sudo owohostctl config host add panel.home.arpa").waitFor();
  await accessible("records");
  await shot("records");
  await page.setViewportSize({ width: 390, height: 900 });
  await shot("records-390");
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.getByLabel("搜索记录").fill("代码");
  assert.equal(await page.locator(".dn-table tbody tr").count(), 2);
  await page.getByLabel("搜索记录").fill("");
  assert.equal(await page.locator(".vm-group-head").count(), 0, "without groups the table stays flat");

  // Groups: made from existing records, changed as a whole, folded, searched, and dissolved.
  await page.getByRole("button", { name: "新建分组" }).click();
  const make = page.getByRole("dialog", { name: "新建分组" });
  await make.getByLabel("分组名称").fill("Web/API");
  const unsent = sent.length;
  await make.getByRole("button", { name: "新建", exact: true }).click();
  await make.getByText("请至少选一条记录").waitFor();
  assert.equal(sent.length, unsent);
  await make.getByLabel("git.home.arpa").check();
  await make.getByLabel("gitlab.example.com").check();
  await make.getByText("已选 2 条").waitFor();
  assert.equal(await make.getByText("请至少选一条记录").count(), 0, "the message goes once it no longer holds");
  await accessible("new group window");
  await shot("group-window");
  state.fail = { error: "groupExists", detail: "Web/API" };
  await make.getByRole("button", { name: "新建", exact: true }).click();
  await make.getByText(/已有同名分组/).waitFor();
  await make.getByRole("button", { name: "新建", exact: true }).click();
  await toast("已新建分组“Web/API”");
  assert.deepEqual(sent.at(-1), { method: "POST", path: "/dns/groups", body: { name: "Web/API", names: ["git.home.arpa", "gitlab.example.com"] } });
  const heads = page.locator(".vm-group-head strong");
  assert.deepEqual(await heads.allTextContents(), ["Web/API", "未分组"]);
  await page.getByRole("button", { name: "编辑 nas.home.arpa" }).click();
  const into = page.getByRole("dialog", { name: "编辑 nas.home.arpa" });
  await into.getByLabel("分组（可选）").fill("家里");
  await into.getByRole("button", { name: "保存" }).click();
  await toast("已保存 nas.home.arpa");
  assert.equal(sent.at(-1).body.group, "家里");
  assert.deepEqual((await heads.allTextContents()).toSorted(), ["Web/API", "家里", "未分组"].toSorted());
  assert.equal((await heads.allTextContents()).at(-1), "未分组");
  await accessible("groups");
  await shot("groups");
  await page.setViewportSize({ width: 390, height: 900 });
  await shot("groups-390");
  await page.setViewportSize({ width: 1280, height: 900 });

  await page.getByRole("button", { name: "停用分组 Web/API 的全部记录" }).click();
  await toast("已停用“Web/API”的全部记录");
  assert.deepEqual(sent.at(-1), { method: "PUT", path: "/dns/groups/Web%2FAPI", body: { enabled: false } });
  assert.equal(await page.getByRole("button", { name: "停用分组 Web/API 的全部记录" }).count(), 0);
  await page.getByRole("button", { name: "启用分组 Web/API 的全部记录" }).click();
  await toast("已启用“Web/API”的全部记录");

  await page.getByRole("button", { name: "展开或收起分组 Web/API" }).click();
  await row("git.home.arpa").waitFor({ state: "detached" });
  await page.reload();
  await row("nas.home.arpa").waitFor();
  assert.equal(await row("git.home.arpa").count(), 0, "a folded group stays folded");
  await page.getByLabel("搜索记录").fill("web/api");
  await row("git.home.arpa").waitFor();
  assert.deepEqual(await heads.allTextContents(), ["Web/API"]);
  await page.getByLabel("搜索记录").fill("");
  await page.getByRole("button", { name: "展开或收起分组 Web/API" }).click();

  await page.getByRole("button", { name: "编辑分组 Web/API" }).click();
  const regroup = page.getByRole("dialog", { name: "编辑分组 Web/API" });
  await regroup.getByText("现在在“家里”").waitFor();
  await regroup.getByLabel("分组名称").fill("代码");
  await regroup.getByLabel("gitlab.example.com").uncheck();
  await regroup.getByRole("button", { name: "保存" }).click();
  await toast("已保存分组“代码”");
  assert.deepEqual(sent.at(-1), { method: "PUT", path: "/dns/groups/Web%2FAPI", body: { name: "代码", names: ["git.home.arpa"] } });
  await page.getByRole("button", { name: "解散分组 代码" }).click();
  await page.getByRole("dialog", { name: "解散分组“代码”？" }).getByRole("button", { name: "解散" }).click();
  await toast("已解散分组“代码”");
  await row("git.home.arpa").waitFor();
  assert.deepEqual(await heads.allTextContents(), ["家里", "未分组"]);

  await page.getByRole("button", { name: "停用 git.home.arpa" }).click();
  await toast("已停用 git.home.arpa");
  assert.equal(sent.at(-1).path, "/dns/records/git.home.arpa");
  assert.equal(sent.at(-1).body.enabled, false);
  await page.getByRole("button", { name: "编辑 far.home.arpa" }).click();
  const edit = page.getByRole("dialog", { name: "编辑 far.home.arpa" });
  await edit.getByLabel("IPv4 地址").fill("192.168.0.30");
  await edit.getByRole("button", { name: "保存" }).click();
  await toast("已保存 far.home.arpa");
  await page.getByRole("button", { name: "删除 far.home.arpa" }).click();
  await page.getByRole("dialog", { name: "删除 far.home.arpa？" }).getByRole("button", { name: "删除" }).click();
  await toast("已删除 far.home.arpa");
  assert.equal(await row("far.home.arpa").count(), 0);

  // Looking a name up, and the checks with their log.
  const lookup = page.getByLabel("查询域名");
  await lookup.fill("nas");
  await page.getByRole("button", { name: "查询" }).click();
  await page.getByText("nas.home.arpa → 192.168.0.20，来自记录 nas.home.arpa").waitFor();
  await lookup.fill("nothing");
  await lookup.press("Enter");
  await page.getByText("nothing.home.arpa 没有记录").waitFor();
  await lookup.fill("a b");
  await lookup.press("Enter");
  await page.getByText(/这个域名不能用/).waitFor();
  await page.getByRole("button", { name: "诊断与日志" }).click();
  const diag = page.getByRole("dialog", { name: /内网 DNS 的诊断与日志/ });
  await diag.getByText("192.168.0.2", { exact: true }).waitFor();
  await diag.getByText("dnsmasq[1]: started").waitFor();
  await accessible("diagnose window");
  await diag.getByRole("button", { name: "关闭" }).click();

  // A new suffix says how many names move with it.
  await page.getByRole("button", { name: "设置", exact: true }).click();
  const settings = page.getByRole("dialog", { name: "内网 DNS 设置" });
  await settings.getByLabel("内网后缀").fill("lan.example.org");
  await settings.getByText("旧后缀下的 3 条记录会一起换成新后缀").waitFor();
  // Dropping an interface devices use asks first, because they would lose every name.
  await settings.getByRole("checkbox", { name: /^wg1/ }).check();
  await settings.getByRole("checkbox", { name: /^wg0/ }).uncheck();
  const kept = sent.length;
  await settings.getByRole("button", { name: "保存" }).click();
  const drop = page.getByRole("dialog", { name: "不再在 wg0 上应答？" });
  await drop.getByRole("button", { name: "取消" }).click();
  assert.equal(sent.length, kept);
  await settings.getByRole("button", { name: "取消" }).click();

  // Trouble shows on the page with what still works.
  state.dns.health = { answers: true, upstream: false };
  await page.reload();
  await page.getByText("上游不通", { exact: true }).waitFor();
  await page.getByText(/下面登记的域名仍可用/).waitFor();
  state.dns.health = { answers: false, upstream: true };
  await page.reload();
  await page.getByText("没有应答", { exact: true }).waitFor();
  await accessible("no answer");
  await shot("no-answer");

  // The English page: nothing left in Chinese but what the user typed, and it fits.
  const english = await page.context().browser().newContext({ locale: "en-US", storageState: await page.context().storageState() });
  const en = await english.newPage();
  await en.route(/\/api\/v1\/admin(\/|$)/, fake);
  for (const width of [320, 1024, 1280, 1440]) {
    await en.setViewportSize({ width, height: 900 });
    await en.goto(base + "/dns");
    await en.getByRole("heading", { level: 1, name: "Internal DNS" }).waitFor();
    await en.getByText("nas.home.arpa").first().waitFor();
    assert(await en.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `English overflows at ${width}`);
    if (width > 768) assert.deepEqual(await en.evaluate(wrappedCells), [], `English at ${width}`);
    const text = (await en.locator("main").innerText()).replaceAll("代码仓库", "").replaceAll("家里", "");
    assert(!/[\u4e00-\u9fff]/.test(text), text);
  }
  if (process.env.SHOTS) await en.screenshot({ path: path.join(process.env.SHOTS, "english-1440.png"), fullPage: true });
  await english.close();

  // Turning it off warns that devices lose every name, and cancelling sends nothing.
  const count = sent.length;
  await page.getByRole("button", { name: "停用", exact: true }).first().click();
  const off = page.getByRole("dialog", { name: "停用内网 DNS？" });
  await off.getByText(/打不开任何域名，包括普通网站/).waitFor();
  await off.getByRole("button", { name: "取消" }).click();
  assert.equal(sent.length, count);
  await page.getByRole("button", { name: "停用", exact: true }).first().click();
  await off.getByRole("button", { name: "停用" }).click();
  await toast("内网 DNS 已停用");
  assert.deepEqual(sent.at(-1).body, { enabled: false });
  await row("nas.home.arpa").waitFor();

  // Without dnsmasq the page only offers to install it.
  state.installed = false;
  await page.reload();
  await page.getByRole("button", { name: "安装 dnsmasq" }).waitFor();
  assert.deepEqual(errors, []);
  console.log("Internal DNS page passed");
} finally {
  await browser.close();
  panel.kill();
  helper.close?.();
  rmSync(data, { recursive: true, force: true });
}
