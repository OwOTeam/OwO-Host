// Login and power operations against a private mock and panel. Needs bin/owovm and bin/mock-vmrest.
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
const data = mkdtempSync(path.join(tmpdir(), "owovm-test-"));
writeFileSync(
  path.join(data, "password"),
  `pbkdf2-sha256$1000$${encode(salt)}$${encode(pbkdf2Sync(password, salt, 1000, 32, "sha256"))}\n`,
);

const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8798"]),
  spawn(bin("owovm"), [
    ..."-source mock -endpoint http://127.0.0.1:8798 -port 8791".split(" "),
    "-data",
    data,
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

  const page = await browser.newPage();
  const accessible = async () => {
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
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
  await page.getByLabel("管理员密码").fill("not the password");
  await page.getByRole("button", { name: "登录" }).click();
  await page.getByText("密码错误").waitFor();
  await accessible();
  await page.getByLabel("管理员密码").fill(password);
  await page.getByRole("button", { name: "登录" }).click();

  const pill = (name) =>
    page.getByRole("row").filter({ hasText: name }).locator(".pill");
  const open = (name) =>
    page.getByRole("button", { name: name + " · 虚拟机网络" }).click();
  const becomes = (name, text) =>
    pill(name).filter({ hasText: text }).waitFor({ timeout: 15000 });

  await open("Windows Studio");
  await page.getByRole("button", { name: "开机" }).click();
  await becomes("Windows Studio", "运行中");

  await open("Atlas Linux");
  const dialog = page.getByRole("dialog");
  const confirm = dialog.getByRole("button", { name: "确认执行" });
  await page.getByRole("button", { name: "正常关机" }).click();
  assert(await confirm.isDisabled());
  await dialog.getByRole("button", { name: "取消" }).click();
  await dialog.waitFor({ state: "hidden" });
  assert.equal((await pill("Atlas Linux").innerText()).trim(), "运行中");

  await page.getByRole("button", { name: "正常关机" }).click();
  await dialog.getByRole("textbox").fill("Atlas Linux");
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    await page.setViewportSize({ width: 320, height: 800 });
    await accessible();
  }
  await page.setViewportSize({ width: 1024, height: 800 });
  await confirm.click();
  await becomes("Atlas Linux", "已关机");

  await page.getByRole("button", { name: "退出" }).click();
  await page.getByLabel("管理员密码").waitFor();
  console.log(
    "Login, protected confirmation, power changes, logout and axe checks passed",
  );
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  rmSync(data, { recursive: true, force: true });
}
