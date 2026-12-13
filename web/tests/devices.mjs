import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { createServer } from "node:http";
import { once } from "node:events";
import { chromium } from "playwright";
const base = process.env.OWOVM_TEST_URL ?? "http://127.0.0.1:8780";
const require = createRequire(import.meta.url);
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
const fixture = createServer();
try {
  const page = await browser.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/devices");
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
  const connected = Promise.withResolvers();
  fixture.on("request", async (req, res) => {
    if (req.url === "/api/v1/devices/events") {
      connected.resolve(res);
      res.writeHead(200, { "content-type": "text/event-stream" });
      res.flushHeaders();
      return;
    }
    const upstream = await fetch(base + req.url);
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
  const send = (group) =>
    writer.write(
      "data: " +
        JSON.stringify({ schemaVersion: 1, usb: group, pci: empty }) +
        "\n\n",
    );
  send(empty);
  await usb.getByText("未发现设备").waitFor();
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
