// Access control: a super user makes a permission group, an ordinary user signs in with only what
// the group grants, and loses the panel when the group goes. Starts its own panel with the
// stand-in sign-in helper (admin is in sudo, viewer is not). Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { accessible, withPanel } from "./fixture.mjs";
import { wrappedCells } from "./oneline.mjs";
import { fillLogin } from "./signin.mjs";

await withPanel(8832, async ({ page, base, password }) => {
  await page.goto(base + "/access");
  await page.getByRole("heading", { level: 1, name: "访问控制" }).waitFor();
  await page.getByText("还没有权限组。现在只有超级管理员能登录。").waitFor();
  const accounts = page.getByRole("region", { name: "能登录的账户" });
  await accounts.getByRole("row", { name: /viewer.*不能登录/ }).waitFor();
  await accounts.getByRole("row", { name: /admin.*超级管理员/ }).waitFor();

  // viewer cannot sign in yet.
  const other = await page.context().browser().newContext({ locale: "zh-CN" });
  const viewer = await other.newPage();
  await viewer.goto(base + "/");
  await fillLogin(viewer, password, "viewer");
  await viewer.getByRole("button", { name: "登录" }).click();
  await viewer.getByText("这个账户不能登录面板").waitFor();

  // A group for viewer: look at the monitor pages, operate the virtual machines.
  await page.getByRole("button", { name: "新建权限组" }).click();
  const editor = page.getByRole("dialog", { name: "新建权限组" });
  await editor.getByLabel("名称").fill("运维值班");
  await editor.getByLabel("虚拟机", { exact: true }).selectOption("operate");
  await editor.getByRole("group", { name: "用户", exact: true }).getByRole("checkbox", { name: "viewer" }).check();
  assert.equal(await editor.getByRole("group", { name: "用户", exact: true }).getByRole("checkbox", { name: "admin" }).count(), 0, "super users need no group");
  await editor.getByRole("button", { name: "保存" }).click();
  const ask = page.getByRole("dialog", { name: "再次输入密码" });
  await ask.getByLabel("密码", { exact: true }).fill(password);
  await ask.getByRole("button", { name: "确认" }).click();
  await page.locator(".toast").getByText("已保存权限组 运维值班").waitFor();
  const groups = page.getByRole("region", { name: "权限组" });
  await groups.getByRole("row", { name: /运维值班.*查看.*操作.*无.*无.*viewer/ }).waitFor();
  await accounts.getByRole("row", { name: /viewer.*运维值班/ }).waitFor();
  assert.deepEqual(await page.evaluate(wrappedCells), [], "one-line cells");
  await accessible(page, "access");

  // viewer signs in and sees only the monitor and VM pages.
  await viewer.getByRole("button", { name: "登录" }).click();
  await viewer.locator("main#overview").waitFor();
  const nav = viewer.getByRole("navigation", { name: "页面导航" });
  const links = await nav.getByRole("link").allInnerTexts();
  for (const shown of ["宿主机概览", "设备", "虚拟机", "操作记录", "命令行手册"]) assert(links.includes(shown), `viewer should see ${shown}: ${links}`);
  for (const hidden of ["访问控制", "设置", "软件更新", "端口转发", "防火墙", "终端"]) assert(!links.includes(hidden), `viewer must not see ${hidden}: ${links}`);
  await viewer.locator(".user-menu summary").getByText("viewer").waitFor();
  // Its overview is its own to arrange, and offers only cards it may use.
  await viewer.getByRole("button", { name: "编辑视图" }).click();
  await viewer.getByRole("button", { name: "添加组件" }).click();
  await viewer.locator('[data-pick="vm-power"]').waitFor();
  const offered = await viewer.locator("[data-pick]").evaluateAll((all) => all.map((el) => el.dataset.pick));
  for (const id of ["alerts", "schedules", "operations"]) assert(offered.includes(id), `viewer should be offered ${id}: ${offered}`);
  for (const id of ["wake", "forwards", "services", "lights", "wireguard", "peers"]) assert(!offered.includes(id), `viewer must not be offered ${id}: ${offered}`);
  await viewer.goto(base + "/access");
  await viewer.getByText("你的账户没有这个页面的权限").waitFor();
  assert.equal(await viewer.evaluate(async () => (await fetch("/api/v1/access")).status), 403);
  assert.equal(await viewer.evaluate(async () => (await fetch("/api/v1/settings/listen")).status), 403);

  // Taking the VM section away: viewer stays signed in, and the overview leaves the VMs out
  // instead of warning that it cannot read them.
  await page.getByRole("button", { name: "编辑权限组 运维值班" }).click();
  const edit = page.getByRole("dialog", { name: "编辑权限组 运维值班" });
  await edit.getByLabel("虚拟机", { exact: true }).selectOption("none");
  await edit.getByRole("button", { name: "保存" }).click();
  await page.locator(".toast").getByText("已保存权限组 运维值班").waitFor();
  await viewer.goto(base + "/");
  await viewer.locator("main#overview").waitFor();
  await viewer.waitForTimeout(2500);
  assert.equal(await viewer.getByRole("heading", { name: "VMware Workstation" }).count(), 0);
  assert.equal(await viewer.getByText(/VMware ·/).count(), 0, "no warning about the VMs");
  assert(!(await nav.getByRole("link").allInnerTexts()).includes("虚拟机"));

  // Another administrator saves meanwhile: what this page showed is not written over it.
  await page.getByRole("button", { name: "编辑权限组 运维值班" }).click();
  const theirs = await page.evaluate(async () => {
    const { policy, revision } = await (await fetch("/api/v1/access")).json();
    policy.groups[0].users = [];
    return (await fetch("/api/v1/access", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ...policy, revision }) })).status;
  });
  assert.equal(theirs, 200);
  await edit.getByLabel("设置与更新").or(edit.getByLabel("系统", { exact: true })).first().selectOption("view");
  await edit.getByRole("button", { name: "保存" }).click();
  await page.locator(".toast").getByText("别人刚改过权限组").waitFor();
  assert.equal(await edit.count(), 0, "the editor of the old groups closes");
  await groups.getByRole("row", { name: /运维值班/ }).filter({ hasNotText: "viewer" }).waitFor();
  assert.equal(await viewer.evaluate(async () => (await fetch("/api/v1/inventory")).status), 401, "viewer stays out");

  // Deleting the group takes it off the list.
  await page.getByRole("button", { name: "删除权限组 运维值班" }).click();
  await page.getByRole("dialog", { name: "删除权限组 运维值班？" }).getByRole("button", { name: "删除" }).click();
  await page.locator(".toast").getByText("已删除权限组 运维值班").waitFor();
  assert.equal(await viewer.evaluate(async () => (await fetch("/api/v1/inventory")).status), 401);
  await other.close();

  // The journal says who changed the groups.
  const log = await page.evaluate(async () => (await fetch("/api/v1/operations?limit=50")).text());
  assert(log.includes('"action":"access"') && log.includes('"user":"admin"'), log);
});
console.log("Access control: groups, elevation, ordinary user's pages and refusals, sign-out on removal, journal and axe passed");
