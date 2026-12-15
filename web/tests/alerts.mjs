// Alerts end to end: an unexpected stop reaches a webhook and the alerts page, then recovers.
// Starts its own mock vmrest and panel. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { pbkdf2Sync, randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import http from "node:http";
import net from "node:net";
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

// A tiny SMTP server that accepts anything, so mail can be seen arriving.
const mails = [];
const smtp = net.createServer((socket) => {
  let data = null;
  let mail = { to: [], raw: "" };
  let pending = "";
  socket.write("220 fake ESMTP\r\n");
  socket.on("data", (chunk) => {
    pending += chunk.toString("latin1");
    for (;;) {
      if (data !== null) {
        const end = pending.indexOf("\r\n.\r\n");
        if (end < 0) return;
        mail.raw = pending.slice(0, end);
        pending = pending.slice(end + 5);
        mails.push(mail);
        mail = { to: [], raw: "" };
        data = null;
        socket.write("250 queued\r\n");
        continue;
      }
      const eol = pending.indexOf("\r\n");
      if (eol < 0) return;
      const line = pending.slice(0, eol);
      pending = pending.slice(eol + 2);
      const verb = line.split(" ")[0].toUpperCase();
      if (verb === "DATA") {
        data = "";
        socket.write("354 go ahead\r\n");
      } else if (verb === "QUIT") {
        socket.end("221 bye\r\n");
        return;
      } else {
        if (verb === "RCPT") mail.to.push(line.slice(line.indexOf("<") + 1, line.indexOf(">")));
        socket.write("250 ok\r\n");
      }
    }
  });
  socket.on("error", () => {});
});
await new Promise((done) => smtp.listen(0, "127.0.0.1", done));
const smtpPort = smtp.address().port;
const subjectOf = (mail) => {
  const header = /^Subject: (.*)$/m.exec(mail.raw)?.[1] ?? "";
  // Whitespace between two encoded words is not part of the text (RFC 2047).
  return header
    .replace(/\?=\s+=\?utf-8\?b\?/gi, "?==?utf-8?b?")
    .replace(/=\?utf-8\?b\?([^?]*)\?=/gi, (_, b64) => Buffer.from(b64, "base64").toString("utf8"));
};
const bodyOf = (mail) => Buffer.from(mail.raw.split("\r\n\r\n").slice(1).join("").replace(/\r\n/g, ""), "base64").toString("utf8");

