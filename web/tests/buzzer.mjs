// Buzzer card on the settings page, with its API stood in by the page's routes, so this machine
// stays quiet. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  let settings = { enabled: false, level: "critical", pattern: "triple" };
  const tests = [];
  let elevated = false;
  await page.route(/\/api\/v1\/(buzzer|elevate)/, async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (url.pathname === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (url.pathname === "/api/v1/buzzer" && req.method() === "GET") {
      return ok({ schemaVersion: 1, present: true, error: "", settings, presets: { triple: [{ hz: 1000, ms: 150 }], long: [{ hz: 880, ms: 1500 }], rising: [{ hz: 523, ms: 180 }], sos: [{ hz: 900, ms: 120 }] } });
    }
    if (!elevated) return ok({ error: "elevationRequired" }, 403);
    if (url.pathname === "/api/v1/buzzer/test") {
      tests.push(JSON.parse(req.postData()).notes);
      return ok({ result: "ok" });
    }
    settings = JSON.parse(req.postData());
    return ok(settings);
  });
  await page.goto(base + "/settings");
  const card = page.locator("main .bz-card");
  await card.getByRole("heading", { name: "蜂鸣器告警" }).waitFor();

  await card.getByLabel("有新告警时响铃").check();
  await card.getByLabel("旋律").selectOption("custom");
  const notes = card.getByLabel("自定义旋律");
  await notes.fill("880:200 nope");
  assert(await card.getByRole("button", { name: "试听" }).isDisabled(), "a bad pattern cannot be played");
  await notes.fill("880:200 0:100 440:400");
  await card.getByRole("button", { name: "试听" }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("已播放。").waitFor();
  assert.deepEqual(tests, [[{ hz: 880, ms: 200 }, { hz: 0, ms: 100 }, { hz: 440, ms: 400 }]]);
  await card.getByRole("button", { name: "保存蜂鸣器设置" }).click();
  await page.getByText("蜂鸣器设置已保存。").waitFor();
  assert.equal(settings.enabled, true);
  assert.equal(settings.pattern, "custom");
  assert.equal(settings.notes.length, 3);

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document.querySelector(".bz-card"), { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  console.log("Buzzer: custom pattern check, password, test, save, widths and axe passed");
} finally {
  await browser.close();
}
