// The overview as each account arranges it: the picker, picking up and putting down with mouse, touch
// and keyboard, widths, removing, the default, what is saved and for whom, and the cards that do
// something or show another page's state. Starts its own panel; forwards, services and lights are stubbed in the page, so nothing
// on this host is switched and no wake packet leaves it. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import path from "node:path";
import { accessible, shots, withPanel } from "./fixture.mjs";
import { fillLogin } from "./signin.mjs";

const standard = ["figures", "trend", "network", "storage", "vm-summary", "vm-usage"];

await withPanel(8850, async ({ page, base, password }) => {
  page.setDefaultTimeout(8000);
  const sent = [];
  let elevated = false;
  const stub = async (target) => {
    const forwards = [
      { id: "a1", name: "SSH", protocol: "tcp", listenIp: "0.0.0.0", listenPort: 2222, targetIp: "192.0.2.20", targetPort: 22, enabled: true, listenCode: "", clients: [] },
      { id: "b2", name: "", protocol: "udp", listenIp: "0.0.0.0", listenPort: 5353, targetIp: "192.0.2.21", targetPort: 53, enabled: false, listenCode: "", clients: [] },
    ];
    const lights = [
      { id: 0, name: "Board", vendor: "", type: "motherboard", location: "", modes: ["Direct", "Breathing"], mode: "Breathing", zones: [], colors: ["#0000ff"], tested: true, saved: null },
      { id: 1, name: "Strip", vendor: "", type: "ledstrip", location: "", modes: ["Direct"], mode: "Direct", zones: [], colors: ["#ff8800"], tested: true, saved: { action: "color", color: "#ff8800" } },
    ];
    const services = [
      { name: "nginx", description: "", state: "running", start: "auto", allowed: true },
      { name: "cron", description: "", state: "running", start: "auto", allowed: false },
    ];
    const answer = (route, body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify({ schemaVersion: 1, ...body }) });
    /** Like the server: a change asks for the password first, once. */
    const guarded = (route, run) => {
      if (!elevated) return answer(route, { error: "elevationRequired" }, 403);
      sent.push(route.request().method() + " " + new URL(route.request().url()).pathname + " " + route.request().postData());
      run?.(JSON.parse(route.request().postData()));
      return answer(route, {});
    };
    await target.route(/\/api\/v1\/elevate$/, (route) => {
      elevated = true;
      return answer(route, {});
    });
    await target.route(/\/api\/v1\/forwards(\/.*)?$/, (route) => {
      const one = forwards.find((f) => route.request().url().endsWith("/" + f.id));
      return one ? guarded(route, (body) => (one.enabled = body.enabled)) : answer(route, { addresses: [], defaultAddress: "", forwards });
    });
    await target.route(/\/api\/v1\/rgb(\/\d+)?$/, (route) => {
      const one = route.request().url().match(/rgb\/(\d+)$/);
      return one ? guarded(route, (body) => (lights[one[1]].saved = body)) : answer(route, { available: true, devices: lights, tested: [], alert: {} });
    });
    await target.route(/\/api\/v1\/admin\/services(\/.*)?$/, (route) => (route.request().method() === "POST" ? guarded(route) : answer(route, { services, logs: true })));
    await target.route(/\/api\/v1\/schedules\/wake$/, (route) => guarded(route));
    // The pages behind the cards that only show something; states replaces what they answer.
    for (const [url, name] of [["alerts", "alerts"], ["schedules", "schedules"], ["operations", "operations"], ["admin/wireguard", "wireguard"], ["peers", "peers"]])
      await target.route((u) => u.pathname === "/api/v1/" + url, (route) => (states[name] ? answer(route, states[name]) : route.fulfill({ status: 500, body: "{}" })));
  };
  const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();
  const task = (id, name, more) => ({ id, name, kind: "wol", mac: "aa:bb:cc:dd:ee:02", at: "08:00", days: [1], enabled: true, ...more });
  const states = {
    alerts: { channels: [], active: [{ key: "disk", severity: "critical", title: "磁盘 / 快满了", detail: "", since: ago(30) }], history: [] },
    schedules: {
      // The host's clock is far ahead of the browser's: its days count, not the browser's.
      now: "2026-12-18T06:30:00+14:00",
      next: { a: "2026-12-25T06:00:00+14:00", b: "2026-12-18T08:00:00+14:00", c: "2026-12-19T00:15:00+14:00", d: "2026-12-21T23:59:00+14:00" },
      tasks: [task("a", "下周", { at: "06:00" }), task("b", "早班", { kind: "vm", vmId: "1", vmName: "Atlas Linux", action: "on" }), task("c", "夜里", { at: "00:15" }), task("d", "周一晚", { at: "23:59" }), task("e", "停用的", { enabled: false })],
    },
    operations: {
      entries: Array.from({ length: 12 }, (_, i) => ({ at: ago(i + 1), client: "192.0.2.9", user: "admin", ...(i === 2 ? { kind: "login" } : { kind: "power", vm: "Machine " + i, action: "on" }), result: i === 1 ? "timeout" : "ok" })),
    },
    wireguard: {
      installed: true, qr: true, resolvconf: true,
      interfaces: [
        { name: "wg0", managed: true, dns: [], routes: [], extra: [], gateway: null, active: true, enabled: true, peers: [ago(1), ago(60), null].map((lastHandshake, i) => ({ publicKey: "k" + i, address: "", disabled: i === 2, lastHandshake, received: 0, sent: 0 })) },
        { name: "wg1", managed: true, dns: [], routes: [], extra: [], gateway: null, active: false, enabled: false, peers: [] },
      ],
      clients: [{ name: "office", managed: true, addresses: [], dns: [], peer: null, fullTunnel: false, active: true, enabled: true, status: { lastHandshake: ago(1), received: 0, sent: 0 } }],
    },
    peers: {
      peers: [
        { id: "p1", name: "nas", url: "https://192.0.2.30:8780", fingerprint: "ab", pairedAt: ago(9000), online: true, status: { name: "nas", version: "", cpu: 12, memory: 40, disk: 71.5, gpus: [], vms: [], alerts: [{ severity: "warning", title: "x" }] } },
        { id: "p2", name: "lab", url: "https://192.0.2.31:8780", fingerprint: "cd", pairedAt: ago(9000), online: false, lastSeen: ago(90) },
      ],
    },
  };
  await stub(page);
  await page.goto(base + "/");

  const cards = () => page.locator("[data-card]").evaluateAll((all) => all.map((el) => el.dataset.card));
  const saved = () => page.evaluate(async () => (await fetch("/api/v1/overview")).json());
  const button = (name, exact = true) => page.getByRole("button", { name, exact });
  const card = (id) => page.locator(`[data-card="${id}"]`);
  const bar = page.getByRole("group", { name: "放置组件" });
  const picker = page.getByRole("dialog", { name: "添加组件" });
  const shot = async (name) => shots && (await page.waitForTimeout(450), await page.screenshot({ path: path.join(shots, name + ".png") }));
  /** The card has stopped gliding, so its place can be measured. */
  const still = () => page.waitForFunction(() => document.getAnimations().every((a) => a.effect?.getComputedTiming().iterations === Infinity || a.playState !== "running"));
  const centre = async (id) => {
    await still();
    await card(id).scrollIntoViewIfNeeded();
    const r = await card(id).boundingBox();
    return { x: r.x + r.width / 2, y: r.y + Math.min(r.height / 2, 200), r };
  };
  const expectCards = async (list, why) => {
    await page.waitForFunction((want) => [...document.querySelectorAll("[data-card]")].map((el) => el.dataset.card).join() === want, list.join()).catch(() => {});
    assert.deepEqual(await cards(), list, why);
  };

  // Without an arrangement of one's own, the page is as it always was.
  await card("vm-usage").waitFor();
  await expectCards(standard, "the default layout");
  assert.equal((await saved()).widgets, null);
  const [trend, net] = [await card("trend").boundingBox(), await card("network").boundingBox()];
  assert(Math.abs(trend.y - net.y) < 1 && Math.abs(trend.height - net.height) < 1, "both chart cards stand beside each other and end level");
  assert.equal(await button("拿起", false).count(), 0, "no tools outside editing");
  await shot("arrange-default");

  // Editing starts and ends on request; its own controls rest meanwhile.
  await button("编辑视图").click();
  assert(await button("添加组件").evaluate((el) => el === document.activeElement), "the keyboard goes on in the tools");
  assert(await card("network").locator(".ov-body").evaluate((el) => el.inert));
  await accessible(page, "arrange-edit");

  // The picker: groups like the sidebar's, a search, the lamp over one card, keys, Escape.
  await button("添加组件").click();
  await picker.waitFor();
  assert.deepEqual(await picker.getByRole("group", { name: "按功能查看" }).getByRole("button").allInnerTexts(), ["常用", "宿主机", "虚拟化", "网络", "系统"]);
  assert.equal(await picker.locator("[data-pick]").count(), 16);
  const underLamp = () =>
    page.waitForFunction(() => {
      const mid = (el) => ((r) => r.left + r.width / 2)(el.getBoundingClientRect());
      return Math.abs(mid(document.querySelector(".ov-track .lit")) - mid(document.querySelector(".ov-beam"))) < 3;
    });
  await underLamp();
  const first = await picker.locator(".lit").boundingBox();
  assert(Math.abs(first.x + first.width / 2 - 640) < 3, "the first suggestion opens in the middle");
  if (shots) await page.waitForTimeout(700);
  await shot("arrange-picker");
  // What the page has already is only shown: neither a click, nor the button, nor Enter adds it again.
  assert.deepEqual(await picker.locator("[data-pick][aria-disabled]").evaluateAll((all) => all.map((el) => el.dataset.pick).sort()), [...standard].sort());
  assert.equal(await picker.locator(".lit").getAttribute("data-pick"), "alerts", "the light starts on a card that can be added");
  await picker.getByLabel("添加组件").fill("每个卷");
  await picker.getByRole("button", { name: "存储已在概览：" }).click({ force: true });
  const taken = picker.getByRole("button", { name: "“存储”已在概览", exact: true });
  assert.equal(await taken.getAttribute("aria-disabled"), "true");
  await taken.click({ force: true });
  await picker.getByLabel("添加组件").press("Enter");
  await page.waitForTimeout(300);
  assert(await picker.isVisible(), "it stays open");
  assert.equal(await page.locator(".ov-ghost").count(), 0, "nothing is in the hand");
  assert.notEqual(await taken.evaluate((el) => getComputedStyle(el).backgroundColor), await button("完成").evaluate((el) => getComputedStyle(el).backgroundColor), "it does not look like something to press");
  await shot("arrange-picker-taken");
  await accessible(page, "arrange-picker");
  await picker.getByLabel("添加组件").fill("");
  await picker.getByRole("button", { name: "常用", exact: true }).click();
  await picker.locator('.lit[data-pick="alerts"]').waitFor();
  await picker.getByRole("button", { name: "网络", exact: true }).click();
  await picker.locator('.lit[data-pick="forwards"]').waitFor();
  await underLamp();
  assert.equal(await picker.locator(".lit").getAttribute("data-pick"), "forwards", "it keeps the light on its way to the middle");
  await picker.getByLabel("添加组件").fill("唤醒");
  assert.deepEqual(await picker.locator("[data-pick]").evaluateAll((all) => all.map((el) => el.dataset.pick)), ["wake"]);
  assert(await picker.getByRole("button", { name: "宿主机", exact: true }).isDisabled(), "a group without a match cannot be chosen");
  await picker.getByLabel("添加组件").fill("没有这种");
  await picker.getByText("没有匹配的组件").waitFor();
  await picker.getByLabel("添加组件").fill("");
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("Escape");
  await picker.waitFor({ state: "detached" });
  assert(await button("添加组件").evaluate((el) => el === document.activeElement), "Escape leads back to the button");
  await expectCards(standard);

  // Pick by click, put down on a card: the new one takes its place, that one moves back by one.
  await button("添加组件").click();
  await picker.getByLabel("添加组件").fill("开机");
  await page.waitForTimeout(500);
  await picker.locator('[data-pick="vm-power"]').click();
  await picker.waitFor({ state: "detached" });
  await bar.getByText("放到最后").waitFor();
  assert(await page.locator(".ov-ghost").isVisible(), "the card is in the hand");
  let at = await centre("trend");
  await page.mouse.move(at.x - 5, at.y, { steps: 4 });
  await page.mouse.move(at.x, at.y);
  await bar.getByText("放在“最近 5 分钟”的位置，它往后让一位").waitFor();
  assert.match(await card("trend").evaluate((el) => getComputedStyle(el).animationName), /ov-shake/, "the card to be replaced shakes too");
  await shot("arrange-hand");
  await page.mouse.click(at.x, at.y);
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-summary", "vm-usage"], "a new card takes the place");

  // Press, drag, release on another card: they swap. At its edge: in between.
  at = await centre("network");
  let to = await centre("trend");
  at = await centre("network");
  await page.mouse.move(at.x, at.r.y + 30);
  await page.mouse.down();
  await page.mouse.move(at.x - 40, at.y - 30, { steps: 3 });
  await page.mouse.move(to.x, to.y, { steps: 6 });
  await bar.getByText("和“最近 5 分钟”交换位置").waitFor();
  await page.mouse.up();
  await expectCards(["figures", "vm-power", "network", "trend", "storage", "vm-summary", "vm-usage"], "dragging swaps");
  // Click, move, click does the same.
  at = await centre("trend");
  await page.mouse.click(at.x, at.r.y + 30);
  await bar.getByText("移到一个组件上").waitFor();
  to = await centre("network");
  await page.mouse.move(to.r.x + 60, to.y);
  await page.mouse.move(to.r.x + 8, to.y, { steps: 3 });
  await bar.getByText("放到“网络”前面").waitFor();
  await page.mouse.click(to.r.x + 8, to.y);
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-summary", "vm-usage"], "the edge puts it in between");

  // Gaps: between two cards of a row, between two rows and at the rim of a card; next to itself means back.
  /** Middle of the gap after card a: to its right, or below it. */
  const gap = async (a, b, below) => {
    await centre(below ? b : a); // a card above may be taller than the window, on a host with many addresses
    const [p, q] = [await card(a).boundingBox(), await card(b).boundingBox()];
    return below ? { x: p.x + p.width / 3, y: (p.y + p.height + q.y) / 2 } : { x: (p.x + p.width + q.x) / 2, y: p.y + 60 };
  };
  const pickUp = async (id) => {
    const c = await centre(id);
    await page.mouse.click(c.r.x + 30, c.r.y + 30); // its name, not a button
    await bar.waitFor();
  };
  await pickUp("storage");
  let g = await gap("vm-power", "trend");
  await page.mouse.move(g.x, g.y, { steps: 5 });
  await bar.getByText("放到“最近 5 分钟”前面").waitFor();
  await page.mouse.click(g.x, g.y);
  await expectCards(["figures", "vm-power", "storage", "trend", "network", "vm-summary", "vm-usage"], "in the gap of a row");
  await pickUp("storage");
  g = await gap("network", "vm-summary", true);
  await page.mouse.move(g.x, g.y, { steps: 5 });
  await bar.getByText("插到“虚拟机概况”上面").waitFor();
  await still();
  const line = await card("vm-summary").evaluate((el) => [parseFloat(getComputedStyle(el, "::after").width), el.parentElement.clientWidth]);
  assert(Math.abs(line[0] - line[1]) < 3, "the bar runs along the row: " + line);
  await shot("arrange-gap");
  await page.mouse.click(g.x, g.y);
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-summary", "vm-usage"], "in the gap between two rows");
  await pickUp("storage");
  g = await gap("storage", "vm-summary", true);
  await page.mouse.move(g.x, g.y, { steps: 5 });
  await bar.getByText("放回原处").waitFor();
  // Dragged, with the rim of a card in place of the gap: above both cards of its row.
  await page.keyboard.press("Escape");
  await bar.waitFor({ state: "detached" });
  at = await centre("vm-usage");
  await page.mouse.move(at.x, at.r.y + 30);
  await page.mouse.down();
  await page.mouse.move(at.x, at.r.y - 40, { steps: 3 });
  await card("network").scrollIntoViewIfNeeded();
  const r2 = await card("network").boundingBox();
  await page.mouse.move(r2.x + r2.width / 2, r2.y + 8, { steps: 6 });
  const above = (await bar.getByText("插到“").innerText()).match(/“(.+)”/)[1];
  await page.mouse.up();
  await bar.waitFor({ state: "detached" });
  const now = await cards();
  const nameOf = (id) => card(id).locator(".ov-tools > strong").innerText();
  assert.equal(await nameOf(now[now.indexOf("vm-usage") + 1]), above, "it went where the words said");
  assert.equal(new Set(now).size, now.length);
  await pickUp("vm-usage");
  await page.locator("[data-end]").scrollIntoViewIfNeeded();
  await page.locator("[data-end]").click({ position: { x: 20, y: 20 } });
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-summary", "vm-usage"], "back to the end");

  // A right-click lets go: a card of the page stays where it was, also while it is dragged; a new one is dropped.
  const order = await cards();
  // Clear of the bars at the top and the bottom.
  await card("trend").evaluate((el) => el.scrollIntoView({ block: "center" }));
  await page.evaluate(() => addEventListener("contextmenu", (e) => setTimeout(() => (window.menus = [...(window.menus ?? []), e.defaultPrevented]))));
  await pickUp("trend");
  to = await centre("vm-power");
  await page.mouse.move(to.x, to.y, { steps: 3 });
  await bar.getByText("交换位置").waitFor();
  await page.mouse.click(to.x, to.y, { button: "right" });
  await bar.waitFor({ state: "detached" });
  await expectCards(order, "right-click puts it back");
  at = await centre("trend");
  await page.mouse.move(at.r.x + 30, at.r.y + 30);
  await page.mouse.down();
  await page.mouse.move(to.x, to.y, { steps: 4 });
  await page.mouse.down({ button: "right" });
  await page.mouse.up({ button: "right" });
  await bar.waitFor({ state: "detached" });
  await page.mouse.up();
  await expectCards(order, "also in the middle of a drag");
  await button("添加组件").click();
  await picker.getByLabel("添加组件").fill("唤醒");
  await page.waitForTimeout(500);
  await picker.locator('[data-pick="wake"]').click();
  await picker.waitFor({ state: "detached" });
  await page.mouse.click(to.x, to.y, { button: "right" });
  await bar.waitFor({ state: "detached" });
  assert.equal(await page.locator(".ov-ghost").count(), 0);
  await expectCards(order, "a new card is dropped");
  await page.mouse.click(to.x, to.y, { button: "right" });
  await page.waitForFunction(() => window.menus?.length === 4);
  assert.deepEqual(await page.evaluate(() => window.menus), [true, true, true, false], "the browser's menu only stays away while a card is held");

  // Keyboard: pick up, choose with the arrows, Escape puts back, Enter puts down; ↑ and ↓ move by one.
  await button("拿起 存储").focus();
  await page.keyboard.press("Enter");
  assert(await bar.getByRole("button", { name: "取消" }).evaluate((el) => el === document.activeElement));
  await page.keyboard.press("ArrowUp");
  await bar.getByText("和“网络”交换位置").waitFor();
  await page.keyboard.press("Escape");
  await bar.waitFor({ state: "detached" });
  assert(await button("拿起 存储").evaluate((el) => el === document.activeElement), "the focus returns to the card");
  await page.keyboard.press("Enter");
  await page.keyboard.press("ArrowUp");
  await bar.getByRole("button", { name: "放在这里" }).focus();
  await page.keyboard.press("Enter");
  await expectCards(["figures", "vm-power", "trend", "storage", "network", "vm-summary", "vm-usage"], "the keyboard swaps");
  await button("存储 往后移").focus();
  await page.keyboard.press("Enter");
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-summary", "vm-usage"]);
  assert(await button("存储 往后移").evaluate((el) => el === document.activeElement), "the focus moves with the card");
  await page.getByText("“存储”现在排第 5，共 7 个。").waitFor({ state: "attached" });
  assert(await button("关键数字 往前移").isDisabled());

  // Widths: a short row is filled by its last card.
  await page.getByRole("group", { name: "虚拟机 的宽度" }).getByRole("button", { name: "窄" }).click();
  await still();
  const row = await Promise.all(["vm-power", "trend", "network"].map((id) => card(id).boundingBox()));
  assert(row[1].y === row[0].y && row[2].y > row[0].y, "narrow and half share a row, the next card starts a new one");
  assert(row[1].width > row[0].width * 1.8, "the last card of the row takes the rest");

  // Removing asks first.
  await button("移走 虚拟机概况").click();
  const ask = page.getByRole("dialog", { name: "移走“虚拟机概况”？" });
  await accessible(page, "arrange-remove");
  await ask.getByRole("button", { name: "取消" }).click();
  assert.equal(await card("vm-summary").count(), 1, "“cancel” keeps it");
  await button("移走 虚拟机概况").click();
  await ask.getByRole("button", { name: "移走" }).click();
  await expectCards(["figures", "vm-power", "trend", "network", "storage", "vm-usage"], "removed after the question");
  assert(await button("添加组件").evaluate((el) => el === document.activeElement), "the keyboard goes on in the tools");

  // Cancel forgets all of it; nothing was sent so far.
  await button("取消").click();
  await expectCards(standard, "cancelled");
  assert(await button("编辑视图").evaluate((el) => el === document.activeElement));
  assert.equal((await saved()).widgets, null);

  // Every card that does something, added with Enter in the search and the button of the bar.
  await button("编辑视图").click();
  for (const name of ["开机", "唤醒", "转发", "系统服务", "灯光"]) {
    await button("添加组件").click();
    await picker.getByLabel("添加组件").fill(name);
    await page.waitForTimeout(100);
    await page.keyboard.press("Enter");
    await picker.waitFor({ state: "detached" });
    await bar.getByRole("button", { name: "放在这里" }).click();
    await bar.waitFor({ state: "detached" });
  }
  const mine = [...standard, "vm-power", "wake", "forwards", "services", "lights"];
  await expectCards(mine);
  await button("完成").click();
  await page.getByText("布局已保存。").waitFor();
  assert.deepEqual((await saved()).widgets.map((w) => w.id), mine);
  await page.reload();
  await card("lights").waitFor();
  await expectCards(mine, "kept over a reload");

  // The actions, with the confirmations of their own pages. The password is asked for once.
  const confirm = page.locator("dialog.confirm[open]");
  await card("forwards").getByRole("button", { name: "停用 SSH" }).click();
  await confirm.getByLabel("密码").fill("any");
  await confirm.getByRole("button", { name: "确认" }).click();
  await card("forwards").getByRole("button", { name: "启用 SSH" }).waitFor();
  await card("forwards").getByRole("button", { name: "启用 UDP 5353" }).waitFor();
  await card("services").getByRole("button", { name: "重启 nginx" }).click();
  assert.equal(await card("services").getByText("cron").count(), 0, "only the services on the list");
  await confirm.getByRole("button", { name: "重启" }).click();
  await page.getByText("已重启 nginx。").waitFor();
  // Lights go out together and come back as they were.
  await card("lights").getByRole("button", { name: "关灯 全部灯光" }).click();
  await card("lights").getByRole("button", { name: "开灯 全部灯光" }).click();
  await card("lights").getByRole("button", { name: "关灯 全部灯光" }).waitFor();
  // Devices to wake: a wrong address is refused, a saved one is kept for the account.
  await card("wake").getByRole("button", { name: "管理设备" }).click();
  const devices = page.getByRole("dialog", { name: "常用唤醒设备" });
  await devices.getByLabel("名称").fill("书房电脑");
  await devices.getByLabel("MAC 地址").fill("aa-bb");
  await devices.getByRole("button", { name: "添加", exact: true }).click();
  await devices.getByText("MAC 地址要写成").waitFor();
  await devices.getByLabel("MAC 地址").fill("AA-BB-CC-DD-EE-01");
  await devices.getByRole("button", { name: "添加", exact: true }).click();
  await devices.getByText("aa:bb:cc:dd:ee:01").waitFor();
  await accessible(page, "arrange-devices");
  await devices.getByRole("button", { name: "关闭" }).click();
  await card("wake").getByRole("button", { name: "唤醒 书房电脑" }).click();
  await page.getByText("已给 书房电脑 发送唤醒包。").waitFor();
  assert.deepEqual(sent, [
    'PUT /api/v1/forwards/a1 {"enabled":false}',
    'POST /api/v1/admin/services/nginx {"action":"restart"}',
    'PUT /api/v1/rgb/0 {"action":"off"}',
    'PUT /api/v1/rgb/1 {"action":"off"}',
    'PUT /api/v1/rgb/0 {"action":"mode","mode":"Breathing"}',
    'PUT /api/v1/rgb/1 {"action":"color","color":"#ff8800"}',
    'POST /api/v1/schedules/wake {"mac":"aa:bb:cc:dd:ee:01"}',
  ]);
  // Shutting a machine down asks as on its own page (the mock's machines only).
  const off = card("vm-power").getByRole("button", { name: "正常关机" }).first();
  await off.click();
  await confirm.getByText("正常关机 ·").waitFor();
  await confirm.getByRole("button", { name: "取消" }).click();
  await accessible(page, "arrange-quick");

  // The cards that only show something: the state of the other page, in its words, with the way there.
  const mineAgain = (await saved()).widgets;
  const put = (widgets) => page.evaluate((body) => fetch("/api/v1/overview/layout", { method: "PUT", headers: { "Content-Type": "application/json" }, body }).then((r) => r.status), JSON.stringify({ widgets }));
  assert.equal(await put([["alerts", "narrow"], ["schedules", "narrow"], ["wireguard", "narrow"], ["operations", "half"], ["peers", "half"]].map(([id, size]) => ({ id, size }))), 200);
  await page.reload();
  const lines = async (id, count) => {
    await page.waitForFunction(([id, count]) => document.querySelectorAll(`[data-card="${id}"] .ov-list li`).length === count, [id, count]);
    return card(id).locator(".ov-list li").evaluateAll((all) => all.map((li) => li.innerText.replace(/\s+/g, " ")));
  };
  assert.match((await lines("alerts", 1))[0], /^磁盘 \/ 快满了 严重 自 \d/);
  assert.deepEqual(await lines("schedules", 4), ["早班 今天 08:00 · 开机 · Atlas Linux", "夜里 明天 00:15 · 唤醒 aa:bb:cc:dd:ee:02", "周一晚 周一 23:59 · 唤醒 aa:bb:cc:dd:ee:02", "下周 周五 12/25 06:00 · 唤醒 aa:bb:cc:dd:ee:02"]);
  const tunnels = await lines("wireguard", 3);
  assert.deepEqual(tunnels.slice(0, 2), ["wg0 运行中 2 个用户，1 个在线", "wg1 已停止"]);
  assert.match(tunnels[2], /^office 已连接 最近握手 /);
  const nodes = await lines("peers", 2);
  assert.match(nodes[0], /^nas 在线 · 1 条告警 CPU 12\.0% · 内存 40\.0% · 硬盘 71\.5% 打开面板$/);
  assert.match(nodes[1], /^lab 失联 最后联系 [^—]+$/);
  assert.equal(await card("peers").getByRole("link", { name: "打开 nas 的面板" }).getAttribute("href"), "https://192.0.2.30:8780");
  const done = await lines("operations", 8);
  assert.match(done[0], /Machine 0 .*admin$/);
  assert.match(done[2], /^登录 \d/, "said once");
  assert.equal(await card("operations").locator(".pill").count(), 1, "only what went wrong is marked");
  assert.deepEqual(await page.locator(".ov-quick .listHead a").evaluateAll((all) => all.map((a) => a.getAttribute("href"))), ["/alerts", "/schedules", "/wireguard", "/operations", "/peers"]);
  await accessible(page, "arrange-view");
  // The picker shows their first lines.
  await button("编辑视图").click();
  await button("添加组件").click();
  await picker.locator('[data-pick="schedules"]').getByText("早班").waitFor();
  await picker.locator('[data-pick="peers"]').getByText("nas").waitFor();
  await page.keyboard.press("Escape");
  await picker.waitFor({ state: "detached" });
  await button("取消").click();
  // Nothing to show, and nothing to read.
  Object.assign(states, { alerts: { channels: [], active: [], history: [{ key: "cpu", severity: "warning", title: "CPU 偏高", detail: "", since: ago(90), kind: "resolved", at: ago(80), delivered: 0, failed: 0 }] }, schedules: { tasks: [], now: ago(0), next: {} }, operations: { entries: [] }, wireguard: { ...states.wireguard, interfaces: [], clients: [] }, peers: null });
  await page.reload();
  await card("alerts").getByText("没有活动告警").waitFor();
  await card("alerts").getByText("最近一次：CPU 偏高").waitFor();
  await card("schedules").getByText("没有等待运行的计划。").waitFor();
  await card("operations").getByText("尚无记录").waitFor();
  await card("wireguard").getByText("还没有接口。").waitFor();
  await card("peers").locator(".empty").waitFor();
  assert.notEqual(await card("peers").locator(".empty").innerText(), "还没有配对的节点。", "an error is not an empty list");
  await shot("arrange-view-empty");
  await put(mineAgain);
  await page.reload();
  await card("lights").waitFor();

  // The layout belongs to the account: another browser has it, another account does not.
  const elsewhere = await page.context().browser().newContext({ locale: "zh-CN", viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
  const phone = await elsewhere.newPage();
  await stub(phone);
  await phone.goto(base + "/");
  await fillLogin(phone, password);
  await phone.getByRole("button", { name: "登录" }).click();
  await phone.locator('[data-card="lights"]').waitFor();
  await phone.getByText("书房电脑").waitFor();
  // Touch: tap to pick up, tap the place. One column, so no widths.
  await phone.getByRole("button", { name: "编辑视图" }).tap();
  assert.equal(await phone.locator(".ov-tools .segments").first().isVisible(), false);
  await phone.getByRole("button", { name: "拿起 关键数字" }).tap();
  const hand = phone.getByRole("group", { name: "放置组件" });
  await hand.getByText("移到一个组件上").waitFor();
  if (shots) await phone.waitForTimeout(500), await phone.screenshot({ path: path.join(shots, "arrange-phone.png") });
  await phone.locator('[data-card="trend"]').scrollIntoViewIfNeeded();
  await phone.waitForTimeout(400);
  const r = await phone.locator('[data-card="trend"]').boundingBox();
  await phone.touchscreen.tap(r.x + r.width / 2, Math.max(r.y, 80) + 100);
  await hand.waitFor({ state: "detached" });
  assert.deepEqual((await phone.locator("[data-card]").evaluateAll((all) => all.map((el) => el.dataset.card))).slice(0, 2), ["trend", "figures"]);
  assert(await phone.evaluate(() => document.documentElement.scrollWidth <= innerWidth), "the phone page does not scroll sideways");
  await elsewhere.close();

  // With less motion nothing shakes, and the text says the same.
  await page.emulateMedia({ reducedMotion: "reduce" });
  await button("编辑视图").click();
  await button("拿起 存储").focus();
  await page.keyboard.press("Enter");
  await page.keyboard.press("ArrowDown");
  await bar.getByText("和“虚拟机概况”交换位置").waitFor();
  assert.equal(await card("vm-summary").evaluate((el) => getComputedStyle(el).animationName), "none");
  await page.keyboard.press("Escape");
  await page.emulateMedia({ reducedMotion: null });

  // The default comes back, and is saved as "no arrangement"; the devices stay.
  await button("恢复默认").click();
  await expectCards(standard);
  await button("完成").click();
  await page.getByRole("button", { name: "编辑视图" }).waitFor();
  const after = await saved();
  assert.equal(after.widgets, null);
  assert.equal(after.devices.length, 1);

  console.log("Arranging: picker, mouse, keyboard, touch, widths, removing, saving per account, quick cards, view-only cards and accessibility passed");
});
