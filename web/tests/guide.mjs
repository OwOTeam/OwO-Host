// The first-use guide: levels, what they hide, the tours and what is kept on the server. Starts its
// own panel with accounts that are new to it. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import path from "node:path";
import { accessible, shots, withPanel } from "./fixture.mjs";
import { fillLogin } from "./signin.mjs";

const basic = ["宿主机概览", "告警", "设备", "系统健康", "虚拟机", "操作记录", "设置", "软件更新"];

await withPanel(
  8846,
  async ({ page, base, password }) => {
    page.setDefaultTimeout(8000); // everything here answers at once; a failure should not wait half a minute
    const nav = page.getByRole("navigation", { name: "页面导航" });
    const links = () => nav.getByRole("link").allInnerTexts();
    const profile = () => page.evaluate(async () => (await fetch("/api/v1/guide")).json());
    const choose = page.getByRole("dialog", { name: "选择适合你的等级" });
    const tour = page.locator("dialog.tour");
    const shot = async (name) => shots && (await page.waitForTimeout(400), await page.screenshot({ path: path.join(shots, name + ".png") }));
    const writes = [];
    page.on("request", (r) => r.method() !== "GET" && writes.push(r.method() + " " + new URL(r.url()).pathname));

    /** Goes through a tour and checks that each step lights up something and its text can be read. */
    const walk = async (label) => {
      const seen = [];
      for (;;) {
        const title = await tour.getByRole("heading").innerText();
        seen.push(title);
        await page.locator(`dialog.tour[data-lit="${seen.length}"]`).waitFor();
        await page.waitForFunction(() => {
          const inside = (r) => r.left >= 0 && r.top >= 0 && r.right <= innerWidth + 1 && r.bottom <= innerHeight + 1;
          const light = document.querySelector(".tour-light").getBoundingClientRect();
          const card = document.querySelector(".tour-card").getBoundingClientRect();
          return light.width > 20 && light.height > 20 && inside(light) && inside(card);
        });
        await shot(`${label}-${seen.length}`);
        const done = tour.getByRole("button", { name: "完成" });
        if (await done.count()) return done.click().then(() => seen);
        await tour.getByRole("button", { name: "下一步" }).click();
      }
    };

    // The first step: how the panel looks. A click applies at once, and the choice stays.
    const welcome = page.getByRole("dialog", { name: "欢迎使用 OwO! Host" });
    await welcome.waitFor();
    const root = (key) => page.evaluate((name) => document.documentElement.dataset[name], key);
    assert(await welcome.getByRole("radio", { name: "经典" }).isChecked());
    await welcome.getByRole("radio", { name: "玻璃" }).check();
    assert.equal(await root("interface"), "glass");
    await welcome.getByLabel("外观").selectOption("dark");
    assert.equal(await root("theme"), "dark");
    await welcome.getByLabel("外观").selectOption("system");
    await welcome.getByLabel("语言").waitFor();
    await accessible(page, "guide-welcome");
    await welcome.getByRole("radio", { name: "经典" }).check();
    await welcome.getByRole("button", { name: "下一步" }).click();

    // The next one spells out every level; Standard is chosen until told otherwise.
    await choose.waitFor();
    assert.equal(await choose.getByRole("radio").count(), 3);
    assert(await choose.getByRole("radio", { name: "标准" }).isChecked());
    for (const text of ["查看、开机、正常关机、重启，打开控制台", "新建、修改、快照、强制关机、删除", "修改放行和拒绝规则"]) await choose.getByText(text).waitFor();
    await accessible(page, "guide-levels");

    // Basic: the tour shows its functions on the real pages and changes nothing.
    await choose.getByRole("radio", { name: "基础" }).check();
    writes.length = 0;
    await choose.getByRole("button", { name: "下一步" }).click();
    await tour.waitFor();
    assert.deepEqual(await walk("tour-basic"), ["先看主机的状态", "出了问题先看告警", "虚拟机都在这里", "在这里开机和关机", "谁做过什么，都有记录", "让面板主动通知你", "随时可以改"]);
    const summary = page.getByRole("dialog", { name: "重点功能看完了" });
    await summary.getByText("已连接，找到").waitFor();
    await summary.getByText("还没有渠道，出问题时不会通知你。").waitFor();
    await accessible(page, "guide-summary");
    assert.deepEqual(writes.filter((w) => w !== "PUT /api/v1/guide"), [], "the tour changes nothing");

    // Going on shows the higher levels' pages and leaves the account at Basic.
    await summary.getByRole("button", { name: "继续了解高级功能" }).click();
    const more = await walk("tour-advanced");
    for (const title of ["新建虚拟机从这里开始", "让虚拟机按时开关", "大改之前先拍快照", "查看进程和服务", "把端口转给另一台设备", "分配别人的权限", "需要时再打开"]) assert(more.includes(title), `${title}: ${more}`);
    assert.deepEqual(writes.filter((w) => w !== "PUT /api/v1/guide"), [], "nor does the advanced one");
    assert.deepEqual(await profile(), { schemaVersion: 1, tier: "basic", done: true, ignoreVmware: false, lookSeen: true });
    assert.deepEqual(await links(), basic);

    // Basic keeps to looking and clean power actions.
    await page.goto(base + "/vms");
    await page.locator(".vm-list").waitFor();
    assert.equal(await page.getByRole("link", { name: "新建虚拟机" }).count(), 0);
    assert.equal(await page.getByRole("button", { name: "新建分类" }).count(), 0);
    const running = page.locator("tr.row", { hasText: "运行中" }).first();
    await running.locator(".vm-more").click();
    const items = await page.getByRole("menuitem").allInnerTexts();
    assert(items.includes("重启") && items.includes("控制台"), String(items));
    for (const hidden of ["强制关机", "挂起", "暂停", "快照"]) assert(!items.some((i) => i.includes(hidden)), `${hidden}: ${items}`);
    await page.keyboard.press("Escape");
    await page.goto(base + "/settings?part=danger");
    await page.getByText("只在“完整”等级里显示").waitFor();
    assert.equal(await page.getByRole("heading", { name: "监听地址" }).count(), 0);

    // A page above the level explains itself and can be shown for now.
    await page.goto(base + "/forwards");
    await page.getByRole("heading", { name: "当前等级没有显示这个页面" }).waitFor();
    await page.getByText("可能把内部服务开放给不该访问的人。").waitFor();
    await accessible(page, "guide-gate");
    await page.getByRole("button", { name: "仅显示此页" }).click();
    await page.getByRole("heading", { name: "添加端口转发" }).or(page.locator("#fwd-add")).first().waitFor();
    assert((await links()).some((l) => l.includes("端口转发") && l.includes("临时")), String(await links()));

    // One that is in use shows by itself, to look at only.
    await page.route("**/api/v1/ddns", async (route) => {
      const response = await route.fetch();
      const view = await response.json();
      await route.fulfill({ response, json: { ...view, tokenSet: true, records: [{ id: "a", zone: "example.com", name: "home.example.com", type: "A", enabled: true, proxied: false }] } });
    });
    await page.goto(base + "/ddns");
    await page.getByText("动态域名正在使用，所以会显示在这里。").waitFor();
    assert((await links()).some((l) => l.includes("动态域名") && l.includes("使用中")));
    const controls = page.locator("main :is(button, input, select)");
    assert((await controls.count()) > 0);
    for (const control of await controls.all()) assert(await control.isDisabled(), await control.evaluate((e) => e.outerHTML));
    await accessible(page, "guide-view-only");
    await page.unroute("**/api/v1/ddns");

    // The user menu switches the level, and another browser finds the same one without a guide.
    await page.goto(base + "/");
    await page.locator(".user-menu summary").click();
    await page.getByRole("button", { name: "等级：基础" }).click();
    await choose.getByRole("radio", { name: "完整" }).check();
    await choose.getByRole("button", { name: "保存等级" }).click();
    await page.locator(".toast").getByText("已切换到“完整”等级").waitFor();
    assert((await links()).includes("访问控制"));
    assert.equal(await page.getByRole("button", { name: /个功能未显示/ }).count(), 0);
    await page.goto(base + "/settings");
    await page.getByRole("link", { name: "危险区域" }).click();
    await page.getByRole("heading", { name: "监听地址" }).first().waitFor();
    const other = await (await page.context().browser().newContext({ locale: "zh-CN" })).newPage();
    await other.goto(base + "/");
    await fillLogin(other, password);
    await other.getByRole("button", { name: "登录" }).click();
    await other.getByRole("link", { name: "访问控制" }).waitFor();
    assert.equal(await other.getByRole("dialog").count(), 0);

    // Without VMware the levels and the tour are about the host; scheduled tasks wake devices.
    await page.route("**/api/v1/components", (route) => route.fulfill({ json: { schemaVersion: 1, components: [{ id: "vmware", installed: false, canInstall: false, packages: [] }] } }));
    await page.goto(base + "/");
    await nav.getByRole("link", { name: "计划任务" }).waitFor();
    await page.locator(".user-menu summary").click();
    await page.getByRole("button", { name: "新手引导" }).click();
    await welcome.getByRole("button", { name: "下一步" }).click();
    await choose.getByText("适合第一次管理主机的人：看状态和告警。").waitFor();
    await choose.getByText("定时唤醒设备").waitFor();
    for (const gone of ["定时开关虚拟机，唤醒设备", "新建、修改、快照、强制关机、删除"]) assert.equal(await choose.getByText(gone).count(), 0, gone);
    await choose.getByRole("button", { name: "下一步" }).click();
    const host = await walk("tour-host");
    assert(host.includes("按时唤醒设备") && !host.some((title) => title.includes("虚拟机")), String(host));
    await summary.getByRole("button", { name: "开始使用" }).click();
    await page.unroute("**/api/v1/components");

    // An account from before the interface styles hears about them once, on any browser, and can try them there.
    await page.evaluate(() => fetch("/api/v1/guide", { method: "PUT", body: JSON.stringify({ lookSeen: false }) }));
    await page.goto(base + "/");
    const news = page.getByRole("dialog", { name: "界面全面更新了" });
    await news.waitFor();
    await news.getByText("以后随时可以在右上角用户菜单的“界面”里切换").waitFor();
    await news.getByRole("radio", { name: "玻璃" }).check();
    assert.equal(await root("interface"), "glass");
    await accessible(page, "look-news");
    await news.getByRole("radio", { name: "经典" }).check();
    assert.equal(await root("interface"), "classic");
    const saved = page.waitForResponse((r) => r.url().endsWith("/api/v1/guide") && r.request().method() === "PUT");
    await news.getByRole("button", { name: "知道了" }).click();
    assert((await saved).ok());
    assert.equal((await profile()).lookSeen, true);
    await page.reload();
    await page.locator("main#overview").waitFor();
    await page.waitForTimeout(1000);
    assert.equal(await page.getByRole("dialog").count(), 0, "the notice comes once");

    // An ordinary account is offered only what its permissions reach; skipping leaves it at Standard.
    await page.evaluate(async (password) => {
      const send = (path, method, body) => fetch("/api/v1/" + path, { method, body: JSON.stringify(body) });
      await send("elevate", "POST", { password });
      const saved = await send("access", "PUT", { groups: [{ name: "ops", permissions: { monitor: "view", vms: "view", access: "none", system: "none" }, users: ["viewer"], systemGroups: [] }] });
      if (!saved.ok) throw Error(await saved.text());
    }, password);
    const viewer = await (await page.context().browser().newContext({ locale: "zh-CN", viewport: { width: 390, height: 800 }, reducedMotion: "reduce" })).newPage();
    await viewer.goto(base + "/");
    await fillLogin(viewer, password, "viewer");
    await viewer.getByRole("button", { name: "登录" }).click();
    const greeting = viewer.getByRole("dialog", { name: "欢迎使用 OwO! Host" });
    await greeting.getByRole("button", { name: "下一步" }).click();
    const asked = viewer.getByRole("dialog", { name: "选择适合你的等级" });
    await asked.waitFor();
    assert.equal(await asked.getByText("决定谁能登录、能用哪些功能").count(), 0);
    assert.equal(await asked.getByText("检查并安装新版本").count(), 0);
    // Back out by keyboard, then take the tour from the menu on a phone with reduced motion.
    await viewer.keyboard.press("Escape");
    await viewer.locator(".toast").getByText("已使用“标准”等级").waitFor();
    await viewer.reload();
    await viewer.locator("main#overview").waitFor();
    assert.equal(await viewer.getByRole("dialog").count(), 0, "the guide comes once");
    await viewer.locator(".user-menu summary").click();
    await viewer.getByRole("button", { name: "新手引导" }).click();
    await greeting.getByRole("button", { name: "下一步" }).click();
    await asked.getByRole("button", { name: "下一步" }).click();
    const step = viewer.locator("dialog.tour");
    for (let i = 0; i < 3; i++) {
      await viewer.waitForFunction(() => {
        const card = document.querySelector(".tour-card").getBoundingClientRect();
        return card.left >= 0 && card.right <= innerWidth && card.top >= 0 && card.bottom <= innerHeight && document.querySelector(".tour-light").offsetWidth > 20;
      });
      if (shots) await viewer.screenshot({ path: path.join(shots, `tour-phone-${i + 1}.png`) });
      await viewer.keyboard.press("Enter"); // the focus stays on "next"
    }
    assert(await step.getByText("第 4 步").count());
    await viewer.keyboard.press("Escape");
    await viewer.locator(".toast").getByText("已跳过导览").waitFor();
    assert.equal(await step.count(), 0);
  },
  { guide: true },
);
console.log("Guide: levels, gates, tours and per-account progress");
