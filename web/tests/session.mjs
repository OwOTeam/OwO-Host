// For tests that run against a panel someone already started (OWOHOST_TEST_URL, default
// http://127.0.0.1:8780), such as the one devpanel.mjs starts: they sign in first, as every panel
// needs a login. OWOHOST_TEST_USER and OWOHOST_TEST_PASSWORD default to devpanel.mjs's account.
export const base = process.env.OWOHOST_TEST_URL ?? "http://127.0.0.1:8780";
export const devUser = process.env.OWOHOST_TEST_USER ?? "admin";
export const devPassword = process.env.OWOHOST_TEST_PASSWORD ?? "owohost-dev";

/**
 * Signs in once and hands out pages and contexts that carry the session. cookie goes on requests
 * a test sends from Node itself.
 */
export async function signedIn(browser) {
  const response = await fetch(base + "/api/v1/login", { method: "POST", body: JSON.stringify({ user: devUser, password: devPassword }) });
  if (!response.ok) throw Error(`signing in to ${base} failed (HTTP ${response.status}); start a panel with: node web/tests/devpanel.mjs`);
  const [name, value] = response.headers.get("set-cookie").split(";")[0].split("=");
  const add = async (context) => {
    await context.addCookies([{ name, value, url: base }]);
    return context;
  };
  return {
    cookie: name + "=" + value,
    newContext: async (options) => add(await browser.newContext({ locale: "zh-CN", ...options })),
    newPage: async (options) => (await add(await browser.newContext({ locale: "zh-CN", ...options }))).newPage(),
  };
}
