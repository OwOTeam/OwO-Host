// System logs page with the privileged helper stood in by the page's routes, so nothing on this
// machine is read. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const asked = [];
  const at = "2026-12-18T00:18:00Z";
  // A time on a December 2026 day in the browser's own zone, as the page reads them.
  const local = (day, hour, minute) => new Date(2026, 11, day, hour, minute).toISOString();
  const answers = {
    ssh: {
      accepted: 3,
      failed: 41,
      topIps: [{ ip: "203.0.113.9", failed: 40, accepted: 0, last: at }],
      connections: [
        { user: "root", ip: "203.0.113.9", method: "password", start: local(20, 17, 30), end: local(20, 17, 30), failed: true },
        { user: "hanskijay", ip: "192.168.0.10", method: "publickey", start: local(20, 17, 0), end: local(20, 18, 0) },
        { user: "hanskijay", ip: "192.168.0.10", method: "publickey", start: local(17, 5, 0), end: local(17, 6, 0) },
      ],
    },
    sudo: {
      events: [
        { at, user: "hanskijay", as: "root", command: "/usr/bin/apt-get clean", denied: false },
        { at, user: "hanskijay", as: "root", command: "/usr/bin/bash switch.sh", denied: true, reason: "wrong password", retryOk: true },
        { at, user: "alice", as: "root", command: "/bin/bash", denied: true, reason: "user NOT in sudoers" },
        { at, user: "bob", denied: true, reason: "wrong password" },
      ],
    },
    sessions: {
      spans: [
        { id: "41", user: "hanskijay", start: local(20, 17, 0), end: local(20, 18, 0) },
        { id: "38", user: "root", start: local(18, 22, 0), end: local(20, 1, 0) },
        { id: "35", user: "hanskijay", start: local(17, 5, 0), end: local(17, 6, 0) },
        { id: "20", user: "root", start: null, end: local(16, 3, 0) },
        { id: "12", user: "hanskijay", start: local(15, 20, 0), end: local(15, 23, 17), shutdown: true },
      ],
    },
    system: { entries: [{ at, priority: 3, source: "kernel", message: "a very long line ".repeat(30) }] },
    kernel: { entries: [] },
    packages: { changes: [{ at, command: "apt-get install -y libegl1", requestedBy: "hanskijay (1000)", install: ["libegl1 1.7.0-1+b2"], upgrade: [], remove: [] }] },
    boots: {
      boots: [
        { index: 0, first: new Date(Date.now() - 37 * 60000).toISOString(), last: new Date().toISOString() },
        { index: -1, first: "2026-12-17T02:01:29Z", last: "2026-12-17T23:17:49Z" },
        { index: -2, first: "2026-12-10T08:00:00Z", last: "2026-12-14T11:30:00Z" },
      ],
    },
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
  // SSH: each day on its own 24-hour scale. 05:00–06:00 sits at 5/24 and is 1/24 wide; the failure
  // is a mark, not a bar.
  const geometry = (bar) => bar.evaluate((b) => [parseFloat(b.style.left), parseFloat(b.style.width)]);
  const sshDays = page.locator(".lg-day");
  assert.equal(await sshDays.count(), 2, "two days");
  const [l1, w1] = await geometry(sshDays.nth(1).locator(".lg-tl-bar"));
  assert(Math.abs(l1 - (100 * 5) / 24) < 0.1 && Math.abs(w1 - 100 / 24) < 0.1, `${l1} ${w1}`);
  assert.equal(await sshDays.nth(0).locator(".lg-tl-mark").count(), 1);
  await page.getByText("password 失败").waitFor();

  const tab = (name) => page.getByRole("tab", { name });
  await page.getByLabel("时间范围").selectOption("7d");
  await page.getByText("失败 41 次").waitFor();
  assert(asked.includes("ssh?range=7d"), asked.join(" "));
  await tab("sudo").click();
  await page.getByText("不在 sudoers 里，被拒绝").waitFor();
  await page.getByText("密码输错一次，随后执行成功").waitFor();
  await page.getByRole("cell", { name: "/usr/bin/bash switch.sh" }).waitFor();
  await page.getByText("（日志里没有记下命令）").waitFor();
  await tab("登录会话").click();
  const days = page.locator(".lg-day");
  await days.first().waitFor();
  assert.equal(await days.count(), 5, "one group per day");
  await days.nth(4).getByText("23:17 关机时断开").waitFor();
  // 17:00–18:00 on the 20th and 05:00–06:00 on the 17th are both an hour: 1/24 of their day.
  for (const [n, hour] of [[0, 17], [2, 5]]) {
    const [l, w] = await geometry(days.nth(n).locator(".lg-tl-bar"));
    assert(Math.abs(l - (100 * hour) / 24) < 0.1 && Math.abs(w - 100 / 24) < 0.1, `day ${n}: ${l} ${w}`);
  }
  // 22:00 on the 18th to 01:00 on the 20th runs to midnight and says "+2 天"; the session before the
  // period starts at 00:00.
  await days.nth(1).getByText("+2 天").waitFor();
  const [lo, wo] = await geometry(days.nth(1).locator(".lg-tl-bar"));
  assert(Math.abs(lo + wo - 100) < 0.1, "reaches 24:00");
  assert.equal((await geometry(days.nth(3).locator(".lg-tl-bar")))[0], 0);
  await days.nth(3).getByText("在此之前").waitFor();
  await page.getByText("1 小时 0 分").first().waitFor();
  await tab("系统日志").click();
  await page.getByLabel("级别").selectOption("3");
  await page.getByLabel("服务").fill("ssh.service");
  await page.getByLabel("关键字").fill("fail");
  await page.getByRole("button", { name: "筛选" }).click();
  await page.getByRole("cell", { name: "错误", exact: true }).waitFor();
  assert(asked.some((a) => a.startsWith("system?") && a.includes("priority=3") && a.includes("unit=ssh.service") && a.includes("q=fail")), asked.join(" "));
  await tab("内核").click();
  await page.getByText("这段时间没有记录。").waitFor();
  // The filter belongs to the log it was set for: the fields are empty when the list is unfiltered.
  assert.equal(await page.getByLabel("级别").inputValue(), "");
  assert.equal(await page.getByLabel("关键字").inputValue(), "");
  await tab("软件包变更").click();
  await page.getByRole("cell", { name: "libegl1 1.7.0-1+b2" }).waitFor();
  await tab("开机记录").click();
  await page.getByRole("cell", { name: "本次开机" }).waitFor();
  // Each run's length: the current one up to now, the others up to their last line.
  await page.getByText("37 分钟").waitFor();
  await page.getByText("21 小时 16 分").waitFor();
  await page.getByText("4 天 3 小时").waitFor();

  await tab("系统日志").click();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await loadAxe(page);
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  console.log("Logs: SSH summary and sources, range, sudo, sessions, system filters, kernel, packages, boots, widths and axe passed");
} finally {
  await browser.close();
}
