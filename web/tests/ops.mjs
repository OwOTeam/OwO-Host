// Journal, list search, notes and the detail page against a private mock and panel.
// Needs bin/owohost and bin/mock-vmrest.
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
const data = mkdtempSync(path.join(tmpdir(), "owohost-ops-"));
const helper = await signInHelper(data, password);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8799"]),
  spawn(bin("owohost"), [
    ..."-source mock -endpoint http://127.0.0.1:8799 -port 8792 -listen 127.0.0.1".split(" "),
    "-data",
    data,
    "-admin-socket",
    helper.socket,
    "-protect",
    "Atlas Linux",
  ]),
];
const base = "http://127.0.0.1:8792";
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
  const page = await browser.newPage({ locale: "zh-CN" });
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
      await loadAxe(page);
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

  await page.goto(base + "/vms");
  await fillLogin(page, "not the password");
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByText("密码错误").waitFor();
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByRole("button", { name: "Atlas Linux · 虚拟机详情" }).waitFor();

  // Search, filter and sort.
  const rows = page.locator("tbody tr.row");
  const names = async () => (await rows.locator("th .vm-name").allInnerTexts()).map((s) => s.trim());
  assert.equal(await rows.count(), 3);
  await page.getByLabel("搜索虚拟机").fill("WINDOWS");
  assert.deepEqual(await names(), ["Windows Studio"]);
  await page.getByText("显示 1 / 3 台").waitFor();
  await page.getByLabel("搜索虚拟机").fill("zzz");
  await page.getByText("没有匹配的虚拟机").waitFor();
  await page.getByLabel("搜索虚拟机").fill("");
  await page.getByRole("button", { name: "已关机" }).click();
  assert.deepEqual(await names(), ["Windows Studio"]);
  await page.getByRole("button", { name: "挂起 / 暂停" }).click();
  assert.deepEqual(await names(), ["Debian Lab"]);
  await page.getByRole("button", { name: "全部" }).click();
  await page.getByLabel("排序").selectOption("memory");
  assert.deepEqual(await names(), ["Windows Studio", "Atlas Linux", "Debian Lab"]);
  await page.getByLabel("排序").selectOption("state");
  assert.deepEqual(await names(), ["Atlas Linux", "Debian Lab", "Windows Studio"]);

  // A refused shutdown of the protected VM must show up in the journal.
  const refused = await page.evaluate(async () => {
    const response = await fetch("/api/v1/vms/vm-01/power", {
      method: "POST",
      body: JSON.stringify({ action: "shutdown", confirm: "guess" }),
    });
    return response.status;
  });
  assert.equal(refused, 400);

  await page.getByRole("link", { name: "操作记录" }).click();
  const table = page.locator("table.ops");
  await table.getByText("名称不一致，已拦截").waitFor();
  await table.getByText("密码错误").waitFor();
  assert.equal(await table.getByText("登录", { exact: true }).count() >= 2, true);
  assert(!(await table.innerText()).includes(password), "the journal must not show the password");
  // Who did it: the account, as the server journals it.
  assert.equal(await table.locator("tr", { hasText: "名称不一致，已拦截" }).first().locator("[data-label='用户']").innerText(), "admin");
  await accessible("operations");

  // Every kind has words, also for what the schedule, a paired panel and the panel itself did.
  const entries = [
    { kind: "schedule", action: "delete", detail: "夜间", user: "admin", client: "127.0.0.1", result: "ok" },
    { kind: "power", vm: "build", action: "shutdown", user: "schedule", client: "", result: "busy" },
    { kind: "peer", vm: "debian", action: "pairRequest", user: "peer", client: "192.0.2.1", result: "wrongCode" },
    { kind: "settings", vm: "thresholds", action: "thresholds", user: "admin", client: "127.0.0.1", result: "ok" },
    { kind: "login", action: "confirm", user: "admin", client: "127.0.0.1", result: "ok" },
    { kind: "admin", action: "backupDelete", user: "admin", client: "127.0.0.1", result: "kept" },
    { kind: "device", vm: "USB Disk", action: "usbAdded", client: "", result: "ok" },
  ].map((e, i) => ({ at: `2026-12-18T00:18:0${i}Z`, ...e }));
  await page.route("**/api/v1/operations", (route) => route.fulfill({ json: { schemaVersion: 1, entries } }));
  await page.reload();
  await table.getByText("删除计划任务 · 夜间").waitFor();
  const lines = await table.locator("tbody tr").evaluateAll((list) => list.map((tr) => [...tr.cells].slice(1).map((c) => c.innerText.trim()).join(" | ")));
  assert.deepEqual(lines, [
    "计划任务 | 删除计划任务 · 夜间 | 成功 | admin | 127.0.0.1",
    "build | 正常关机 | 这台虚拟机正在执行其他操作 | 计划任务 | 面板",
    "debian | 收到配对请求 | 配对码不对或已过期。请在对方面板重新生成。 | 配对的面板 | 192.0.2.1",
    "性能指标告警阈值 | 修改设置 | 成功 | admin | 127.0.0.1",
    "登录 | 输入密码确认 | 成功 | admin | 127.0.0.1",
    "主机访问 | 删除备份 | 这个备份要保留，不能删除。 | admin | 127.0.0.1",
    "USB Disk | USB 接入 | 成功 | — | 主机",
  ]);
  await page.unroute("**/api/v1/operations");

  // Detail page, note and per-VM records.
  await page.goto(base + "/vms/vm-01");
  await page.getByRole("heading", { level: 1, name: "Atlas Linux" }).waitFor();
  const crumbs = page.getByRole("navigation", { name: "当前位置" });
  await crumbs.getByRole("link", { name: "虚拟机" }).waitFor();
  assert.equal(await crumbs.locator("[aria-current=page]").innerText(), "虚拟机详情");
  await page.getByText("受保护").first().waitFor();
  await page.getByRole("button", { name: "正常关机" }).waitFor();
  await page.getByText("高风险操作").waitFor();
  await page.locator(".vm-ops-table, table.ops").getByText("名称不一致，已拦截").waitFor();
  assert.equal(await page.locator("table.ops").getByText("密码错误").count(), 0);

  const note = page.getByLabel(/最多 200 字/);
  const save = page.getByRole("button", { name: "保存备注" });
  assert(await save.isDisabled());
  await note.fill("  生产环境，勿随意关机  ");
  await save.click();
  await page.getByText("已保存").waitFor();
  await page.reload();
  assert.equal(await page.getByLabel(/最多 200 字/).inputValue(), "生产环境，勿随意关机");
  assert.equal(await page.getByLabel(/最多 200 字/).getAttribute("maxlength"), "200");
  await accessible("detail");

  await page.goto(base + "/vms");
  await page.getByText("生产环境，勿随意关机").waitFor();
  await page.getByLabel("搜索虚拟机").fill("勿随意");
  assert.deepEqual(await names(), ["Atlas Linux"]);
  await page.getByRole("link", { name: "Atlas Linux" }).click();
  await page.getByRole("heading", { level: 1, name: "Atlas Linux" }).waitFor();

  await page.goto(base + "/vms/no-such-vm");
  await page.getByText("没有找到这台虚拟机").waitFor();
  await page.getByRole("link", { name: /返回虚拟机清单/ }).waitFor();
  await accessible("missing");

  // An account that may operate machines sorts them into categories, and is not offered what needs
  // the right to manage them.
  await page.evaluate(async (password) => {
    const send = (path, method, body) => fetch("/api/v1/" + path, { method, body: JSON.stringify(body) });
    await send("elevate", "POST", { password });
    const saved = await send("access", "PUT", { groups: [{ name: "ops", permissions: { monitor: "view", vms: "operate", access: "none", system: "none" }, users: ["viewer"], systemGroups: [] }] });
    if (!saved.ok) throw Error(await saved.text());
  }, password);
  const manager = page.getByRole("link", { name: "新建虚拟机" });
  await page.goto(base + "/vms");
  await manager.waitFor();
  const viewer = await (await browser.newContext({ locale: "zh-CN" })).newPage();
  await viewer.goto(base + "/vms");
  await fillLogin(viewer, password, "viewer");
  await viewer.getByRole("button", { name: "登录" }).click();
  await viewer.locator(".user-menu summary", { hasText: "viewer" }).waitFor();
  await viewer.evaluate(() => fetch("/api/v1/guide", { method: "PUT", body: JSON.stringify({ tier: "full", done: true, lookSeen: true }) }));
  await viewer.reload();
  await viewer.getByRole("button", { name: "新建分类" }).click();
  await viewer.getByRole("dialog").getByRole("textbox").fill("实验");
  await viewer.getByRole("dialog").getByRole("button", { name: "新建" }).click();
  await viewer.getByText("实验", { exact: true }).first().waitFor();
  for (const name of ["新建虚拟机", "登记已有虚拟机"]) assert.equal(await viewer.getByText(name, { exact: true }).count(), 0, name);
  await viewer.locator(".vm-more").first().click();
  const items = await viewer.getByRole("menuitem").allInnerTexts();
  assert(items.includes("控制台") && !items.some((i) => ["快照", "克隆", "修改配置"].includes(i)), String(items));
  await viewer.goto(base + "/vms/vm-01");
  await viewer.getByRole("button", { name: "正常关机" }).waitFor();
  assert.equal(await viewer.locator("#snapshots").count(), 0);
  await viewer.goto(base + "/images");
  await viewer.getByRole("heading", { level: 1, name: "系统镜像" }).waitFor();
  assert.equal(await viewer.locator(".dropzone").count(), 0);
  for (const to of ["/vms/new", "/vms/vm-01/edit"]) {
    await viewer.goto(base + to);
    await viewer.getByText("你的账户没有这个页面的权限").waitFor();
  }

  console.log("Journal, search, filter, sort, notes, detail page, words for every kind, rights and axe checks passed");
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
