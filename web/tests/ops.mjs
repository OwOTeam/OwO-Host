// Journal, list search, notes and the detail page against a private mock and panel.
// Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { pbkdf2Sync, randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";

const require = createRequire(import.meta.url);
const bin = (name) =>
  fileURLToPath(new URL("../../bin/" + name, import.meta.url)) +
  (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const salt = randomBytes(16);
const encode = (b) => b.toString("base64").replace(/=+$/, "");
const data = mkdtempSync(path.join(tmpdir(), "owohost-ops-"));
writeFileSync(
  path.join(data, "password"),
  `pbkdf2-sha256$1000$${encode(salt)}$${encode(pbkdf2Sync(password, salt, 1000, 32, "sha256"))}\n`,
);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8799"]),
  spawn(bin("owohost"), [
    ..."-source mock -endpoint http://127.0.0.1:8799 -port 8792 -listen 127.0.0.1".split(" "),
    "-data",
    data,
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

  await page.goto(base + "/vms");
  await page.getByLabel("管理员密码").fill("not the password");
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByText("密码错误").waitFor();
  await page.getByLabel("管理员密码").fill(password);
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
  await accessible("operations");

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

  console.log("Journal, search, filter, sort, notes, detail page and axe checks passed");
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  rmSync(data, { recursive: true, force: true });
}
