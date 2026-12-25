// Login and power operations against a private mock and panel. Needs bin/owohost and bin/mock-vmrest.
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

const bin = (name) =>
  fileURLToPath(new URL("../../bin/" + name, import.meta.url)) +
  (process.platform === "win32" ? ".exe" : "");

const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-test-"));
const helper = await signInHelper(data, password);

const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8798"]),
  spawn(bin("owohost"), [
    ..."-source mock -endpoint http://127.0.0.1:8798 -port 8791 -listen 127.0.0.1".split(" "),
    "-data",
    data,
    "-admin-socket",
    helper.socket,
    "-protect",
    "Atlas Linux",
  ]),
];
const base = "http://127.0.0.1:8791";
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
  assert.equal((await fetch(base + "/api/v1/inventory")).status, 401);

  const page = await browser.newPage({ locale: "zh-CN" });
  const accessible = async () => {
    await loadAxe(page);
    const result = await page.evaluate(() =>
      window.axe.run(document, {
        runOnly: {
          type: "tag",
          values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"],
        },
      }),
    );
    assert.deepEqual(
      result.violations.map((v) => v.id + " " + v.nodes.map((n) => n.target + ": " + n.any.map((c) => c.message)).join("; ")),
      [],
    );
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
      "overflow",
    );
  };

  await page.goto(base + "/vms");
  await fillLogin(page, "not the password");
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByText("密码错误").waitFor();
  await accessible();
  await page.getByRole("button", { name: "显示密码" }).click();
  assert.equal(await page.getByLabel("密码", { exact: true }).getAttribute("type"), "text");
  await page.getByRole("button", { name: "隐藏密码" }).click();
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();

  const pill = (name) =>
    page.getByRole("row").filter({ hasText: name }).locator(".pill");
  const open = (name) =>
    page.getByRole("button", { name: name + " · 虚拟机详情" }).click();
  const becomes = (name, text) =>
    pill(name).filter({ hasText: text }).waitFor({ timeout: 15000 });

  const row = (name) => page.getByRole("row").filter({ hasText: name });
  // Each row offers one everyday action; the risky ones stay out of the list.
  await row("Windows Studio").getByRole("button", { name: "开机" }).waitFor();
  assert.equal(await page.getByRole("button", { name: "强制关机" }).count(), 0);
  await row("Windows Studio").getByRole("button", { name: "开机" }).click();
  await row("Windows Studio").getByText("正在开机").waitFor();
  await becomes("Windows Studio", "运行中");

  await open("Atlas Linux");
  await row("Atlas Linux").getByText("受保护").first().waitFor();
  const risk = page.locator(".vm-power.risk");
  await risk.getByText("高风险操作").waitFor();
  for (const name of ["重启", "暂停", "挂起", "强制关机"])
    await risk.getByRole("button", { name }).waitFor();
  assert.equal(await risk.getByRole("button", { name: "正常关机" }).count(), 0);
  const dialog = page.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: "确认执行" });
  await dialog.waitFor({ state: "hidden" });
  await row("Atlas Linux").getByRole("button", { name: "正常关机" }).click();
  await dialog.getByText("受保护的虚拟机").waitFor();
  assert(await confirm.isDisabled());
  await dialog.getByRole("button", { name: "取消" }).click();
  await dialog.waitFor({ state: "hidden" });
  assert.equal((await pill("Atlas Linux").innerText()).trim(), "运行中");

  await row("Atlas Linux").getByRole("button", { name: "正常关机" }).click();
  await dialog.getByRole("textbox").fill("Atlas Linux");
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.setViewportSize({ width: 320, height: 800 });
    await accessible();
  }
  await page.setViewportSize({ width: 1024, height: 800 });
  await confirm.click();
  await becomes("Atlas Linux", "已关机");

  // Without VMware Tools a shutdown is refused, and the page offers what works instead.
  const refuse = (route) => route.fulfill({ status: 409, json: { error: "noTools" } });
  await page.route("**/power", refuse);
  await row("Windows Studio").getByRole("button", { name: "正常关机" }).click();
  await confirm.click();
  await dialog.getByText("没法让系统正常关机").waitFor();
  await dialog.getByRole("link", { name: "打开控制台" }).waitFor();
  await dialog.getByRole("button", { name: "安装 VMware Tools" }).waitFor();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.setViewportSize({ width: 320, height: 800 });
    await accessible();
    if (process.env.SHOTS) await page.screenshot({ path: process.env.SHOTS + "/notools-" + theme + ".png" });
  }
  await page.setViewportSize({ width: 1024, height: 800 });
  if (process.env.SHOTS) await page.screenshot({ path: process.env.SHOTS + "/notools-wide.png" });
  await page.unroute("**/power", refuse);
  await dialog.getByRole("button", { name: "强制关机" }).click();
  await dialog.getByText("相当于直接断电").waitFor();
  await confirm.click();
  await becomes("Windows Studio", "已关机");

  // A machine that waits for an answer nobody can give: release it, then end its process.
  await row("Windows Studio").getByRole("button", { name: "开机" }).click();
  await becomes("Windows Studio", "运行中");
  const id = await page.evaluate(async () => (await (await fetch("/api/v1/inventory")).json()).vms.find((v) => v.name === "Windows Studio").id);
  await page.route("**/prompt", (route) => route.fulfill({ json: { schemaVersion: 1, prompt: "msg.tools.toolsImage" } }));
  const asked = [];
  await page.route("**/release", (route) => {
    asked.push(route.request().postDataJSON().action);
    return route.fulfill({ status: 409, json: { error: "stillStuck" } });
  });
  await page.goto(base + "/vms/" + id);
  const stuck = page.getByRole("alert").filter({ hasText: "卡在关机或挂起途中" });
  await stuck.getByText("要不要提醒安装 VMware Tools").waitFor();
  assert.equal(await stuck.getByRole("button", { name: "结束虚拟机进程" }).count(), 0);
  if (process.env.SHOTS) await page.screenshot({ path: process.env.SHOTS + "/stuck.png" });
  await stuck.getByRole("button", { name: "释放" }).click();
  await confirm.click();
  await stuck.getByRole("button", { name: "结束虚拟机进程" }).click();
  await dialog.getByText("相当于拔电源").waitFor();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.setViewportSize({ width: 320, height: 800 });
    await accessible();
  }
  await page.setViewportSize({ width: 1024, height: 800 });
  await confirm.click();
  await page.getByText("结束虚拟机进程 · 提示还在").first().waitFor();
  assert.deepEqual(asked, ["release", "end"]);

  await page.locator(".user-menu summary").click();
  await page.getByRole("button", { name: "退出" }).click();
  await page.getByLabel("密码", { exact: true }).waitFor();
  console.log(
    "Login, protected confirmation, power changes, missing Tools, stuck power off, logout and axe checks passed",
  );
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
