// Steady mock panel for the promo: devpanel.mjs with the steady scenario.
import { spawn } from "node:child_process";
import { mkdtempSync, mkdirSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { signInHelper } from "../../web/tests/signin.mjs";
const root = new URL("../../bin/", import.meta.url).pathname;
const port = 8790;
const data = mkdtempSync(path.join(tmpdir(), "owohost-promo-"));
mkdirSync(path.join(data, "vms"));
const helper = await signInHelper(data, "owohost-dev");
const kids = [
  spawn(root + "mock-vmrest", ["-scenario", "steady", "-port", String(port + 1)], { stdio: "inherit" }),
  spawn(root + "owohost", ["-source", "mock", "-endpoint", `http://127.0.0.1:${port + 1}`, "-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket, "-vm-dir", path.join(data, "vms"), "-openrgb", "mock"], { stdio: "inherit" }),
];
console.log("ready on", port);
process.on("SIGTERM", () => { kids.forEach((k) => k.kill()); helper.close(); process.exit(0); });
setInterval(() => {}, 1 << 30);
