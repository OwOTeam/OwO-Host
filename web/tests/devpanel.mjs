// A panel for development and for the tests that need one already running: the cycle mock vmrest
// and a panel on its own data folder, with a stand-in sign-in helper (user admin, password
// owohost-dev, or OWOHOST_TEST_PASSWORD). Runs until Ctrl+C. Needs bin/owohost and bin/mock-vmrest.
//   node web/tests/devpanel.mjs [port] [none]   (default 8780; vmrest takes the next port;
//   none starts the panel without a VMware source, as overview.mjs expects)
import { spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { devPassword, devUser } from "./session.mjs";
import { signInHelper } from "./signin.mjs";

const port = Number(process.argv[2] ?? 8780);
const source = process.argv[3] === "none" ? [] : ["-source", "mock", "-endpoint", `http://127.0.0.1:${port + 1}`];
const bin = (name) => fileURLToPath(new URL("../../bin/" + name, import.meta.url)) + (process.platform === "win32" ? ".exe" : "");
const data = mkdtempSync(path.join(tmpdir(), "owohost-dev-"));
const helper = await signInHelper(data, devPassword);
const children = [
  spawn(bin("mock-vmrest"), ["-scenario", "cycle", "-port", String(port + 1)], { stdio: "inherit" }),
  spawn(bin("owohost"), [...source, "-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket, "-vm-dir", path.join(data, "vms"), "-openrgb", "mock"], { stdio: "inherit" }),
];
console.log(`Panel on http://127.0.0.1:${port}; sign in as ${devUser} / ${devPassword}. Ctrl+C stops it.`);
const stop = () => {
  children.forEach((c) => c.kill());
  helper.close();
  setTimeout(() => {
    rmSync(data, { recursive: true, force: true });
    process.exit(0);
  }, 300);
};
process.on("SIGINT", stop);
process.on("SIGTERM", stop);
setInterval(() => {}, 1 << 30); // the helper's socket does not hold the process open
