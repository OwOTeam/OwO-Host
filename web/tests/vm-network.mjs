import assert from "node:assert/strict";
import { chromium } from "playwright";
import { base, signedIn } from "./session.mjs";

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH || undefined,
});
try {
  const page = await (await signedIn(browser)).newPage();
  const requests = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/network")) requests.push(r.url());
  });
  await page.goto(
    new URL("/vms", base).href,
  );
  const atlas = page.getByRole("button", { name: "Atlas Linux · 虚拟机详情" });
  await atlas.waitFor();
  assert.equal(requests.length, 0);
  await atlas.click();
  await page.getByText("192.0.2.10", { exact: true }).waitFor();
  const detail = page.locator(".vm-network");
  assert.equal(await detail.locator("li").count(), 2);
  assert.match(await detail.innerText(), /vmnet8/);
  await page
    .getByRole("button", { name: "Windows Studio · 虚拟机详情" })
    .click();
  await detail.getByText("当前电源状态不支持该查询").waitFor();
  assert.equal(await detail.locator("li").count(), 1);
  await page.getByRole("button", { name: "Debian Lab · 虚拟机详情" }).click();
  await detail.getByText("未配置网卡").waitFor();
  await page.route("**/vm-03/network", (route) =>
    route.fulfill({
      json: { adapters: null, adapterError: "forbidden", ip: "2001:db8::1" },
    }),
  );
  await detail.getByRole("button", { name: "刷新网络信息" }).click();
  await detail.getByText("当前账户无权读取").waitFor();
  await detail.getByText("2001:db8::1").waitFor();
  await page.setViewportSize({ width: 320, height: 800 });
  assert(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= innerWidth,
    ),
  );
  await page.getByRole("button", { name: "Debian Lab · 虚拟机详情" }).click();
  assert.equal(await detail.count(), 0);
  console.log(
    "On-demand network details, separate field errors, refresh, collapse and narrow layout passed.",
  );
} finally {
  await browser.close();
}
