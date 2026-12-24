// Missing programs, with GET /api/v1/components and the helper stood in by the page's routes:
// without VMware Workstation the VM pages leave the navigation and say where to get it, and the
// reminder can be ignored; scheduled tasks stay. WireGuard
// installs after a confirmation and the password, then its page works; nftables that cannot be
// installed hides the firewall. Nothing is installed. Needs a panel from devpanel.mjs.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { loadAxe } from "./axe.mjs";
import { wrappedCells } from "./oneline.mjs";
import { base, devPassword, signedIn } from "./session.mjs";

const browser = await chromium.launch({ executablePath: process.env.CHROMIUM_PATH || undefined });
try {
  const page = await (await signedIn(browser)).newPage();
  const components = [
    { id: "vmware", installed: false, canInstall: false, packages: [] },
    { id: "wireguard", installed: false, canInstall: true, packages: ["wireguard-tools", "iptables", "qrencode"] },
    { id: "nftables", installed: false, canInstall: false, packages: ["nftables"] },
    { id: "smartmontools", installed: true, canInstall: false, packages: ["smartmontools"] },
  ];
  let elevated = false;
  const installs = [];
  await page.route(/\/api\/v1\/(components|admin|elevate)/, (route) => {
    const path = new URL(route.request().url()).pathname;
    const ok = (body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
    if (path === "/api/v1/components") return ok({ schemaVersion: 1, components });
    if (path === "/api/v1/elevate") {
      elevated = true;
      return ok({ result: "ok" });
    }
    if (path === "/api/v1/admin") return ok({ schemaVersion: 1, supported: true, running: true, features: ["wireguard", "firewall"] });
    if (path === "/api/v1/admin/wireguard") return ok({ installed: true, qr: true, version: "wireguard-tools v1.0.20210914", interfaces: [] });
    const install = path.match(/^\/api\/v1\/admin\/components\/(\w+)\/install$/);
    if (install) {
      if (!elevated) return ok({ error: "elevationRequired" }, 403);
      installs.push(install[1]);
      components.find((c) => c.id === install[1]).installed = true;
      return ok({ result: "ok" });
    }
    return route.continue();
  });

  await page.goto(base + "/");
  const nav = page.getByRole("navigation", { name: "页面导航" });
  await nav.getByRole("link", { name: "WireGuard" }).waitFor();
  for (const hidden of ["虚拟机", "系统镜像", "虚拟网络", "防火墙"])
    assert.equal(await nav.getByRole("link", { name: hidden, exact: true }).count(), 0, `${hidden} is hidden`);
  await nav.getByRole("link", { name: "计划任务", exact: true }).waitFor();
  const notice = page.locator("main .notice", { hasText: "没有安装 VMware Workstation" });
  await notice.waitFor();

  // Ignored, the reminder stays away for the account, in other browsers too; Settings brings it back.
  const profile = () => page.evaluate(async () => (await fetch("/api/v1/guide")).json());
  const before = await profile();
  await page.route("**/api/v1/guide", (route) => (route.request().method() === "PUT" ? route.fulfill({ status: 500, json: { error: "saveFailed" } }) : route.continue()));
  await notice.getByRole("button", { name: "忽略" }).click();
  await page.locator(".toasts").getByText("没能保存这个选择").waitFor();
  await notice.waitFor();
  await page.unroute("**/api/v1/guide");
  await notice.getByRole("button", { name: "忽略" }).click();
  await page.locator(".toasts").getByText("可以在“设置 → 组件”里恢复").waitFor();
  await notice.waitFor({ state: "detached" });
  assert.deepEqual(await profile(), { ...before, ignoreVmware: true }, "nothing else changed");
  await page.reload();
  await nav.getByRole("link", { name: "WireGuard" }).waitFor();
  await page.locator("main .meters").first().waitFor();
  assert.equal(await notice.count(), 0);
  await page.goto(base + "/settings?part=components");
  const vmware = page.locator("main .need-list tr", { hasText: "VMware Workstation（可选）" });
  await vmware.getByText("未安装，已忽略提醒").waitFor();
  assert.equal(await vmware.locator(".pill.hold").count(), 0, "an optional component is no warning");
  await vmware.getByRole("button", { name: "恢复提醒" }).click();
  await vmware.getByText("未安装", { exact: true }).waitFor();
  assert.deepEqual(await profile(), before);
  await page.goto(base + "/");
  await notice.waitFor();
  assert.equal(await page.locator("main").getByText("尚未配置 VMware 数据源").count(), 0);

  // The VM pages, opened directly, only say how to get Workstation: never an install button.
  for (const path of ["/vms", "/vms/new", "/images"]) {
    await page.goto(base + path);
    await page.getByRole("heading", { name: "需要先安装 VMware Workstation" }).waitFor();
    assert.match(await page.getByRole("link", { name: "博通的下载说明" }).getAttribute("href"), /^https:\/\/knowledge\.broadcom\.com\//);
    assert.equal(await page.locator("main button.primary").count(), 0);
  }
  await page.goto(base + "/firewall");
  await page.getByText("sudo apt install nftables").waitFor();

  // WireGuard: ask, the password, install; then the page itself.
  await page.goto(base + "/wireguard");
  await page.getByRole("button", { name: "安装 WireGuard" }).click();
  const confirm = page.getByRole("dialog", { name: "安装 WireGuard？" });
  await confirm.getByText("wireguard-tools、iptables、qrencode", { exact: false }).waitFor();
  await confirm.getByRole("button", { name: "安装", exact: true }).click();
  await page.getByRole("textbox", { name: "密码", exact: true }).fill(devPassword);
  await page.getByRole("button", { name: "确认" }).click();
  await page.getByText("WireGuard 已安装").waitFor();
  await page.getByText("wireguard-tools v1.0.20210914").waitFor();
  assert.deepEqual(installs, ["wireguard"]);

  // Settings lists every one; the vmrest account card goes with Workstation.
  await page.goto(base + "/settings?part=components");
  const card = page.locator("main .need-list");
  await card.getByRole("cell", { name: "VMware Workstation" }).waitFor();
  assert.equal(await card.locator("tr", { hasText: "WireGuard" }).getByText("已安装").count(), 1);
  assert.equal(await card.locator("tr", { hasText: "nftables" }).getByText("未安装").count(), 1);
  await card.locator("tr", { hasText: "VMware" }).getByRole("link", { name: "查看安装方法" }).waitFor();
  assert.equal(await page.getByRole("heading", { name: "vmrest 账号" }).count(), 0);

  for (const path of ["/settings?part=components", "/vms"]) {
    await page.goto(base + path);
    await page.locator(path === "/vms" ? "main .need-body" : "main .need-list").waitFor();
    for (const theme of ["light", "dark"]) {
      await page.emulateMedia({ colorScheme: theme });
      for (const width of [390, 768, 1024, 1280, 1440]) {
        await page.setViewportSize({ width, height: 900 });
        assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${path} overflows at ${width} (${theme})`);
        if (width >= 768) assert.deepEqual(await page.evaluate(wrappedCells), [], `${path} at ${width} (${theme})`);
      }
      await loadAxe(page);
      const result = await page.evaluate(() => window.axe.run(document.querySelector("main"), { runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21aa", "wcag22aa"] } }));
      assert.deepEqual(result.violations.map((v) => `${path} ${theme} ${v.id} ${v.nodes.map((n) => n.target).join(" ")}`), []);
    }
  }
  console.log("Components: VM pages hidden with Broadcom's steps, WireGuard installed after asking, nftables hidden; widths and axe passed");
} finally {
  await browser.close();
}
