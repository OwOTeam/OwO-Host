import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { createServer } from "node:http";
import { once } from "node:events";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";
const require = createRequire(import.meta.url);
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const fixture = createServer();
try {
  const session = await signedIn(browser);
  const page = await session.newPage({ locale: "zh-CN" });
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/devices");
  // Hardware summary from this machine: the processor model, and memory either listed or explained.
  const hardware = await (await page.request.get(base + "/api/v1/hardware")).json();
  const card = (name) => page.getByRole("region", { name, exact: true });
  await page.getByRole("heading", { name: "硬件概况" }).waitFor();
  if (hardware.cpu.model) await card("处理器").getByText(hardware.cpu.model).waitFor();
  if (hardware.memory.status === "denied")
    await card("内存").getByText("sudo owohostctl admin on").waitFor();
  const usb = page.getByRole("tabpanel", { name: "USB 设备", exact: true });
  const pci = page.getByRole("tabpanel", { name: "PCI / PCIe 设备" });
  const tab = (name) => page.getByRole("tab", { name: new RegExp("^" + name) });
  assert.equal(await tab("USB 设备").getAttribute("aria-selected"), "true");
  await tab("PCI / PCIe 设备").click();
  await pci.locator("time").waitFor();
  const first = await pci.locator("time").getAttribute("datetime");
  await page.waitForFunction(
    (value) =>
      document.querySelector('[aria-label="PCI / PCIe 设备"] time')
        ?.dateTime !== value,
    first,
    { timeout: 12000 },
  );
  const data = await (await page.request.get(base + "/api/v1/devices")).json();
  assert.equal(await pci.locator("li").count(), data.pci.rows.length);
  await page.keyboard.press("ArrowLeft");
  assert.equal(await tab("USB 设备").getAttribute("aria-selected"), "true");
  assert.equal(await pci.count(), 0);
  if (data.usb.status === "unavailable")
    await usb.getByText("此环境未提供该总线").waitFor();
  else assert.equal(await usb.locator("li").count(), data.usb.rows.length);
  // Serve controlled SSE events to the same built page.
  const hardwareFixture = {
    schemaVersion: 1,
    system: { manufacturer: "Micro-Star International Co., Ltd.", product: "MS-7D98" },
    board: { manufacturer: "ASUSTeK COMPUTER INC.", product: "PRIME B760M-A WIFI D4", version: "Rev 1.xx" },
    bios: { vendor: "American Megatrends Inc.", version: "1662", date: "03/14/2024" },
    cpu: { model: "13th Gen Intel(R) Core(TM) i5-13500", sockets: 1, cores: 14, threads: 20, maxMHz: 4800, baseMHz: 2500 },
    memory: {
      total: 66_571_993_088,
      slots: 4,
      status: "ready",
      modules: [
        { slot: "Controller0-ChannelA-DIMM1", bytes: 2 ** 35, type: "DDR5", formFactor: "DIMM", speed: 5600, configuredSpeed: 4800, manufacturer: "Kingston", partNumber: "KF556C40-32-LONG-PART-NUMBER" },
        { slot: "Controller1-ChannelA-DIMM1", bytes: 2 ** 35, type: "DDR5", formFactor: "DIMM", speed: 5600, configuredSpeed: 4800, manufacturer: "Kingston", partNumber: "KF556C40-32" },
      ],
    },
  };
  const connected = Promise.withResolvers();
  fixture.on("request", async (req, res) => {
    if (req.url === "/api/v1/hardware") {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify(hardwareFixture));
      return;
    }
    if (req.url === "/api/v1/devices/events") {
      connected.resolve(res);
      res.writeHead(200, { "content-type": "text/event-stream" });
      res.flushHeaders();
      return;
    }
    const upstream = await fetch(base + req.url, { headers: { cookie: session.cookie } });
    res.writeHead(upstream.status, {
      "content-type": upstream.headers.get("content-type"),
    });
    res.end(Buffer.from(await upstream.arrayBuffer()));
  });
  fixture.listen(0, "127.0.0.1");
  await once(fixture, "listening");
  await page.goto("http://127.0.0.1:" + fixture.address().port + "/devices", {
    waitUntil: "domcontentloaded",
  });
  await page.waitForFunction(
    () => document.querySelector("h1")?.textContent === "设备",
  );
  const writer = await Promise.race([
    connected.promise,
    new Promise((_, reject) => {
      setTimeout(
        () => reject(Error("fixture stream did not connect")),
        5000,
      ).unref();
    }),
  ]);
  const empty = {
    status: "ready",
    updatedAt: new Date().toISOString(),
    rows: [],
  };
  const send = (group, pci = empty) =>
    writer.write(
      "data: " +
        JSON.stringify({ schemaVersion: 1, usb: group, pci }) +
        "\n\n",
    );
  send(empty);
  await usb.getByText("未发现设备").waitFor();
  await card("显卡").getByText("未发现显卡").waitFor();
  send(empty, {
    ...empty,
    rows: [
      { id: "0000:01:00.0", bus: "PCIe", kind: "display", name: "GA104 [GeForce RTX 3070]", manufacturer: "NVIDIA Corporation" },
      { id: "0000:00:1f.3", bus: "PCI", name: "Audio controller" },
    ],
  });
  await card("显卡").getByText("GA104 [GeForce RTX 3070]").waitFor();
  assert.equal(await card("显卡").getByText("Audio controller").count(), 0);
  await card("主板").getByText("ASUSTeK COMPUTER INC. PRIME B760M-A WIFI D4 Rev 1.xx").waitFor();
  await card("处理器").getByText("14 核 20 线程").waitFor();
  await card("处理器").getByText("基准 2.5 GHz · 最高 4.8 GHz").waitFor();
  await card("内存").getByText("64 GiB（系统识别 62 GiB）").waitFor();
  await card("内存").getByText("已用 2 / 共 4").waitFor();
  await card("内存").getByText("DDR5 DIMM", { exact: true }).waitFor();
  assert.equal(await card("内存").getByRole("listitem").count(), 2);
  await card("内存").getByText("5600 MT/s，当前 4800 MT/s").first().waitFor();
  // Cards that share a row are equally tall, however much each one holds.
  const rows = await page.locator(".hardware-card").evaluateAll((cards) => {
    const byTop = {};
    for (const c of cards) {
      const r = c.getBoundingClientRect();
      (byTop[Math.round(r.top)] ??= []).push(Math.round(r.height));
    }
    return Object.values(byTop);
  });
  assert(rows.some((heights) => heights.length > 1), "the cards should share a row at this width");
  for (const heights of rows) assert.equal(new Set(heights).size, 1, "uneven row: " + heights);
  // No width leaves a row half empty: every row of cards fills the grid from edge to edge.
  for (const width of [390, 768, 1024, 1280, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    const gaps = await page.locator(".hardware-grid").evaluate((grid) => {
      const right = grid.getBoundingClientRect().right;
      const rows = {};
      for (const c of grid.children) {
        const r = c.getBoundingClientRect();
        (rows[Math.round(r.top)] ??= []).push(r);
      }
      return Object.values(rows).map((cards) => ({
        empty: Math.round(right - Math.max(...cards.map((r) => r.right))),
        heights: new Set(cards.map((r) => Math.round(r.height))).size,
      }));
    });
    for (const g of gaps) assert.deepEqual(g, { empty: 0, heights: 1 }, "hardware row at " + width);
  }
  await page.setViewportSize({ width: 1280, height: 720 });
  const group = {
    ...empty,
    rows: [
      {
        id: "USB-path-" + "1".repeat(90),
        bus: "USB",
        vendorId: "1234",
        productId: "5678",
        permission: true,
      },
    ],
    status: "partial",
  };
  send(group);
  await usb.getByText("名称未提供").waitFor();
  await usb.getByText("部分属性无读取权限").waitFor();
  await usb.getByText("1234 : 5678").waitFor();
  send({ ...group, status: "denied" });
  await usb.getByText(/没有权限读取设备清单.*显示上次读取的清单/).waitFor();
  assert.equal(await usb.locator("li").count(), 1);
  for (const theme of ["light", "dark"]) {
    // Appearance lives in the user menu.
    if (!(await page.locator(".user-menu").evaluate((menu) => menu.open))) await page.locator(".user-menu summary").click();
    await page.getByLabel("外观").selectOption(theme);
    await page.keyboard.press("Escape");
    for (const width of [320, 390, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 800 });
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        "overflow " + width,
      );
      // The tab bar stays one row high and never scrolls.
      const bar = await page.getByRole("tablist").evaluate((el) => ({
        height: el.getBoundingClientRect().height,
        scrolls: el.scrollHeight > el.clientHeight || el.scrollWidth > el.clientWidth,
        overflow: getComputedStyle(el).overflow,
        rows: new Set([...el.children].map((c) => c.getBoundingClientRect().top)).size,
      }));
      assert.deepEqual(bar, { height: 44, scrolls: false, overflow: "visible", rows: 1 }, "tab bar " + width);
    }
    await page.addScriptTag({ path: require.resolve("axe-core/axe.min.js") });
    const audit = await page.evaluate(() =>
      window.axe.run(document, {
        runOnly: {
          type: "tag",
          values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"],
        },
      }),
    );
    assert.deepEqual(
      audit.violations.map((v) => v.id),
      [],
    );
  }
  send(empty);
  await usb.getByText("未发现设备").waitFor();
  assert.equal(await usb.locator("li").count(), 0);
  send({ ...empty, status: "denied", updatedAt: null });
  await usb.getByText("没有权限读取设备清单", { exact: true }).waitFor();
  assert.equal(await usb.getByText("未发现设备").count(), 0);
  assert.deepEqual(errors, []);
  await page.close();
  console.log(
    "Live refresh and controlled plug, unplug, missing name, partial access, stale list, themes and layout passed.",
  );
} finally {
  await browser.close();
  fixture.closeAllConnections();
  fixture.close();
}
