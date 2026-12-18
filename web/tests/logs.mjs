// System logs page with the privileged helper stood in by the page's routes, so nothing on this
// machine is read. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const asked = [];
  const at = "2026-12-18T00:18:00Z";
  const answers = {
    ssh: {
      accepted: 3,
      failed: 41,
      topIps: [{ ip: "203.0.113.9", failed: 40, accepted: 0, last: at }],
      events: [
        { at, kind: "failed", user: "root", ip: "203.0.113.9", method: "password" },
        { at, kind: "accepted", user: "hanskijay", ip: "192.168.0.10", method: "publickey" },
      ],
    },
    sudo: { events: [{ at, user: "hanskijay", as: "root", command: "/usr/bin/apt-get clean", denied: false }, { at, user: "alice", denied: true, reason: "user NOT in sudoers" }] },
    sessions: { events: [{ at, kind: "new", id: "12", user: "hanskijay" }] },
    system: { entries: [{ at, priority: 3, source: "kernel", message: "a very long line ".repeat(30) }] },
    kernel: { entries: [] },
    packages: { changes: [{ at, command: "apt-get install -y libegl1", requestedBy: "hanskijay (1000)", install: ["libegl1 1.7.0-1+b2"], upgrade: [], remove: [] }] },
    boots: { boots: [{ index: 0, first: at, last: at }, { index: -1, first: at, last: at }] },
  };
  await page.route(/\/api\/v1\/admin/, (route) => {
    const url = new URL(route.request().url());
    const ok = (body) => route.fulfill({ contentType: "application/json", body: JSON.stringify(body) });
    if (url.pathname === "/api/v1/admin") return ok({ schemaVersion: 1, supported: true, running: true, features: ["logs"] });
    const kind = url.pathname.split("/").pop();
    asked.push(kind + url.search);
    return ok(answers[kind]);
  });
  await page.goto(base + "/logs");
  await page.getByRole("heading", { level: 1, name: "系统日志" }).waitFor();
  await page.getByText("失败 41 次").waitFor();
  await page.getByRole("cell", { name: "203.0.113.9" }).first().waitFor();

  const tab = (name) => page.getByRole("tab", { name });
  await page.getByLabel("时间范围").selectOption("7d");
  await page.getByText("失败 41 次").waitFor();
  assert(asked.includes("ssh?range=7d"), asked.join(" "));
  await tab("sudo").click();
  await page.getByText("被拒绝：user NOT in sudoers").waitFor();
  await tab("登录会话").click();
  await page.getByRole("cell", { name: "开始" }).waitFor();
  await tab("系统日志").click();
  await page.getByLabel("级别").selectOption("3");
  await page.getByLabel("服务").fill("ssh.service");
  await page.getByLabel("关键字").fill("fail");
  await page.getByRole("button", { name: "筛选" }).click();
  await page.getByRole("cell", { name: "错误", exact: true }).waitFor();
  assert(asked.some((a) => a.startsWith("system?") && a.includes("priority=3") && a.includes("unit=ssh.service") && a.includes("q=fail")), asked.join(" "));
  await tab("内核").click();
  await page.getByText("这段时间没有记录。").waitFor();
  await tab("软件包变更").click();
  await page.getByRole("cell", { name: "libegl1 1.7.0-1+b2" }).waitFor();
  await tab("开机记录").click();
  await page.getByRole("cell", { name: "本次开机" }).waitFor();

  await tab("系统日志").click();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  console.log("Logs: SSH summary and sources, range, sudo, sessions, system filters, kernel, packages, boots, widths and axe passed");
} finally {
  await browser.close();
}
