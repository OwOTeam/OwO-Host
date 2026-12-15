// Update page and header chip with the update API faked. Needs a panel on :8780.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";

const require = createRequire(import.meta.url);
const base = process.env.OWOHOST_TEST_URL ?? "http://127.0.0.1:8780";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const idle = {
  schemaVersion: 1,
  current: "v1.0.0",
  enabled: true,
  checkedAt: new Date().toISOString(),
  latest: null,
  available: false,
  installing: false,
};
const newer = {
  ...idle,
  latest: {
    tag: "v1.1.0",
    name: "OwO! Host v1.1.0",
    notes: [
      "### 新增",
      "",
      "- **告警**：支持 `webhook`，详见 [文档](https://example.com/docs)",
      "- 这个 [链接](javascript:alert(1)) 不能点",
      "- 很长的地址 https://example.com/" + "a".repeat(120),
      "",
      "### 变更",
      "",
      "1. 第一步",
      "2. 第二步",
      "",
      "| 项目 | 状态 |",
      "|:--|--:|",
      "| 告警 | `ok` |",
      "",
      "```sh",
      "sudo owohostctl autoapply on",
      "```",
      "",
      "<script>window.__xss = 1</script>",
      '<img src=x onerror="window.__xss = 2">',
    ].join("\n"),
    url: "https://github.com/OwOTeam/OwO-Host/releases/tag/v1.1.0",
    publishedAt: "2026-12-20T08:00:00Z",
  },
  available: true,
};
try {
  const page = await browser.newPage();
  let status = idle;
  let statusCode = 200;
  const posts = [];
  let install = { status: 200, json: { result: "installed", restartIn: 3 } };
  let check = { result: "checked" };
  const restarts = [];
  await page.route("**/api/v1/update/restart", (route) => {
    restarts.push("restart");
    return route.fulfill({ json: { result: "restarting" } });
  });
  await page.route("**/api/v1/update", (route) => route.fulfill({ status: statusCode, json: statusCode === 200 ? status : { error: "loginRequired" } }));
  await page.route("**/api/v1/update/check", (route) => {
    posts.push("check");
    return route.fulfill({ json: { ...status, check } });
  });
  await page.route("**/api/v1/update/install", (route) => {
    posts.push(route.request().postData());
    return route.fulfill(install);
  });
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

  // Up to date: no chip, and the page says so.
  await page.goto(base + "/update");
  await page.getByText("已是最新版本").waitFor();
  assert.equal(await page.locator(".update-chip:not(.alert-chip)").count(), 0);
  await accessible("up to date");

  // A newer release shows a chip on every page and the notes as plain text.
  status = newer;
  await page.goto(base + "/vms");
  const chip = page.getByRole("link", { name: "新版本 v1.1.0" });
  await chip.waitFor();
  await chip.click();
  await page.getByText("有新版本 v1.1.0").first().waitFor();
  // The notes are Markdown: formatted, with every link checked and nothing run as HTML.
  const notes = page.locator(".release .markdown");
  await notes.locator("h5").first().waitFor();
  assert.equal(await notes.locator("h5").first().innerText(), "新增");
  assert.equal(await notes.locator("h5").count(), 2);
  assert.equal(await notes.locator("ul li").count(), 3);
  assert.equal(await notes.locator("ul li strong").innerText(), "告警");
  assert.equal(await notes.locator("ul li code").first().innerText(), "webhook");
  const docs = notes.getByRole("link", { name: "文档" });
  assert.equal(await docs.getAttribute("href"), "https://example.com/docs");
  assert.equal(await docs.getAttribute("rel"), "noopener noreferrer");
  assert.equal(await docs.getAttribute("target"), "_blank");
  assert.equal(await notes.locator('a[href^="javascript"]').count(), 0, "an unsafe link is not a link");
  assert.equal(await notes.getByText("这个 链接 不能点").count(), 1, "its label stays");
  assert.equal(await notes.locator("ol li").count(), 2);
  assert.equal(await notes.locator("table th").first().innerText(), "项目");
  assert.equal(await notes.locator("table td code").innerText(), "ok");
  assert.equal(await notes.locator("pre code").innerText(), "sudo owohostctl autoapply on");
  assert.equal(await notes.locator("script, img, iframe, style").count(), 0, "no markup from the notes becomes an element");
  assert((await notes.innerText()).includes("<script>window.__xss = 1</script>"), "raw HTML shows as the text it is");
  assert((await notes.locator("li", { hasText: "很长的地址" }).locator("a").getAttribute("href")).startsWith("https://example.com/aaaa"));
  assert.equal(await page.evaluate(() => window.__xss), undefined, "notes must not run as HTML");
  assert.equal(await page.getByRole("link", { name: "在 GitHub 查看发布页" }).getAttribute("rel"), "noopener noreferrer");
  await accessible("available");

  // Cancelling sends nothing; confirming sends exactly the version that was shown.
  await page.getByRole("button", { name: "下载并更新" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("更新到 v1.1.0").waitFor();
  await dialog.getByRole("button", { name: "取消" }).click();
  await dialog.waitFor({ state: "hidden" });
  assert.deepEqual(posts, []);

  // Refusals leave a clear reason and the button usable.
  install = { status: 400, json: { error: "badSignature" } };
  await page.getByRole("button", { name: "下载并更新" }).click();
  await dialog.getByRole("button", { name: "下载并更新" }).click();
  await page.locator(".toasts").getByText("签名不符，已拒绝安装，没有改动任何文件。").waitFor();
  assert.deepEqual(posts, ['{"version":"v1.1.0"}']);
  install = { status: 409, json: { error: "stale" } };
  await page.getByRole("button", { name: "下载并更新" }).click();
  await dialog.getByRole("button", { name: "下载并更新" }).click();
  await page.locator(".toasts").getByText("最新版本已变化").waitFor();

  // A read-only program file leaves a verified download and the command to finish it.
  install = { status: 200, json: { result: "staged" } };
  const pendingApply = { ...newer, staged: "v1.1.0", applyCommand: "sudo /usr/local/bin/owohost apply-update -data /var/lib/owohost" };
  status = pendingApply;
  await page.getByRole("button", { name: "下载并更新" }).click();
  await dialog.getByRole("button", { name: "下载并更新" }).click();
  await page.getByText("sudo /usr/local/bin/owohost apply-update -data /var/lib/owohost").waitFor();
  await page.getByText("sudo systemctl restart owohost").waitFor();
  await accessible("staged");

  // On a system service a root-owned helper finishes the job without a password: the page says
  // so, then reloads when the panel is back, or shows why the helper refused.
  status = newer;
  statusCode = 200;
  await page.goto(base + "/update");
  install = { status: 200, json: { result: "applying" } };
  await page.getByRole("button", { name: "下载并更新" }).click();
  await dialog.getByRole("button", { name: "下载并更新" }).click();
  const restartDialog = page.getByRole("alertdialog");
  await restartDialog.getByText("系统服务正在安装").waitFor();
  status = { ...newer, autoApply: true, result: { tag: "v1.1.0", ok: false, error: "badSignature", at: new Date().toISOString() } };
  await page.locator(".toasts").getByText("系统服务没能安装：签名不符，已拒绝安装，没有改动任何文件。").waitFor({ timeout: 8000 });
  assert.equal(await page.getByRole("button", { name: "下载并更新" }).isEnabled(), true, "after a refusal you can try again");
  status = newer;
  await page.getByRole("button", { name: "下载并更新" }).click();
  await dialog.getByRole("button", { name: "下载并更新" }).click();
  await restartDialog.getByText("系统服务正在安装").waitFor();
  statusCode = 401;
  await restartDialog.getByText("已更新到 v1.1.0。请重新登录。").waitFor({ timeout: 8000 });
  const back = page.waitForEvent("load", { timeout: 8000 });
  await restartDialog.getByRole("button", { name: "去登录" }).click();
  await back;
  statusCode = 200;
  status = { ...idle, current: "v1.1.0" };

  // After an in-place update the new program has no sessions, so it answers 401 until you sign in
  // again. That means it is back: the page must reload instead of waiting for a version it can
  // no longer read.
  // Before the panel goes away it says so, counts down and can go ahead sooner; Escape does not
  // hide the warning. Once back, it says you must sign in again and then goes there by itself.
  for (const comesBackAs of ["401", "version"]) {
    status = newer;
    statusCode = 200;
    await page.goto(base + "/update");
    install = { status: 200, json: { result: "installed", restartIn: 3 } };
    restarts.length = 0;
    await page.getByRole("button", { name: "下载并更新" }).click();
    await dialog.getByRole("button", { name: "下载并更新" }).click();
    await restartDialog.getByText(/面板将在 \d 秒后重启。重启后需要重新登录/).waitFor();
    await page.keyboard.press("Escape");
    assert(await restartDialog.isVisible(), "Escape must not hide the restart warning");
    if (comesBackAs === "401") {
      await restartDialog.getByRole("button", { name: "立即重启" }).click();
      await restartDialog.getByText("面板正在重启").waitFor();
      assert.deepEqual(restarts, ["restart"]);
      statusCode = 401;
    } else {
      await restartDialog.getByText("面板正在重启").waitFor({ timeout: 6000 });
      assert.deepEqual(restarts, [], "the countdown restarts on the server; the page sends nothing");
      status = { ...idle, current: "v1.1.0" };
    }
    await restartDialog.getByText("已更新到 v1.1.0。请重新登录。").waitFor({ timeout: 8000 });
    const reloaded = page.waitForEvent("load", { timeout: 8000 });
    await reloaded;
    statusCode = 200;
    status = { ...idle, current: "v1.1.0" };
    await page.goto(base + "/update");
    await page.getByText("已是最新版本").first().waitFor();
  }

  // Reasons why installing is not offered.
  for (const [blocked, text] of [
    ["noKey", "没有内置发布签名公钥"],
    ["noSignature", "没有签名文件"],
    ["noPassword", "没有设置面板密码"],
    ["dev", "开发版没有版本号"],
  ]) {
    status = { ...newer, blocked };
    await page.goto(base + "/update");
    await page.getByText(text).waitFor();
    assert.equal(await page.getByRole("button", { name: "下载并更新" }).count(), 0, blocked);
  }

  // Manual check, failures from GitHub and the switched-off state.
  status = { ...idle, error: "rateLimited" };
  await page.goto(base + "/update");
  await page.getByText("GitHub 暂时限制了请求").waitFor();
  // The button shows that it is working, then what it did, and keeps focus throughout.
  status = { ...idle, current: "v1.0.0" };
  const checkButton = page.getByRole("button", { name: "立即检查" });
  await checkButton.focus();
  await checkButton.press("Enter");
  await page.getByRole("button", { name: "正在检查……" }).waitFor();
  await page.locator(".toasts").getByText(/检查完成（\d\d:\d\d:\d\d）/).waitFor();
  await page.getByText("已是最新版本").waitFor();
  assert(posts.includes("check"));
  assert.equal(await page.evaluate(() => document.activeElement?.closest(".update-check") !== null), true, "focus stays on the button");
  // Clicking again within 15 seconds says how long to wait and counts down.
  check = { result: "throttled", retryIn: 4 };
  await checkButton.click();
  await page.locator(".toasts").getByText("刚检查过。为避免频繁请求 GitHub，4 秒后可以再查。").waitFor();
  const waiting = page.getByRole("button", { name: /秒后可再查/ });
  await waiting.waitFor();
  assert.equal(await waiting.getAttribute("aria-disabled"), "true");
  const before = posts.length;
  // Playwright waits for an aria-disabled button to become usable; force the click to test the guard.
  await waiting.click({ force: true });
  await page.waitForTimeout(300);
  assert.equal(posts.length, before, "a waiting button sends nothing");
  await page.getByRole("button", { name: "立即检查" }).waitFor({ timeout: 6000 });
  // A failed check says why next to the button.
  check = { result: "offline" };
  await page.locator(".toasts").getByRole("button", { name: "关闭通知" }).first().click();
  await page.getByRole("button", { name: "立即检查" }).click();
  await page.locator(".toasts").getByText("检查失败：无法连接 GitHub").waitFor();
  check = { result: "checked" };
  await accessible("checked");
  status = { ...idle, enabled: false, checkedAt: null };
  await page.goto(base + "/update");
  await page.getByText("更新检测已关闭").first().waitFor();
  assert(await page.getByRole("button", { name: "立即检查" }).isDisabled());
  await accessible("disabled");

  // The sign-in page says once why you are signing in again.
  await page.evaluate(() => sessionStorage.setItem("owohost-updated", "v1.1.0"));
  await page.route("**/api/v1/session", (route) => route.fulfill({ json: { authRequired: true, authenticated: false } }));
  await page.goto(base + "/");
  await page.getByText("已更新到 v1.1.0，请重新登录。").waitFor();
  await page.reload();
  await page.getByRole("heading", { name: "登录" }).waitFor();
  assert.equal(await page.getByText("已更新到 v1.1.0，请重新登录。").count(), 0, "shown once");

  console.log("Update chip, notes as text, confirmation, refusals, staged command, check feedback, restart warning, blocked reasons and axe passed");
} finally {
  await browser.close();
}
