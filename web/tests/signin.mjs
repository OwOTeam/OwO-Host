// Stands in for the root helper's sign-in operations, on a Unix socket like the real one, so a test
// panel checks passwords without root. It also settles the panel's data folder. Only "admin" (a sudo member) and "viewer" (an ordinary user)
// exist; both use the password given. Every other operation answers like a helper without it.
import { writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { once } from "node:events";
import path from "node:path";

export const admin = "admin";

/**
 * Makes a fresh panel open at its root, without a login entry, and show every function at once
 * instead of the first-use guide.
 */
export function settle(dir) {
  writeFileSync(path.join(dir, "entry.json"), '{"path":""}');
  const seen = { tier: "full", done: true, lookSeen: true };
  writeFileSync(path.join(dir, "guide.json"), JSON.stringify({ schemaVersion: 1, accounts: { admin: seen, viewer: seen } }));
}

export async function signInHelper(dir, password) {
  settle(dir);
  const socket = path.join(dir, "helper.sock");
  const users = {
    admin: { name: "admin", uid: 1000, groups: ["admin", "sudo"], super: true },
    viewer: { name: "viewer", uid: 1001, groups: ["viewer", "ops"], super: false },
  };
  const send = (res, status, body) => {
    res.writeHead(status, { "content-type": "application/json" });
    res.end(JSON.stringify(body));
  };
  const server = createServer(async (req, res) => {
    let raw = "";
    for await (const chunk of req) raw += chunk;
    const url = new URL(req.url, "http://helper");
    if (req.method === "POST" && url.pathname === "/v1/auth/verify") {
      const body = JSON.parse(raw || "{}");
      const user = users[body.user];
      return user && body.password === password ? send(res, 200, user) : send(res, 401, { error: "wrongPassword" });
    }
    const one = url.pathname.match(/^\/v1\/auth\/users\/([\w-]+)$/);
    if (req.method === "GET" && one) return users[one[1]] ? send(res, 200, users[one[1]]) : send(res, 404, { error: "noAccount" });
    if (req.method === "GET" && url.pathname === "/v1/auth/directory") {
      return send(res, 200, { schemaVersion: 1, users: Object.values(users), groups: ["admin", "ops", "sudo", "viewer"] });
    }
    res.writeHead(404, { "content-type": "text/plain" });
    res.end("404 page not found\n");
  });
  server.listen(socket);
  server.unref(); // the test ends when its own work is done
  await once(server, "listening");
  return { socket, close: () => server.close(), forget: (name) => delete users[name] };
}

/** Fills the login form; the caller clicks 登录 or presses Enter. */
export async function fillLogin(page, password, user = admin) {
  await page.getByLabel("用户名").fill(user);
  await page.getByLabel("密码", { exact: true }).fill(password);
}
