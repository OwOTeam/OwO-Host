// Port forwards and dynamic DNS. Starts its own panel with a password. Forwards go through the real
// panel, except the busy one with clients, which is a canned answer; Cloudflare is an in-page fake, so
// the test needs no account and no network. Needs bin/owohost.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { fillLogin, signInHelper } from "./signin.mjs";

const require = createRequire(import.meta.url);
const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-reach-"));
const helper = await signInHelper(data, password);
const panel = spawn(bin("owohost"), ["-port", "8828", "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
const base = "http://127.0.0.1:8828";
const shots = process.env.SHOTS; // a folder for screenshots to look at

// A port somebody else has, and one that is free.
const busy = createServer().listen(0, "127.0.0.1");
await new Promise((done) => busy.once("listening", done));
const busyPort = busy.address().port;
const free = createServer().listen(0, "127.0.0.1");
await new Promise((done) => free.once("listening", done));
const freePort = free.address().port;
await new Promise((done) => free.close(done));

const dns = { tokenSet: false, intervalMinutes: 5, records: [], ipv4: "", existing: { "www.example.com": "198.51.100.4" }, sent: [] };
const dnsView = () => ({ schemaVersion: 1, tokenSet: dns.tokenSet, intervalMinutes: dns.intervalMinutes, intervals: [1, 5, 10, 30, 60], ipv4: dns.ipv4, ipv6: "", checkedAt: new Date().toISOString(), nextAt: new Date(Date.now() + 3e5).toISOString(), records: dns.records });
const fakeDNS = async (route) => {
  const request = route.request();
  const p = new URL(request.url()).pathname.replace("/api/v1/ddns", "");
  const method = request.method();
  const body = request.postData() ? JSON.parse(request.postData()) : {};
  if (method !== "GET") dns.sent.push({ method, path: p, body });
  const ok = (json = dnsView()) => route.fulfill({ json });
  const fail = (status, error, detail = "") => route.fulfill({ status, json: { error, detail } });
  if (p === "") return ok();
  if (p === "/zones") return ok({ schemaVersion: 1, zones: [{ id: "z1", name: "example.com" }, { id: "z2", name: "a-rather-long-domain-name-for-a-homelab.example.org" }] });
  if (p === "/zones/z1/records") return ok({ schemaVersion: 1, records: [{ id: "zr1", type: "A", name: "www.example.com", content: dns.existing["www.example.com"], proxied: true }, { id: "zr4", type: "A", name: "direct.example.com", content: dns.existing["www.example.com"], proxied: false }, { id: "zr2", type: "AAAA", name: "nas.example.com", content: "2001:db8::42", proxied: false }] });
  if (p === "/zones/z2/records") return ok({ schemaVersion: 1, records: [{ id: "zr3", type: "A", name: "a-rather-long-domain-name-for-a-homelab.example.org", content: "198.51.100.99", proxied: false }] });
  if (p === "/token" && method === "DELETE") return (dns.tokenSet = false), ok();
  if (p === "/token") {
    if (body.token !== "good-token-0123456789") return fail(502, "tokenRejected", "Invalid access token (9109)");
    dns.tokenSet = true;
    return ok();
  }
  if (p === "/interval") return (dns.intervalMinutes = body.minutes), ok();
  if (p === "/check") {
    Object.assign(dns.records[0], { code: "noPermission", detail: "Authentication error (10000)" });
    return ok();
  }
  if (p === "/records") {
    const name = (body.name ? body.name + "." : "") + "example.com";
    if (dns.existing[name] && !body.overwrite) return fail(409, "recordExists", dns.existing[name]);
    dns.ipv4 = "203.0.113.7";
    dns.records.push({ id: "r" + dns.records.length, zone: "example.com", name, type: body.type, proxied: body.proxied, enabled: true, ip: dns.ipv4, updatedAt: new Date().toISOString(), checkedAt: new Date().toISOString(), code: "" });
    return ok();
  }
  const record = dns.records.find((r) => p === "/records/" + r.id);
  if (method === "DELETE") dns.records = dns.records.filter((r) => r !== record);
  else record.enabled = body.enabled;
  return ok();
};

let browser;
try {
  browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
  const page = await browser.newPage({ locale: "zh-CN", viewport: { width: 1280, height: 900 } });
  page.on("pageerror", (error) => {
    throw error;
  });
  for (let i = 0; ; i++) {
    try {
      await page.goto(base + "/forwards");
      break;
    } catch (error) {
      if (i > 40) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  await page.route(/\/api\/v1\/ddns/, fakeDNS);
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("heading", { level: 1, name: "端口转发" }).waitFor();

  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 390, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${label} overflows at ${width} (${theme})`);
        const spilled = await page.evaluate(() =>
          [...document.querySelectorAll("main .card")].filter((c) => c.scrollWidth > c.clientWidth + 1).map((c) => c.getAttribute("aria-labelledby")),
        );
        assert.deepEqual(spilled, [], `${label}: cards spill at ${width}`);
        // Squeezed columns do not overflow, they fold short labels into towers.
        const folded = await page.evaluate(() =>
          [...document.querySelectorAll("main :is(.pill, .fwd-address)")].filter((e) => e.getBoundingClientRect().height > 30).map((e) => e.textContent),
        );
        assert.deepEqual(folded, [], `${label}: labels fold at ${width}`);
        if (shots) await page.waitForTimeout(250); // let the rail labels fade
        if (shots) await page.screenshot({ path: path.join(shots, `${label}-${theme}-${width}.png`), fullPage: true });
      }
      await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
      const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
      assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  const nav = page.getByRole("navigation", { name: "页面导航" });
  await nav.getByRole("link", { name: "动态域名" }).waitFor();
  await page.getByText("还没有转发").waitFor();
  const add = page.getByRole("form", { name: "添加转发" });
  const fill = async (listenPort, targetIp, targetPort) => {
    await add.getByLabel("监听地址").selectOption("127.0.0.1");
    await add.getByLabel("监听端口").fill(String(listenPort));
    await add.getByLabel("目标 IP").fill(targetIp);
    await add.getByLabel("目标端口").fill(String(targetPort));
  };

  // The check asks for the password once, then tells both ends apart. Nothing is added.
  await fill(busyPort, "10.255.255.1", 80);
  await add.getByRole("button", { name: "只检测" }).click();
  const dialog = page.getByRole("dialog", { name: "再次输入密码" });
  await dialog.getByLabel("密码", { exact: true }).fill(password);
  await dialog.getByRole("button", { name: "确认" }).click();
  await add.getByText(/端口已被.*占用/).waitFor({ timeout: 15000 });
  await add.getByText(/目标没有回应|这个端口没有服务/).waitFor();
  await accessible("forward-check");
  await add.getByLabel("监听端口").fill(String(freePort));
  assert.equal(await add.getByText(/端口已被.*占用/).count(), 0, "a result goes away with the values it was for");

  // The server's refusals arrive as words.
  await fill(freePort, "127.0.0.1", 80);
  await add.getByRole("button", { name: "添加转发" }).click();
  await add.getByText("目标必须是局域网设备的 IP").waitFor();
  await add.getByLabel("监听地址").selectOption("0.0.0.0");
  await add.getByText("端口会直接对公网开放").waitFor();

  // A silent target needs a second yes.
  await fill(freePort, "10.255.255.1", 80);
  await add.getByLabel("名称（可选）").fill("NAS");
  await add.getByRole("button", { name: "添加转发" }).click();
  const anyway = page.getByRole("dialog", { name: "目标现在连不上，仍然添加？" });
  await anyway.waitFor({ timeout: 15000 });
  await page.keyboard.press("Escape");
  await page.getByText("还没有转发").waitFor();
  await add.getByRole("button", { name: "添加转发" }).click();
  await anyway.getByRole("button", { name: "仍然添加" }).click({ timeout: 15000 });
  const row = page.getByRole("row", { name: /NAS/ });
  await row.getByText("监听中").waitFor({ timeout: 15000 });
  await row.getByText("无法转发").waitFor({ timeout: 15000 });

  // Details fold out and in.
  const toggle = row.getByRole("button", { name: "NAS 的详细数据" });
  assert.equal(await toggle.getAttribute("aria-expanded"), "false");
  await toggle.click();
  const details = page.getByRole("group", { name: "NAS 的详细数据" });
  await details.getByText("现在没有连接").waitFor();
  await details.getByText("累计上行（发往目标）").waitFor();
  await toggle.click();
  await details.waitFor({ state: "detached" });

  await row.getByRole("button", { name: "停用 NAS" }).click();
  await page.locator(".toasts").getByText("已停用 NAS，端口已释放。").waitFor();
  await new Promise((done, failed) => {
    const probe = createServer().once("error", failed).listen(freePort, "127.0.0.1", () => probe.close(done));
  });
  await row.getByRole("button", { name: "启用 NAS" }).click();
  await row.getByText("监听中").waitFor();

  // A busy forward, from a canned answer whose counters grow.
  let polls = 0;
  const now = () => new Date().toISOString();
  await page.route("**/api/v1/forwards", async (route) => {
    if (route.request().method() !== "GET") return route.continue();
    const view = await (await route.fetch()).json();
    polls++;
    const common = { protocol: "tcp", listenIp: "192.168.100.205", targetIp: "192.168.100.120", enabled: true, listenCode: "", listeningSince: now(), targetCode: "", targetCheckedAt: now(), failed: 2, refused: 0, lastActiveAt: now() };
    const clients = [1, 2, 3].map((n) => ({ address: `192.168.100.3${n}:5012${n}`, since: now(), up: 2048 * n, down: 5e6 * n }));
    view.forwards = [
      { ...common, id: "b1", name: "家里的照片服务器（相册与备份）", listenPort: 18443, targetPort: 443, active: 3, connections: 1284, up: 7.4e7 + polls * 2e6, down: 5.9e9 + polls * 4e7, clients },
      { ...common, id: "b2", name: "", protocol: "udp", listenPort: 51820, targetPort: 51820, targetCode: "targetUnknown", active: 0, connections: 0, failed: 0, up: 0, down: 0, lastActiveAt: null, clients: [] },
      { ...common, id: "b3", name: "旧 Web", listenPort: 8080, targetPort: 80, listenCode: "portInUse", listeningSince: null, targetCode: "targetClosed", active: 0, connections: 9, up: 900, down: 1800, clients: [] },
      ...view.forwards,
    ];
    await route.fulfill({ json: view });
  });
  const photos = page.getByRole("row", { name: /照片服务器/ });
  await photos.getByRole("button", { name: /的详细数据/ }).click();
  const busyDetails = page.getByRole("group", { name: /照片服务器/ });
  await busyDetails.getByText("当前连接（3）").waitFor();
  await busyDetails.getByText("192.168.100.33:50123").waitFor();
  await busyDetails.getByText(/MiB\/s/).first().waitFor({ timeout: 10000 });
  await page.getByText("UDP 没有连接过程").waitFor();
  await accessible("forwards");
  await page.unroute("**/api/v1/forwards");

  await page.getByRole("row", { name: /NAS/ }).getByRole("button", { name: "删除 NAS" }).click();
  await page.getByRole("dialog", { name: "删除转发 NAS？" }).getByRole("button", { name: "删除" }).click();
  await page.locator(".toasts").getByText("已删除 NAS。").waitFor();
  await page.getByText("还没有转发").waitFor();

  // Dynamic DNS: the token is tried first and never stays in the page.
  await nav.getByRole("link", { name: "动态域名" }).click();
  await page.getByRole("heading", { name: "连接 Cloudflare" }).waitFor();
  await accessible("ddns-token");
  await page.getByLabel("API 令牌", { exact: true }).fill("bad-token-0123456789");
  await page.getByRole("button", { name: "验证并保存" }).click();
  await page.locator("main").getByText(/Cloudflare 不接受这个令牌.*9109/).waitFor();
  await page.getByLabel("API 令牌", { exact: true }).fill("good-token-0123456789");
  await page.getByRole("button", { name: "验证并保存" }).click();
  await page.getByText("还没有域名记录").waitFor();
  assert.equal(await page.getByRole("heading", { name: "连接 Cloudflare" }).count(), 0);

  const record = page.getByRole("form", { name: "添加记录" });
  // Existing records in the selected zone load automatically and can be picked in one click.
  await page.getByText("该域名已解析的记录").waitFor();
  await page.getByText("2001:db8::42").waitFor();
  const zoneTable = page.locator(".ddns-zone-table");
  await zoneTable.getByRole("row", { name: /www\.example\.com/ }).getByText("已代理").waitFor();
  await zoneTable.getByRole("row", { name: /direct\.example\.com/ }).getByText("公网 IP 已暴露").waitFor();
  await page.getByRole("button", { name: "选用 nas.example.com AAAA" }).click();
  assert.equal(await record.getByLabel("名称").inputValue(), "nas");
  assert.equal(await record.getByLabel("地址类型").inputValue(), "AAAA");
  await record.getByLabel("地址类型").selectOption("A");
  await record.getByLabel("名称").fill("home");
  await record.getByText("完整域名：home.example.com").waitFor();
  await record.getByRole("button", { name: "添加记录" }).click();
  await page.locator(".toasts").getByText("home.example.com 已指向这台主机的公网地址。").waitFor();
  await page.locator(".ddns-table").getByRole("row", { name: /home\.example\.com/ }).getByText("已同步").waitFor();

  // A name already in use is taken over only after a yes.
  await page.getByRole("button", { name: "选用 www.example.com A" }).click();
  assert.equal(await record.getByLabel("名称").inputValue(), "www");
  assert.equal(await record.getByLabel("经 Cloudflare 代理").isChecked(), true);
  await record.getByLabel("经 Cloudflare 代理").uncheck();
  await record.getByRole("button", { name: "添加记录" }).click();
  const overwrite = page.getByRole("dialog", { name: /www\.example\.com 已有记录/ });
  await overwrite.getByText("198.51.100.4").waitFor();
  await overwrite.getByRole("button", { name: "取消" }).click();
  assert.equal(dns.records.length, 1);
  await record.getByLabel("经 Cloudflare 代理").check();
  await record.getByRole("button", { name: "添加记录" }).click();
  await overwrite.getByRole("button", { name: "改为这台主机" }).click();
  await page.locator(".ddns-table").getByRole("row", { name: /www\.example\.com/ }).getByText("已同步").waitFor();
  assert.deepEqual(dns.sent.at(-1).body, { zoneId: "z1", name: "www", type: "A", proxied: true, overwrite: true });

  await page.getByRole("button", { name: "立即检查" }).click();
  await page.locator(".toasts").getByText("检查完成，1 条记录没有更新。").waitFor();
  await page.getByText(/令牌缺少权限.*Authentication error/).waitFor();
  await accessible("ddns");
  await page.getByRole("button", { name: "停用 www.example.com A" }).click();
  await page.locator(".toasts").getByText("已停止更新 www.example.com").waitFor();
  await page.getByRole("button", { name: "移除 www.example.com A" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "移除" }).click();
  await page.locator(".toasts").getByText("已移除 www.example.com。").waitFor();

  // Multi-select: batch adopt from the zone list, then batch disable and remove.
  await page.locator(".ddns-zone-table").getByLabel("全选").check();
  await page.getByRole("button", { name: /接管所选（3）/ }).click();
  await page.getByRole("dialog", { name: /把选中的 3 条记录改为指向这台主机/ }).getByRole("button", { name: /接管所选（3）/ }).click();
  await page.locator(".toasts").getByText("已接管 3 条记录。").waitFor();
  await page.getByLabel("选择 www.example.com A").check();
  await page.getByLabel("选择 nas.example.com AAAA").check();
  const bulkRegion = page.getByRole("region", { name: "已选 2 项" });
  await bulkRegion.getByRole("button", { name: "停用" }).click();
  await page.locator(".toasts").getByText("已停用 2 条记录。").waitFor();
  await page.getByLabel("选择 www.example.com A").check();
  await page.getByLabel("选择 nas.example.com AAAA").check();
  await page.getByRole("region", { name: "已选 2 项" }).getByRole("button", { name: "移除" }).click();
  await page.getByRole("dialog", { name: /不再更新选中的 2 条记录/ }).getByRole("button", { name: "移除" }).click();
  await page.locator(".toasts").getByText("已移除 2 条记录。").waitFor();

  await page.getByLabel("检查间隔").selectOption("30");
  await page.locator(".toasts").getByText("已更改检查间隔。").waitFor();
  assert.equal(dns.intervalMinutes, 30);
  await page.getByRole("button", { name: "移除令牌" }).click();
  await page.getByRole("dialog", { name: "移除 Cloudflare 令牌？" }).getByRole("button", { name: "移除令牌" }).click();
  await page.getByRole("heading", { name: "连接 Cloudflare" }).waitFor();

  // Every change of the real forward is in the journal, in words.
  await nav.getByRole("link", { name: "操作记录" }).click();
  for (const action of ["添加转发 · NAS", "停用转发 · NAS", "启用转发 · NAS", "删除转发 · NAS"]) await page.getByText(action, { exact: true }).first().waitFor();
  await page.getByText(`端口转发 tcp 127.0.0.1:${freePort} → 10.255.255.1:80`).first().waitFor();
  console.log("Forwards and dynamic DNS: checks, refusals, folding details, enable and remove, token, take-over, journal and axe passed");
} finally {
  await browser?.close();
  panel.kill();
  busy.close();
  await new Promise((done) => setTimeout(done, 300));
  rmSync(data, { recursive: true, force: true });
}
