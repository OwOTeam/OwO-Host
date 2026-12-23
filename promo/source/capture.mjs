// Captures every panel screen the promo needs from the steady mock panel on 8790. Anything that
// would show this machine (host metrics, drives, NICs) or needs the root helper is faked per page.
// usage: node capture.mjs [names…]   → shots/<lang>/   (PROMO_LANG picks zh, en or xhs)
import { execFileSync } from "node:child_process";
import { randomBytes } from "node:crypto";
import { copyFileSync, mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { dir, lang, launch, repo } from "./common.mjs";
const T = (zh, en) => (lang === "en" ? en : zh);
// Xiaohongshu rejects anything that leads off the site: no repository links, domain or scannable QR code there.
const offsite = lang !== "xhs";
const endpoint = offsite ? "vpn.example.com" : "家里的公网地址";
const base = "http://127.0.0.1:8790";
const out = `${dir}shots/${lang}/`;
mkdirSync(out, { recursive: true });
copyFileSync(repo + "web/src/logo.svg", out + "logo.svg");
const only = process.argv.slice(2);
const want = (n) => !only.length || only.includes(n);

const now = Date.now();
const iso = (ms) => new Date(ms).toISOString();
const GiB = 2 ** 30;

function fakeHost() {
  const history = [];
  for (let i = 149; i >= 0; i--) {
    const k = 149 - i;
    const cpu = 24 + 9 * Math.sin(k / 9) + 5 * Math.sin(k / 3.7) + (k > 120 && k < 128 ? 18 : 0);
    const used = 0.56 + 0.04 * Math.sin(k / 25);
    history.push({
      at: iso(now - i * 2000), cpu,
      memory: { total: 64 * GiB, available: 64 * GiB * (1 - used) },
      rates: { eth0: { rx: 2.2e6 + 1.4e6 * Math.sin(k / 6) ** 2, tx: 6e5 + 4e5 * Math.cos(k / 8) ** 2 }, lo: { rx: 900, tx: 900 } },
      gpus: [{ id: "GPU-demo", name: "NVIDIA GeForce RTX 4060", vendor: "nvidia", memoryUsed: 3.1 * GiB + 0.2 * GiB * Math.sin(k / 10), memoryTotal: 8 * GiB, load: 32 + 10 * Math.sin(k / 7), temperature: 58, power: 71.5 }],
    });
  }
  return {
    schemaVersion: 1,
    host: { name: "demo-host", os: "linux", system: "Debian GNU/Linux 13", kernel: "6.12.0-amd64", arch: "amd64", cores: 16, boot: Math.floor(now / 1000) - 12 * 86400 },
    history,
    interfaces: [
      { name: "eth0", up: true, loopback: false, addresses: ["192.168.1.10/24"] },
      { name: "lo", up: true, loopback: true, addresses: ["127.0.0.1/8", "::1/128"] },
    ],
    storage: {
      at: iso(now), partial: false,
      volumes: [
        { path: "/", device: "/dev/nvme0n1p2", type: "ext4", capacity: { total: 500e9, used: 186e9, free: 288e9, percent: 37.2 }, io: { read: 1.2e6, write: 3.4e6 } },
        { path: "/srv/vm", device: "/dev/sda1", type: "ext4", capacity: { total: 2e12, used: 0.92e12, free: 1.08e12, percent: 46 }, io: { read: 2.9e6, write: 6.6e6 } },
      ],
    },
  };
}

const blankDisk = { temperature: null, powerOnHours: null, written: null, wear: null, spare: null, reallocated: null, pending: null, uncorrectable: null, mediaErrors: null, standby: false, problems: [], tooHot: 55, attributes: [], selfTests: [] };
const drives = {
  schemaVersion: 1, code: "", installed: true, at: iso(now),
  disks: [
    { ...blankDisk, device: "/dev/nvme0", model: "Samsung SSD 980 PRO 500GB", serial: "S5P2NG0R604817", kind: "nvme", capacity: 5e11, level: "ok", temperature: 41, powerOnHours: 5210, written: 3.4e13, wear: 4, spare: 100, mediaErrors: 0 },
    { ...blankDisk, device: "/dev/sda", model: "WDC WD20EFZX", serial: "WD-WX52D41K7HN3", kind: "hdd", capacity: 2e12, level: "ok", temperature: 36, powerOnHours: 18320, reallocated: 0, pending: 0, uncorrectable: 0 },
    { ...blankDisk, device: "/dev/sdb", model: "WDC WD20EFZX", serial: "WD-WX52D41K8XQ9", kind: "hdd", capacity: 2e12, level: "ok", temperature: 37, powerOnHours: 18300, reallocated: 0, pending: 0, uncorrectable: 0 },
  ],
};

const key = () => randomBytes(32).toString("base64");
const peerConf = (address) => `[Interface]\nPrivateKey = ${key()}\nAddress = ${address}/32\nDNS = 192.168.1.1\n\n[Peer]\nPublicKey = ${key()}\nEndpoint = ${endpoint}:51820\nAllowedIPs = 10.66.66.0/24, 192.168.1.0/24\nPersistentKeepalive = 25\n`;
// Without qrencode (Windows), QRCODE_FROM names a project folder that has the npm package qrcode installed.
const qr = (text) => process.env.QRCODE_FROM
  ? createRequire(process.env.QRCODE_FROM + "/package.json")("qrcode").toString(text, { type: "svg", margin: 2 })
  : execFileSync("qrencode", ["-t", "SVG", "-m", "2", "-o", "-", text]).toString();
const hs = (s) => iso(now - s * 1000);
const at = (daysAgo, h, m) => { const d = new Date(now); d.setDate(d.getDate() - daysAgo); d.setHours(h, m, 0, 0); return d.toISOString(); };
const peers = [
  { id: "P0", name: T("我的手机", "My phone"), publicKey: key(), address: "10.66.66.2", disabled: false, hasKey: true, lastHandshake: hs(42), received: 1.8e9, sent: 2.6e8 },
  { id: "P1", name: T("笔记本", "Laptop"), publicKey: key(), address: "10.66.66.3", disabled: false, hasKey: true, lastHandshake: hs(3 * 3600), received: 6.4e8, sent: 9.1e7 },
  { id: "P2", name: T("平板", "Tablet"), publicKey: key(), address: "10.66.66.4", disabled: false, hasKey: true, lastHandshake: null, received: 0, sent: 0 },
];
const wgInterface = {
  name: "home", managed: true, active: true, address: "10.66.66.1/24", listenPort: 51820, endpoint, dns: ["192.168.1.1"],
  routes: ["10.66.66.0/24", "192.168.1.0/24"], publicKey: key(), extra: [], gateway: { lanCidr: "192.168.1.0/24", lanGateway: "192.168.1.1", guardPorts: [22, 3389] }, peers,
};
const firewall = {
  backend: "nftables", status: { available: true, others: [], systemDefault: "accept" },
  policy: { defaultInbound: "accept", rules: [{ id: "r1", action: "allow", protocol: "tcp", ports: "22", source: "192.168.1.0/24", comment: T("SSH 仅局域网", "SSH from the LAN"), enabled: true }] },
  protected: [{ label: "ICMP", protocol: "icmp" }, { label: T("OwO! Host 面板", "OwO! Host panel"), protocol: "tcp", port: 8780 }, { label: "SSH", protocol: "tcp", port: 22 }],
  trial: {
    policy: {
      defaultInbound: "drop",
      rules: [
        { id: "r1", action: "allow", protocol: "tcp", ports: "22", source: "192.168.1.0/24", comment: T("SSH 仅局域网", "SSH from the LAN"), enabled: true },
        { id: "r2", action: "allow", protocol: "udp", ports: "51820", source: "", comment: "WireGuard", enabled: true },
        { id: "r3", action: "allow", protocol: "tcp", ports: "80,443", source: "", comment: T("网站", "Website"), enabled: true },
      ],
    },
    seconds: 74,
  },
  trialSeconds: 90,
};
const forward = (id, name, protocol, listenPort, targetIp, targetPort, active, up, down) => ({
  id, name, protocol, listenIp: "0.0.0.0", listenPort, targetIp, targetPort, enabled: true, listenCode: "", listeningSince: hs(5 * 86400),
  targetCode: "", targetCheckedAt: hs(20), active, connections: active * 37 + 12, failed: 0, refused: 0, up, down, lastActiveAt: hs(4), clients: [],
});
const forwards = {
  schemaVersion: 1,
  addresses: [{ ip: "0.0.0.0", interface: "" }, { ip: "192.168.1.10", interface: "eth0" }], defaultAddress: "0.0.0.0",
  forwards: [
    forward("f1", T("NAS 网页", "NAS web page"), "tcp", 5000, "192.168.1.20", 5000, 2, 3.2e8, 4.1e9),
    forward("f2", T("Minecraft 服务器", "Minecraft server"), "tcp", 25565, "192.168.1.30", 25565, 3, 7.5e8, 2.2e9),
    forward("f3", T("游戏语音", "Voice chat"), "udp", 9987, "192.168.1.30", 9987, 1, 1.1e8, 1.4e8),
  ],
};
const tasks = [
  { id: "t1", name: T("工作日早上开机", "Weekday mornings"), kind: "vm", vmId: "vm-01", vmName: "Atlas Linux", action: "on", at: "08:30", days: [1, 2, 3, 4, 5], enabled: true, lastRun: at(0, 8, 30), lastResult: "ok" },
  { id: "t2", name: T("夜里关掉 Windows", "Windows off at night"), kind: "vm", vmId: "vm-02", vmName: "Windows Studio", action: "shutdown", at: "23:30", days: [0, 1, 2, 3, 4, 5, 6], enabled: true, lastRun: at(1, 23, 30), lastResult: "ok" },
  { id: "t3", name: T("唤醒书房 NAS", "Wake the NAS"), kind: "wol", mac: "a8:5e:45:12:34:56", at: "07:50", days: [1, 2, 3, 4, 5], enabled: true, lastRun: at(0, 7, 50), lastResult: "ok" },
];
const update = {
  schemaVersion: 1, current: "v0.11.1", enabled: true, checkedAt: iso(now - 60000), installing: false, available: true, autoApply: true,
  latest: {
    tag: "v0.12.0", name: "OwO! Host v0.12.0", url: "https://github.com/OwOTeam/OwO-Host/releases/tag/v0.12.0", publishedAt: iso(now - 3600e3),
    notes: [T("### 新增", "### Added"), "", T("- WireGuard 客户端：WireGuard 页分成“服务端”和“客户端”两个页签，这台主机可以连到别处的 WireGuard 服务器。", "- WireGuard client: the WireGuard page now has Server and Client tabs, and this host can connect to a WireGuard server elsewhere."), "", T("### 修复", "### Fixed"), "", T("- Ubuntu 26.04 及更新版本上的 WireGuard：修改用户后不再提示 Permission denied。", "- WireGuard on Ubuntu 26.04 and later: changing users no longer ends with Permission denied.")].join("\n"),
  },
};

const usage = (() => {
  const points = [];
  for (let i = 149; i >= 0; i--) {
    const k = 149 - i;
    points.push({ at: iso(now - i * 2000), cpu: 17 + 6 * Math.sin(k / 8) + (k === 96 ? 38 : 0), memory: (2.85 + 0.1 * Math.sin(k / 30)) * GiB,
      diskRead: 1.4e6 + 0.7e6 * Math.sin(k / 5.1) + 0.4e6 * Math.sin(k / 2.3), diskWrite: Math.max(3e5, 3.5e6 + 1.6e6 * Math.sin(k / 4.3) + 0.9e6 * Math.sin(k / 1.7)), received: 44 + 10 * Math.sin(k / 5), sent: 8.5 + 3 * Math.cos(k / 6) });
  }
  return { schemaVersion: 1, available: true, vcpus: 4, memoryLimit: 8 * GiB, points, space: { disks: 54.1 * GiB, snapshots: 6.2 * GiB, memory: 8 * GiB, other: 0.3 * GiB, total: 68.6 * GiB, capacity: 100 * GiB } };
})();
const entry = (s, e) => ({ at: hs(s), client: "192.168.1.23", user: "admin", result: "ok", ...e });
const journal = {
  schemaVersion: 1,
  entries: [
    entry(5, { kind: "power", vmId: "vm-02", vm: "Windows Studio", action: "on" }),
    entry(95, { kind: "admin", action: "wgPeerAdd", vm: T("我的手机", "My phone") }),
    entry(160, { kind: "admin", action: "fwConfirm" }),
    entry(170, { kind: "admin", action: "fwChange" }),
    entry(620, { kind: "forward", action: "add", vm: T("Minecraft 服务器", "Minecraft server") }),
    entry(1900, { kind: "power", vmId: "vm-03", vm: "Debian Lab", action: "suspend" }),
    entry(3700, { kind: "login", result: "wrongPassword", user: "root", client: "192.168.1.57" }),
    entry(3720, { kind: "login" }),
    entry(7300, { kind: "power", vmId: "vm-01", vm: "Atlas Linux", action: "shutdown", result: "confirmRequired" }),
    entry(9100, { kind: "update", vm: "v0.11.1" }),
  ],
};

function fakeVNC(ws, pixels, width, height) {
  let stage = "version", pending = Buffer.alloc(0), drawn = false;
  ws.send(Buffer.from("RFB 003.008\n"));
  ws.onMessage((message) => {
    pending = Buffer.concat([pending, Buffer.from(message)]);
    for (;;) {
      if (stage === "version" && pending.length >= 12) { pending = pending.subarray(12); ws.send(Buffer.from([1, 1])); stage = "security"; }
      else if (stage === "security" && pending.length >= 1) { pending = pending.subarray(1); ws.send(Buffer.alloc(4)); stage = "init"; }
      else if (stage === "init" && pending.length >= 1) {
        pending = pending.subarray(1);
        const name = Buffer.from("Atlas Linux"), init = Buffer.alloc(24);
        init.writeUInt16BE(width, 0); init.writeUInt16BE(height, 2);
        Buffer.from([32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0]).copy(init, 4);
        init.writeUInt32BE(name.length, 20);
        ws.send(Buffer.concat([init, name])); stage = "normal";
      } else if (stage === "normal" && pending.length >= 1) {
        const type = pending[0];
        const size = { 0: 20, 3: 10, 4: 8, 5: 6 }[type] ?? (type === 2 && pending.length >= 4 ? 4 + 4 * pending.readUInt16BE(2) : type === 6 && pending.length >= 8 ? 8 + pending.readUInt32BE(4) : 0);
        if (!size || pending.length < size) break;
        if (type === 3 && !drawn) {
          drawn = true;
          const head = Buffer.alloc(16);
          head.writeUInt16BE(1, 2); head.writeUInt16BE(width, 8); head.writeUInt16BE(height, 10);
          ws.send(Buffer.concat([head, pixels]));
        }
        pending = pending.subarray(size);
      } else break;
    }
  });
}

/** A guest desktop drawn on a canvas: a terminal on a dark wallpaper, as raw RGBA pixels. */
async function guestScreen(browser, width, height) {
  const page = await browser.newPage();
  const data = await page.evaluate(([w, h]) => {
    const c = document.createElement("canvas"); c.width = w; c.height = h;
    const g = c.getContext("2d");
    const bg = g.createLinearGradient(0, 0, w, h); bg.addColorStop(0, "#1d2b53"); bg.addColorStop(1, "#4b2c6f"); g.fillStyle = bg; g.fillRect(0, 0, w, h);
    g.fillStyle = "#11131a"; g.fillRect(0, 0, w, 26); g.fillStyle = "#cfd3dc"; g.font = "14px 'Noto Sans Mono CJK SC', 'Cascadia Mono', Consolas, monospace"; g.fillText("Activities          Atlas Linux                      Mon 08:30", 12, 18);
    const x = 90, y = 70, tw = w - 180, th = h - 140;
    g.fillStyle = "#0f1117"; g.fillRect(x, y, tw, th); g.fillStyle = "#2a2e3a"; g.fillRect(x, y, tw, 28);
    g.fillStyle = "#ff5f56"; g.beginPath(); g.arc(x + 16, y + 14, 6, 0, 7); g.fill(); g.fillStyle = "#ffbd2e"; g.beginPath(); g.arc(x + 36, y + 14, 6, 0, 7); g.fill(); g.fillStyle = "#27c93f"; g.beginPath(); g.arc(x + 56, y + 14, 6, 0, 7); g.fill();
    g.fillStyle = "#aab"; g.fillText("dev@atlas: ~", x + tw / 2 - 45, y + 19);
    const lines = [
      ["#7ee787", "dev@atlas", "#c9d1d9", ":~$ uname -sr"], ["#c9d1d9", "Linux 6.12.0-amd64"],
      ["#7ee787", "dev@atlas", "#c9d1d9", ":~$ uptime -p"], ["#c9d1d9", "up 3 days, 4 hours, 12 minutes"],
      ["#7ee787", "dev@atlas", "#c9d1d9", ":~$ docker ps --format '{{.Names}}'"], ["#c9d1d9", "web"], ["#c9d1d9", "postgres"], ["#c9d1d9", "redis"],
      ["#7ee787", "dev@atlas", "#c9d1d9", ":~$ █"],
    ];
    g.font = "17px 'Noto Sans Mono CJK SC', 'Cascadia Mono', Consolas, monospace";
    lines.forEach((parts, i) => { let cx = x + 20; for (let j = 0; j < parts.length; j += 2) { g.fillStyle = parts[j]; g.fillText(parts[j + 1], cx, y + 62 + i * 30); cx += g.measureText(parts[j + 1]).width; } });
    return Array.from(g.getImageData(0, 0, w, h).data);
  }, [width, height]);
  await page.close();
  return Buffer.from(data);
}

async function installFakes(ctx, browser) {
  const json = (route, body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
  await ctx.route("**/api/v1/host", (r) => json(r, fakeHost()));
  await ctx.route("**/api/v1/host/events", () => new Promise(() => {}));
  await ctx.route("**/api/v1/host/drives", (r) => json(r, drives));
  await ctx.route("**/api/v1/settings/listen", (r) => json(r, { schemaVersion: 1, current: ["192.168.1.10"], max: 4, options: [{ ip: "127.0.0.1", interface: "" }, { ip: "192.168.1.10", interface: "eth0" }], pending: null, port: 8780 }));
  await ctx.route("**/api/v1/components", (r) => json(r, { schemaVersion: 1, components: ["vmware", "wireguard", "nftables", "smartmontools"].map((id) => ({ id, installed: true, canInstall: false, packages: [] })) }));
  await ctx.route("**/api/v1/wireguard/endpoints", (r) => json(r, { schemaVersion: 1, default: endpoint, choices: [{ address: "203.0.113.7", public: true, router: true }, { address: "192.168.1.10", public: false, interface: "eth0" }] }));
  await ctx.route(/\/api\/v1\/schedules(\/|$|\?)/, (r) => json(r, { schemaVersion: 1, tasks }));
  await ctx.route(/\/api\/v1\/forwards(\?|$)/, (r) => json(r, forwards));
  await ctx.route("**/api/v1/vms/usage", (r) => json(r, { schemaVersion: 1, machines: [{ id: "vm-01", memoryLimit: 8 * GiB, point: usage.points.at(-1), space: usage.space }, { id: "vm-02", memoryLimit: 16 * GiB, point: null, space: null }, { id: "vm-03", memoryLimit: 4 * GiB, point: null, space: null }] }));
  await ctx.route("**/api/v1/vms/vm-01/usage", (r) => json(r, usage));
  await ctx.route(/\/api\/v1\/operations(\?|$)/, (r) => json(r, journal));
  await ctx.route("**/api/v1/vms/vm-01/console", (r) => json(r, { schemaVersion: 1, enabled: true, running: true }));
  const screen = await guestScreen(browser, 1024, 640);
  await ctx.routeWebSocket("**/api/v1/vms/vm-01/console/ws", (ws) => fakeVNC(ws, screen, 1024, 640));
  await ctx.route(/\/api\/v1\/admin(\/|$|\?)/, async (route) => {
    const p = new URL(route.request().url()).pathname.replace("/api/v1/admin", "");
    if (p === "") return json(route, { schemaVersion: 1, supported: true, running: true, features: ["wireguard", "accounts", "certs", "firewall", "disks", "events", "services", "usb", "cleanup", "logs", "cockpit", "backups"] });
    if (p === "/events") return json(route, { days: 7, events: [], unclean: [] });
    if (p === "/wireguard") return json(route, { installed: true, qr: true, version: "wireguard-tools v1.0.20210914", interfaces: [wgInterface] });
    let m;
    if ((m = p.match(/^\/wireguard\/interfaces\/home\/peers\/(\w+)\/config$/))) {
      const peer = peers.find((x) => x.id === m[1]);
      const config = peerConf(peer.address);
      return json(route, { name: peer.name, config, hasKey: true, qr: await qr(config) });
    }
    if (p.endsWith("/diagnose")) return json(route, { checks: [{ id: "running", ok: true }, { id: "forwarding", ok: true }, { id: "udpOpen", ok: true }], logs: "" });
    if (p === "/firewall") return json(route, firewall);
    return json(route, { error: "notFound" }, 404);
  });
}

const browser = await launch();
const login = await fetch(base + "/api/v1/login", { method: "POST", body: JSON.stringify({ user: "admin", password: "owohost-dev" }) });
const [cname, cvalue] = login.headers.get("set-cookie").split(";")[0].split("=");
async function context({ mobile = false, dark = false, signedIn = true } = {}) {
  const ctx = await browser.newContext({
    locale: T("zh-CN", "en-US"), colorScheme: dark ? "dark" : "light", deviceScaleFactor: mobile ? 3 : 2,
    viewport: mobile ? { width: 390, height: 844 } : { width: 1440, height: 900 }, isMobile: mobile, hasTouch: mobile,
  });
  if (!offsite) await ctx.addInitScript(() => {
    const sheet = new CSSStyleSheet();
    sheet.replaceSync('a[href*="github.com"] { visibility: hidden } .wg-qr { filter: blur(7px) }');
    document.adoptedStyleSheets = [sheet];
  });
  if (signedIn) await ctx.addCookies([{ name: cname, value: cvalue, url: base }]);
  await installFakes(ctx, browser);
  return ctx;
}
async function shot(page, name, path, ready, settle = 1500) {
  if (!want(name)) return;
  await page.goto(base + path);
  if (ready) await ready(page);
  await page.waitForTimeout(settle);
  await page.screenshot({ path: out + name + ".png" });
  console.log("shot", name);
}

const desk = await (await context()).newPage();
desk.on("pageerror", (e) => console.error("page error:", e.message));
const h1 = (name) => (p) => p.getByRole("heading", { level: 1, name }).waitFor();
await shot(desk, "overview", "/", h1(T("宿主机概览", "Host overview")), 2500);
await shot(desk, "health", "/health", h1(T("系统健康", "System health")));
await shot(desk, "vms", "/vms", h1(T("虚拟机", "Virtual machines")));
if (want("console")) {
  await desk.goto(base + "/vms/vm-01");
  await desk.getByRole("link", { name: T("控制台", "Console") }).waitFor();
  await desk.evaluate(() => {
    const own = WebSocket.prototype;
    for (let p = Object.getPrototypeOf(own); p && p !== Object.prototype; p = Object.getPrototypeOf(p))
      for (const name of Object.getOwnPropertyNames(p)) if (!Object.hasOwn(own, name)) Object.defineProperty(own, name, Object.getOwnPropertyDescriptor(p, name));
  });
  await desk.getByRole("link", { name: T("控制台", "Console") }).click();
  await desk.waitForURL("**/console");
  await desk.waitForTimeout(3500);
  await desk.screenshot({ path: out + "console.png" });
  console.log("shot console");
}
await shot(desk, "schedules", "/schedules", h1(T("计划任务", "Scheduled tasks")));
await shot(desk, "wireguard", "/wireguard", h1("WireGuard"), 2000);
if (want("wireguard-qr")) {
  await desk.goto(base + "/wireguard");
  await h1("WireGuard")(desk);
  await desk.waitForTimeout(1000);
  const row = desk.locator("tr, .card, li", { hasText: T("我的手机", "My phone") }).last();
  const buttons = await row.getByRole("button").allInnerTexts();
  console.log("peer row buttons:", buttons);
  await row.getByRole("button", { name: /配置|二维码|QR code/ }).first().click();
  await desk.getByRole("dialog").waitFor();
  await desk.waitForTimeout(800);
  await desk.screenshot({ path: out + "wireguard-qr.png" });
  console.log("shot wireguard-qr");
}
await shot(desk, "firewall", "/firewall", h1(T("防火墙", "Firewall")));
await shot(desk, "forwards", "/forwards", h1(T("端口转发", "Port forwarding")));
await shot(desk, "ddns", "/ddns", h1(T("动态域名", "Dynamic DNS")));
await desk.route(/\/api\/v1\/update(\?|$)/, (r) => r.fulfill({ json: update }));
await shot(desk, "update", "/update", h1(T("软件更新", "Software update")));
await desk.unroute(/\/api\/v1\/update(\?|$)/);
await shot(desk, "operations", "/operations", h1(T("操作记录", "Operation history")));

if (want("login")) {
  const page = await (await context({ signedIn: false })).newPage();
  await page.goto(base + "/");
  await page.waitForTimeout(1500);
  await page.screenshot({ path: out + "login.png" });
  console.log("shot login");
}
if (want("mobile")) {
  const page = await (await context({ mobile: true })).newPage();
  await page.goto(base + "/vms");
  await page.getByText("Windows Studio").first().waitFor();
  await page.waitForTimeout(1200);
  const card = page.locator("tr, article, li, .card", { hasText: "Windows Studio" }).last();
  const button = card.getByRole("button", { name: T("开机", "Power on") });
  await button.scrollIntoViewIfNeeded();
  await page.evaluate(() => window.scrollBy(0, 120));
  await page.waitForTimeout(600);
  await page.screenshot({ path: out + "m-vms-before.png" });
  console.log("button box", JSON.stringify(await button.boundingBox()));
  await button.click();
  await page.waitForTimeout(400);
  await page.screenshot({ path: out + "m-vms-click.png" });
  await page.getByRole("dialog").getByRole("button").allInnerTexts().then((b) => console.log("dialog?", b)).catch(() => {});
  await card.getByText(T("运行中", "Running")).waitFor({ timeout: 30000 });
  await page.waitForTimeout(6000);
  await page.screenshot({ path: out + "m-vms-after.png" });
  console.log("shot mobile");
}
if (want("dark")) {
  const page = await (await context({ dark: true })).newPage();
  await page.goto(base + "/vms");
  await page.getByText("Windows Studio").first().waitFor();
  await page.waitForTimeout(1200);
  await page.screenshot({ path: out + "vms-dark.png" });
  console.log("shot dark");
}
if (want("detail")) {
  await desk.goto(base + "/vms/vm-01");
  await desk.waitForTimeout(3000);
  await desk.screenshot({ path: out + "vm-detail.png" });
  console.log("shot detail");
}
await browser.close();
