// Scheduled tasks page with its API stood in by the page's routes. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { base, devPassword, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  let tasks = [
    { id: "a1", name: "夜间关闭构建机", kind: "vm", vmId: "2", vmName: "build", action: "shutdown", at: "23:30", days: [1, 2, 3, 4, 5], enabled: true, lastRun: "2026-12-17T22:30:00Z", lastResult: "ok" },
  ];
  const sent = [];
  let elevated = false;
  await page.route(/\/api\/v1\/(schedules|inventory|elevate)/, async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (url.pathname === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (url.pathname === "/api/v1/inventory") return ok({ schemaVersion: 1, vms: [{ id: "1", name: "prod", protected: true }, { id: "2", name: "build", protected: false }] });
    if (req.method() === "GET") return ok({ schemaVersion: 1, tasks });
    if (!elevated) return ok({ error: "elevationRequired" }, 403);
    const body = req.postData() ? JSON.parse(req.postData()) : {};
    sent.push([req.method(), url.pathname, body]);
    if (url.pathname === "/api/v1/schedules/wake") return ok({ result: "ok" });
    if (req.method() === "DELETE") {
      tasks = tasks.filter((t) => "/api/v1/schedules/" + t.id !== url.pathname);
      return ok({});
    }
    const task = { ...body, id: body.id ?? "b" + tasks.length, vmName: body.vmId === "1" ? "prod" : "build" };
    tasks = [...tasks.filter((t) => t.id !== task.id), task];
    return ok(task);
  });
  await page.goto(base + "/schedules");
  await page.getByRole("heading", { level: 1, name: "计划任务" }).waitFor();
  await page.getByText("关机 · build").waitFor();
  await page.getByText("周一 周二 周三 周四 周五 23:30").waitFor();

  // A scheduled stop of a protected machine needs its name.
  const form = page.getByRole("form", { name: "添加计划任务" });
  await form.getByLabel("名称").fill("周末关生产机");
  await form.getByLabel("虚拟机").selectOption("1");
  await form.getByLabel("动作").selectOption("shutdown");
  await form.getByLabel("周一").uncheck();
  await form.getByLabel("周六").check();
  const add = form.getByRole("button", { name: "添加任务" });
  assert(await add.isDisabled(), "a protected stop waits for its name");
  await form.getByLabel("prod 是受保护的虚拟机，输入它的名称确认按计划中断它").fill("prod");
  await add.click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("计划任务已保存。").waitFor();
  assert.deepEqual(sent[0][2].days.sort(), [2, 3, 4, 5, 6]);
  assert.equal(sent[0][2].confirm, "prod");
  await page.getByText("关机 · prod").waitFor();

  // Wake-on-LAN, now and on a schedule.
  await page.getByLabel("MAC 地址").fill("aa:bb:cc:dd:ee:ff");
  await page.getByRole("button", { name: "发送唤醒包" }).click();
  await page.getByText("唤醒包已发送。").waitFor();
  await form.getByLabel("名称").fill("唤醒 NAS");
  await form.getByLabel("类型").selectOption("wol");
  await form.getByLabel("MAC 地址").fill("11:22:33:44:55:66");
  await form.getByRole("button", { name: "添加任务" }).click();
  await page.getByText("唤醒 11:22:33:44:55:66").waitFor();

  // Pausing and deleting.
  const row = page.locator("main tr", { hasText: "夜间关闭构建机" });
  await row.getByRole("button", { name: "暂停" }).click();
  await page.getByText("夜间关闭构建机（已暂停）").waitFor();
  await page.locator("main tr", { hasText: "唤醒 NAS" }).getByRole("button", { name: "删除" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "删除" }).click();
  await page.getByText("计划任务已删除。").waitFor();
  assert.equal(await page.getByText("唤醒 11:22:33:44:55:66").count(), 0);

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
  // A Wake-on-LAN task has no action of its own; changing it to a VM task sends the one shown.
  tasks = [{ id: "w1", name: "唤醒 NAS", kind: "wol", mac: "11:22:33:44:55:66", at: "07:00", days: [1], enabled: true }];
  await page.reload();
  await page.locator("main tr", { hasText: "唤醒 NAS" }).getByRole("button", { name: "修改" }).click();
  const editing = page.getByRole("form", { name: "修改计划任务" });
  await editing.getByLabel("类型").selectOption("vm");
  await editing.getByLabel("虚拟机").selectOption("2");
  await editing.getByRole("button", { name: "保存修改" }).click();
  await page.getByText("开机 · build").waitFor();
  assert.equal(sent.at(-1)[2].action, "on");

  // Without VMware only waking is offered; tasks for VMs stay listed, to pause or delete.
  tasks = [
    { id: "a1", name: "夜间关闭构建机", kind: "vm", vmId: "2", vmName: "build", action: "shutdown", at: "23:30", days: [1], enabled: true },
    { id: "w1", name: "唤醒 NAS", kind: "wol", mac: "11:22:33:44:55:66", at: "07:00", days: [1], enabled: true },
  ];
  const missing = (route) => route.fulfill({ json: { schemaVersion: 1, components: [{ id: "vmware", installed: false, canInstall: false, packages: [] }] } });
  await page.route("**/api/v1/components", missing);
  await page.reload();
  await page.getByText("虚拟机任务只能暂停或删除").waitFor();
  const vmRow = page.locator("main tr", { hasText: "关机 · build" });
  assert.deepEqual(await vmRow.getByRole("button").allInnerTexts(), ["暂停", "删除"]);
  assert.deepEqual(await page.locator("main tr", { hasText: "唤醒 NAS" }).getByRole("button").allInnerTexts(), ["暂停", "修改", "删除"]);
  assert.equal(await form.getByLabel("类型").count(), 0);
  assert.equal(await form.getByLabel("虚拟机").count(), 0);
  await form.getByLabel("名称").fill("唤醒打印机");
  await form.getByLabel("MAC 地址").fill("22:33:44:55:66:77");
  await form.getByRole("button", { name: "添加任务" }).click();
  await page.getByText("唤醒 22:33:44:55:66:77").waitFor();
  assert.equal(sent.at(-1)[2].kind, "wol");
  await vmRow.getByRole("button", { name: "暂停" }).click();
  await page.getByText("夜间关闭构建机（已暂停）").waitFor();
  assert.deepEqual(await vmRow.getByRole("button").allInnerTexts(), ["删除"], "it cannot be resumed");
  await page.unroute("**/api/v1/components", missing);

  // A refused change says why: no right, a session that ended, or no answer at all.
  await page.reload();
  let refusal = [403, "forbidden"];
  await page.route("**/api/v1/schedules/wake", (route) => (refusal ? route.fulfill({ status: refusal[0], json: { error: refusal[1] } }) : route.abort()));
  for (const [answer, text] of [[[403, "forbidden"], "当前账户没有这项操作的权限"], [[401, "loginRequired"], "登录已过期"], [[500, "somethingNew"], "操作失败，详情见服务日志"], [null, "无法连接 OwO! Host 服务"]]) {
    refusal = answer;
    await page.getByLabel("MAC 地址").last().fill("aa:bb:cc:dd:ee:ff");
    await page.getByRole("button", { name: "发送唤醒包" }).click();
    await page.locator(".toasts").getByText(text).waitFor();
  }

  // An account that may only look gets no controls.
  await page.route("**/api/v1/session", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), user: { name: "viewer", super: false }, permissions: { monitor: "view", vms: "view", access: "none", system: "none" } } });
  });
  await page.reload();
  await page.getByText("关机 · build").waitFor();
  assert.equal(await page.locator("main").getByRole("button").count(), 0);

  // A page that throws leaves the navigation, and the other pages, in use.
  tasks = null;
  await page.reload();
  await page.getByText("这个页面出错了，无法显示").waitFor();
  await page.getByRole("heading", { level: 1, name: "计划任务" }).waitFor();
  await page.getByRole("navigation", { name: "页面导航" }).getByRole("link", { name: "宿主机概览" }).click();
  await page.locator("main#overview .meters").first().waitFor();
  await page.goBack();
  await page.getByRole("button", { name: "重新加载" }).waitFor();
  tasks = [];
  await page.getByRole("button", { name: "重新加载" }).click();
  await page.getByText("还没有计划任务").waitFor();

  console.log("Schedules: list, protected confirmation, password, add, wake, pause, delete, change of kind, without VMware, refusals, view only, a page that throws, widths and axe passed");
} finally {
  await browser.close();
}
