// The overview's VM comparison ranked by each measure, with inventory and usage stood in by the
// page's routes. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const vm = (id, name) => ({ id, name, path: `/vms/${name}.vmx`, power: "poweredOn", cpu: 2, memoryMiB: 4096, partial: false, note: "", group: "", protected: false });
  const point = (cpu, memory, disk, net) => ({ at: new Date().toISOString(), cpu, memory, diskRead: disk, diskWrite: 0, received: net, sent: 0 });
  await page.route(/\/api\/v1\/(inventory|vms\/usage)$/, (route) => {
    const usage = route.request().url().endsWith("/usage");
    const body = usage
      ? { schemaVersion: 1, machines: [
          { id: "a", memoryLimit: 4 * 2 ** 30, point: point(80, 1 * 2 ** 30, 10, 900), space: { total: 5 * 2 ** 30 } },
          { id: "b", memoryLimit: 4 * 2 ** 30, point: point(10, 3 * 2 ** 30, 5000, 10), space: { total: 50 * 2 ** 30 } },
          { id: "c", memoryLimit: 4 * 2 ** 30, point: null, space: null },
        ] }
      : { schemaVersion: 1, vms: [vm("a", "alpha"), vm("b", "beta"), vm("c", "gamma")], groups: [], status: "connected", source: "mock", canOperate: false, canNote: false };
    return route.fulfill({ contentType: "application/json", body: JSON.stringify(body) });
  });
  await page.goto(base + "/");
  const card = page.locator("main .vm-compare");
  await card.waitFor();
  const order = () => card.locator("tbody .row-title").allTextContents();
  const rank = card.getByLabel("排序");
  await card.locator("tbody tr").nth(2).waitFor();
  for (const [value, want] of [
    ["name", ["alpha", "beta", "gamma"]],
    ["cpu", ["alpha", "beta", "gamma"]],
    ["memory", ["beta", "alpha", "gamma"]],
    ["disk", ["beta", "alpha", "gamma"]],
    ["net", ["alpha", "beta", "gamma"]],
    ["space", ["beta", "alpha", "gamma"]],
  ]) {
    await rank.selectOption(value);
    assert.deepEqual(await order(), want, value);
  }
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width}`);
  }
  console.log("Ranking: every measure orders the running VMs, a VM without samples last");
} finally {
  await browser.close();
}
