// Image library, new-VM wizard, hardware editor, snapshots and deletion against a private mock and panel.
// The image library is real; creating, editing and snapshots need VMware's own tools, so those answers are
// faked in the browser. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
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
const data = mkdtempSync(path.join(tmpdir(), "owohost-manage-"));
const vmDir = path.join(data, "vms");
const helper = await signInHelper(data, password);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", "8801"]),
  spawn(bin("owohost"), [
    ..."-source mock -endpoint http://127.0.0.1:8801 -port 8802 -listen 127.0.0.1".split(" "),
    "-data", data, "-admin-socket", helper.socket, "-vm-dir", vmDir, "-protect", "Atlas Linux",
  ]),
];
const base = "http://127.0.0.1:8802";
const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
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
            : [...document.querySelectorAll("body *")].filter((e) => !e.closest(".side")).filter((e) => e.getBoundingClientRect().right > innerWidth + 1).slice(0, 5).map((e) => e.tagName + "." + e.className + " " + Math.round(e.getBoundingClientRect().right)),
        );
        assert.deepEqual(wide, [], `${label} overflow ${theme} ${width}`);
      }
      await loadAxe(page);
      const result = await page.evaluate(() =>
        window.axe.run(document, { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }),
      );
      assert.deepEqual(
        result.violations.map((v) => `${label} ${theme} ${v.id}: ${v.nodes.map((n) => n.target + " " + n.any.map((c) => c.message)).join("; ")}`),
        [],
      );
    }
    await page.setViewportSize({ width: 1280, height: 900 });
  };

  await page.goto(base + "/images");
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录" }).click();

  // --- Image library (real) ---
  await page.getByRole("heading", { name: "系统镜像" }).waitFor();
  await page.getByText("镜像库是空的").waitFor();
  await page.getByRole("navigation", { name: "页面导航" }).getByRole("link", { name: "系统镜像" }).waitFor();
  const iso = (name, size = 2048) => ({ name, mimeType: "application/octet-stream", buffer: Buffer.alloc(size, 1) });
  await page.getByLabel("选择 .iso 文件").setInputFiles(iso("debian.iso"));
  await page.locator(".toasts").getByText("debian.iso 已上传").waitFor();
  await page.getByRole("row").filter({ hasText: "debian.iso" }).waitFor();
  await page.getByLabel("选择 .iso 文件").setInputFiles(iso("debian.iso"));
  await page.locator(".toasts").getByText("同名对象已存在").waitFor();
  await page.getByLabel("选择 .iso 文件").setInputFiles(iso("notes.txt"));
  await page.locator(".toasts").getByText("名称不可用").waitFor();
  for (const [status, error, text] of [[400, "stalled", "一分钟没有收到新数据"], [429, "tooManyUploads", "已有 3 个文件在上传"], [507, "noSpace", "磁盘剩余空间不够"]]) {
    await page.route("**/api/v1/images/refused.iso", (route) => route.fulfill({ status, json: { error } }), { times: 1 });
    await page.getByLabel("选择 .iso 文件").setInputFiles(iso("refused.iso"));
    await page.locator(".toasts").getByText(text).waitFor();
  }
  await page.getByLabel("选择 .iso 文件").setInputFiles(iso("ubuntu 24.04.iso", 4096));
  await page.getByRole("row").filter({ hasText: "ubuntu 24.04.iso" }).waitFor();
  // Totals follow the list; the share is measured against the volume that holds the folder.
  const stat = (name) => page.locator(".image-stats > div", { hasText: name }).locator("dd").first();
  assert.equal(await stat("镜像总数").innerText(), "2");
  assert.equal(await stat("使用中").innerText(), "0");
  assert.match(await stat("占所在磁盘").innerText(), /%$/);
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer();
    data.items.add(new File(["dropped"], "dropped.iso"));
    return data;
  });
  await page.locator(".dropzone").dispatchEvent("drop", { dataTransfer: transfer });
  await page.getByRole("row").filter({ hasText: "dropped.iso" }).waitFor();
  await accessible("images");
  await page.getByRole("button", { name: "删除 ubuntu 24.04.iso" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByText("文件会从宿主机删除").waitFor();
  await dialog.getByRole("button", { name: "取消" }).click();
  await dialog.waitFor({ state: "hidden" });
  assert.equal(await page.getByRole("row").filter({ hasText: "ubuntu 24.04.iso" }).count(), 1);
  await page.getByRole("button", { name: "删除 ubuntu 24.04.iso" }).click();
  await dialog.getByRole("button", { name: "删除", exact: true }).click();
  await page.locator(".toasts").getByText("ubuntu 24.04.iso 已删除").waitFor();
  await page.getByRole("row").filter({ hasText: "ubuntu 24.04.iso" }).waitFor({ state: "detached" });
  assert.equal(await page.getByRole("row").filter({ hasText: "debian.iso" }).count(), 1);

  // --- New VM wizard ---
  let created = null;
  await page.route("**/api/v1/vms", (route) => {
    if (route.request().method() !== "POST") return route.continue();
    created = route.request().postDataJSON();
    return route.fulfill({ json: { result: "ok", id: "vm-02" } });
  });
  await page.goto(base + "/vms");
  await page.getByRole("link", { name: "新建虚拟机" }).click();
  await page.getByRole("heading", { name: /第 1 步/ }).waitFor();
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("alert").filter({ hasText: "名称不能为空" }).waitFor();
  assert.equal(await page.getByLabel("名称").getAttribute("aria-invalid"), "true");
  await page.getByLabel("名称").fill("Build/Box");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("alert").filter({ hasText: "名称不能为空" }).waitFor();
  await page.getByLabel("名称").fill("Build Box");
  // Where the files go is chosen on the next step, so the name says nothing about it.
  assert.equal(await page.getByText(/文件位置/).count(), 0);
  assert.equal(await page.getByLabel("名称").getAttribute("aria-describedby"), null);
  await accessible("wizard 1");
  // Windows 11 without a TPM: the page lists what is affected, and the user has to accept it.
  await page.getByLabel("客户机系统").selectOption("windows11-64");
  await page.getByRole("heading", { name: "没有 TPM 的 Windows 11" }).waitFor();
  for (const what of ["每月安全更新", "每年的大版本升级", "BitLocker", "Windows Hello PIN"]) await page.getByText(what, { exact: true }).waitFor();
  assert.equal(await page.getByLabel("固件").locator("option").count(), 1, "Windows 11 needs UEFI");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("alert").filter({ hasText: "勾选确认" }).waitFor();
  await accessible("wizard windows 11");
  await page.getByRole("checkbox", { name: /我了解这些影响/ }).check();
  await page.getByRole("button", { name: "下一步" }).click();
  assert.equal(await page.getByLabel("磁盘容量（GiB）").inputValue(), "64");
  await page.getByLabel("内存（MiB）").fill("2048");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("alert").filter({ hasText: "4096" }).waitFor();
  await page.getByLabel("内存（MiB）").fill("4096");
  await page.getByRole("button", { name: "下一步" }).click();
  // An image without Windows 11 leaves only the installation by hand.
  await page.getByRole("radio", { name: /debian\.iso/ }).check();
  await page.getByText("不是 64 位 Windows 11 安装镜像").waitFor();
  assert.equal(await page.getByRole("radio", { name: /自动安装/ }).count(), 0);
  await page.route("**/api/v1/images/debian.iso/windows", (route) =>
    route.fulfill({ json: { schemaVersion: 1, language: "zh-CN", build: 26100, editions: [{ index: 1, name: "Windows 11 Home", id: "Core" }, { index: 6, name: "Windows 11 Pro", id: "Professional" }] } }),
  );
  await page.getByRole("radio", { name: /不挂载镜像/ }).check();
  await page.getByRole("radio", { name: /debian\.iso/ }).check();
  await page.getByRole("radio", { name: /自动安装/ }).check();
  assert.equal(await page.getByLabel("Windows 版本").inputValue(), "6");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("alert").filter({ hasText: "用户名不能为空" }).waitFor();
  await page.getByLabel("用户名").fill("tom");
  await accessible("wizard windows 11 install");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByText("自动安装 Windows 11 Pro，用户 tom").waitFor();
  await page.getByText("接受微软的 Windows 许可条款").waitFor();
  await accessible("wizard windows 11 review");
  await page.getByRole("button", { name: "创建并开始安装" }).click();
  await page.waitForURL("**/vms/vm-02/console");
  assert.deepEqual([created.guest, created.firmware, created.acknowledged, created.windows], ["windows11-64", "efi", true, { edition: 6, user: "tom" }]);
  await page.goto(base + "/vms/new");
  await page.getByLabel("名称").fill("Build Box");
  // Each system brings its usual firmware; a choice made afterwards is kept.
  await page.getByLabel("客户机系统").selectOption("debian12-64");
  assert.equal(await page.getByRole("heading", { name: "没有 TPM 的 Windows 11" }).count(), 0);
  assert.equal(await page.getByLabel("固件").inputValue(), "efi");
  await page.getByLabel("固件").selectOption("bios");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("heading", { name: /第 2 步/ }).waitFor();
  assert.equal(await page.evaluate(() => document.activeElement?.tagName), "H2", "focus moves to the new step");
  await page.getByLabel("vCPU 数量").fill("0");
  await page.getByLabel("内存（MiB）").fill("2050");
  await page.getByRole("button", { name: "下一步" }).click();
  assert.equal(await page.getByRole("alert").count(), 2);
  await page.getByLabel("vCPU 数量").fill("4");
  await page.getByLabel("内存（MiB）").fill("8192");
  await page.getByLabel("磁盘容量（GiB）").fill("80");
  await page.getByLabel("网络").selectOption("bridged");
  // The disk of -vm-dir is chosen to begin with, and the folder it means is shown.
  const places = (await page.evaluate(async () => (await (await fetch("/api/v1/places")).json()).places)).filter((p) => p.writable);
  const main = places.find((p) => p.default);
  assert.equal(main.dir, vmDir);
  assert.equal(await page.getByLabel("存放硬盘").inputValue(), main.volume);
  await page.getByText("存放到 " + vmDir).waitFor();
  await page.getByLabel("存放硬盘").selectOption(main.volume);
  await accessible("wizard 2");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("radio", { name: /debian\.iso/ }).check();
  await accessible("wizard 3");
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("heading", { name: /第 4 步/ }).waitFor();
  await page.getByText("Debian 12").first().waitFor();
  await accessible("wizard 4");
  await page.getByRole("button", { name: "上一步" }).click();
  await page.getByRole("button", { name: "下一步" }).click();
  await page.getByRole("button", { name: "创建虚拟机" }).click();
  await page.waitForURL("**/vms/vm-02");
  assert.deepEqual(created, { name: "Build Box", guest: "debian12-64", firmware: "bios", cpu: 4, memoryMiB: 8192, diskGiB: 80, network: "bridged", image: "debian.iso", location: main.volume });
  await page.unroute("**/api/v1/vms");

  // --- Detail page: hardware, snapshots, delete (VMware tools faked) ---
  const config = {
    schemaVersion: 1, cpu: 2, memoryMiB: 4096, firmware: "bios",
    disks: [{ slot: "scsi0:0", file: "Windows Studio.vmdk", sizeBytes: 40 * 2 ** 30 }],
    cds: [{ slot: "sata0:0", image: path.join(data, "images", "debian.iso") }],
    nics: [{ slot: "ethernet0", type: "nat", model: "e1000e", vmnet: "", mac: "" }],
    options: { firmware: "bios", secureBoot: "off", usb: "2.0", sound: "off", nestedVirtualization: "off", performanceCounters: "off", iommu: "off", accel3d: "off", graphicsMemory: "default", bootDelay: "0", enterSetup: "off", console: "off" },
    optionTable: [
      { id: "firmware", values: ["bios", "efi"], default: "bios" },
      { id: "secureBoot", values: ["off", "on"], default: "off", needEfi: true },
      { id: "usb", values: ["off", "2.0", "3.1"], default: "off" },
      { id: "nestedVirtualization", values: ["off", "on"], default: "off" },
      { id: "graphicsMemory", values: ["default", "256", "512", "1024"], default: "default" },
      { id: "console", values: ["off", "on"], default: "off" },
    ],
    buses: ["scsi", "sata", "nvme"],
    nicModels: ["e1000e", "vmxnet3", "e1000"],
  };
  let applied = null;
  let upkeep = null; // work on the disks
  let working = false; // keeps it running so its progress can be seen
  const snapshots = [{ name: "clean install", depth: 0 }, { name: "after updates", depth: 1 }];
  const calls = [];
  let task = null;
  await page.route("**/api/v1/vms/*/config", (route) => {
    if (route.request().method() === "GET") return route.fulfill({ json: config });
    applied = route.request().postDataJSON();
    if (!applied.changes.some((c) => c.op === "growDisk")) return route.fulfill({ json: { result: "ok" } });
    // Growing a disk goes on in the background.
    upkeep = { action: "growDisk", running: true, error: "" };
    return route.fulfill({ status: 202, json: { result: "started" } });
  });
  let hold = false; // keeps an operation running so the row's progress can be seen
  await page.route("**/api/v1/vms/*/snapshots**", (route) => {
    const request = route.request();
    // The first read after a POST shows the operation running; the next one shows it ended.
    if (request.method() === "GET") {
      const answer = { schemaVersion: 1, snapshots, task: task && { ...task } };
      if (task && !hold) task.running = false;
      return route.fulfill({ json: answer });
    }
    const body = request.postDataJSON();
    calls.push(request.url().split("/").pop() + " " + JSON.stringify(body));
    if (request.url().endsWith("/snapshots") && body.name === "clean install") return route.fulfill({ status: 409, json: { error: "exists" } });
    if (request.url().endsWith("/delete") && body.name === "clean install") return route.fulfill({ status: 409, json: { error: "hasClones", clones: ["Lab copy", "Lab 2"] } });
    const last = request.url().split("/").pop();
    const action = last === "revert" ? "revert" : last === "delete" ? "deleteSnapshot" : "snapshot";
    if (action === "snapshot") snapshots.push({ name: body.name, depth: 0 });
    task = { action, name: body.name, running: true, error: "" };
    return route.fulfill({ status: 202, json: { result: "started" } });
  });
  await page.route("**/api/v1/vms/vm-02", (route) => {
    if (route.request().method() !== "DELETE") return route.continue();
    calls.push("delete-vm " + route.request().postData());
    if (needed) return route.fulfill({ status: 409, json: { error: "hasClones", clones: ["Lab copy"] } });
    return route.fulfill({ json: { result: "ok" } });
  });
  let needed = true; // by a linked clone

  await page.goto(base + "/vms/vm-02");
  await page.getByRole("heading", { name: "硬件配置" }).waitFor();
  await page.getByText("sata0:0 · debian.iso").waitFor();
  await page.getByText("scsi0:0 · 40 GiB").waitFor();
  await page.getByRole("heading", { name: "快照" }).waitFor();
  await page.locator(".snap-name", { hasText: "after updates" }).waitFor();
  await accessible("detail");

  await page.getByLabel("快照名称").fill("clean install");
  await page.getByRole("button", { name: "创建快照" }).click();
  await page.locator(".toasts").getByText("同名对象已存在").waitFor();
  // vmrun would read a slash as a path through the snapshots.
  await page.getByLabel("快照名称").fill("2026/12/22");
  await page.getByText("不能含 / 或 \\").waitFor();
  assert(await page.getByRole("button", { name: "创建快照" }).isDisabled());
  await page.getByLabel("快照名称").fill("before upgrade");
  await page.getByRole("button", { name: "创建快照" }).click();
  await page.locator(".toasts").getByText("快照“before upgrade”已创建").waitFor();
  await page.locator(".snap-name", { hasText: "before upgrade" }).waitFor();
  await page.getByRole("button", { name: "恢复 clean install" }).click();
  await dialog.getByText("此后的更改会丢失").waitFor();
  await dialog.getByRole("button", { name: "取消" }).click();
  await page.getByRole("button", { name: "恢复 clean install" }).click();
  await dialog.getByRole("button", { name: "恢复", exact: true }).click();
  await page.locator(".toasts").getByText("已恢复到“clean install”").waitFor();
  hold = true;
  await page.getByRole("button", { name: "删除快照 after updates" }).click();
  await dialog.getByRole("button", { name: "删除快照", exact: true }).click();
  // The row stays, its buttons replaced by the progress, until the host reports the end.
  const going = page.locator(".snap-tree li", { hasText: "after updates" });
  await going.getByRole("button", { name: "删除中……" }).waitFor();
  assert.equal(await going.getByRole("button").count(), 1);
  assert(await page.getByRole("button", { name: "恢复 clean install" }).isDisabled());
  await accessible("deleting a snapshot");
  hold = false;
  const gone = page.locator(".toasts").getByText("快照“after updates”已删除");
  await gone.waitFor();
  // The outcome is told once: starting the VM later does not bring it back.
  await gone.waitFor({ state: "detached", timeout: 10000 });
  await page.route("**/api/v1/inventory", async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    for (const vm of body.vms) if (vm.id === "vm-02") vm.power = "poweredOn";
    return route.fulfill({ response, json: body });
  });
  const shrink = page.getByRole("button", { name: "压缩磁盘" }); // needs the VM off
  await page.waitForFunction((b) => b.disabled, await shrink.elementHandle(), { timeout: 15000 });
  assert.equal(await gone.count(), 0, "the old outcome came back");
  await page.unroute("**/api/v1/inventory");
  await page.waitForFunction((b) => !b.disabled, await shrink.elementHandle(), { timeout: 15000 });
  // A snapshot that linked clones need stays, and the answer names them.
  await page.getByRole("button", { name: "删除快照 clean install" }).click();
  await dialog.getByRole("button", { name: "删除快照", exact: true }).click();
  await page.locator(".vm-snapshots").getByText("还有链接克隆在用它的磁盘：Lab copy, Lab 2。").waitFor();
  assert.deepEqual(calls, [
    'snapshots {"name":"clean install"}', 'snapshots {"name":"before upgrade"}',
    'revert {"name":"clean install","confirm":""}', 'delete {"name":"after updates","confirm":""}',
    'delete {"name":"clean install","confirm":""}',
  ]);

  // Cloning: a linked clone needs a snapshot; the copy runs in the background and the card follows it.
  let cloneTask = null;
  let clonePolls = 0;
  await page.route("**/api/v1/vms/*/clone", (route) => {
    if (route.request().method() === "GET") {
      const answer = { schemaVersion: 1, task: cloneTask && { ...cloneTask } };
      if (cloneTask && ++clonePolls > 1) cloneTask.running = false;
      return route.fulfill({ json: answer });
    }
    calls.push("clone " + route.request().postData());
    cloneTask = { name: route.request().postDataJSON().name, running: true, error: "" };
    clonePolls = 0;
    return route.fulfill({ status: 202, json: { result: "started" } });
  });
  const cloneCard = page.locator("section", { has: page.getByRole("heading", { name: "克隆" }) });
  assert.equal(await cloneCard.getByLabel("新虚拟机名称").inputValue(), "Windows Studio-copy");
  await cloneCard.getByLabel(/链接克隆/).check();
  await cloneCard.getByRole("button", { name: "开始克隆" }).click();
  await cloneCard.getByText("链接克隆需要选一个快照。").waitFor();
  await cloneCard.getByLabel("从快照").selectOption("clean install");
  await cloneCard.getByRole("button", { name: "开始克隆" }).click();
  await cloneCard.getByText(/正在克隆 Windows Studio-copy/).waitFor();
  await page.locator(".toasts").getByText("已克隆为 Windows Studio-copy。").waitFor({ timeout: 10000 });
  const { location, ...cloned } = JSON.parse(calls.at(-1).slice("clone ".length));
  assert.deepEqual(cloned, { name: "Windows Studio-copy", linked: true, snapshot: "clean install" });
  assert(location === "" || places.some((p) => p.volume === location), "the copy goes to a listed disk: " + location);
  await page.evaluate(() => scrollTo(0, 0)); // the sticky header must not cover buttons while axe measures
  await accessible("clone");

  // Maintenance: tools need a running guest; upgrading is permanent and asks first.
  // Work on the disks runs in the background, and the card follows it.
  await page.route("**/api/v1/vms/*/maintenance", (route) => {
    if (route.request().method() === "GET") {
      const answer = { schemaVersion: 1, task: upkeep && { ...upkeep } };
      if (upkeep && !working) upkeep.running = false;
      return route.fulfill({ json: answer });
    }
    calls.push("maintain " + route.request().postData());
    const { action } = route.request().postDataJSON();
    if (action !== "defragment" && action !== "shrink") return route.fulfill({ json: { result: "ok" } });
    upkeep = { action, running: true, error: "" };
    return route.fulfill({ status: 202, json: { result: "started" } });
  });
  const maint = page.locator("section", { has: page.getByRole("heading", { name: "维护" }) });
  assert(await maint.getByRole("button", { name: "安装 VMware Tools" }).isDisabled(), "tools go into a running guest");
  working = true;
  await maint.getByRole("button", { name: "整理磁盘碎片" }).click();
  await maint.getByText("整理磁盘碎片 · 正在进行").waitFor();
  assert(await maint.getByRole("button", { name: "升级硬件兼容性" }).isDisabled(), "one thing at a time");
  await accessible("disk work");
  await page.reload(); // still running on the host
  await maint.getByText("整理磁盘碎片 · 正在进行").waitFor();
  working = false;
  await page.locator(".toasts").getByText("整理磁盘碎片 · 完成。").waitFor();
  await maint.getByRole("button", { name: "升级硬件兼容性" }).click();
  await dialog.getByText("升级后不能降回").waitFor();
  await dialog.getByRole("button", { name: "取消" }).click();
  assert.equal(calls.at(-1), 'maintain {"action":"defragment","confirm":""}');
  await maint.getByRole("button", { name: "升级硬件兼容性" }).click();
  await dialog.getByRole("button", { name: "升级硬件兼容性" }).click();
  await page.locator(".toasts").getByText("升级硬件兼容性 · 完成。").waitFor();
  assert.equal(calls.at(-1), 'maintain {"action":"upgrade","confirm":""}');
  await accessible("maintenance");
  // In a running guest the answer comes once the disc is in, so it says what is left to do.
  await page.goto(base + "/vms/vm-01");
  await maint.getByRole("button", { name: "安装 VMware Tools" }).click();
  await page.locator(".toasts").getByText("安装光盘已放进光驱。请到客户机里打开它，运行 setup.exe。").waitFor();
  assert.equal(calls.at(-1), 'maintain {"action":"installTools","confirm":""}');


  // A .vmx already in the VM folder can be registered; the server says why one elsewhere cannot.
  let registerAnswer = { status: 400, json: { error: "outsideVMDir" } };
  await page.route("**/api/v1/vms/register", (route) => {
    calls.push("register " + route.request().postData());
    return route.fulfill(registerAnswer);
  });
  await page.goto(base + "/vms");
  await page.getByRole("button", { name: "登记已有虚拟机" }).click();
  await dialog.getByLabel(".vmx 文件路径").fill("C:\\elsewhere\\x.vmx");
  await dialog.getByRole("button", { name: "登记" }).click();
  await dialog.getByText("只能登记虚拟机目录里的 .vmx 文件。").waitFor();
  registerAnswer = { status: 409, json: { error: "notOwned" } };
  await dialog.getByRole("button", { name: "登记" }).click();
  await dialog.getByText("这个 .vmx 文件或它所在的文件夹属于别的用户").waitFor();
  registerAnswer = { status: 200, json: { id: "vm-02" } };
  await dialog.getByLabel(".vmx 文件路径").fill(path.join(vmDir, "Studio", "Studio.vmx"));
  await dialog.getByRole("button", { name: "登记" }).click();
  await page.waitForURL("**/vms/vm-02");
  await page.getByRole("heading", { name: "快照" }).waitFor();

  // Deleting needs the typed name and stays off for a running or protected machine.
  await page.getByRole("button", { name: "删除虚拟机" }).click();
  const remove = dialog.getByRole("button", { name: "删除虚拟机", exact: true });
  assert(await remove.isDisabled());
  await dialog.getByRole("textbox").fill("Windows Studio");
  await remove.click();
  await page.locator(".vm-delete").getByText("还有链接克隆在用它的磁盘：Lab copy。").waitFor();
  needed = false;
  await page.getByRole("button", { name: "删除虚拟机" }).click();
  await dialog.getByRole("textbox").fill("Windows Studio");
  await remove.click();
  await page.waitForURL("**/vms");
  assert.equal(calls.at(-1), 'delete-vm {"confirm":"Windows Studio"}');

  await page.goto(base + "/vms");
  await page.getByRole("link", { name: "Atlas Linux" }).click();
  await page.getByRole("heading", { name: "Atlas Linux" }).waitFor();
  assert(await page.getByRole("button", { name: "删除虚拟机" }).isDisabled());
  await page.getByText("受保护的虚拟机不能在这里删除").first().waitFor();
  await page.getByText("先关机才能克隆。").waitFor();
  // A protected machine needs its name to revert.
  await page.getByRole("button", { name: "恢复 clean install" }).click();
  assert(await dialog.getByRole("button", { name: "恢复", exact: true }).isDisabled());
  await dialog.getByRole("textbox").fill("Atlas Linux");
  await dialog.getByRole("button", { name: "恢复", exact: true }).click();
  await page.locator(".toasts").getByText("已恢复到").waitFor();
  assert.equal(calls.at(-1), 'revert {"name":"clean install","confirm":"Atlas Linux"}');

  // --- Hardware editor ---
  await page.goto(base + "/vms/vm-02/edit");
  await page.getByRole("heading", { name: "编辑配置 · Windows Studio" }).waitFor();
  await page.getByText("还没有更改").waitFor();
  await page.getByLabel("显示名称").fill("Bad/Name");
  await page.getByRole("alert").filter({ hasText: "名称不能为空" }).waitFor();
  await page.getByLabel("显示名称").fill("Studio 2");
  await page.getByLabel("vCPU 数量").fill("4");
  await page.getByLabel("内存（MiB）").fill("8192");
  await page.getByLabel("扩容到").fill("30");
  await page.getByRole("alert").filter({ hasText: "必须大于当前容量" }).waitFor();
  assert(await page.getByRole("button", { name: "应用更改" }).isDisabled());
  await page.getByLabel("扩容到").fill("80");
  await page.getByRole("button", { name: "新增硬盘" }).click();
  await page.getByLabel("磁盘容量（GiB）").fill("10");
  await page.getByLabel("总线").selectOption("nvme");
  // Advanced options: secure boot waits for UEFI; nested virtualization is one switch.
  assert(await page.getByLabel("安全启动").isDisabled());
  await page.getByText("需要 UEFI 固件。").waitFor();
  await page.getByLabel("固件", { exact: true }).selectOption("efi");
  await page.getByLabel("安全启动").selectOption("on");
  await page.getByLabel("嵌套虚拟化（VT-x / AMD-V）").selectOption("on");
  await page.getByLabel("网页控制台").selectOption("on");
  await page.getByText("在面板里操作这台虚拟机的画面。开启时一并设置鼠标，没有 USB 控制器会加上。下次开机生效。").waitFor();
  // A fixed MAC outside VMware's range blocks applying until it is fixed or cleared.
  await page.getByLabel("MAC 地址").fill("00:0c:29:00:00:01");
  assert(await page.getByRole("button", { name: "应用更改" }).isDisabled());
  await page.getByLabel("MAC 地址").fill("00:50:56:3a:00:01");
  await page.getByLabel("网卡型号").selectOption("vmxnet3");
  await page.getByRole("button", { name: "新增网卡" }).click();
  await page.locator("#new-nic-0").selectOption("hostonly");
  await page.locator("#cd-sata0\\:0").selectOption("");
  await page.getByText("有 13 项待应用的更改").waitFor();
  // The apply bar sticks to the bottom; check from the top, where nothing is under it yet.
  await page.evaluate(() => scrollTo(0, 0));
  await accessible("editor with options");
  await page.locator("li", { hasText: "ethernet0" }).getByRole("button", { name: "移除" }).click();
  await page.getByText("有 12 项待应用的更改").waitFor();
  await accessible("editor");
  await page.getByRole("button", { name: "应用更改" }).click();
  await dialog.getByText("硬盘 scsi0:0 扩容到 80 GiB").waitFor();
  await dialog.getByText("移除 ethernet0").waitFor();
  await dialog.getByText("名称：Windows Studio → Studio 2").waitFor();
  working = true;
  await dialog.getByRole("button", { name: "应用更改" }).click();
  await page.getByText("扩容磁盘 · 正在进行").waitFor();
  assert.equal(await page.locator(".toasts").getByText("配置已更新").count(), 0);
  working = false;
  await page.locator(".toasts").getByText("配置已更新").waitFor();
  assert.deepEqual(applied, {
    confirm: "",
    changes: [
      { op: "rename", name: "Studio 2" },
      { op: "option", slot: "firmware", type: "efi" }, { op: "option", slot: "secureBoot", type: "on" },
      { op: "option", slot: "nestedVirtualization", type: "on" }, { op: "option", slot: "console", type: "on" },
      { op: "remove", slot: "ethernet0" }, { op: "cpu", value: 4 }, { op: "memory", value: 8192 },
      { op: "growDisk", slot: "scsi0:0", sizeGiB: 80 }, { op: "setCD", slot: "sata0:0", image: "" },
      { op: "addDisk", sizeGiB: 10, type: "nvme" }, { op: "addNIC", type: "hostonly" },
    ],
  });

  // A running machine cannot be edited.
  await page.goto(base + "/vms");
  await page.getByRole("link", { name: "Atlas Linux" }).click();
  await page.getByRole("link", { name: "编辑配置" }).click();
  await page.getByText("关机后才能修改配置").waitFor();
  assert(await page.getByRole("button", { name: "应用更改" }).isDisabled());
  assert(await page.getByLabel("vCPU 数量").isDisabled());
  assert(await page.getByLabel("显示名称").isDisabled(), "a protected machine keeps its name");

  // Virtual networks from vmrest; port forwards of the NAT network are added and removed for real.
  await page.goto(base + "/networks");
  await page.getByRole("heading", { level: 1, name: "虚拟网络" }).waitFor();
  await page.getByRole("rowheader", { name: "vmnet8" }).waitFor();
  const nat = page.locator("section", { has: page.getByRole("heading", { name: "端口转发 · vmnet8" }) });
  await nat.getByText("192.168.80.10:22").waitFor();
  await nat.getByLabel("宿主机端口").fill("8080");
  await nat.getByLabel("客户机 IP").fill("not-an-ip");
  await nat.getByLabel("客户机端口").fill("80");
  await nat.getByRole("button", { name: "添加转发" }).click();
  await nat.getByText("请检查端口").waitFor();
  await nat.getByLabel("客户机 IP").fill("192.168.80.20");
  // On Linux vmrest may not change root's network files; the page says why.
  await page.route("**/api/v1/networks/vmnet8/forwards/tcp/8080", (route) => route.fulfill({ status: 502, json: { error: "forbidden" } }));
  await nat.getByRole("button", { name: "添加转发" }).click();
  await nat.getByText("vmrest 没有权限改端口转发").waitFor();
  await page.unroute("**/api/v1/networks/vmnet8/forwards/tcp/8080");
  await nat.getByLabel("说明").fill("web");
  await nat.getByRole("button", { name: "添加转发" }).click();
  await page.locator(".toasts").getByText("已添加 tcp/8080 的转发。").waitFor();
  await nat.getByText("192.168.80.20:80").waitFor();
  await accessible("networks");
  // A port that is forwarded already is replaced only after asking.
  await nat.getByLabel("宿主机端口").fill("8080");
  await nat.getByLabel("客户机 IP").fill("192.168.80.21");
  await nat.getByLabel("客户机端口").fill("81");
  await nat.getByRole("button", { name: "添加转发" }).click();
  await dialog.getByText("它现在转到 192.168.80.20:80。").waitFor();
  await accessible("replacing a forward");
  await dialog.getByRole("button", { name: "取消" }).click();
  assert.equal(await nat.getByText("192.168.80.21:81").count(), 0);
  await nat.getByRole("button", { name: "添加转发" }).click();
  await dialog.getByRole("button", { name: "替换" }).click();
  await nat.getByText("192.168.80.21:81").waitFor();
  await nat.getByRole("button", { name: "删除 tcp/8080" }).click();
  await dialog.getByRole("button", { name: "删除", exact: true }).click();
  await page.locator(".toasts").getByText("已删除。").waitFor();
  await nat.getByText("192.168.80.21:81").waitFor({ state: "detached" }); // the list is read again after the message

  // Settings: each disk has a folder; a folder off the disk is refused, a good one is kept.
  await page.goto(base + "/settings?part=vms");
  const card = page.locator("section", { has: page.getByRole("heading", { name: "虚拟机存放位置" }) });
  const row = card.locator("li", { has: page.locator("strong", { hasText: main.volume }) }).first();
  const field = row.getByRole("textbox");
  assert.equal(await field.inputValue(), vmDir);
  const elevate = async () => {
    const ask = page.getByRole("dialog", { name: "再次输入密码" });
    await ask.getByLabel("密码", { exact: true }).fill(password);
    await ask.getByRole("button", { name: "确认" }).click();
  };
  await field.fill("not/absolute");
  await row.getByRole("button", { name: "保存 " + main.volume + " 的文件夹" }).click();
  await elevate();
  await card.getByText("文件夹必须是这块盘上的完整路径。").waitFor();
  const mine = path.join(data, "my-machines");
  await field.fill(mine);
  await row.getByRole("button", { name: "保存 " + main.volume + " 的文件夹" }).click();
  await page.locator(".toasts").getByText("已保存 " + main.volume + " 的文件夹。").waitFor();
  await row.getByText("手动指定").waitFor();
  await accessible("places");
  await row.getByRole("button", { name: "恢复 " + main.volume + " 的默认文件夹" }).click();
  await row.getByText("来自启动参数 -vm-dir").waitFor();

  // Whoever manages the machines and the settings without being a super user sees the folders only.
  const ordinary = async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), user: { name: "viewer", super: false }, permissions: { monitor: "view", vms: "manage", access: "none", system: "manage" } } });
  };
  await page.route("**/api/v1/session", ordinary);
  await page.reload();
  await card.getByText("只有超级管理员能更改文件夹。").waitFor();
  assert.equal(await field.inputValue(), vmDir);
  assert.equal(await field.getAttribute("readonly"), "");
  assert.equal(await card.getByRole("button").count(), 0);
  await accessible("places, to look at");
  await page.unroute("**/api/v1/session", ordinary);

  // The real image calls are in the journal, refusals included; the faked VMware calls are not.
  const log = await page.evaluate(() => fetch("/api/v1/operations").then((r) => r.text()));
  for (const want of ['"kind":"network"', '"action":"setForward"', '"kind":"image"', '"action":"upload"', '"action":"delete"', '"result":"exists"', '"result":"invalidName"'])
    assert(log.includes(want), "journal lacks " + want);
  assert(!readdirSync(path.join(data, "images")).some((f) => f.endsWith(".part")), "no partial upload is left");
  console.log("Images, wizard, editor with rename, snapshots, clone, register, maintenance, networks and delete checks passed");
} finally {
  await browser.close();
  servers.forEach((server) => server.kill());
  await new Promise((done) => setTimeout(done, 300)); // the panel still writes while it ends
  rmSync(data, { recursive: true, force: true });
}
