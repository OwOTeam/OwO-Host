// Host access pages: accounts and SSH login, SSH certificates and WireGuard. Starts its own panel with a
// password; the root helper is replaced by an in-page fake so nothing on this machine changes. The
// helper's own rules are covered by the Go tests. Needs bin/owohost; the pages exist on Linux only.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { wrappedCells } from "./oneline.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

if (process.platform !== "linux") {
  console.log("Host access: skipped, Linux only");
  process.exit(0);
}
const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url));
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-admin-"));
const helper = await signInHelper(data, password);
const panel = spawn(bin("owohost"), ["-port", "8824", "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket]);
const base = "http://127.0.0.1:8824";

// The fake helper: the state the pages read and a log of the changes they send.
const state = {
  off: false,
  users: [
    { name: "vmowner", uid: 1000, gid: 1000, home: "/home/vmowner", shell: "/bin/bash", groups: ["vmowner", "sudo"], hasPassword: true, ssh: "system", keys: 1, self: true, sudo: true },
    { name: "alice", uid: 1001, gid: 1001, home: "/home/alice", shell: "/bin/bash", groups: ["alice", "dev"], hasPassword: false, ssh: "system", keys: 0, self: false },
    { name: "carol", uid: 1006, gid: 1006, home: "/home/carol", shell: "/bin/bash", groups: ["carol", "docker"], hasPassword: true, ssh: "system", keys: 0, self: false, sudo: false, privileged: true },
    { name: "keyonly", uid: 1007, gid: 1007, home: "/home/keyonly", shell: "/bin/bash", groups: ["keyonly", "sudo"], hasPassword: false, ssh: "system", keys: 1, self: false, sudo: true },
    // Long enough to be cut in every column: the cells must stay one line and show it all on hover.
    { name: "svc_nightly_backup_archiver", uid: 1005, gid: 1005, home: "/srv/backup/service-accounts/svc_nightly_backup_archiver/home", shell: "/bin/bash", groups: ["svc_nightly_backup_archiver", "dev", "ops"], hasPassword: true, ssh: "key", keys: 12, self: false },
  ],
  groups: [
    { name: "vmowner", gid: 1000, members: [] },
    { name: "alice", gid: 1001, members: [] },
    { name: "dev", gid: 1002, members: ["alice", "svc_nightly_backup_archiver"] },
    { name: "ops", gid: 1004, members: ["svc_nightly_backup_archiver"] },
    { name: "svc_nightly_backup_archiver", gid: 1005, members: [] },
  ],
  aliceKeys: "", aliceRevision: "k1",
  ca: { exists: false },
  certs: [],
  installed: false,
  interfaces: [],
};
// A hand-written interface as the old wireguard-manager.sh left it, and what the panel reads from it.
const homePeer = (name, address, disabled, hasKey) => ({ name, address, disabled, hasKey });
const homePreview = {
  address: "10.66.66.1/24", listenPort: 51820, endpoint: "home-proxy.example.org", dns: ["192.168.0.1"], routes: ["10.66.66.0/24", "192.168.0.0/24"],
  extra: ["PostUp = iptables -A FORWARD -i home -j ACCEPT", "PostDown = iptables -D FORWARD -i home -j ACCEPT"],
  gateway: { lanCidr: "192.168.0.0/24", lanGateway: "192.168.0.1", guardPorts: [22, 3389] }, guard: true, skipped: ["stray"],
  peers: [homePeer("iphone", "10.66.66.2", false, true), homePeer("laptop", "10.66.66.4", true, true)],
};
const qrSvg = '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 4 4"><rect width="2" height="2"/></svg>';
const sent = [];
const fake = async (route) => {
  const request = route.request();
  const url = new URL(request.url());
  const p = url.pathname.replace("/api/v1/admin", "");
  const method = request.method();
  const body = request.postData() ? JSON.parse(request.postData()) : {};
  const ok = (json) => route.fulfill({ json });
  if (state.off) return route.fulfill({ status: 503, json: { error: "agentOff" } });
  if (method === "GET") {
    if (p === "/accounts") return ok({ users: state.users, groups: state.groups, sshd: { installed: true, includes: true } });
    if (p === "/accounts/users/carol/keys") return ok({ name: "carol", text: "", keys: [] });
    if (p === "/accounts/users/alice/keys") return ok({ name: "alice", text: state.aliceKeys, revision: state.aliceRevision, keys: state.aliceKeys ? [{ type: "ssh-ed25519", fingerprint: "SHA256:qgSBOCuomBqPJiotOxsxJnitgBs6elEEPfJ7uRsuXsQ", comment: "alice@laptop" }] : [] });
    if (p === "/certs") return ok({ ca: state.ca, certs: state.certs });
    if (p === "/wireguard") return ok({ installed: state.installed, canInstall: true, qr: true, version: state.installed ? "wireguard-tools v1.0.20210914" : undefined, interfaces: state.interfaces });
    if (p === "/wireguard/interfaces/home/adopt") return ok(homePreview);
    if (p.endsWith("/diagnose")) return ok({ checks: [{ id: "running", ok: true }, { id: "forwarding", ok: true }, { id: "udpOpen", ok: false, detail: "51820" }], logs: "wg-quick: [#] ip link add home type wireguard" });
  }
  sent.push({ method, path: p, body });
  if (method === "POST" && p === "/accounts/users") {
    if (body.name === "alice") return route.fulfill({ status: 409, json: { error: "exists" } });
    if (body.name === "erin" && !body.keepHome) return route.fulfill({ status: 409, json: { error: "homeExists" } });
    state.users.push({ name: body.name, uid: 1003, gid: 1003, home: "/home/" + body.name, shell: "/bin/bash", groups: [body.name, ...body.groups], hasPassword: !!body.password, ssh: body.ssh, keys: 0, self: false });
    return ok({ name: body.name });
  }
  let m;
  // Like the helper: an account that is as good as root changes only with its own password.
  const target = state.users.find((u) => u.name === (p.match(/^\/accounts\/users\/(\w+)/)?.[1] ?? (p === "/certs" && body.user)));
  if ((target?.sudo || target?.privileged) && body.current !== "carol's own") return route.fulfill({ status: 403, json: { error: body.current ? "sudoWrongPassword" : "sudoPassword" } });
  if ((m = p.match(/^\/accounts\/users\/(\w+)\/password$/))) {
    state.users.find((u) => u.name === m[1]).hasPassword = true;
    return ok({ name: m[1] });
  }
  if ((m = p.match(/^\/accounts\/users\/(\w+)\/keys$/))) {
    if (m[1] === "alice" && body.revision !== state.aliceRevision) return route.fulfill({ status: 409, json: { error: "changed" } });
    if (body.keys.includes("not a key")) return route.fulfill({ status: 400, json: { error: "keys", detail: "2" } });
    state.aliceKeys = body.keys;
    state.users.find((u) => u.name === m[1]).keys = 1;
    return ok({ name: m[1], keys: [{ type: "ssh-ed25519", fingerprint: "SHA256:qgSBOCuomBqPJiotOxsxJnitgBs6elEEPfJ7uRsuXsQ", comment: "alice@laptop" }] });
  }
  if ((m = p.match(/^\/accounts\/users\/(\w+)\/ssh$/))) {
    if (body.mode === "password") return route.fulfill({ status: 502, json: { error: "sshdInvalid", detail: "line 4: Bad configuration option" } });
    state.users.find((u) => u.name === m[1]).ssh = body.mode;
    return ok({ name: m[1] });
  }
  if ((m = p.match(/^\/accounts\/users\/(\w+)$/)) && method === "DELETE") {
    state.users = state.users.filter((u) => u.name !== m[1]);
    return ok({ name: m[1] });
  }
  if ((m = p.match(/^\/accounts\/groups\/(\w+)\/members$/))) {
    const g = state.groups.find((g) => g.name === m[1]);
    g.members = body.member ? [...g.members, body.user] : g.members.filter((u) => u !== body.user);
    const u = state.users.find((u) => u.name === body.user);
    u.groups = body.member ? [...u.groups, g.name] : u.groups.filter((n) => n !== g.name);
    return ok({ name: g.name });
  }
  if (p === "/certs/ca") {
    state.ca = { exists: true, fingerprint: "SHA256:caFingerprint", publicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIca owohost-user-ca" };
    return ok({ fingerprint: state.ca.fingerprint });
  }
  if (p === "/certs") {
    const cert = { serial: state.certs.length + 1, user: body.user, keyId: "owohost:" + body.user, fingerprint: "SHA256:key", validAfter: new Date().toISOString(), validBefore: new Date(Date.now() + body.days * 864e5).toISOString(), created: new Date().toISOString(), revokedAt: null };
    state.certs.unshift(cert);
    return ok({ cert, privateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nencrypted\n-----END OPENSSH PRIVATE KEY-----\n", publicKey: "ssh-ed25519 AAAA key\n", certificate: "ssh-ed25519-cert-v01@openssh.com AAAA cert\n" });
  }
  if ((m = p.match(/^\/certs\/(\d+)\/revoke$/))) {
    state.certs.find((c) => c.serial === Number(m[1])).revokedAt = new Date().toISOString();
    return ok({});
  }
  if (p === "/wireguard/install") {
    state.installed = true;
    return ok({ result: "ok" });
  }
  if (p === "/wireguard/interfaces") {
    state.interfaces.push({ name: body.name, managed: true, address: body.address, listenPort: body.listenPort, endpoint: body.endpoint, dns: body.dns, routes: body.routes.length ? body.routes : ["10.8.0.0/24"], publicKey: "c2VydmVyIHB1YmxpYyBrZXkgYmFzZTY0IGVuY29kZWQ=", extra: [], gateway: null, active: true, enabled: true, peers: [] });
    return ok({ name: body.name });
  }
  if (p === "/wireguard/interfaces/home/adopt") {
    const i = state.interfaces.find((i) => i.name === "home");
    Object.assign(i, { managed: true, address: homePreview.address, listenPort: 51820, endpoint: body.endpoint, dns: body.dns, routes: body.routes, publicKey: "aG9tZQ==", extra: homePreview.extra, gateway: homePreview.gateway });
    i.peers = homePreview.peers.map((x, n) => ({ id: "H" + n, name: x.name, publicKey: "k" + n, address: x.address, disabled: x.disabled, hasKey: true, lastHandshake: n ? null : new Date().toISOString(), received: 2048, sent: 4096 }));
    return ok({ name: "home", backup: "/var/lib/owohost-admin/backups/adopt-home.tar.gz", peers: 2 });
  }
  if ((m = p.match(/^\/wireguard\/interfaces\/(\w+)\/peers\/(\w+)\/(config|rotate)$/))) {
    const x = state.interfaces.find((i) => i.name === m[1]).peers.find((x) => x.id === m[2]);
    return ok({ name: x.name, config: "[Interface]\nPrivateKey = " + (m[3] === "rotate" ? "rotated" : "kept") + "\nAddress = " + x.address + "/32\n", hasKey: true, qr: qrSvg });
  }
  if ((m = p.match(/^\/wireguard\/interfaces\/(\w+)$/)) && method === "PUT") {
    Object.assign(state.interfaces.find((i) => i.name === m[1]), { endpoint: body.endpoint, listenPort: body.listenPort, dns: body.dns, routes: body.routes });
    return ok({ name: m[1] });
  }
  if ((m = p.match(/^\/wireguard\/interfaces\/(\w+)\/peers$/))) {
    const i = state.interfaces.find((i) => i.name === m[1]);
    const peer = { id: "P" + (i.peers.length + 1), name: body.name, publicKey: "cGVlcg==", address: "10.8.0." + (i.peers.length + 2), disabled: false, lastHandshake: null, received: 0, sent: 0 };
    i.peers.push(peer);
    return ok({ id: peer.id, name: peer.name, address: peer.address, hasKey: true, qr: qrSvg, config: "[Interface]\nPrivateKey = secret\nAddress = " + peer.address + "/32\n" });
  }
  if ((m = p.match(/^\/wireguard\/interfaces\/(\w+)\/peers\/(\w+)$/)) && method === "PUT") {
    state.interfaces.find((i) => i.name === m[1]).peers.find((x) => x.id === m[2]).disabled = body.disabled;
    return ok({});
  }
  if ((m = p.match(/^\/wireguard\/interfaces\/(\w+)\/service$/))) {
    const i = state.interfaces.find((i) => i.name === m[1]);
    if (body.action === "stop") i.active = false;
    if (body.action === "start") i.active = true;
    return ok({});
  }
  return route.fulfill({ status: 404, json: { error: "notFound" } });
};

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const context = await browser.newContext({ locale: "zh-CN", acceptDownloads: true });
  const page = await context.newPage();
  page.on("pageerror", (error) => console.error("page error:", error.message));
  for (let i = 0; ; i++) {
    try {
      await page.goto(base + "/accounts");
      break;
    } catch (error) {
      if (i > 40) throw error;
      await new Promise((done) => setTimeout(done, 250));
    }
  }
  // Changes go through the panel's real elevation: the first one asks for the password again.
  let elevated = false;
  await page.route("**/api/v1/admin/**", async (route) => {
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
  await page.getByRole("heading", { level: 1, name: "主机账户" }).waitFor();

  // oneLine: the page's tables keep every cell one line high (see oneline.mjs).
  const accessible = async (label, { oneLine = false } = {}) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 390, 768, 1024, 1280, 1440, 1920]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${label} overflows at ${width} (${theme})`);
        if (oneLine) assert.deepEqual(await page.evaluate(wrappedCells), [], `${label} at ${width}`);
      }
      await loadAxe(page);
      const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
      assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  // Navigation: the three pages, in their groups.
  const nav = page.getByRole("navigation", { name: "导航" });
  for (const name of ["主机账户", "SSH 证书", "WireGuard"]) await nav.getByRole("link", { name }).waitFor();
  for (const name of ["网络", "账户与安全"]) await page.getByRole("button", { name, exact: true }).waitFor();

  // Accounts: the panel's own user cannot be changed; a new user goes through the password prompt.
  const users = page.locator("section", { has: page.getByRole("heading", { name: "用户", exact: true }) });
  assert(await users.getByLabel("vmowner 的 SSH 登录方式").isDisabled(), "the panel user is locked");
  assert.equal(await users.getByRole("row", { name: /vmowner/ }).getByRole("button", { name: "删除" }).count(), 0);
  await accessible("accounts", { oneLine: true });

  // Cut text: an ellipsis, focusable, and the whole text above it on hover or focus until Escape.
  await page.setViewportSize({ width: 1440, height: 900 });
  const longHome = "/srv/backup/service-accounts/svc_nightly_backup_archiver/home";
  const homeCell = users.locator(".clip", { hasText: longHome });
  assert.equal(await homeCell.getAttribute("tabindex"), "0", "a cut value can be focused");
  assert.equal(await users.locator(".clip", { hasText: "/home/alice" }).getAttribute("tabindex"), null, "a value that fits is not a tab stop");
  const layer = page.locator(".clip-tip:popover-open");
  await homeCell.hover();
  await layer.waitFor();
  assert.equal(await layer.textContent(), longHome);
  const [tip, cell] = await Promise.all([layer.boundingBox(), homeCell.boundingBox()]);
  assert(tip.y + tip.height <= cell.y && tip.x >= 0 && tip.x + tip.width <= 1440, "the layer sits above the text, inside the window");
  await layer.hover(); // moving onto the layer keeps it open
  await page.waitForTimeout(300);
  assert.equal(await layer.count(), 1);
  await page.keyboard.press("Escape");
  assert.equal(await layer.count(), 0, "Escape closes it");
  await homeCell.focus();
  await layer.waitFor();
  await homeCell.blur();
  assert.equal(await layer.count(), 0);
  await page.setViewportSize({ width: 1280, height: 900 });

  await users.getByLabel("用户", { exact: true }).fill("bob");
  await users.getByLabel("密码（可选）").fill("a long password");
  await users.getByLabel("再输一次").fill("a long passwor");
  await users.getByText("两次输入不一样").waitFor();
  assert(await users.getByRole("button", { name: "新建用户" }).isDisabled());
  await users.getByLabel("再输一次").fill("a long password");
  await users.getByLabel("dev").check();
  await users.getByLabel("SSH 登录", { exact: true }).selectOption("key");
  await users.getByRole("button", { name: "新建用户" }).click();
  const dialog = page.getByRole("dialog", { name: "再次输入密码" });
  await dialog.getByLabel("密码", { exact: true }).fill(password);
  await dialog.getByRole("button", { name: "确认" }).click();
  await page.locator(".toasts").getByText("已新建用户 bob").waitFor();
  assert.deepEqual(sent.at(-1), { method: "POST", path: "/accounts/users", body: { name: "bob", password: "a long password", groups: ["dev"], ssh: "key" } });
  assert.equal(await users.getByLabel("密码（可选）").inputValue(), "", "the password does not stay in the page");

  // A folder an earlier user of that name left is used only when the administrator says so.
  await users.getByLabel("用户", { exact: true }).fill("erin");
  await users.getByRole("button", { name: "新建用户" }).click();
  const left = page.getByRole("dialog", { name: "接着用以前留下的主目录？" });
  await left.getByText("里面的公钥可能让人登录成新用户").waitFor();
  await accessible("home folder left");
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "home-left.png") });
  await left.getByRole("button", { name: "取消" }).click();
  assert(!state.users.some((u) => u.name === "erin"), "cancelling makes no user");
  await users.getByRole("button", { name: "新建用户" }).click();
  await left.getByRole("button", { name: "接着用" }).click();
  await page.locator(".toasts").getByText("已新建用户 erin").waitFor();
  assert.equal(sent.at(-1).body.keepHome, true);

  // SSH mode: a refused sshd setting shows sshd's own words; denying asks first.
  await users.getByLabel("alice 的 SSH 登录方式").selectOption("password");
  await users.getByText(/sshd 不接受新的设置.*Bad configuration option/).waitFor();
  await users.getByLabel("alice 的 SSH 登录方式").selectOption("deny");
  await page.getByRole("dialog", { name: "禁止 alice 通过 SSH 登录？" }).getByRole("button", { name: "禁止 SSH 登录" }).click();
  await page.locator(".toasts").getByText("已把 alice 的 SSH 登录改为“禁止 SSH 登录”").waitFor();
  assert.equal(await users.getByLabel("alice 的 SSH 登录方式").inputValue(), "deny");

  // Passwords and keys: every user, the panel's own included; root is never listed.
  await users.getByRole("button", { name: "重设 vmowner 的密码" }).waitFor();
  await users.getByRole("button", { name: "设置 alice 的密码" }).click();
  const pass = page.getByRole("dialog", { name: "设置 alice 的密码" });
  await pass.getByLabel("新密码").fill("another long one");
  await pass.getByLabel("再输一次").fill("another long one");
  await pass.getByRole("button", { name: "保存" }).click();
  await page.locator(".toasts").getByText("已设置 alice 的密码").waitFor();
  assert.deepEqual(sent.at(-1), { method: "PUT", path: "/accounts/users/alice/password", body: { password: "another long one" } });
  await users.getByRole("button", { name: "重设 alice 的密码" }).waitFor();

  const key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl alice@laptop";
  await users.getByRole("button", { name: "管理 alice 的登录公钥" }).click();
  const keys = page.getByRole("dialog", { name: "alice 的登录公钥" });
  await keys.getByText("还没有公钥。").waitFor();
  await accessible("accounts keys dialog", { oneLine: true });

  await keys.getByLabel("公钥", { exact: true }).fill(key + "\nnot a key");
  await keys.getByRole("button", { name: "保存" }).click();
  await keys.getByText("有一行不是有效的公钥，行号（2）").waitFor();
  assert.equal(sent.at(-1).body.revision, "k1");
  state.aliceRevision = "k2"; // someone else saved meanwhile
  await keys.getByLabel("公钥", { exact: true }).fill(key);
  await keys.getByRole("button", { name: "保存" }).click();
  await keys.getByText("别人刚改过这里").waitFor();
  state.aliceRevision = "k1";
  await keys.getByLabel("公钥", { exact: true }).fill(key);
  await keys.getByRole("button", { name: "保存" }).click();
  await page.locator(".toasts").getByText("已保存 alice 的公钥，共 1 把").waitFor();
  assert.equal(await keys.count(), 0, "the dialog closes once saved");
  await users.getByRole("row", { name: /alice/ }).getByText("1 把").waitFor();

  // The saved key, one line in the dialog. On a phone the fingerprint is cut: Escape closes its layer
  // first and leaves the dialog open, then closes the dialog.
  await page.setViewportSize({ width: 390, height: 900 });
  await users.getByRole("button", { name: "管理 alice 的登录公钥" }).click();
  const print = keys.locator(".clip", { hasText: "SHA256:qgSB" });
  await print.waitFor();
  assert.deepEqual(await page.evaluate(wrappedCells), []);
  await print.focus();
  await page.locator(".clip-tip:popover-open").waitFor();
  await page.keyboard.press("Escape");
  assert.equal(await page.locator(".clip-tip:popover-open").count(), 0);
  assert(await keys.isVisible(), "the dialog stays open");
  await page.keyboard.press("Escape");
  await keys.waitFor({ state: "hidden" });
  await page.setViewportSize({ width: 1280, height: 900 });

  // An account that is as good as root (sudo, docker) asks for its own password with every change, once a wrong one is
  // refused again; one without a password cannot be changed here, and others are never asked.
  const own = "carol 的当前密码";
  await users.getByRole("button", { name: "重设 carol 的密码" }).click();
  const sudoPass = page.getByRole("dialog", { name: "设置 carol 的密码" });
  await sudoPass.getByLabel("新密码").fill("another long one");
  await sudoPass.getByLabel("再输一次").fill("another long one");
  assert(await sudoPass.getByRole("button", { name: "保存" }).isDisabled(), "nothing is sent without the current password");
  await sudoPass.getByLabel(own).fill("guess");
  await sudoPass.getByRole("button", { name: "保存" }).click();
  await sudoPass.getByText("这个账户的当前密码不对").waitFor();
  assert.equal(await sudoPass.getByLabel(own).inputValue(), "");
  await accessible("sudo password dialog");
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "sudo-password.png") });
  await sudoPass.getByLabel(own).fill("carol's own");
  await sudoPass.getByRole("button", { name: "保存" }).click();
  await page.locator(".toasts").getByText("已设置 carol 的密码").waitFor();
  assert.deepEqual(sent.at(-1).body, { password: "another long one", current: "carol's own" });
  await users.getByRole("button", { name: "管理 carol 的登录公钥" }).click();
  const sudoKeys = page.getByRole("dialog", { name: "carol 的登录公钥" });
  await sudoKeys.getByLabel(own).fill("carol's own");
  await sudoKeys.getByLabel("公钥", { exact: true }).fill(key);
  await sudoKeys.getByRole("button", { name: "保存" }).click();
  await page.locator(".toasts").getByText("已保存 carol 的公钥").waitFor();
  assert.deepEqual(sent.at(-1).body, { keys: key, current: "carol's own" });
  await users.getByLabel("carol 的 SSH 登录方式").selectOption("key");
  const mode = page.getByRole("dialog", { name: /把 carol 的 SSH 登录改为/ });
  assert(await mode.getByRole("button", { name: "修改" }).isDisabled());
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "sudo-ssh.png") });
  await mode.getByLabel(own).fill("carol's own");
  await mode.getByRole("button", { name: "修改" }).click();
  await page.locator(".toasts").getByText("已把 carol 的 SSH 登录改为").waitFor();
  assert.deepEqual(sent.at(-1).body, { mode: "key", current: "carol's own" });
  await users.getByRole("button", { name: "设置 keyonly 的密码" }).click();
  const noPass = page.getByRole("dialog", { name: "设置 keyonly 的密码" });
  await noPass.getByText("没有密码，无法确认修改").waitFor();
  assert(await noPass.getByRole("button", { name: "保存" }).isDisabled());
  await noPass.getByRole("button", { name: "取消" }).click();

  // Groups: add and remove members.
  const groups = page.locator("section", { has: page.getByRole("heading", { name: "用户组", exact: true }) });
  await groups.getByLabel("选择要加入或移出 ops 的用户").selectOption("bob");
  await groups.getByRole("button", { name: "把 bob 加入 ops" }).click();
  await page.locator(".toasts").getByText("已把 bob 加入 ops").waitFor();
  await groups.getByLabel("选择要加入或移出 dev 的用户").selectOption("alice");
  await groups.getByRole("button", { name: "把 alice 移出 dev" }).click();
  await page.locator(".toasts").getByText("已把 alice 移出 dev").waitFor();

  // Deleting a user needs the name typed.
  await users.getByRole("row", { name: /bob/ }).getByRole("button", { name: "删除" }).click();
  const remove = page.getByRole("dialog", { name: "删除用户 bob？" });
  assert(await remove.getByRole("button", { name: "删除" }).isDisabled());
  await remove.getByLabel(/同时删除主目录/).check();
  await remove.getByRole("textbox").fill("bob");
  await remove.getByRole("button", { name: "删除" }).click();
  await page.locator(".toasts").getByText("已删除用户 bob").waitFor();
  assert.deepEqual(sent.at(-1).body, { removeHome: true });
  await users.getByRole("row", { name: /carol/ }).getByRole("button", { name: "删除" }).click();
  const removeSudo = page.getByRole("dialog", { name: "删除用户 carol？" });
  await removeSudo.getByRole("textbox", { name: /输入/ }).last().fill("carol");
  assert(await removeSudo.getByRole("button", { name: "删除" }).isDisabled(), "the name alone is not enough");
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "sudo-delete.png") });
  await removeSudo.getByLabel(own).fill("carol's own");
  await removeSudo.getByRole("button", { name: "删除" }).click();
  await page.locator(".toasts").getByText("已删除用户 carol").waitFor();
  assert.deepEqual(sent.at(-1).body, { removeHome: false, current: "carol's own" });
  state.users.push({ name: "carol", uid: 1006, gid: 1006, home: "/home/carol", shell: "/bin/bash", groups: ["carol", "docker"], hasPassword: true, ssh: "system", keys: 0, self: false, sudo: false, privileged: true });

  // SSH certificates: create the CA, then issue with a passphrase that is required.
  await nav.getByRole("link", { name: "SSH 证书" }).click();
  await page.getByRole("button", { name: "创建证书颁发机构" }).click();
  await page.getByText("SHA256:caFingerprint").waitFor();
  const issue = page.locator("section", { has: page.getByRole("heading", { name: "签发证书" }) });
  await issue.getByLabel("用户").selectOption("carol");
  await issue.getByLabel(own).fill("carol's own");
  await issue.getByLabel("私钥密码").fill("a long passphrase");
  await issue.getByLabel("再输一次").fill("a long passphrase");
  await accessible("certificate for a sudo account");
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "sudo-cert.png"), fullPage: true });
  await issue.getByRole("button", { name: "签发并导出" }).click();
  await issue.locator(".adm-once").getByRole("button", { name: "我已保存，关闭" }).click();
  assert.deepEqual(sent.at(-1).body, { user: "carol", days: 30, passphrase: "a long passphrase", current: "carol's own" });
  await issue.getByLabel("用户").selectOption("alice");
  assert.equal(await issue.getByLabel(/的当前密码/).count(), 0, "only sudo accounts are asked");
  await issue.getByLabel("有效期").selectOption("90");
  await issue.getByLabel("私钥密码").fill("short");
  assert(await issue.getByRole("button", { name: "签发并导出" }).isDisabled(), "a short passphrase cannot export");
  await issue.getByLabel("私钥密码").fill("a long passphrase");
  await issue.getByLabel("再输一次").fill("a long passphrase");
  await issue.getByRole("button", { name: "签发并导出" }).click();
  const once = issue.locator(".adm-once");
  await once.getByText("只显示这一次").waitFor();
  assert.deepEqual(sent.at(-1).body, { user: "alice", days: 90, passphrase: "a long passphrase" });
  const download = page.waitForEvent("download");
  await once.getByRole("button", { name: "下载" }).first().click();
  assert.equal((await download).suggestedFilename(), "id_ed25519_alice");
  await once.getByText("id_ed25519_alice-cert.pub").waitFor();
  await accessible("certificates", { oneLine: true });
  await once.getByRole("button", { name: "我已保存，关闭" }).click();
  // One issued before its account became as good as root is pointed out until it is revoked.
  state.certs.find((c) => c.serial === 1).promoted = true;
  await page.reload();
  await page.getByText("有 1 张有效证书要核对").waitFor();
  await page.getByRole("row", { name: /#1/ }).getByText("待核对").waitFor();
  await accessible("certificate to check", { oneLine: true });
  if (process.env.OWOHOST_TEST_SHOTS) await page.screenshot({ path: path.join(process.env.OWOHOST_TEST_SHOTS, "cert-promoted.png"), fullPage: true });
  await page.getByRole("row", { name: /#1/ }).getByRole("button", { name: "吊销" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "吊销" }).click();
  await page.getByRole("row", { name: /#1/ }).getByText("已吊销").waitFor();

  // WireGuard has its own test: tests/wireguard.mjs.

  // The helper off: the page says how to turn it on.
  state.off = true;
  await page.reload();
  await page.getByText("sudo owohostctl admin on").waitFor();
  await accessible("off");
  console.log("Host access: accounts, SSH modes, groups, certificates, password prompt and axe passed");
} finally {
  await browser.close();
  panel.kill();
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
