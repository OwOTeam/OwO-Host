// Shell checks: no theme flash, breadcrumb, dark sidebar, device search. Needs a panel on :8780.
import assert from "node:assert/strict";
import { chromium } from "playwright";

const base = process.env.OWOVM_TEST_URL ?? "http://127.0.0.1:8780";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const brightness = (rgb) => {
  const [r, g, b] = rgb.match(/\d+/g).map(Number);
  return (r + g + b) / 3;
};
try {
  // The saved theme must apply from index.html alone, before any script bundle runs.
  const early = await browser.newPage({ colorScheme: "light" });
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

  const page = await browser.newPage({ colorScheme: "light" });
  await page.goto(base + "/vms");
  const crumbs = page.getByRole("navigation", { name: "当前位置" });
  await crumbs.getByText("虚拟化").waitFor();
  assert.equal(await crumbs.locator("[aria-current=page]").innerText(), "虚拟机");
  const side = await page.locator(".side").evaluate((el) => getComputedStyle(el).backgroundColor);
  assert(brightness(side) < 80, "sidebar stays dark in the light theme: " + side);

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
  console.log("Theme before paint, breadcrumb, dark sidebar and device search passed");
} finally {
  await browser.close();
}
