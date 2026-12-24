import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { base, signedIn } from "./session.mjs";
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  const page = await (await signedIn(browser)).newPage();
  const errors = [];
  page.on("pageerror", (err) => errors.push(err.message));
  await page.goto(base);
  await page.getByRole("heading", { name: "宿主机概览" }).waitFor();
  await page.getByText("实时更新", { exact: true }).waitFor();
  await page.getByText(/尚未配置 VMware 数据源/).waitFor();
  // The header links to the project on GitHub, in a new tab; on a phone only the mark shows.
  const repo = page.getByRole("link", { name: /OwOTeam\/OwO-Host/ });
  assert.equal(await repo.getAttribute("href"), "https://github.com/OwOTeam/OwO-Host");
  assert.equal(await repo.getAttribute("target"), "_blank");
  assert.match(await repo.getAttribute("rel"), /noopener/);
  // The host line names the release and kernel, not just linux / amd64.
  const { host } = await (await page.request.get(base + "/api/v1/host")).json();
  const meta = await page.locator(".overview > .meta").innerText();
  assert(host.system && meta.includes(host.system) && meta.includes(host.kernel), meta);
  const readings = page.locator(".panel").first().locator(".heading small");
  const first = await readings.innerText();
  await page.waitForFunction(
    (stamp) =>
      document.querySelector(".panel .heading small")?.textContent !== stamp,
    first,
  );
  const link = page.getByLabel("网卡");
  if ((await link.locator("option").count()) > 1) {
    await link.selectOption({ index: 1 });
    assert(
      (await page.locator(".meters").innerText()).includes(
        await link.inputValue(),
      ),
    );
  }
  for (const theme of ["light", "dark"]) {
    // Appearance lives in the user menu.
    if (!(await page.locator(".user-menu").evaluate((menu) => menu.open))) await page.locator(".user-menu summary").click();
    await page.getByLabel("外观").selectOption(theme);
    await page.keyboard.press("Escape");
    for (const width of [320, 390, 768, 1024, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        "overflow at " + width,
      );
    }
    await loadAxe(page);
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
  // The network meter and the network panel show the same adapter, and the choice outlives leaving
  // the page and reloading. While the chosen adapter is away, the default stands in for it.
  {
    const page = await (await signedIn(browser)).newPage();
    const link = (name, virtual = false) => ({ name, up: true, loopback: false, virtual, addresses: ["192.0.2.1/24"] });
    // A network card comes before Docker's bridge, which sorts first.
    let interfaces = [link("docker0", true), link("eth0"), link("eth1")];
    await page.route(/\/api\/v1\/host(\/events)?$/, (route) => {
      const now = Date.now();
      const body = JSON.stringify({
        schemaVersion: 1,
        host: { name: "dev", os: "linux", arch: "amd64", cores: 4, boot: Math.floor(now / 1000) - 600 },
        history: [{ at: new Date(now).toISOString(), cpu: 5, memory: null, rates: { eth0: { rx: 1024, tx: 2048 }, eth1: { rx: 5120, tx: 7168 } } }],
        interfaces,
        storage: null,
      });
      return route.request().url().endsWith("/events")
        ? route.fulfill({ contentType: "text/event-stream", body: "data: " + body + "\n\n" })
        : route.fulfill({ contentType: "application/json", body });
    });
    const shows = async (name, rx, tx) => {
      const meter = page.locator(".meters > div", { hasText: "网络" });
      await meter.getByText(name, { exact: true }).waitFor();
      const flows = await meter.locator(".flow").evaluateAll((all) => all.map((el) => [el.textContent, getComputedStyle(el).color]));
      assert.deepEqual(flows.map(([text]) => text), ["接收 " + rx, "发送 " + tx]);
      assert.notEqual(flows[0][1], flows[1][1], "received and sent differ in colour");
      assert.equal(await page.getByLabel("网卡").inputValue(), name);
      assert.deepEqual(await page.locator(".trend-head h3 strong").allInnerTexts(), [rx, tx]);
    };
    await page.goto(base);
    await shows("eth0", "1 KiB/s", "2 KiB/s");
    assert.deepEqual(
      await page.getByLabel("网卡").locator("optgroup").evaluateAll((all) => all.map((g) => [g.label, [...g.children].map((o) => o.value)])),
      [["物理网卡", ["eth0", "eth1"]], ["虚拟与其他", ["docker0"]]],
    );
    await page.getByLabel("网卡").selectOption("eth1");
    await shows("eth1", "5 KiB/s", "7 KiB/s");
    await page.getByRole("link", { name: "设备", exact: true }).click();
    await page.getByLabel("网卡").waitFor({ state: "detached" });
    await page.goBack();
    await shows("eth1", "5 KiB/s", "7 KiB/s");
    interfaces = [link("eth0")];
    await page.reload();
    await shows("eth0", "1 KiB/s", "2 KiB/s");
    interfaces = [link("eth0"), link("eth1")];
    await page.reload();
    await shows("eth1", "5 KiB/s", "7 KiB/s");
    await page.close();
  }
  await page.getByRole("link", { name: "虚拟机", exact: true }).click();
  await page
    .getByRole("status")
    .filter({ hasText: "尚未配置 VMware 数据源" })
    .waitFor();
  await page.goBack();
  await page.getByText("实时更新", { exact: true }).waitFor();
  assert.deepEqual(errors, []);
  console.log(
    "Live overview, interface selection, navigation, responsive layout and accessibility passed.",
  );
} finally {
  await browser.close();
}
