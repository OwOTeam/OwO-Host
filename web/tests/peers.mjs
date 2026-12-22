// Peers page with its API stood in by the page's routes: a code, a discovered panel, pairing, a
// peer's status, a message and unpairing. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { chromium } from "playwright";
import { base, devPassword, signedIn } from "./session.mjs";

const require = createRequire(import.meta.url);
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const fp = "ab".repeat(32);
  const GiB = 2 ** 30;
  const state = {
    schemaVersion: 1,
    enabled: true,
    self: { name: "debian", url: "https://192.168.0.15:8780", fingerprint: "cd".repeat(32) },
    peers: [],
    messages: [{ id: "m1", peerId: "p1", peerName: "ubuntu", from: "hanskijay", text: "今晚维护", at: "2026-12-18T01:00:00Z", incoming: true, read: false }],
    unread: 1,
    found: [{ name: "ubuntu", url: "https://192.168.0.5:8780", fingerprint: fp }],
    codeActive: false,
  };
  const sent = [];
  let elevated = false;
  await page.route(/\/api\/v1\/(peers|elevate)/, (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (url.pathname === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (req.method() === "GET") return ok(state);
    if (url.pathname === "/api/v1/peers/read") {
      state.unread = 0;
      state.messages[0].read = true;
      return ok({ result: "ok" });
    }
    if (url.pathname.endsWith("/messages")) {
      sent.push(JSON.parse(req.postData()).text);
      return ok({ id: "m2" });
    }
    if (!elevated) return ok({ error: "elevationRequired" }, 403);
    if (url.pathname === "/api/v1/peers/code") {
      state.codeActive = true;
      return ok({ code: "K7Q2M9XB", until: new Date(Date.now() + 600000).toISOString() });
    }
    if (req.method() === "DELETE") {
      state.peers = [];
      return ok({ result: "ok" });
    }
    const body = JSON.parse(req.postData());
    if (body.code !== "K7Q2M9XB") return ok({ error: "wrongCode" }, 400);
    state.found = [];
    state.peers = [{
      id: "p1", name: "ubuntu", url: body.url, fingerprint: fp, pairedAt: new Date().toISOString(), lastSeen: new Date().toISOString(), online: true,
      status: { name: "ubuntu", version: "v0.9.0+bb03de5", cpu: 4.4, memory: 8.2, disk: 89.6, diskPath: "/", gpus: [{ name: "NVIDIA GeForce RTX 3070", memoryUsed: 1.4 * GiB, memoryTotal: 8 * GiB }],
        vms: [{ name: "build", power: "poweredOn" }, { name: "lab", power: "poweredOff" }], alerts: [{ severity: "warning", title: "磁盘 / 快满了" }],
        cockpit: "https://192.168.0.5:9090/" },
    }];
    return ok({ name: "ubuntu" });
  });
  await page.goto(base + "/peers");
  await page.getByRole("heading", { level: 1, name: "节点" }).waitFor();
  await page.getByText("今晚维护").waitFor();

  await page.getByRole("button", { name: "生成配对码" }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("K7Q2M9XB").waitFor();

  const form = page.getByRole("form", { name: "添加节点" });
  await form.getByRole("button", { name: "填入地址" }).click();
  assert.equal(await form.getByLabel("对方面板地址").inputValue(), "https://192.168.0.5:8780");
  await form.getByLabel("对方的配对码").fill("WRONG");
  await form.getByRole("button", { name: "配对" }).click();
  await page.getByText("配对码不对或已过期").waitFor();
  await form.getByLabel("对方的配对码").fill("K7Q2M9XB");
  await form.getByRole("button", { name: "配对" }).click();
  await page.getByText("已和 ubuntu 配对。").waitFor();

  const card = page.locator(".pr-peer");
  await card.getByText("虚拟机：1 台运行 / 共 2 台").waitFor();
  await card.getByText("磁盘 / 快满了").waitFor();
  await card.getByText("显存 · NVIDIA GeForce RTX 3070").waitFor();
  assert.equal(await card.getByRole("link", { name: "打开面板" }).getAttribute("href"), "https://192.168.0.5:8780");
  assert.equal(await card.getByRole("link", { name: "打开 Cockpit" }).getAttribute("href"), "https://192.168.0.5:9090/");
  // Wide: resources on the left, VMs and alerts beside them, not below.
  await page.setViewportSize({ width: 1600, height: 900 });
  const [res, vms] = await card.locator(".pr-col").evaluateAll((cols) => cols.map((c) => c.getBoundingClientRect()));
  assert(vms.left > res.right - 1 && Math.abs(vms.top - res.top) < 2, "two columns side by side");
  await page.setViewportSize({ width: 1280, height: 900 });

  await card.getByRole("button", { name: "留言" }).click();
  await page.getByLabel("内容").fill("收到，谢谢");
  await page.getByRole("button", { name: "发送" }).click();
  await page.getByText("已发给 ubuntu。").waitFor();
  assert.deepEqual(sent, ["收到，谢谢"]);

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
  // Offline peer: all four actions are disabled and every resource gauge reads N/A without a bar.
  state.peers[0].online = false;
  await page.reload();
  await card.getByText("失联").waitFor();
  for (const label of ["打开面板", "打开 Cockpit", "留言", "取消配对"]) {
    assert.equal(await card.getByRole("button", { name: label }).isDisabled(), true, `${label} should be disabled offline`);
  }
  assert.equal(await card.getByRole("link", { name: "打开面板" }).count(), 0);
  assert.equal(await card.getByRole("link", { name: "打开 Cockpit" }).count(), 0);
  assert.deepEqual(await card.locator(".pr-gauge strong").allTextContents(), ["N/A", "N/A", "N/A", "N/A"]);
  assert.equal(await card.locator(".pr-gauge [role='progressbar']").count(), 0);

  state.peers[0].online = true;
  await page.reload();
  await card.getByRole("button", { name: "取消配对" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "取消配对" }).click();
  await page.getByText("已和 ubuntu 取消配对。").waitFor();
  await page.getByText("还没有配对的节点。").waitFor();
  console.log("Peers: message, code, discovered address, wrong and right code, status card, message, widths, axe and unpair passed");
} finally {
  await browser.close();
}
