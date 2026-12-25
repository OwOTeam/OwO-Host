// The classic and the glass interface, the folding navigation and the solid fallback of the glass.
// Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const session = await signedIn(browser);
  const page = await session.newPage({ locale: "zh-CN", colorScheme: "light", viewport: { width: 1440, height: 900 } });
  const errors = [];
  page.on("pageerror", (error) => errors.push(error.message));
  const root = (key) => page.evaluate((name) => document.documentElement.dataset[name], key);
  const box = (selector) => page.locator(selector).first().evaluate((el) => el.getBoundingClientRect().toJSON());
  const menu = page.locator(".user-menu");
  const choose = async (label, value) => {
    if (!(await menu.evaluate((el) => el.open))) await menu.locator("summary").click();
    await menu.getByLabel(label).selectOption(value);
  };

  // Classic until chosen otherwise. The choice applies at once, keeps the page, and survives a reload.
  await page.goto(base + "/vms");
  await page.locator("main h1").waitFor();
  assert.equal(await root("interface"), "classic");
  assert.equal((await box(".side")).left, 0);
  await page.evaluate(() => (window.loaded = true));
  await choose("界面", "glass");
  assert.equal(await page.evaluate(() => window.loaded), true, "no reload");
  assert.equal((await box(".side")).left, 8, "the sidebar floats");
  await page.reload();
  await page.locator("main h1").waitFor();
  assert.equal(await root("interface"), "glass");
  await choose("界面", "classic");
  assert.equal((await box(".side")).left, 0, "and back");
  await choose("界面", "glass");
  await page.keyboard.press("Escape");

  // It applies from index.html alone, before the panel's own script.
  const early = await page.context().newPage();
  await early.route("**/assets/*.js", (route) => route.abort());
  await early.goto(base + "/vms");
  assert.equal(await early.evaluate(() => document.documentElement.dataset.interface), "glass");
  await early.close();

  // Glass: nothing lies under the bar at the top of a page, and the menu opens above everything.
  assert((await box("main h1")).top >= (await box(".top")).bottom);
  await menu.locator("summary").click();
  assert(await menu.locator(".menu").evaluate((el) => {
    const r = el.getBoundingClientRect();
    return el.contains(document.elementFromPoint(r.left + r.width / 2, r.bottom - 8));
  }), "the menu is on top");
  await page.keyboard.press("Escape");

  // The bar and the sidebar are both fixed, so neither leaves the other when the page bounces at its
  // end, and scrolling moves neither.
  const frame = () => page.evaluate(() => [".top", ".side"].map((s) => {
    const el = document.querySelector(s);
    return { fixed: getComputedStyle(el).position, top: el.getBoundingClientRect().top };
  }));
  const still = await frame();
  assert.deepEqual(still.map((f) => f.fixed), ["fixed", "fixed"]);
  await page.setViewportSize({ width: 1440, height: 400 });
  await page.evaluate(() => scrollTo(0, document.documentElement.scrollHeight));
  assert(await page.evaluate(() => scrollY > 0), "the page scrolls");
  assert.deepEqual(await frame(), still);
  await page.evaluate(() => scrollTo(0, 0));

  // The sidebar's scrollbar shows while the sidebar is used and fades afterwards.
  const thumb = (seen) => page.waitForFunction((want) => {
    const alpha = getComputedStyle(document.querySelector(".side")).getPropertyValue("--thumb");
    return want === !/^transparent$|, 0\)$|\/ 0\)$/.test(alpha.trim());
  }, seen, { timeout: 3000 });
  await page.mouse.move(800, 300);
  await thumb(false);
  await page.mouse.move(100, 200);
  await page.mouse.move(100, 220);
  await thumb(true);
  await thumb(false);
  await page.setViewportSize({ width: 1440, height: 900 });

  // Where blurring is too slow, or the system wants none, the glass is solid.
  const glass = () => page.evaluate(() => {
    const style = getComputedStyle(document.querySelector(".top"), "::before");
    return { blur: style.backdropFilter, colour: style.backgroundColor };
  });
  assert.match((await glass()).blur, /blur/);
  await page.evaluate(() => (document.documentElement.dataset.glass = "off"));
  assert.deepEqual(await glass(), { blur: "none", colour: "rgb(250, 250, 252)" });
  await page.evaluate(() => delete document.documentElement.dataset.glass);

  // The names beside the icon rail are whole and beside their icons, in the glass sidebar too.
  await page.getByRole("button", { name: "收起侧栏" }).click();
  const rail = page.locator("#side-nav a").first();
  await rail.hover();
  const name = await rail.evaluate(async (el) => {
    const label = el.querySelector("span");
    await Promise.all(label.getAnimations().map((a) => a.finished));
    label.style.pointerEvents = "auto";
    const r = label.getBoundingClientRect();
    return { beside: r.left >= el.getBoundingClientRect().right, whole: [r.left + 3, r.right - 3].every((x) => label.contains(document.elementFromPoint(x, r.top + r.height / 2))) };
  });
  assert.deepEqual(name, { beside: true, whole: true });

  // Pressing the rail's button does not move it: a click near its edge counts, in both interfaces.
  await page.setViewportSize({ width: 1440, height: 1300 });
  for (const look of ["classic", "glass"]) {
    await page.evaluate((l) => (document.documentElement.dataset.interface = l), look);
    const toggle = page.locator(".side-toggle");
    const at = await toggle.boundingBox();
    await page.mouse.move(at.x + at.width - 6, at.y + at.height - 5);
    await page.mouse.down();
    await page.waitForTimeout(250);
    const held = await toggle.boundingBox();
    assert.deepEqual([held.x, held.y], [at.x, at.y], `${look}: the button stays under the pointer`);
    await page.mouse.up();
    assert.equal(await toggle.getAttribute("aria-expanded"), "true", `${look}: the sidebar opens`);
    await toggle.click();
  }

  // In a low window the icons scroll and the button stays at the foot, with no icon behind it.
  await page.setViewportSize({ width: 1440, height: 600 });
  for (const look of ["classic", "glass"]) {
    await page.evaluate((l) => (document.documentElement.dataset.interface = l), look);
    const spots = await page.locator("#side-nav").evaluate((side) => {
      const toggle = side.querySelector(".side-toggle");
      return [0, 60, side.scrollHeight].map((to) => {
        side.scrollTop = to;
        const r = toggle.getBoundingClientRect();
        const middle = r.left + r.width / 2;
        return {
          scrolls: side.scrollHeight > side.clientHeight,
          top: Math.round(r.top),
          inside: r.bottom <= innerHeight,
          free: toggle.contains(document.elementFromPoint(middle, r.top + 4)) && !document.elementFromPoint(middle, r.bottom + 3)?.closest("#side-nav a"),
        };
      });
    });
    assert.deepEqual(spots.map(({ scrolls, inside, free }) => scrolls && inside && free), [true, true, true], `${look}: ${JSON.stringify(spots)}`);
    assert.equal(new Set(spots.map(({ top }) => top)).size, 1, `${look}: the button does not scroll away: ${JSON.stringify(spots)}`);
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/foot-${look}.png` });
  }
  await page.setViewportSize({ width: 1440, height: 900 });

  // Groups fold and stay folded; the open page stays in view, and the icon rail shows every page.
  await page.getByRole("button", { name: "展开侧栏" }).click();
  const links = page.locator("#side-nav a");
  const all = await links.count();
  // The VM pages appear once the panel knows VMware is there.
  const shows = (n) => page.waitForFunction((count) => document.querySelectorAll("#side-nav a").length === count, n);
  const group = page.getByRole("button", { name: "虚拟化", exact: true });
  assert.equal(await group.getAttribute("aria-expanded"), "true");
  await group.click();
  assert.equal(await group.getAttribute("aria-expanded"), "false");
  const left = await links.count();
  assert(left < all, "pages are folded away");
  await page.getByRole("navigation", { name: "页面导航" }).getByRole("link", { name: "虚拟机", exact: true }).waitFor();
  await page.reload();
  await group.waitFor();
  await shows(left);
  await page.getByRole("button", { name: "收起侧栏" }).click();
  await shows(all);
  await page.getByRole("button", { name: "展开侧栏" }).click();
  await group.click();
  await shows(all);

  // Side by side, the charts of the overview share the height; none grows to the size of a page.
  await page.goto(base + "/");
  await page.locator(".ov-cell.part svg[role=img]").first().waitFor();
  const heights = await page.locator(".ov-cell.part svg[role=img]").evaluateAll((all) => all.map((el) => el.getBoundingClientRect().height));
  assert(heights.every((h) => h >= 95 && h <= 260), String(heights));

  // Both interfaces in both themes: no sideways overflow, no accessibility findings.
  for (const route of ["/", "/vms", "/settings?part=notices", "/alerts"]) {
    await page.goto(base + route);
    await page.locator("main h1").waitFor();
    await page.waitForTimeout(500);
    await loadAxe(page);
    for (const look of ["classic", "glass"])
      for (const theme of ["light", "dark"]) {
        await page.evaluate(([l, t]) => Object.assign(document.documentElement.dataset, { interface: l, theme: t }), [look, theme]);
        const label = `${route} ${look} ${theme}`;
        for (const width of [320, 390, 768, 1024, 1440]) {
          await page.setViewportSize({ width, height: 900 });
          assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${label} overflows at ${width}`);
        }
        const audit = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
        assert.deepEqual(audit.violations.map((v) => `${label} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
      }
  }
  assert.deepEqual(errors, []);
  console.log("Interfaces: switching, before the first paint, solid fallback, icon rail, folding groups, widths and axe passed");
} finally {
  await browser.close();
}
