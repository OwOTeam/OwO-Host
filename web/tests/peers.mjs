// Peers page with its API stood in by the page's routes: a code, a discovered panel, comparing its
// fingerprint, pairing, a
// peer's status, a message and unpairing. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { base, devPassword, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const fp = "3f9a0c27b81e64d5".repeat(4);
  const GiB = 2 ** 30;
  const state = {
    schemaVersion: 1,
    enabled: true,
    self: { name: "debian", url: "https://192.168.0.15:8780", fingerprint: "cd".repeat(32) },
    peers: [],
    messages: [{ id: "m1", peerId: "p1", peerName: "ubuntu", from: "alice", text: "今晚维护", at: "2026-12-18T01:00:00Z", incoming: true, read: false }],
    unread: 1,
    found: [{ name: "ubuntu", url: "https://192.168.0.5:8780", fingerprint: fp }],
    codeActive: false,
  };
  const sent = [];
  const checks = [];
  const pairings = [];
  let refusal = "";
  const accepted = [];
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
    if (url.pathname === "/api/v1/peers/p1/certificate") {
      const body = JSON.parse(req.postData());
      if (body.password !== devPassword) return ok({ error: "wrongPassword" }, 403);
      accepted.push(body.fingerprint);
      Object.assign(state.peers[0], { fingerprint: body.fingerprint, newFingerprint: undefined, online: true });
      return ok({ result: "ok" });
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
    if (url.pathname === "/api/v1/peers/check") {
      checks.push(body);
      return refusal ? ok({ error: refusal }, 409) : ok({ schemaVersion: 1, url: "https://192.168.0.5:8780", fingerprint: fp });
    }
    pairings.push(body);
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
  await page.getByText("另一个面板会先显示一串证书指纹，和上面的一致才继续。").waitFor();
  assert.equal((await page.locator(".pr-self .pr-fp").innerText()).replace(/\s/g, ""), state.self.fingerprint, "this panel's fingerprint in full");

  const form = page.getByRole("form", { name: "添加节点" });
  const compare = page.getByRole("dialog", { name: /^和 .+ 配对$/ });
  assert.equal(await form.getByLabel("对方的配对码").count(), 0, "the code is asked for after comparing");
  // One that shows another certificate than it announced goes no further, and the page keeps saying why.
  refusal = "certMismatch";
  await form.getByRole("button", { name: "核对指纹 · ubuntu" }).click();
  await form.getByText("对方出示的证书和它在局域网里广播的不一样").waitFor();
  assert.deepEqual(checks.at(-1), { url: "https://192.168.0.5:8780", fingerprint: fp }, "what it announced goes along");
  assert.equal(await compare.count(), 0);
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/mismatch.png`, fullPage: true });
  refusal = "";

  // Typed by hand.
  await form.getByLabel("对方面板地址").fill("https://192.168.0.5:8780/k3f9x2ab");
  await form.getByRole("button", { name: "下一步：核对指纹" }).click();
  await page.getByRole("dialog", { name: "和 192.168.0.5:8780 配对" }).waitFor();
  assert.deepEqual(checks.at(-1), { url: "https://192.168.0.5:8780/k3f9x2ab" });
  await compare.getByRole("button", { name: "取消" }).click();
  await compare.waitFor({ state: "detached" });
  assert.deepEqual(pairings, []);

  // Found on the network: the whole fingerprint, where to find the other one, what to do if they differ.
  await form.getByRole("button", { name: "核对指纹 · ubuntu" }).click();
  await page.getByRole("dialog", { name: "和 ubuntu 配对" }).waitFor();
  assert.equal((await compare.locator(".pr-fp").innerText()).replace(/\s/g, ""), fp);
  await compare.getByText("找到“本面板”里的“证书指纹”").waitFor();
  await compare.getByText("有一组不同，就关掉这个窗口").waitFor();
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [320, 390, 1280]) {
      await page.setViewportSize({ width, height: 900 });
      const box = await compare.boundingBox();
      assert(box.x >= 0 && box.x + box.width <= width, `the pairing dialog fits ${width}`);
      assert(await compare.evaluate((d) => [...d.querySelectorAll("*")].every((e) => e.scrollWidth <= e.clientWidth + 1 || getComputedStyle(e).display === "inline")), `nothing is cut at ${width}`);
      const lines = await page.locator(".pr-fp").evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight))));
      assert.deepEqual(lines, [4, 4], `both fingerprints have the same shape at ${width}`);
      if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/compare-${theme}-${width}.png` });
    }
    await loadAxe(page);
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  await page.emulateMedia({ colorScheme: "light" });
  // Without having compared, the code stays here.
  await compare.getByLabel("对方的配对码").fill("WRONG");
  await compare.getByRole("button", { name: "配对" }).click();
  assert(await compare.getByRole("checkbox", { name: "两边每一组都相同" }).evaluate((box) => box.validity.valueMissing));
  assert.deepEqual(pairings, []);
  await compare.getByRole("checkbox", { name: "两边每一组都相同" }).check();
  await compare.getByRole("button", { name: "配对" }).click();
  await compare.getByText("配对码不对或已过期").waitFor();
  await compare.getByLabel("对方的配对码").fill("K7Q2M9XB");
  await compare.getByRole("button", { name: "配对" }).click();
  await compare.waitFor({ state: "detached" });
  assert.deepEqual(pairings.at(-1), { url: "https://192.168.0.5:8780", fingerprint: fp, code: "K7Q2M9XB" });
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
  await page.getByLabel("内容").fill("写给别的节点的");
  await page.keyboard.press("Escape");
  await page.getByRole("dialog").waitFor({ state: "detached" });
  await card.getByRole("button", { name: "留言" }).click();
  assert.equal(await page.getByLabel("内容").inputValue(), "", "a cancelled message does not stay for the next node");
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
    await loadAxe(page);
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
  // Offline peer: it can still be unpaired; the other actions are disabled and every resource gauge
  // reads N/A without a bar.
  state.peers[0].online = false;
  await page.reload();
  await card.getByText("失联").waitFor();
  for (const label of ["打开面板", "打开 Cockpit", "留言"]) {
    assert.equal(await card.getByRole("button", { name: label }).isDisabled(), true, `${label} should be disabled offline`);
  }
  assert.equal(await card.getByRole("link", { name: "打开面板" }).count(), 0);
  assert.equal(await card.getByRole("link", { name: "打开 Cockpit" }).count(), 0);
  assert.deepEqual(await card.locator(".pr-gauge strong").allTextContents(), ["N/A", "N/A", "N/A", "N/A"]);
  assert.equal(await card.locator(".pr-gauge [role='progressbar']").count(), 0);

  await card.getByRole("button", { name: "取消配对" }).click();
  await page.getByRole("dialog").getByText("只会删掉本面板上的记录").waitFor();
  await page.getByRole("dialog").getByRole("button", { name: "取消", exact: true }).click();

  // A new certificate is not trusted until the administrator compares the fingerprints, enters the
  // password and accepts it.
  const renewed = "0123456789abcdef".repeat(4);
  state.peers[0].newFingerprint = renewed;
  await page.reload();
  await card.getByText("证书已变更").waitFor();
  assert.equal(await card.getByText("失联").count(), 0);
  assert.equal(await card.getByRole("button", { name: "取消配对" }).count(), 1);
  for (const theme of ["light", "dark"]) {
    await page.emulateMedia({ colorScheme: theme });
    for (const width of [390, 768, 1024, 1280, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `certificate notice overflows at ${width} (${theme})`);
      if (process.env.SHOTS) await card.screenshot({ path: `${process.env.SHOTS}/card-${theme}-${width}.png` });
    }
    await card.getByRole("button", { name: "接受新证书" }).click();
    const accept = page.getByRole("dialog", { name: "接受 ubuntu 的新证书？" });
    const shown = (await accept.locator("dd").allTextContents()).map((s) => s.replaceAll(" ", ""));
    assert.deepEqual(shown, [fp, renewed], "both fingerprints in full");
    await loadAxe(page);
    const result = await page.evaluate(() => window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
    assert.deepEqual(result.violations.map((v) => `${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    await page.setViewportSize({ width: 390, height: 900 });
    const box = await accept.boundingBox();
    assert(box.x >= 0 && box.x + box.width <= 390, "the dialog fits a phone");
    if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/dialog-${theme}.png` });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.keyboard.press("Escape");
    await accept.waitFor({ state: "detached" });
  }
  assert.deepEqual(accepted, [], "nothing is accepted without the password");
  await card.getByRole("button", { name: "接受新证书" }).click();
  const accept = page.getByRole("dialog");
  await accept.getByRole("textbox", { name: "密码", exact: true }).fill("guess");
  await accept.getByRole("button", { name: "接受新证书" }).click();
  await accept.getByRole("alert").filter({ hasText: /\S/ }).waitFor();
  await accept.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await accept.getByRole("button", { name: "接受新证书" }).click();
  await page.getByText("已接受 ubuntu 的新证书。").waitFor();
  await card.getByText("在线").waitFor();
  assert.deepEqual(accepted, [renewed]);
  await card.getByRole("button", { name: "取消配对" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "取消配对" }).click();
  await page.getByText("已和 ubuntu 取消配对。").waitFor();
  await page.getByText("还没有配对的节点。").waitFor();
  console.log("Peers: message, code, announced and shown certificate, comparing the fingerprint, wrong and right code, status card, message, widths, axe, new certificate and unpair passed");
} finally {
  await browser.close();
}
