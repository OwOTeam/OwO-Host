// What each VM uses, the groups and quick menu of the list, and the messages in the corner. Starts its
// own mock vmrest and panel; only the usage figures are canned. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { accessible, withPanel } from "./fixture.mjs";

const GiB = 2 ** 30;
const space = { disks: 42 * GiB, snapshots: 8 * GiB, memory: 4 * GiB, other: GiB / 8, total: 54.125 * GiB, capacity: 100 * GiB };
const point = (i, n, cpu) => ({ at: new Date(Date.now() - (n - 1 - i) * 2000).toISOString(), cpu, memory: (3 + i / n) * GiB, diskRead: i * 1e5, diskWrite: i * 3e5, received: 40 + i, sent: 8.5 });
const series = (extra = {}) => ({ schemaVersion: 1, available: true, vcpus: 4, memoryLimit: 4 * GiB, points: [10, 20, 80, 42.5].map((v, i, all) => point(i, all.length, v)), space, ...extra });

await withPanel(8830, async ({ page, base }) => {
  let body = series();
  const asked = [];
  await page.route(/\/api\/v1\/vms\/[^/]+\/usage$/, (route) => {
    asked.push(route.request().url());
    return route.fulfill({ json: body });
  });
  await page.route("**/api/v1/vms/usage", (route) =>
    route.fulfill({ json: { schemaVersion: 1, machines: [{ id: "vm-01", memoryLimit: 4 * GiB, point: point(3, 4, 42.5), space }] } }),
  );
  const toasts = page.locator(".toasts");

  // The detail page is marked as a VM's in word and colour; the overview as the host's.
  await page.goto(base + "/vms/vm-01");
  const usage = page.getByRole("region", { name: "Atlas Linux 的资源占用" });
  await usage.getByText("虚拟机 · Atlas Linux").waitFor();
  await usage.getByText("当前 42.5% · 峰值 80.0%").waitFor();
  await usage.getByText("虚拟硬盘上限 100 GiB").waitFor();
  await usage.getByText("快照 8 GiB").waitFor();
  await usage.getByText(/收 43 包\/秒 · 发 8\.5 包\/秒/).waitFor();
  assert.equal(await usage.locator(".bar.full, .bar.high").count(), 0, "memory a guest keeps is no alarm");
  const colour = (selector) => page.locator(selector).first().evaluate((e) => getComputedStyle(e).backgroundColor);
  const vmColour = await colour(".vm-usage .bar > span");
  await accessible(page, "vm-usage");
  body = series({ diskReason: "agentOff", netReason: "unsupported", points: series().points.map((p) => ({ ...p, diskRead: null, diskWrite: null, received: null, sent: null })) });
  await usage.getByText(/读取每台虚拟机的硬盘读写需要主机访问服务/).waitFor({ timeout: 6000 });
  await usage.getByText("Windows 只统计整个虚拟网络，分不出每台虚拟机的流量。").first().waitFor();
  body = { ...series(), available: false, reason: "notRunning", points: [] };
  await usage.getByText("没有找到这台虚拟机的运行进程").waitFor({ timeout: 6000 });
  body = series();
  await page.goto(base + "/");
  await page.locator(".scope-tag.host").waitFor();
  const compare = page.getByRole("region", { name: "运行中的虚拟机占用" });
  await compare.getByRole("link", { name: "Atlas Linux" }).waitFor();
  await compare.getByText("54.1 GiB").waitFor();
  assert.notEqual(await colour(".meters .bar > span"), vmColour, "host and VM figures have different colours");
  await accessible(page, "overview-vms");

  // The list: a compact summary for a running VM only.
  await page.goto(base + "/vms");
  await page.getByRole("button", { name: "Atlas Linux · 虚拟机详情" }).click();
  await page.locator(".vm-usage.compact").getByText("42.5%").waitFor();
  await page.getByRole("button", { name: "Windows Studio · 虚拟机详情" }).click();
  await page.waitForTimeout(200);
  assert.equal(await page.locator(".vm-usage").count(), 0);

  // Groups: made from the toolbar, from the menu, and filled by dragging.
  const menu = (name) => page.getByRole("menu", { name: name + " 的更多操作" });
  const open = (name) => page.getByRole("button", { name: name + " 的更多操作" }).click();
  await page.getByRole("button", { name: "新建分类" }).click();
  const make = page.getByRole("dialog", { name: "新建分类" });
  await make.getByLabel("分类名称").fill("生产");
  await make.getByRole("button", { name: "新建", exact: true }).click();
  await toasts.getByText("已新建分类“生产”。").waitFor();
  const section = (name) => page.locator("tbody.vm-group", { has: page.getByRole("rowheader", { name: new RegExp(name) }).locator("strong", { hasText: name }) });
  await section("生产").getByText("0 台").waitFor();
  await page.locator("tr", { has: page.getByRole("link", { name: "Atlas Linux" }) }).locator(".vm-grip").dragTo(section("生产").locator(".vm-group-head"));
  await toasts.getByText("已把 Atlas Linux 移到“生产”。").waitFor();
  await section("生产").getByRole("link", { name: "Atlas Linux" }).waitFor();

  // The same without a mouse: the menu works with the keyboard, and can make the group on the way.
  await page.getByRole("button", { name: "Debian Lab 的更多操作" }).focus();
  await page.keyboard.press("Enter");
  await menu("Debian Lab").waitFor();
  await page.waitForFunction(() => document.activeElement.textContent === "虚拟机详情");
  while ((await page.evaluate(() => document.activeElement.textContent)) !== "移动到分类…") await page.keyboard.press("ArrowDown");
  await page.keyboard.press("Enter");
  const move = page.getByRole("dialog", { name: "移动 Debian Lab" });
  await move.getByLabel("分类", { exact: true }).selectOption({ label: "新建分类…" });
  await move.getByLabel("分类名称").fill("生产");
  await move.getByRole("button", { name: "移动", exact: true }).click();
  await move.getByText("已有同名分类。").waitFor();
  await move.getByLabel("分类名称").fill("测试");
  await move.getByRole("button", { name: "移动", exact: true }).click();
  await toasts.getByText("已把 Debian Lab 移到“测试”。").waitFor();
  await section("测试").getByRole("link", { name: "Debian Lab" }).waitFor();
  await open("Windows Studio");
  for (const name of ["编辑配置", "快照", "克隆", "复制配置文件路径"]) await menu("Windows Studio").getByRole("menuitem", { name }).waitFor();
  await accessible(page, "vm-groups");
  if (!(await menu("Windows Studio").isVisible())) await open("Windows Studio");
  await menu("Windows Studio").getByRole("menuitem", { name: "克隆" }).click();
  await page.getByRole("dialog", { name: "克隆 Windows Studio" }).getByLabel("新虚拟机名称").waitFor();
  await page.keyboard.press("Escape");

  // Folded groups stay folded; deleting a group lets its machines go.
  await page.getByRole("button", { name: "展开或收起分类 生产" }).click();
  await page.reload();
  await section("生产").getByText("1 台").waitFor();
  assert.equal(await section("生产").getByRole("link").count(), 0);
  await page.getByRole("button", { name: "改名 生产" }).click();
  await page.getByRole("dialog", { name: "改名" }).getByLabel("分类名称").fill("线上");
  await page.getByRole("dialog", { name: "改名" }).getByRole("button", { name: "保存" }).click();
  await toasts.getByText("分类已改名为“线上”。").waitFor();
  await page.getByRole("button", { name: "删除 线上" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "删除" }).click();
  await toasts.getByText("已删除分类“线上”，虚拟机不受影响。").waitFor();
  await section("未分类").getByRole("link", { name: "Atlas Linux" }).waitFor();

  // Messages sit in what can be seen at every size, under the header, and leave by themselves.
  const note = () => toasts.locator(".toast").first();
  for (const [width, height] of [[320, 568], [390, 844], [844, 390], [768, 1024], [1440, 900], [2560, 1300]]) {
    await page.setViewportSize({ width, height });
    await open("Windows Studio");
    await menu("Windows Studio").getByRole("menuitem", { name: "复制配置文件路径" }).click();
    await note().waitFor();
    await page.waitForTimeout(250);
    const at = await page.evaluate(() => {
      const r = document.querySelector(".toast").getBoundingClientRect();
      const header = document.querySelector(".top").getBoundingClientRect();
      const hit = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
      return { left: r.left, right: innerWidth - r.right, top: r.top - header.bottom, bottom: innerHeight - r.bottom, hit: !!hit?.closest(".toast") };
    });
    assert(at.left >= 8 && at.right >= 8 && at.right <= 24 && at.top >= 8 && at.top <= 24 && at.bottom >= 8 && at.hit, `${width}x${height}: ${JSON.stringify(at)}`);
    await toasts.getByRole("button", { name: "关闭通知" }).first().click();
  }
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.mouse.move(10, 500);
  await page.waitForFunction(() => !document.querySelector(".toast"), null, { timeout: 15000 });
  await open("Windows Studio");
  await menu("Windows Studio").getByRole("menuitem", { name: "复制配置文件路径" }).click();
  await note().hover();
  await page.mouse.move(1100, 100, { steps: 4 });
  await page.waitForTimeout(6000);
  assert.equal(await toasts.locator(".toast").count(), 1, "it waits while it is being read");
  await page.mouse.move(10, 500);
  await toasts.locator(".toast").waitFor({ state: "detached", timeout: 9000 });

  // The outcome survives the jump to another page, and shows above an open dialog.
  await page.evaluate(() => sessionStorage.setItem("owo-toasts", JSON.stringify([{ id: 1, text: "来自上一页", failed: false, until: Date.now() + 5000 }])));
  await page.goto(base + "/operations");
  await toasts.getByText("来自上一页").waitFor();
  await page.getByText("移动到分类 · 生产").first().waitFor();
  console.log("VM usage, host and VM told apart, groups, quick menu, corner messages at six sizes and axe passed");
});
