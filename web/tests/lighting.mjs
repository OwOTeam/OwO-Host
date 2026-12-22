// Lighting page (experimental) against the panel's mock OpenRGB. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  await page.goto(base + "/lighting");
  await page.getByRole("heading", { level: 1, name: "灯光" }).waitFor();
  const cards = page.locator("main .rgb-device");
  await cards.first().waitFor();
  assert.equal(await cards.count(), 3);
  assert.equal(await cards.nth(0).getByText("已实测").count(), 1);
  assert.equal(await cards.nth(2).getByText("未实测").count(), 1);
  assert.equal(await cards.nth(0).locator(".rgb-led").count(), 10);

  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width} (${theme})`);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  await page.setViewportSize({ width: 1280, height: 900 });

  // Turning a light off asks for the password once, then the preview goes dark and the choice is kept.
  await cards.nth(1).getByRole("button", { name: "关灯" }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("灯光已更新").waitFor();
  await cards.nth(1).getByText("开机时关灯").waitFor();
  const dark = await cards.nth(1).locator(".rgb-led").evaluateAll((leds) => leds.every((l) => getComputedStyle(l).backgroundColor === "rgb(0, 0, 0)"));
  assert(dark, "the preview shows the light off");

  // The cooler has an Off mode of its own; a colour on the other stick uses Static.
  await cards.nth(0).getByLabel("颜色").fill("#00ff80");
  await cards.nth(0).getByRole("button", { name: "应用颜色" }).click();
  await cards.nth(0).getByText("开机时设为 #00ff80").waitFor();
  await cards.nth(0).getByText("当前灯效：Static").waitFor();
  // Alert link: saved once, then shown on the page.
  const alertCard = page.locator("main .rgb-alert");
  await alertCard.getByLabel("开启告警联动").check();
  await alertCard.getByLabel("触发级别").selectOption("warning");
  await alertCard.getByRole("button", { name: "保存告警联动" }).click();
  await page.getByText("告警联动已保存。").waitFor();
  console.log("Lighting: devices, tested marks, preview, widths, axe, password, off and colour passed");
} finally {
  await browser.close();
}
