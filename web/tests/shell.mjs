// Shell checks: no theme flash, breadcrumb, sidebar theme, layout at narrow widths, device search.
// Needs a panel on :8780.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const brightness = (rgb) => {
  const [r, g, b] = rgb.match(/[\d.]+/g).map(Number);
  return (r + g + b) / 3;
};
const box = (page, selector) =>
  page.locator(selector).first().evaluate((el) => el.getBoundingClientRect().toJSON());
try {
  // The saved theme must apply from index.html alone, before any script bundle runs.
  const session = await signedIn(browser);
  const early = await session.newPage({ locale: "zh-CN", colorScheme: "light" });
  await early.addInitScript(() => localStorage.setItem("owo-theme", "dark"));
  await early.route("**/assets/*.js", (route) => route.abort());
  await early.goto(base + "/vms");
  assert.equal(
    await early.evaluate(() => document.documentElement.dataset.theme),
    "dark",
  );
  assert(
    brightness(await early.evaluate(() => getComputedStyle(document.body).backgroundColor)) < 60,
    "dark background before React starts",
  );

  const page = await session.newPage({ locale: "zh-CN", colorScheme: "light" });
  // Breadcrumbs only on sub-pages; the sidebar already marks top-level pages.
  await page.goto(base + "/vms");
  await page.locator("main h1").waitFor();
  const crumbs = page.getByRole("navigation", { name: "当前位置" });
  assert.equal(await crumbs.count(), 0, "no breadcrumb on a top-level page");
  await page.getByRole("link", { name: "Atlas Linux" }).click();
  await crumbs.getByText("虚拟化").waitFor();
  assert.equal(await crumbs.locator("[aria-current=page]").innerText(), "虚拟机详情");

  // The user menu holds appearance; Escape closes it and returns focus to its button.
  const menu = page.locator(".user-menu");
  await menu.locator("summary").click();
  await page.getByLabel("外观").focus();
  await page.keyboard.press("Escape");
  assert.equal(await menu.evaluate((m) => m.open), false);
  assert.equal(await page.evaluate(() => document.activeElement.tagName), "SUMMARY");

  // The sidebar collapses to the icon rail and stays that way after a reload.
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole("button", { name: "收起侧栏" }).click();
  await page.reload();
  await page.getByRole("button", { name: "展开侧栏" }).waitFor();
  assert((await box(page, ".side")).width <= 60, "collapsed sidebar is a rail");
  await page.getByRole("button", { name: "展开侧栏" }).click();
  assert((await box(page, ".side")).width >= 200, "expanded sidebar is full width");
  await page.goto(base + "/vms");

  // The sidebar is flush with the window edge and the top bar, solid, and follows the theme.
  const edge = await box(page, ".side");
  assert.equal(edge.left, 0, "sidebar starts at the window edge");
  assert.equal(edge.top, (await box(page, ".top")).bottom, "sidebar starts right under the top bar");
  const sideColour = () => page.locator(".side").evaluate((el) => getComputedStyle(el).backgroundColor);
  assert(brightness(await sideColour()) > 230, "light sidebar in the light theme");
  await page.emulateMedia({ colorScheme: "dark" });
  assert(brightness(await sideColour()) < 60, "dark sidebar in the dark theme");
  await page.emulateMedia({ colorScheme: "light" });

  // Phone: the navigation sits right under the top bar and leaves the page title visible.
  await page.setViewportSize({ width: 375, height: 812 });
  const top = await box(page, ".top");
  const nav = await box(page, ".side");
  const title = await box(page, "main h1");
  assert(nav.top >= top.bottom && nav.top - top.bottom <= 16, `navigation under the top bar: ${top.bottom} → ${nav.top}`);
  assert(title.top >= nav.bottom, `title below the navigation: ${nav.bottom} → ${title.top}`);

  // Icon rail: the page name appears beside the icon on keyboard focus.
  await page.setViewportSize({ width: 800, height: 900 });
  const link = page.getByRole("navigation", { name: "页面导航" }).getByRole("link", { name: "设备" });
  const label = link.locator("span");
  const opacity = (value) =>
    label.evaluate(
      (el, want) =>
        new Promise((done) => {
          const check = () => (getComputedStyle(el).opacity === want ? done() : requestAnimationFrame(check));
          check();
        }),
      value,
    );
  await opacity("0");
  await link.focus();
  await opacity("1");

  // Overview at 1100px: the four metric cards keep a readable width.
  await page.setViewportSize({ width: 1100, height: 900 });
  await page.goto(base + "/");
  await page.locator(".meters > div").nth(3).waitFor();
  for (const meter of await page.locator(".meters > div").all()) {
    const width = await meter.evaluate((el) => el.getBoundingClientRect().width);
    assert(width >= 240, "metric card width " + width);
  }
  await page.setViewportSize({ width: 1280, height: 900 });

  await page.goto(base + "/devices");
  await page.getByRole("tab", { name: /^PCI/ }).click();
  const pci = page.getByRole("tabpanel", { name: /PCI/ });
  await pci.locator("li").first().waitFor();
  const total = await pci.locator("li").count();
  await page.getByLabel("搜索设备").fill("zzz-no-such-device");
  await pci.getByText("没有匹配的设备").waitFor();
  assert.equal(await pci.locator("li").count(), 0);
  await page.getByLabel("搜索设备").fill("");
  assert.equal(await pci.locator("li").count(), total);
  console.log("Theme before paint, breadcrumb, sidebar theme, narrow layouts and device search passed");
} finally {
  await browser.close();
}
