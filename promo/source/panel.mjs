// Steady mock panel for the promo: devpanel.mjs with the steady scenario.
// On Windows the panel checks passwords with Windows itself, so a temporary build gets the demo
// account from demo-logon.go.txt instead. That build stays in the temp folder and serves this machine only.
import { execFileSync, spawn } from "node:child_process";
import { mkdtempSync, mkdirSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { signInHelper } from "../../web/tests/signin.mjs";
import { dir, repo } from "./common.mjs";
const port = 8790;
const data = mkdtempSync(path.join(tmpdir(), "owohost-promo-"));
mkdirSync(path.join(data, "vms"));
let bin = path.join(repo, "bin"), helper = { socket: path.join(data, "helper.sock"), close() {} };
if (process.platform === "win32") {
  bin = data;
  writeFileSync(path.join(data, "entry.json"), '{"path":""}'); // no login entry, as in signin.mjs
  const overlay = path.join(data, "overlay.json");
  writeFileSync(overlay, JSON.stringify({ Replace: { [path.join(repo, "internal/sysauth/logon_windows.go")]: path.join(dir, "demo-logon.go.txt") } }));
  execFileSync("go", ["build", "-overlay", overlay, "-o", data + path.sep, "./cmd/owohost", "./cmd/mock-vmrest"], { cwd: repo, stdio: "inherit" });
} else helper = await signInHelper(data, "owohost-dev");
const kids = [
  spawn(path.join(bin, "mock-vmrest"), ["-scenario", "steady", "-port", String(port + 1)], { stdio: "inherit" }),
  spawn(path.join(bin, "owohost"), ["-source", "mock", "-endpoint", `http://127.0.0.1:${port + 1}`, "-port", String(port), "-listen", "127.0.0.1", "-update-check=false", "-data", data, "-admin-socket", helper.socket, "-vm-dir", path.join(data, "vms"), "-openrgb", "mock"], { stdio: "inherit" }),
];
console.log("ready on", port);
for (const signal of ["SIGTERM", "SIGINT"]) process.on(signal, () => { kids.forEach((k) => k.kill()); helper.close(); process.exit(0); });
setInterval(() => {}, 1 << 30);