const password = randomBytes(12).toString("base64url");
const salt = randomBytes(16);
const encode = (b) => b.toString("base64").replace(/=+$/, "");
const data = mkdtempSync(path.join(tmpdir(), "owohost-alerts-"));
writeFileSync(
  path.join(data, "password"),
  `pbkdf2-sha256$1000$${encode(salt)}$${encode(pbkdf2Sync(password, salt, 1000, 32, "sha256"))}\n`,
);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "cycle", "-port", "8797"]),
  spawn(
    bin("owohost"),
    [..."-source mock -endpoint http://127.0.0.1:8797 -port 8793 -listen 127.0.0.1 -update-check=false".split(" "), "-data", data, "-protect", "Atlas Linux"],
    { env: { ...process.env, OWOHOST_ALERT_WEBHOOKS: "text=" + hook } },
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
  assert(firing.body.includes("OwO! Host 告警") && firing.body.includes("[严重]"), firing.body);
  assert.equal(firing.url, "/hook/SECRET-KEY");

  await page.locator("table.ops").last().getByText("触发").first().waitFor();

  // It recovers when the mock brings the VM back, and that is announced too.
  await stopped.waitFor({ state: "detached", timeout: 40000 });
  await page.locator("table.ops").last().getByText("恢复").first().waitFor();
  assert(received.some((r) => r.body.includes("OwO! Host 恢复") && r.body.includes("已恢复运行")), "the recovery was sent");
  await accessible("alerts");

  // Where alerts go is set on the settings page; the alerts page links there.
  await page.getByRole("link", { name: "在设置中配置通知渠道和邮件" }).click();
  await page.getByRole("heading", { level: 1, name: "设置" }).waitFor();
  assert.equal(await page.locator("nav.side a[aria-current=page]").innerText(), "设置");

  // The page shows the channel by host only, never the key in its address.
  const channels = page.locator("table.channels");
  await channels.getByText("text · 127.0.0.1").waitFor();
  await channels.getByText("已送达").waitFor();
  assert(!(await page.content()).includes("SECRET-KEY"), "the key must not reach the page");

  const before = received.length;
  await page.getByRole("button", { name: "发送测试", exact: true }).click();
  await page.locator(".toasts").getByText("测试消息已发送").waitFor();
  assert(received.slice(before).some((r) => r.body.includes("这是一条测试消息")));
  await accessible("settings");

  // Mail settings: pick a provider, try the form before saving it, save it, and receive alerts.
  const mail = page.locator(".mail");
  await mail.getByRole("heading", { name: "邮件通知（SMTP）" }).waitFor();
  assert.equal(await mail.getByLabel("端口").inputValue(), "587");
  assert.equal(await mail.getByLabel("加密方式").inputValue(), "starttls");
  await mail.getByLabel("常用邮箱").selectOption({ label: "QQ 邮箱" });
  assert.equal(await mail.getByLabel("SMTP 服务器").inputValue(), "smtp.qq.com");
  assert.equal(await mail.getByLabel("端口").inputValue(), "465");
  assert.equal(await mail.getByLabel("加密方式").inputValue(), "tls");
  await mail.getByText("授权码").first().waitFor();
  // Changing the encryption follows the usual port, but a port typed on purpose is kept.
  await mail.getByLabel("加密方式").selectOption("starttls");
  assert.equal(await mail.getByLabel("端口").inputValue(), "587");

  await mail.getByLabel("常用邮箱").selectOption("");
  await mail.getByLabel("SMTP 服务器").fill("127.0.0.1");
  await mail.getByLabel("加密方式").selectOption("none");
  await mail.getByLabel("端口").fill(String(smtpPort));
  await mail.getByLabel("发件人邮箱").fill("owohost@example.com");

  await mail.getByRole("button", { name: "保存设置" }).click();
  await mail.getByText("至少填写一个收件人").waitFor();
  assert.equal((await page.locator("table.channels").innerText()).includes("邮件"), false, "nothing is saved when the form is refused");
  await mail.getByLabel("收件人").fill("admin@example.com, ops@example.com;\nthird@example.com");

  // A login over an unencrypted connection to another machine is refused.
  await mail.getByLabel("SMTP 服务器").fill("smtp.example.com");
  await mail.getByLabel("用户名").fill("me");
  await mail.getByRole("button", { name: "保存设置" }).click();
  await mail.getByText("不加密的连接不能发送用户名和密码").waitFor();
  await mail.getByLabel("SMTP 服务器").fill("127.0.0.1");
  await mail.getByLabel("用户名").fill("");

  // Try it before saving: the test uses what is on the screen.
  const mailsBefore = mails.length;
  await mail.getByRole("button", { name: "发送测试邮件" }).click();
  await page.locator(".toasts").getByText("测试邮件已发送到 admin@example.com、ops@example.com、third@example.com").waitFor();
  assert.equal(mails.length, mailsBefore + 1);
  assert.equal(subjectOf(mails.at(-1)), "[OwO! Host] 测试邮件");
  assert.deepEqual(mails.at(-1).to, ["admin@example.com", "ops@example.com", "third@example.com"]);
  assert((bodyOf(mails.at(-1))).includes("收到它说明 SMTP 设置正确"));
  assert.equal(await page.locator("table.channels").getByText("邮件").count(), 0, "a test does not save");

  // A wrong port says what is wrong in plain words.
  await page.waitForTimeout(3200);
  await mail.getByLabel("端口").fill("1");
  await mail.getByRole("button", { name: "发送测试邮件" }).click();
  await mail.getByText(/没有发出去：.*拒绝了连接/).waitFor();
  await mail.getByLabel("端口").fill(String(smtpPort));

  await mail.getByLabel("启用邮件通知").check();
  await mail.getByRole("button", { name: "保存设置" }).click();
  await page.locator(".toasts").getByText("已保存，之后的告警会发到：admin@example.com、ops@example.com、third@example.com").waitFor();
  await page.locator("table.channels").getByText("邮件 · 127.0.0.1").waitFor();

  // It survives a reload, and a password is stored but never shown again.
  await mail.getByLabel("加密方式").selectOption("starttls");
  await mail.getByLabel("用户名").fill("me");
  await mail.getByLabel("密码或授权码").fill("hunter2-secret");
  await mail.getByRole("button", { name: "保存设置" }).click();
  await page.locator(".toasts").getByText("已保存，之后的告警会发到").waitFor();
  await page.reload();
  assert.equal(await page.getByLabel("SMTP 服务器").inputValue(), "127.0.0.1");
  assert.equal(await page.getByLabel("用户名").inputValue(), "me");
  assert.equal(await page.getByLabel("密码或授权码").inputValue(), "");
  assert.equal(await page.getByLabel("密码或授权码").getAttribute("placeholder"), "已设置，留空表示不修改");
  assert(!(await page.content()).includes("hunter2-secret"), "the password must not reach the page");
  assert.equal(await page.getByLabel("密码或授权码").getAttribute("autocomplete"), "new-password");
  await page.getByLabel("清除已保存的密码").check();
  assert(await page.getByLabel("密码或授权码").isDisabled());
  await page.getByLabel("用户名").fill("");
  await page.getByLabel("加密方式").selectOption("none");
  await page.getByRole("button", { name: "保存设置" }).click();
  await page.locator(".toasts").getByText("已保存，之后的告警会发到").waitFor();
  await page.reload();
  assert.equal(await page.getByLabel("清除已保存的密码").count(), 0, "no password is left to clear");

  // The real thing: the mock stops Atlas Linux, and the mail arrives by itself.
  const deadline = Date.now() + 60000;
  while (!mails.some((m) => subjectOf(m).includes("[OwO! Host 严重] 虚拟机 Atlas Linux 意外停止"))) {
    assert(Date.now() < deadline, "no alert mail arrived: " + mails.map(subjectOf).join(" | "));
    await page.waitForTimeout(500);
  }
  const alertMail = mails.find((m) => subjectOf(m).includes("意外停止"));
  assert((bodyOf(alertMail)).includes("[严重] 虚拟机 Atlas Linux 意外停止"));
  await accessible("mail settings");

  // The journal says that settings were changed and tested, without saying what the password was.
  const log = await page.evaluate(async () => (await fetch("/api/v1/operations?limit=200")).text());
  assert(log.includes('"kind":"settings"') && log.includes('"action":"test"') && log.includes('"action":"save"'));
  assert(!log.includes("hunter2"));

  // Changing the administrator password: checked as you type, refused when the current one is
  // wrong, and once changed, every other browser is signed out while this one stays.
  const other = await browser.newContext();
  const otherPage = await other.newPage();
  await otherPage.goto(base + "/");
  await otherPage.getByLabel("管理员密码").fill(password);
  await otherPage.getByRole("button", { name: "登录" }).click();
  await otherPage.getByRole("heading", { level: 1 }).first().waitFor();
  const otherStatus = () => otherPage.evaluate(async () => (await fetch("/api/v1/alerts")).status);
  assert.equal(await otherStatus(), 200);

  const card = page.locator("section", { has: page.getByRole("heading", { name: "管理员密码" }) });
  const save = card.getByRole("button", { name: "更改密码" });
  assert(await save.isDisabled(), "nothing to save yet");
  await card.getByLabel("当前密码").fill(password);
  await card.getByLabel("新密码", { exact: true }).fill("short");
  assert.equal(await card.getByLabel("新密码", { exact: true }).getAttribute("aria-invalid"), "true");
  await card.getByLabel("再输一次新密码").fill("shorter");
  await card.getByText("两次输入的新密码不一样").waitFor();
  assert(await save.isDisabled());
  const changed = "changed-" + randomBytes(9).toString("base64url");
  await card.getByLabel("新密码", { exact: true }).fill(changed);
  await card.getByLabel("再输一次新密码").fill(changed);
  await card.getByLabel("当前密码").fill("not the password");
  await save.click();
  await card.getByText("当前密码不对，密码没有改变。").waitFor();
  assert.equal(await otherStatus(), 200, "a refused change signs nobody out");
  await card.getByLabel("显示密码").check();
  assert.equal(await card.getByLabel("当前密码").getAttribute("type"), "text");
  await card.getByLabel("显示密码").uncheck();
  await card.getByLabel("当前密码").fill(password);
  await save.click();
  await page.locator(".toasts").getByText("密码已更改，其他设备上的登录已退出。").waitFor();
  assert.equal(await card.getByLabel("当前密码").inputValue(), "", "the fields are cleared");
  assert.equal(await otherStatus(), 401, "other browsers are signed out");
  assert.equal(await page.evaluate(async () => (await fetch("/api/v1/alerts")).status), 200, "this one stays signed in");
  await other.close();
  const login = (p) => fetch(base + "/api/v1/login", { method: "POST", body: JSON.stringify({ password: p }) }).then((r) => r.status);
  assert.equal(await login(password), 401, "the old password no longer works");
  assert.equal(await login(changed), 200);
  const journal = await page.evaluate(async () => (await fetch("/api/v1/operations?limit=200")).text());
  assert(journal.includes('"action":"password","result":"wrongPassword"') && journal.includes('"action":"password","result":"ok"'), journal);
  assert(!journal.includes(changed) && !journal.includes(password), "no password in the journal");
  await accessible("password");

  // With no channel the page explains how to add one, and the test button is off.
  await page.route("**/api/v1/alerts", (route) =>
    route.fulfill({ json: { schemaVersion: 1, channels: [], active: [], history: [] } }),
  );
  await page.reload();
  await page.getByText("还没有配置通知渠道").waitFor();
  await page.getByText("owohostctl config alert add").waitFor();
  assert(await page.getByRole("button", { name: "发送测试", exact: true }).isDisabled());
  await accessible("no channel");
  await page.goto(base + "/alerts");
  await page.getByText("还没有告警记录").waitFor();

  console.log("Unexpected stop alert, webhook, key hidden, recovery, test message, password change, empty state and axe passed");
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  receiver.close();
  smtp.close();
  rmSync(data, { recursive: true, force: true });
}
