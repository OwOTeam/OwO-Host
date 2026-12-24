// Page geometry on every route: the frame owns page padding and block spacing, nothing collides.
// Starts its own mock vmrest and panel. Needs bin/owohost and bin/mock-vmrest.
//   node web/tests/layout.mjs [glass]   (the classic interface without it; both can run side by side)
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { randomBytes } from "node:crypto";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium } from "playwright";
import { wrappedCells } from "./oneline.mjs";
import { fillLogin, signInHelper } from "./signin.mjs";

const bin = (name) =>
  fileURLToPath(new URL("../../bin/" + name, import.meta.url)) +
  (process.platform === "win32" ? ".exe" : "");
const look = process.argv[2] === "glass" ? "glass" : "classic";
const port = look === "glass" ? 8813 : 8811;
const password = randomBytes(12).toString("base64url");
const data = mkdtempSync(path.join(tmpdir(), "owohost-layout-"));
const helper = await signInHelper(data, password);
const servers = [
  spawn(bin("mock-vmrest"), ["-scenario", "steady", "-port", String(port)]),
  spawn(bin("owohost"), [
    ...`-source mock -endpoint http://127.0.0.1:${port} -port ${port + 1} -listen 127.0.0.1 -update-check=false`.split(" "),
    "-data", data, "-admin-socket", helper.socket, "-vm-dir", path.join(data, "vms"),
  ]),
];
const base = `http://127.0.0.1:${port + 1}`;
const routes = ["/", "/devices", "/alerts", "/vms", "/networks", "/connections", "/settings", "/settings?part=notices", "/settings?part=components", "/settings?part=danger", "/cli", "/vms/new", "/vms/vm-01", "/vms/vm-02/edit", "/images", "/operations", "/update", "/forwards", "/ddns", "/health", "/processes", "/access"];
const widths = [390, 768, 1100, 1440, 2000];

