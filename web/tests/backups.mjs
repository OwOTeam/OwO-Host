// Backups page with the helper and the delete stood in by the page's routes, so nothing on this
// machine is deleted. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const MiB = 2 ** 20;
  let backups = [
    { id: "deploy/owohost-20261218-2000", kind: "deploy", path: "/var/backups/owohost-20261218-2000", bytes: 30 * MiB, modified: "2026-12-18T19:00:00Z", kept: true },
    { id: "upload/c547269", kind: "upload", path: "/home/hanskijay/owohost-deploy/c547269", bytes: 30 * MiB, modified: "2026-12-18T18:59:00Z", kept: true },
    { id: "deploy/owohost-20261218-0205", kind: "deploy", path: "/var/backups/owohost-20261218-0205", bytes: 30 * MiB, modified: "2026-12-18T01:05:00Z", kept: false },
    { id: "migrate/20261216-010046", kind: "migrate", path: "/var/backups/owohost-migrate/20261216-010046", bytes: 773 * MiB, modified: "2026-12-16T00:00:46Z", kept: false },
  ];
  const tries = [];
  await page.route(/\/api\/v1\/(admin|backups)/, (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/v1/admin") return ok({ schemaVersion: 1, supported: true, running: true, features: ["backups"] });
    if (path === "/api/v1/admin/backups") return ok({ backups });
    if (path === "/api/v1/backups/delete") {
      const body = JSON.parse(req.postData());
      tries.push(body);
      if (body.password !== devPassword) return ok({ error: "wrongPassword" }, 403);
      backups = backups.filter((b) => b.id !== body.id);
      return ok({ deleted: {} });
    }
    return route.continue();
  });
  await page.goto(base + "/backups");
  await page.getByRole("heading", { level: 1, name: "备份" }).waitFor();
  await page.getByRole("heading", { name: "共 4 项，863 MiB，可删除 803 MiB" }).waitFor();
  const row = (text) => page.locator("main tr", { hasText: text });
  assert.equal(await row("owohost-20261218-2000").getByRole("button").count(), 0, "the rollback backup cannot be deleted");
  await row("owohost-20261218-2000").getByText("保留").waitFor();

  // A wrong password keeps the dialog open and deletes nothing.
  await row("owohost-migrate").getByRole("button", { name: "删除" }).click();
  const dialog = page.getByRole("dialog", { name: "删除这个备份？" });
  await dialog.getByText("773 MiB").waitFor();
  await dialog.getByRole("textbox", { name: "密码", exact: true }).fill("guess");
  await dialog.getByRole("button", { name: "删除" }).click();
  await dialog.getByRole("alert").filter({ hasText: /\S/ }).waitFor(); // says why
  assert.equal(await dialog.getByRole("textbox", { name: "密码", exact: true }).inputValue(), "", "the wrong password is cleared");
  await dialog.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await dialog.getByRole("button", { name: "删除" }).click();
  await page.getByText("已删除 /var/backups/owohost-migrate/20261216-010046，释放 773 MiB。").waitFor();
  await page.getByRole("heading", { name: "共 3 项，90 MiB，可删除 30 MiB" }).waitFor();

  // The next delete asks again: the password is not remembered.
  await row("owohost-20261218-0205").getByRole("button", { name: "删除" }).click();
  assert.equal(await page.getByRole("dialog").getByRole("textbox", { name: "密码", exact: true }).inputValue(), "");
  await page.getByRole("dialog").getByRole("button", { name: "取消" }).click();
  assert.deepEqual(tries.map((t) => t.id), ["migrate/20261216-010046", "migrate/20261216-010046"]);

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  console.log("Backups: total, kept rows, wrong password, delete, asks again, widths and axe passed");
} finally {
  await browser.close();
}
