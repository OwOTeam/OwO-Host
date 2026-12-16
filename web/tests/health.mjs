// System health, processes and services. The panel is real, processes too; what the privileged helper
// would say is canned. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { accessible, withPanel } from "./fixture.mjs";

const none = { temperature: null, powerOnHours: null, written: null, wear: null, spare: null, reallocated: null, pending: null, uncorrectable: null, mediaErrors: null, standby: false, problems: [], tooHot: 55 };
const disks = [
  { ...none, device: "/dev/sda", model: "TOSHIBA HDWD120", serial: "X8K1", kind: "hdd", capacity: 2e12, level: "ok", temperature: 36, powerOnHours: 41230, reallocated: 8, pending: 0, uncorrectable: 0, problems: ["reallocated"] },
  { ...none, device: "/dev/sdb", model: "TOSHIBA HDWD120", serial: "X8K2", kind: "hdd", capacity: 2e12, level: "critical", temperature: 58, powerOnHours: 41200, pending: 12, problems: ["failing", "pending", "hot"] },
  { ...none, device: "/dev/nvme0", model: "GIGABYTE GP-GSM2NE3256GNTD", serial: "N1", kind: "nvme", capacity: 2.56e11, level: "ok", temperature: 44, powerOnHours: 900, written: 1.2e13, wear: 3, spare: 100, mediaErrors: 0 },
  { ...none, device: "/dev/sdx", model: "", serial: "", kind: "", capacity: 0, level: "unknown" },
];
const now = new Date().toISOString();
const events = [
  { level: "critical", source: "kernel", message: "Out of memory: Killed process 4242 (vmware-vmx)", count: 1, first: now, last: now },
  { level: "error", source: "crs.service", message: "crs.service: Failed at step CHDIR spawning /usr/bin/node: No such file or directory", count: 45239, first: now, last: now },
];
const service = (name, state, allowed, start = "auto") => ({ name, description: name + " 说明", state, start, allowed });

await withPanel(8834, async ({ page, base, password }) => {
  let drives = { schemaVersion: 1, code: "agentOff", installed: false, disks: [] };
  let eventAnswer = { status: 503, json: { error: "agentOld" } };
  await page.route("**/api/v1/host/drives", (route) => route.fulfill({ json: drives }));
  await page.route("**/api/v1/admin/events", (route) => route.fulfill(eventAnswer));

  // Without the helper, both parts say how to get it.
  await page.goto(base + "/health");
  await page.getByText("sudo owohostctl admin on").first().waitFor();
  await page.getByText("主机访问服务还是旧版本").waitFor();
  drives = { schemaVersion: 1, code: "", installed: false, at: now, disks: [] };
  eventAnswer = { json: { days: 7, events: [], unclean: [] } };
  await page.reload();
  await page.getByText("sudo apt install smartmontools").waitFor();
  await page.getByText("最近 7 天没有严重错误。").waitFor();

  drives = { schemaVersion: 1, code: "", installed: true, at: now, disks };
  eventAnswer = { json: { days: 7, events, unclean: [now], since: now } };
  await page.reload();
  await page.getByText("硬盘预报自己即将故障，请尽快备份并更换").waitFor();
  await page.getByText("硬盘没有报告健康状态").waitFor();
  await page.getByText(/有 1 次没有正常关机/).waitFor();
  await page.getByText(/45,239 次，最近/).waitFor();
  await accessible(page, "health");
  await page.getByLabel("来源").selectOption("kernel");
  assert.equal(await page.getByText(/CHDIR/).count(), 0);

  // Real processes, most active first, then by memory.
  await page.goto(base + "/processes");
  await page.getByRole("tab", { name: "进程" }).waitFor();
  const rows = page.locator(".ps-table tbody tr");
  await rows.first().waitFor({ timeout: 10000 });
  assert((await rows.count()) > 3);
  await page.getByRole("button", { name: "按内存" }).click();
  const units = { B: 1, KiB: 2 ** 10, MiB: 2 ** 20, GiB: 2 ** 30 };
  const memory = (await rows.locator("td:nth-child(3)").allInnerTexts()).map((x) => parseFloat(x.replace(/[^\d.]*([\d.,]+).*/s, "$1").replace(",", "")) * units[x.match(/([KMG]i)?B/)[0]]);
  assert(memory[0] >= memory[2], "sorted by memory");
  await accessible(page, "processes");

  // Services: failed and allowed ones first; only allowed ones have buttons.
  let services = [service("crs.service", "failed", false), service("nginx.service", "running", true), service("ssh.service", "running", false)];
  const sent = [];
  await page.route("**/api/v1/admin/services**", (route) => {
    const request = route.request();
    if (request.method() === "GET" && request.url().endsWith("/logs")) return route.fulfill({ json: { logs: "12-15 nginx started" } });
    if (request.method() === "GET") return route.fulfill({ json: { services, logs: true } });
    return route.continue();
  });
  let elevated = false;
  await page.route("**/api/v1/elevate", async (route) => {
    const response = await route.fetch();
    elevated = response.ok();
    await route.fulfill({ response });
  });
  await page.route("**/api/v1/admin/services/*.service", (route) => {
    if (!elevated) return route.fulfill({ status: 403, json: { error: "elevationRequired" } });
    sent.push(route.request().postDataJSON());
    if (sent.at(-1).action === "stop") return route.fulfill({ status: 502, json: { error: "actionFailed", detail: "Job for nginx.service canceled." } });
    return route.fulfill({ json: { name: "nginx.service" } });
  });
  await page.getByRole("tab", { name: "进程" }).press("ArrowRight");
  await page.getByText("1 个服务失败").waitFor();
  assert.equal(await page.getByText("ssh.service", { exact: true }).count(), 0, "the rest shows on request");
  await page.getByRole("searchbox").fill("ssh");
  await page.getByText("ssh.service", { exact: true }).waitFor();
  assert.equal(await page.getByRole("button", { name: /停止|重启/ }).count(), 0);
  await page.getByRole("searchbox").fill("");
  await page.getByRole("button", { name: "重启 nginx.service" }).click();
  await page.getByRole("dialog", { name: "重启 nginx.service？" }).getByRole("button", { name: "重启" }).click();
  const again = page.getByRole("dialog", { name: "再次输入密码" });
  await again.getByLabel("密码", { exact: true }).fill(password);
  await again.getByRole("button", { name: "确认" }).click();
  await page.locator(".toasts").getByText("已重启 nginx.service。").waitFor();
  await page.getByRole("button", { name: "停止 nginx.service" }).click();
  await page.getByRole("dialog", { name: "停止 nginx.service？" }).getByText("停止 SSH 或网络服务").waitFor();
  await page.getByRole("dialog").getByRole("button", { name: "停止" }).click();
  await page.locator("main").getByText(/Job for nginx.service canceled/).waitFor();
  assert.deepEqual(sent, [{ action: "restart" }, { action: "stop" }]);
  await page.getByRole("button", { name: "日志 nginx.service" }).click();
  await page.getByText("12-15 nginx started").waitFor();
  await accessible(page, "services");
  services = [service("ssh.service", "running", false)];
  await page.getByText("sudo owohostctl services add nginx").waitFor({ timeout: 15000 });
  console.log("Drives, system errors, processes, services, missing helper, password prompt and axe passed");
});
