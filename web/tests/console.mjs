// The VM console page against a private mock and panel. The panel's VNC relay needs a running VMware
// machine, so the console status and the WebSocket are faked in the browser: a small VNC server that
// offers no authentication, as the relay does, draws a red screen and records the keys it gets and the
// encodings the page announces.
// Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) =>
  fileURLToPath(new URL("../../bin/" + name, import.meta.url)) +
  (process.platform === "win32" ? ".exe" : "");
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-console-"));
const helper = await signInHelper(data, password);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8821"]),
  spawn(bin("owohost"), [
    ..."-source mock -endpoint http://127.0.0.1:8821 -port 8822 -listen 127.0.0.1".split(" "),
    "-data", data, "-admin-socket", helper.socket,
  ]),
];
const base = "http://127.0.0.1:8822";
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });

/** A VNC server after the relay's greeting: no password, one red 64×48 screen, keys and encodings recorded. */
function fakeVNC(ws, keys, encodings) {
  const [width, height] = [64, 48];
  let stage = "version";
  let pending = Buffer.alloc(0);
  let drawn = false;
  ws.send(Buffer.from("RFB 003.008\n"));
  ws.onMessage((message) => {
    pending = Buffer.concat([pending, Buffer.from(message)]);
    for (;;) {
      if (stage === "version" && pending.length >= 12) {
        pending = pending.subarray(12);
        ws.send(Buffer.from([1, 1]));
        stage = "security";
      } else if (stage === "security" && pending.length >= 1) {
        pending = pending.subarray(1);
        ws.send(Buffer.alloc(4));
        stage = "init";
      } else if (stage === "init" && pending.length >= 1) {
        pending = pending.subarray(1);
        const name = Buffer.from("Atlas Linux");
        const init = Buffer.alloc(24);
        init.writeUInt16BE(width, 0);
        init.writeUInt16BE(height, 2);
        Buffer.from([32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0]).copy(init, 4);
        init.writeUInt32BE(name.length, 20);
        ws.send(Buffer.concat([init, name]));
        stage = "normal";
      } else if (stage === "normal" && pending.length >= 1) {
        const type = pending[0];
        const size = { 0: 20, 3: 10, 4: 8, 5: 6 }[type] ?? (type === 2 && pending.length >= 4 ? 4 + 4 * pending.readUInt16BE(2) : type === 6 && pending.length >= 8 ? 8 + pending.readUInt32BE(4) : 0);
        if (!size || pending.length < size) break;
        if (type === 2) for (let i = 4; i < size; i += 4) encodings.push(pending.readInt32BE(i));
        if (type === 4) keys.push({ down: pending[1] === 1, keysym: pending.readUInt32BE(4) });
        if (type === 3 && !drawn) {
          drawn = true;
          // A "pointer type" message, which carries nothing, then raw pixels in the format noVNC asked
          // for: red in the lowest byte.
          const update = Buffer.from([0, 0, 0, 2]);
          const pointer = Buffer.alloc(12);
          pointer.writeInt32BE(-257, 8);
          const head = Buffer.alloc(12);
          head.writeUInt16BE(width, 4);
          head.writeUInt16BE(height, 6);
          const pixels = Buffer.alloc(width * height * 4);
          for (let i = 0; i < pixels.length; i += 4) pixels[i] = 255;
          ws.send(Buffer.concat([update, pointer, head, pixels]));
        }
        pending = pending.subarray(size);
      } else break;
    }
  });
}

