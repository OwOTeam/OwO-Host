// The overview's graphics card meters, with the host snapshot stood in by the page's routes: a
// card with all readings, one whose driver tells only memory, and a nearly full card that raises
// "needs attention". Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const GiB = 2 ** 30;
  const gpus = [
    { id: "GPU-a", name: "NVIDIA GeForce RTX 5070 Ti", vendor: "nvidia", memoryUsed: 2.2 * GiB, memoryTotal: 16 * GiB, load: 3, temperature: 40, power: 38.6 },
    { id: "card1", name: "Radeon RX 6600", vendor: "amd", memoryUsed: 7.8 * GiB, memoryTotal: 8 * GiB, load: null, temperature: null, power: null },
  ];
  const now = Date.now();
  const snapshot = {
    schemaVersion: 1,
    host: { name: "dev", os: "linux", arch: "amd64", cores: 16, boot: Math.floor(now / 1000) - 600 },
    history: [0, 1, 2].map((i) => ({ at: new Date(now - (2 - i) * 2000).toISOString(), cpu: 5, memory: { total: 32 * GiB, available: 20 * GiB }, rates: {}, gpus })),
    interfaces: [],
    storage: { at: new Date(now).toISOString(), volumes: [{ path: "/", type: "ext4", io: null, capacity: { total: 221 * GiB, used: 198 * GiB, free: 23 * GiB, percent: 89.6 } }] },
  };
  await page.route(/\/api\/v1\/host(\/events)?$/, (route) =>
    route.request().url().endsWith("/events")
      ? route.fulfill({ contentType: "text/event-stream", body: "data: " + JSON.stringify(snapshot) + "\n\n" })
      : route.fulfill({ contentType: "application/json", body: JSON.stringify(snapshot) }),
  );
  await page.route(/\/api\/v1\/cockpit$/, (route) => route.fulfill({ contentType: "application/json", body: JSON.stringify({ schemaVersion: 1, url: "https://192.168.0.15:9090/" }) }));
  await page.goto(base + "/");
  await page.getByRole("heading", { name: "显存 · NVIDIA GeForce RTX 5070 Ti" }).first().waitFor();
  await page.getByText("已用 2.2 GiB / 16 GiB · 负载 3.0% · 40 °C · 39 W").waitFor();
  await page.getByText("已用 7.8 GiB / 8 GiB").waitFor();
  // Storage reads like CPU and memory: what is used, then what is left.
  const storage = page.locator(".meters > div", { hasText: "存储" });
  assert.equal((await storage.locator("strong").textContent()).trim(), "198 GiB");
  await storage.getByText("/ · 已用 89.6% · 可用 23 GiB / 221 GiB").waitFor();
  await page.getByText("Radeon RX 6600 的显存已用 97.5%").waitFor();
  assert.equal(await page.getByRole("heading", { name: /^显存 · / }).count(), 4, "a meter and a trend per card");
  assert.equal(await page.getByRole("link", { name: "打开 Cockpit" }).getAttribute("href"), "https://192.168.0.15:9090/");
  for (const width of [390, 1280]) {
    await page.setViewportSize({ width, height: 900 });
    assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `overflows at ${width}`);
  }
  console.log("GPU: meters with and without driver readings, trends and the attention line passed");
} finally {
  await browser.close();
}
