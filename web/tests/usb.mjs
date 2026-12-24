// USB devices: the message on any page when one is plugged in or pulled out, and the USB storage card
// on the devices page (mount, unmount, eject). Starts its own panel; the privileged helper and the
// change feed are replaced in the page, so nothing on this machine is mounted or switched off.
// The helper's own rules are covered by the Go tests. Needs bin/owohost and bin/mock-vmrest.
import assert from "node:assert/strict";
import { accessible, withPanel } from "./fixture.mjs";
import { wrappedCells } from "./oneline.mjs";

if (process.platform !== "linux") {
  console.log("USB storage: skipped, Linux only");
  process.exit(0);
}

const disks = () => [
  {
    name: "sdb",
    port: "2-1.4",
    vendor: "SanDisk",
    model: "Ultra Fit",
    size: 30752636928,
    system: false,
    partitions: [
      { name: "sdb1", size: 536870912, fsType: "vfat", label: "EFI", mounts: [], mountable: true },
      { name: "sdb2", size: 30215766016, fsType: "exfat", label: "Holiday photos from the long trip to the mountains 2026", mounts: ["/media/owohost/Holiday_photos_from_the_long_trip_to_the_mountains_2026"], mountable: true },
      { name: "sdb3", size: 1048576, fsType: "crypto_LUKS", mounts: [], mountable: false },
    ],
  },
  { name: "sdc", port: "3-2", vendor: "WD", model: "Elements", size: 2000398934016, system: true, partitions: [{ name: "sdc1", size: 2000397885440, fsType: "ext4", mounts: ["/srv/vms"], mountable: true }] },
];

await withPanel(8826, async ({ page, base, password }) => {
  // The change feed: empty at first, then one stick arrives, then two devices leave at once.
  let changes = [];
  let latest = 1000;
  await page.route("**/api/v1/devices/usb-changes*", (route) => {
    const after = Number(new URL(route.request().url()).searchParams.get("after"));
    route.fulfill({ json: { schemaVersion: 1, latest, changes: after ? changes.filter((c) => c.seq > after) : [] } });
  });
  let state = disks();
  const calls = [];
  let elevated = false;
  await page.route("**/api/v1/admin/**", async (route) => {
    const request = route.request();
    const p = new URL(request.url()).pathname.replace("/api/v1/admin", "");
    if (request.method() === "GET" && p === "/usb") return route.fulfill({ json: { schemaVersion: 1, disks: state } });
    if (!elevated) return route.fulfill({ status: 403, json: { error: "elevationRequired" } });
    const body = request.postDataJSON();
    calls.push(p + " " + JSON.stringify(body));
    const part = state[0].partitions.find((x) => x.name === body.partition);
    if (p === "/usb/mount") {
      part.mounts = ["/media/owohost/" + part.label];
      return route.fulfill({ json: { schemaVersion: 1, mount: part.mounts[0] } });
    }
    if (p === "/usb/unmount") return route.fulfill({ status: 409, json: { error: "inUse", detail: "vmware-vmx (2140)" } });
    if (p === "/usb/eject") {
      state = state.slice(1);
      return route.fulfill({ json: { schemaVersion: 1, poweredOff: true } });
    }
    return route.fulfill({ status: 404, json: { error: "notFound" } });
  });
  await page.route("**/api/v1/elevate", async (route) => {
    const response = await route.fetch();
    elevated = response.ok();
    await route.fulfill({ response });
  });

  await page.goto(base + "/devices");
  const card = page.getByRole("region", { name: "USB 存储" });
  await card.getByText("SanDisk Ultra Fit").waitFor();
  await card.getByText("系统在用").waitFor();
  assert.equal(await card.getByRole("button", { name: /sdc1/ }).count(), 0, "a system drive has no actions");
  assert.equal(await card.getByRole("button", { name: "弹出 WD Elements" }).count(), 0);
  assert.equal(await card.getByRole("button", { name: /sdb3/ }).count(), 0, "an encrypted partition cannot be mounted");
  assert.deepEqual(await page.evaluate(wrappedCells), [], "one-line cells");

  // Mount read-only: the password is asked once, then the result pops up.
  await card.getByRole("button", { name: "挂载 EFI（sdb1）" }).click();
  const dialog = page.getByRole("dialog", { name: "挂载 EFI（sdb1）" });
  await dialog.getByLabel("只读挂载").check();
  await dialog.getByRole("button", { name: "挂载" }).click();
  await page.getByRole("dialog", { name: "再次输入密码" }).getByLabel("密码", { exact: true }).fill(password);
  await page.getByRole("button", { name: "确认" }).click();
  await page.locator(".toast").getByText("已挂载到 /media/owohost/EFI").waitFor();
  assert.deepEqual(calls, ['/usb/mount {"partition":"sdb1","readOnly":true}']);
  await card.getByRole("button", { name: "卸载 EFI（sdb1）" }).waitFor();

  // A busy partition says who holds it.
  await card.getByRole("button", { name: /^卸载 Holiday/ }).click();
  await page.locator(".toast").getByText("还有程序在使用它，先关闭这些程序（vmware-vmx (2140)）").waitFor();

  await accessible(page, "usb-storage");

  // Eject asks first; the drive is gone afterwards.
  await card.getByRole("button", { name: "弹出 SanDisk Ultra Fit" }).click();
  const confirm = page.getByRole("dialog", { name: "弹出 SanDisk Ultra Fit？" });
  await confirm.getByText("之后要重新插拔才能再用").waitFor();
  await confirm.getByRole("button", { name: "弹出" }).click();
  await page.locator(".toast").getByText("已弹出 SanDisk Ultra Fit，可以拔下了。").waitFor();
  await card.getByText("SanDisk Ultra Fit").waitFor({ state: "detached" });

  // Plugging in shows a message on another page too; several at once become one line.
  await page.goto(base + "/");
  await page.locator("main#overview").waitFor();
  changes = [{ seq: 1001, kind: "added", at: new Date().toISOString(), device: { id: "1-2", name: "DataTraveler 3.0" } }];
  latest = 1001;
  await page.locator(".toast").getByText("已接入 USB 设备：DataTraveler 3.0").waitFor({ timeout: 12000 });
  changes.push(
    { seq: 1002, kind: "removed", at: new Date().toISOString(), device: { id: "1-2", name: "DataTraveler 3.0" } },
    { seq: 1003, kind: "removed", at: new Date().toISOString(), device: { id: "1-3", manufacturer: "Logitech" } },
  );
  latest = 1003;
  await page.locator(".toast").getByText("USB 设备有变化：接入 0 个，移除 2 个。到设备页查看。").waitFor({ timeout: 12000 });
  // The next page carries on from the last number: nothing is reported twice.
  await page.goto(base + "/alerts");
  await page.waitForTimeout(1500);
  assert.equal(await page.locator(".toast").getByText("DataTraveler").count(), 0);

  // The alert channels can also hear about it: off until ticked.
  await page.goto(base + "/settings?part=notices");
  const tick = page.getByLabel("USB 设备接入或移除时，也发到告警渠道");
  assert.equal(await tick.isChecked(), false);
  await tick.check();
  await page.locator(".toast").getByText("已保存通知设置").waitFor();
  const saved = await (await page.request.get(base + "/api/v1/alerts/notices")).json();
  assert.equal(saved.options.usb, true);
});
console.log("USB storage and messages: ok");