try {
  for (let i = 0; ; i++) {
    try {
      if ((await fetch(base + "/api/v1/session")).ok) break;
    } catch (error) {
      if (i > 50) throw error;
    }
    await new Promise((done) => setTimeout(done, 100));
  }
  const page = await browser.newPage({ locale: "zh-CN" });
  const accessible = async (label) => {
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [320, 390, 768, 1024, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        const wide = await page.evaluate(() =>
          document.documentElement.scrollWidth <= innerWidth
            ? []
            : [...document.querySelectorAll("body *")].filter((e) => !e.closest(".side")).filter((e) => e.getBoundingClientRect().right > innerWidth + 1).slice(0, 5).map((e) => e.tagName + "." + e.className),
        );
        assert.deepEqual(wide, [], `${label} overflow ${theme} ${width}`);
      }
      await loadAxe(page);
      const result = await page.evaluate(() =>
        window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }),
      );
      assert.deepEqual(result.violations.map((v) => `${label} ${theme} ${v.id}: ${v.nodes.map((n) => n.target).join("; ")}`), []);
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };
  const pill = page.locator(".console-bar .pill");

  await page.goto(base + "/vms");
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();

  // The row menu offers the console for running machines only.
  await page.getByRole("button", { name: "Atlas Linux 的更多操作" }).click();
  await page.getByRole("menuitem", { name: "控制台" }).waitFor();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Windows Studio 的更多操作" }).click();
  await page.getByRole("menuitem", { name: "虚拟机详情" }).waitFor();
  assert.equal(await page.getByRole("menuitem", { name: "控制台" }).count(), 0);
  await page.keyboard.press("Escape");

  // Against the real panel: the mock machine has no .vmx on disk, so the console cannot open.
  await page.getByRole("link", { name: "Atlas Linux" }).click();
  await page.getByRole("link", { name: "控制台" }).click();
  await page.waitForURL("**/vms/vm-01/console");
  // A reload or a bookmark asks the server for this address.
  assert.equal((await page.request.get(base + "/vms/vm-01/console")).status(), 200);
  await page.getByRole("heading", { name: "Atlas Linux" }).waitFor();
  await page.getByRole("navigation", { name: "当前位置" }).getByText("控制台").waitFor();
  await page.getByText("连不上控制台").waitFor();
  assert.equal(await page.title().then((title) => title.startsWith("Atlas Linux · 控制台")), true);

  let status = { schemaVersion: 1, enabled: false, running: true, pointer: false };
  await page.route("**/api/v1/vms/vm-01/console", (route) => route.fulfill({ json: status }));
  const keys = [];
  const encodings = [];
  let socket = null;
  let sockets = 0;
  await page.routeWebSocket("**/api/v1/vms/vm-01/console/ws", (ws) => {
    sockets++;
    socket = ws;
    fakeVNC(ws, keys, encodings);
  });
  // noVNC checks that the socket has send() on its own prototype; Playwright's stand-in inherits it.
  await page.evaluate(() => {
    const own = WebSocket.prototype;
    for (let p = Object.getPrototypeOf(own); p && p !== Object.prototype; p = Object.getPrototypeOf(p)) {
      for (const name of Object.getOwnPropertyNames(p)) {
        if (!Object.hasOwn(own, name)) Object.defineProperty(own, name, Object.getOwnPropertyDescriptor(p, name));
      }
    }
  });

  // Not turned on: say where to turn it on, and do not connect.
  await page.getByRole("button", { name: "重新连接" }).click();
  await page.getByText("关机后在“编辑配置”的高级选项里开启").waitFor();
  assert.equal(await pill.innerText(), "已断开");
  assert(await page.getByRole("button", { name: "发送 Ctrl+Alt+Del" }).isDisabled());
  assert.equal(sockets, 0);

  // On: the picture appears and keys reach the machine.
  status = { ...status, enabled: true };
  await page.getByRole("button", { name: "重新连接" }).click();
  await page.locator(".console-bar .pill.on", { hasText: "已连接" }).waitFor();
  await page.getByText("点一下画面再操作").waitFor();
  // The machine lacks the mouse; while it runs there is nothing to press.
  const missing = page.getByText("缺少网页控制台需要的鼠标设置");
  const add = page.getByRole("button", { name: "补上鼠标设置" });
  await missing.waitFor();
  assert.equal(await add.count(), 0);
  const canvas = page.locator(".console-screen canvas");
  await page.waitForFunction(() => {
    const c = document.querySelector(".console-screen canvas");
    if (!c || !c.width) return false;
    const [r, g, b] = c.getContext("2d").getImageData(c.width / 2, c.height / 2, 1, 1).data;
    return r === 255 && g === 0 && b === 0;
  });
  // VMware passes the mouse on only with this announced, and the pointer stays visible when the
  // server sends no shape for it.
  assert(encodings.includes(-257), "pointer type announced: " + encodings);
  assert((await canvas.evaluate((c) => c.style.cursor)).startsWith("url("), "a dot for the pointer");
  const box = await canvas.boundingBox();
  assert(box.width > 300, "the picture is scaled to the window: " + box.width);
  await canvas.click();
  await page.keyboard.press("a");
  await page.getByRole("button", { name: "发送 Ctrl+Alt+Del" }).click();
  for (let i = 0; i < 50 && !keys.some((k) => k.keysym === 0xffff); i++) await new Promise((done) => setTimeout(done, 50));
  const pressed = keys.filter((k) => k.down).map((k) => k.keysym);
  assert(pressed.includes(0x61), "the a key: " + pressed);
  for (const keysym of [0xffe3, 0xffe9, 0xffff]) assert(pressed.includes(keysym), "Ctrl+Alt+Del: " + pressed.map((k) => k.toString(16)));

  // Keys the browser would keep for itself come from a menu, and are let go in the reverse order.
  const sent = async (count) => {
    for (let i = 0; i < 100 && keys.length < count; i++) await new Promise((done) => setTimeout(done, 50));
    return keys.map((k) => (k.down ? "+" : "-") + k.keysym.toString(16)).join(" ");
  };
  keys.length = 0;
  const sendKeys = page.getByRole("button", { name: "发送按键" });
  await sendKeys.click();
  // The menu opens under its button, right edges in line.
  await page.waitForTimeout(300);
  const [from, list] = [await sendKeys.boundingBox(), await page.getByRole("menu", { name: "发送按键" }).boundingBox()];
  assert(Math.abs(list.y - from.y - from.height - 4) < 2 && Math.abs(list.x + list.width - from.x - from.width) < 2, JSON.stringify({ from, list }));
  await accessible("send keys");
  await page.getByRole("menuitem", { name: "Win + R" }).click();
  assert.equal(await sent(4), "+ffeb +72 -72 -ffeb");

  // Text goes in key by key, with Shift held where the key needs it; what no key types is refused.
  await page.getByRole("button", { name: "粘贴文字" }).click();
  const text = page.getByLabel("要打进虚拟机的文字");
  const typeIt = page.getByRole("button", { name: "打进虚拟机" });
  await text.fill("中");
  await page.getByText("这些字符打不进去：中").waitFor();
  assert(await typeIt.isDisabled());
  await text.fill("aB!\n");
  await accessible("type text");
  keys.length = 0;
  await typeIt.click();
  assert.equal(await sent(12), "+61 -61 +ffe1 +42 -42 -ffe1 +ffe1 +21 -21 -ffe1 +ff0d -ff0d");
  await page.getByRole("dialog").waitFor({ state: "detached" });

  // Full screen hands the page the system's keys where the browser can, and gives them back.
  await page.getByText("全屏后可以直接按").waitFor();
  await page.evaluate(() => {
    window.keyLocks = [];
    navigator.keyboard.lock = async () => void window.keyLocks.push("lock");
    navigator.keyboard.unlock = () => void window.keyLocks.push("unlock");
  });
  await page.getByRole("button", { name: "全屏" }).click();
  await page.waitForFunction(() => window.keyLocks.includes("lock"));
  await page.evaluate(() => document.exitFullscreen());
  await page.waitForFunction(() => window.keyLocks.includes("unlock"));

  // Original size shows the guest's own pixels.
  const fit = page.getByRole("button", { name: "适应窗口" });
  assert.equal(await fit.getAttribute("aria-pressed"), "true");
  await fit.click();
  assert.equal(await fit.getAttribute("aria-pressed"), "false");
  await page.waitForFunction(() => document.querySelector(".console-screen canvas")?.getBoundingClientRect().width === 64);
  await fit.click();
  await accessible("console");

  // The guest's resolution: left alone at first, then the window's, a fixed one, or one's own.
  const sizes = [];
  let answer = { status: 200, json: { result: "ok" } };
  await page.route("**/api/v1/vms/vm-01/console/size", (route) => {
    sizes.push(route.request().postDataJSON());
    return route.fulfill(answer);
  });
  const asked = async (n) => {
    for (let i = 0; i < 60 && sizes.length < n; i++) await page.waitForTimeout(50);
    assert.equal(sizes.length, n, JSON.stringify(sizes));
    return sizes[n - 1];
  };
  const resolution = page.getByLabel("分辨率");
  assert.equal(await resolution.inputValue(), "keep");
  const area = () => page.locator(".console-stage").evaluate((e) => ({ width: Math.floor(e.clientWidth / 2) * 2, height: Math.floor(e.clientHeight / 2) * 2 }));
  await resolution.selectOption("window");
  assert.deepEqual(await asked(1), await area());
  for (const width of [1300, 1340, 1380]) await page.setViewportSize({ width, height: 900 });
  assert.deepEqual(await asked(2), await area(), "dragging the window asks once, at the end");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal((await asked(3)).width, 640, "a phone gets a usable desktop, scaled down");
  await page.setViewportSize({ width: 1280, height: 900 });
  await asked(4);
  await resolution.selectOption("1920x1080");
  assert.deepEqual(await asked(5), { width: 1920, height: 1080 });
  await resolution.selectOption("custom");
  await accessible("console custom size");
  await page.getByLabel(/^宽度/).fill("100");
  await page.getByRole("button", { name: "应用" }).click();
  await page.getByLabel(/^宽度/).fill("1111");
  await page.getByLabel(/^高度/).fill("777");
  answer = { status: 409, json: { error: "noTools" } };
  await page.getByRole("button", { name: "应用" }).click();
  assert.deepEqual(await asked(6), { width: 1111, height: 777 }, "a width out of range is not sent");
  await page.getByText("客户机现在不能改分辨率").waitFor();
  assert.equal(await resolution.inputValue(), "1111x777");
  await accessible("console without tools");
  await resolution.selectOption("keep");
  await page.getByText("客户机现在不能改分辨率").waitFor({ state: "detached" });
  assert.equal(sizes.length, 6);

  // The machine stops: the relay ends and the page says why.
  status = { ...status, running: false };
  await socket.close();
  await page.getByText("虚拟机没有运行，开机后再连接。").waitFor();
  assert.equal(await pill.innerText(), "已断开");
  assert.equal(await page.locator(".console-screen canvas").count(), 0);
  await accessible("console stopped");

  // A stopped machine without the mouse: its details page offers to add it, as the console is out of reach.
  let lacks = true;
  const posted = [];
  await page.route("**/api/v1/vms/vm-02/console", (route) =>
    route.fulfill({ json: { schemaVersion: 1, enabled: true, running: false, pointer: !lacks } }));
  await page.route("**/api/v1/vms/vm-02/config", (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    posted.push(route.request().postDataJSON());
    lacks = false;
    return route.fulfill({ json: { result: "ok" } });
  });
  await page.goto(base + "/vms/vm-02");
  await missing.waitFor();
  await accessible("details without the mouse");
  await add.click();
  await page.getByRole("dialog").getByRole("button", { name: "补上鼠标设置" }).click();
  await page.getByText("鼠标设置已补上").waitFor();
  await missing.waitFor({ state: "detached" });
  assert.deepEqual(posted, [{ confirm: "", changes: [{ op: "consolePointer" }] }]);
  console.log("Console page: entry points, states, picture, keys, pointer, mouse settings, scaling, resolution and accessibility ok");
} finally {
  await browser.close();
  for (const server of servers) server.kill();
  helper.close();
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