/** Runs in the page: every rule the frame promises, as a list of broken ones. */
function measure() {
  const problems = [];
  const main = document.querySelector("main");
  const stage = document.querySelector(".stage");
  const side = document.querySelector(".side");
  const name = (el) => el.tagName.toLowerCase() + (el.id ? "#" + el.id : "") + (el.classList.length ? "." + [...el.classList].join(".") : "");
  const m = main.getBoundingClientRect();
  const s = stage.getBoundingClientRect();
  const pad = parseFloat(getComputedStyle(main).paddingLeft);
  if (pad < 12) problems.push(`main padding ${pad}px`);
  if (side && getComputedStyle(side).flexDirection === "column") {
    const gap = m.left + pad - side.getBoundingClientRect().right;
    if (gap < 16) problems.push(`content ${Math.round(gap)}px from the sidebar`);
  }
  // On phones the navigation is one row under the header, however short the page.
  if (side && getComputedStyle(side).flexDirection === "row" && side.getBoundingClientRect().height > 64)
    problems.push(`navigation row ${Math.round(side.getBoundingClientRect().height)}px high`);
  const left = m.left - s.left;
  const right = s.right - m.right;
  if (Math.abs(left - right) > 2) problems.push(`main not centred: ${Math.round(left)} / ${Math.round(right)}`);
  // Page blocks: visible direct children of main, in order, must not touch or overlap.
  // The login card stacks its own small parts, so it is left out.
  const blocks = main.classList.contains("login") ? [] : [...main.children].filter((el) => {
    const style = getComputedStyle(el);
    return style.display !== "none" && style.position !== "absolute" && el.getBoundingClientRect().height > 0;
  });
  for (let i = 1; i < blocks.length; i++) {
    const gap = blocks[i].getBoundingClientRect().top - blocks[i - 1].getBoundingClientRect().bottom;
    if (gap < 8) problems.push(`${name(blocks[i - 1])} → ${name(blocks[i])} gap ${Math.round(gap)}px`);
  }
  // Nothing spills out of a card or panel sideways.
  for (const box of main.querySelectorAll(".card, .panel")) {
    if (box.scrollWidth > box.clientWidth + 1) problems.push(`${name(box)} overflows by ${box.scrollWidth - box.clientWidth}px`);
  }
  // Fields in a two-column form fill their column.
  for (const control of main.querySelectorAll(".form-grid .field :is(input, select, textarea)")) {
    const field = control.closest(".field").getBoundingClientRect().width;
    if (control.getBoundingClientRect().width < field - 1) problems.push(`${name(control)} narrower than its field`);
  }
  return problems;
}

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
  await page.addInitScript((name) => localStorage.setItem("owo-interface", name), look);
  const found = [];
  const check = async (label) => {
    for (const width of widths) {
      await page.setViewportSize({ width, height: 900 });
      for (const problem of await page.evaluate(measure)) found.push(`${label} @${width}: ${problem}`);
      // Tables show as tables from 768px; below that rows stack and wrap by design.
      if (width >= 768) for (const problem of await page.evaluate(wrappedCells)) found.push(`${label} @${width}: ${problem}`);
    }
  };

  await page.goto(base + "/");
  await page.locator("main.login").waitFor();
  await check("login");
  await fillLogin(page, password);
  await page.getByRole("button", { name: "登录", exact: true }).click();
  await page.locator("main#overview").waitFor();

  for (const route of routes) {
    await page.goto(base + route);
    await page.locator("main h1").first().waitFor();
    await page.waitForTimeout(400); // let the first poll fill the page
    await check(route);
  }
  assert.deepEqual(found, [], "layout problems:\n" + found.join("\n"));
  console.log(`${look}: frame padding, centring, block spacing, card overflow, form fields and one-line table cells passed on ${routes.length + 1} pages at ${widths.length} widths`);

  // Links switch pages inside the loaded panel; back returns to the last page.
  // On a phone the current page's link comes first in the navigation row, however far along it is.
  const currentFirst = async (route) => {
    // Give the row a frame to settle after the page or the list of links changes.
    await page.waitForTimeout(200);
    const place = await page.evaluate(() => {
      const row = document.querySelector("#side-nav");
      const link = row.querySelector('[aria-current="page"]').getBoundingClientRect();
      const box = row.getBoundingClientRect();
      return {
        offset: Math.round(link.left - box.left - parseFloat(getComputedStyle(row).paddingInlineStart)),
        inView: link.left >= box.left && link.right <= box.right + 1,
        atEnd: row.scrollLeft + row.clientWidth >= row.scrollWidth - 1,
      };
    });
    // First in the row; near the end, where the row cannot scroll further, at least fully in view.
    const ok = Math.abs(place.offset) <= 1 || (place.atEnd && place.inView);
    assert.ok(ok, `${route}: current link ${place.offset}px from the start of the row`);
  };
  await page.setViewportSize({ width: 390, height: 900 });
  await page.goto(base + "/update");
  await page.locator("main#update").waitFor();
  await currentFirst("/update (opened directly)");
  await page.goto(base + "/");
  await page.evaluate(() => (window.loaded = true));
  for (const route of ["/ddns", "/update", "/devices"]) {
    await page.locator(`#side-nav a[href="${route}"]`).click();
    await page.waitForURL(base + route);
    assert.equal(await page.locator(`#side-nav a[href="${route}"]`).getAttribute("aria-current"), "page");
    await currentFirst(route);
  }
  await page.goBack();
  await page.waitForURL(base + "/update");
  await page.locator("main#update").waitFor();
  await currentFirst("/update (back)");
  assert.equal(await page.evaluate(() => window.loaded), true, "a link reloaded the page");
  console.log(look + ": navigation switched pages without reloading, back returned, and the current link came first on a phone");
} finally {
  await browser.close();
  for (const server of servers) server.kill();
  await new Promise((done) => setTimeout(done, 300));
  rmSync(data, { recursive: true, force: true });
}
