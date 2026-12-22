// Cockpit card on the settings page, with the panel's check and the helper stood in by the page's
// routes: missing (command, install with the password, then found) and found. Nothing is installed.
// Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  let url = "";
  let elevated = false;
  const installs = [];
  await page.route(/\/api\/v1\/(cockpit|admin|elevate)/, (route) => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (path === "/api/v1/cockpit") return ok({ schemaVersion: 1, url });
    if (path === "/api/v1/admin") return ok({ schemaVersion: 1, supported: true, running: true, features: ["cockpit"] });
    if (path === "/api/v1/admin/cockpit/install") {
      if (!elevated) return ok({ error: "elevationRequired" }, 403);
      installs.push(1);
      url = "https://192.168.0.15:9090/";
      return ok({ result: "ok" });
    }
    return route.continue();
  });
  await page.goto(base + "/settings");
  const card = page.locator("main .ck-card");
  await card.getByText("没有检测到 Cockpit").waitFor();
  await card.getByText("sudo apt install --no-install-recommends cockpit cockpit-packagekit cockpit-storaged").waitFor();

  await card.getByRole("button", { name: "在后台安装" }).click();
  const confirm = page.getByRole("dialog", { name: "安装 Cockpit？" });
  await confirm.getByText("NetworkManager", { exact: false }).waitFor();
  await confirm.getByRole("button", { name: "在后台安装" }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("Cockpit 已安装并启动。").waitFor();
  await card.getByRole("link", { name: "打开 Cockpit" }).waitFor({ timeout: 15000 });
  assert.equal(installs.length, 1);
  assert.equal(await card.getByRole("link", { name: "打开 Cockpit" }).getAttribute("href"), "https://192.168.0.15:9090/");

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document.querySelector(".ck-card"), { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  console.log("Cockpit: missing with command, confirm, password, install, then found and linked; widths and axe passed");
} finally {
  await browser.close();
}
