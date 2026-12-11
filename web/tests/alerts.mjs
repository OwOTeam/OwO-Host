// Alerts end to end: an unexpected stop reaches a webhook and the alerts page, then recovers.
// Starts its own mock vmrest and panel. Needs bin/owovm and bin/mock-vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { pbkdf2Sync, randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const require = createRequire(import.meta.url);
const bin = (name) =>
  fileURLToPath(new URL("../../bin/" + name, import.meta.url)) +
  (process.platform === "win32" ? ".exe" : "");

const received = [];
const receiver = http.createServer((req, res) => {
  let body = "";
  req.on("data", (chunk) => (body += chunk));
  req.on("end", () => {
    received.push({ url: req.url, body });
    res.end("ok");
  });
});
await new Promise((done) => receiver.listen(0, "127.0.0.1", done));
const hook = "http://127.0.0.1:" + receiver.address().port + "/hook/SECRET-KEY";

const password = randomBytes(12).toString("base64url");
const salt = randomBytes(16);
const encode = (b) => b.toString("base64").replace(/=+$/, "");
const data = mkdtempSync(path.join(tmpdir(), "owovm-alerts-"));
writeFileSync(
  path.join(data, "password"),
  `pbkdf2-sha256$1000$${encode(salt)}$${encode(pbkdf2Sync(password, salt, 1000, 32, "sha256"))}\n`,
);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "cycle", "-port", "8797"]),
  spawn(
    bin("owovm"),
    [..."-source mock -endpoint http://127.0.0.1:8797 -port 8793 -update-check=false".split(" "), "-data", data, "-protect", "Atlas Linux"],
    { env: { ...process.env, OWOVM_ALERT_WEBHOOKS: "text=" + hook } },
  ),
];
const base = "http://127.0.0.1:8793";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(base + "/api/v1/session")).ok) break;
    } catch (error) {
      if (i > 50) throw error;
    }
    await new Promise((done) => setTimeout(done, 100));
  }
  const page = await browser.newPage();
  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 1024]) {
        await page.setViewportSize({ width, height: 900 });
        assert(
          await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
          label + " overflow " + width,
        );
      }
      await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
      const result = await page.evaluate(() =>
        window.axe.run(document, {
          runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] },
        }),
      );
      assert.deepEqual(
        result.violations.map((v) => label + " " + v.id + " " + v.nodes.map((n) => n.target)),
        [],
      );
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  await page.goto(base + "/alerts");
  await page.getByLabel("管理员密码").fill(password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("heading", { level: 1, name: "告警" }).waitFor();

  // The mock flips Atlas Linux by itself, which nobody did from this panel. The host's own
  // disks may also raise alerts, so look for this one by name.
  const stopped = page.locator(".alert-list li").filter({ hasText: "虚拟机 Atlas Linux 意外停止" });
  await stopped.waitFor({ timeout: 60000 });
  assert.equal(await stopped.locator(".pill").innerText(), "严重", "Atlas Linux is protected, so this is critical");
  const chip = page.locator(".alert-chip");
  await chip.waitFor();
  assert.match(await chip.getAttribute("class"), /critical/);

  const firing = received.find((r) => r.body.includes("意外停止"));
  assert(firing, "the webhook got the message");
  assert(firing.body.includes("OwO VM 告警") && firing.body.includes("[严重]"), firing.body);
  assert.equal(firing.url, "/hook/SECRET-KEY");

  // The page shows the channel by host only, never the key in its address.
  const channels = page.locator("table.channels");
  await channels.getByText("text · 127.0.0.1").waitFor();
  await channels.getByText("已送达").waitFor();
  assert(!(await page.content()).includes("SECRET-KEY"), "the key must not reach the page");
  await page.locator("table.ops").last().getByText("触发").first().waitFor();

  // It recovers when the mock brings the VM back, and that is announced too.
  await stopped.waitFor({ state: "detached", timeout: 40000 });
  await page.locator("table.ops").last().getByText("恢复").first().waitFor();
  assert(received.some((r) => r.body.includes("OwO VM 恢复") && r.body.includes("已恢复运行")), "the recovery was sent");

  const before = received.length;
  await page.getByRole("button", { name: "发送测试" }).click();
  await page.getByText("测试消息已发送").waitFor();
  assert(received.slice(before).some((r) => r.body.includes("这是一条测试消息")));
  await accessible("alerts");

  // With no channel the page explains how to add one, and the test button is off.
  await page.route("**/api/v1/alerts", (route) =>
    route.fulfill({ json: { schemaVersion: 1, channels: [], active: [], history: [] } }),
  );
  await page.reload();
  await page.getByText("还没有配置通知渠道").waitFor();
  await page.getByText("owovmctl config alert add").waitFor();
  assert(await page.getByRole("button", { name: "发送测试" }).isDisabled());
  await page.getByText("还没有告警记录").waitFor();
  await accessible("no channel");

  console.log("Unexpected stop alert, webhook, key hidden, recovery, test message, empty state and axe passed");
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  receiver.close();
  rmSync(data, { recursive: true, force: true });
}
