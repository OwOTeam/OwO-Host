import { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Inventory } from "./Inventory";
import { Overview } from "./Overview";
import t from "./locales/zh-CN.json";
import "./style.css";
import { Devices } from "./Devices";
import { Login } from "./Login";
const pages = [
  {
    path: "/",
    title: t.overview,
    skip: t.skipOverview,
    target: "#overview",
    Page: Overview,
  },
  {
    path: "/vms",
    title: t.title,
    skip: t.skip,
    target: "#inventory",
    Page: Inventory,
  },
  {
    path: "/devices",
    title: t.devices,
    skip: t.skipDevices,
    target: "#devices",
    Page: Devices,
  },
];
function App() {
  const current =
    pages.find((page) => page.path === location.pathname) ?? pages[0];
  const { Page } = current;
  const [session, setSession] = useState<{
    authRequired: boolean;
    authenticated: boolean;
  } | null>(null);
  const checkSession = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/session");
      if (response.ok) setSession(await response.json());
    } catch {
      /* The pages report an unreachable server themselves. */
      setSession((last) => last ?? { authRequired: false, authenticated: false });
    }
  }, []);
  useEffect(() => {
    void checkSession();
    const timer = window.setInterval(checkSession, 15000);
    return () => clearInterval(timer);
  }, [checkSession]);
  const locked = session?.authRequired && !session.authenticated;
  async function logout() {
    await fetch("/api/v1/logout", { method: "POST" });
    await checkSession();
  }
  const [theme, setTheme] = useState(() => {
    try {
      return localStorage.getItem("owo-theme") ?? "system";
    } catch {
      return "system";
    }
  });
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("owo-theme", theme);
    } catch {
      /* Storage is optional. */
    }
  }, [theme]);
  useEffect(() => {
    document.title = current.title + " · OwO VM";
  }, [current]);
  return (
    <>
      {!locked && (
        <a className="skip" href={current.target}>
          {current.skip}
        </a>
      )}
      <header>
        <div className="bar">
          <strong className="brand">
            <span className="logo" aria-hidden="true">
              ▤
            </span>
            {t.brand}
          </strong>
          <span className="section">{t.hostPanel}</span>
          <label className="theme">
            {t.theme}
            <select value={theme} onChange={(e) => setTheme(e.target.value)}>
              {(["system", "light", "dark"] as const).map((v) => (
                <option key={v} value={v}>
                  {t[v]}
                </option>
              ))}
            </select>
          </label>
          {session?.authenticated && (
            <button type="button" onClick={() => void logout()}>
              {t.logout}
            </button>
          )}
        </div>
      </header>
      {locked ? (
        <Login onDone={() => void checkSession()} />
      ) : (
        session && (
          <div className="shell">
            <nav aria-label={t.navigation}>
              {pages.map((page) => (
                <a
                  key={page.path}
                  href={page.path}
                  aria-current={page === current ? "page" : undefined}
                >
                  {page.title}
                </a>
              ))}
            </nav>
            <Page />
          </div>
        )
      )}
    </>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
