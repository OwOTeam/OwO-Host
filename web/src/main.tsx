import { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Inventory } from "./Inventory";
import { Overview } from "./Overview";
import t from "./locales/zh-CN.json";
import "./style.css";
import { Devices } from "./Devices";
import { Login } from "./Login";
import { Icon } from "./Icon";
const pages = [
  {
    group: t.navMonitor,
    icon: "overview",
    path: "/",
    title: t.overview,
    skip: t.skipOverview,
    target: "#overview",
    Page: Overview,
  },
  {
    group: t.navVirtual,
    icon: "vms",
    path: "/vms",
    title: t.title,
    skip: t.skip,
    target: "#inventory",
    Page: Inventory,
  },
  {
    group: t.navMonitor,
    icon: "devices",
    path: "/devices",
    title: t.devices,
    skip: t.skipDevices,
    target: "#devices",
    Page: Devices,
  },
] as const;
const groups = [t.navMonitor, t.navVirtual];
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
  const shown = !locked && !!session;
  return (
    <>
      {!locked && (
        <a className="skip" href={current.target}>
          {current.skip}
        </a>
      )}
      <div className={"app" + (shown ? "" : " locked")}>
        {shown && (
          <div className="side">
            <strong className="brand">
              <span className="logo" aria-hidden="true">
                <Icon name="logo" />
              </span>
              <span>{t.brand}</span>
            </strong>
            <nav aria-label={t.navigation}>
              {groups.map((group) => (
                <div className="nav-group" key={group}>
                  <p className="nav-title">{group}</p>
                  {pages
                    .filter((page) => page.group === group)
                    .map((page) => (
                      <a
                        key={page.path}
                        href={page.path}
                        aria-current={page === current ? "page" : undefined}
                      >
                        <Icon name={page.icon} />
                        <span>{page.title}</span>
                      </a>
                    ))}
                </div>
              ))}
            </nav>
          </div>
        )}
        <div className="stage">
          <header className="top">
            <div className="crumb">
              <span>
                {t.brand} · {t.hostPanel}
              </span>
              {shown && (
                <>
                  <span aria-hidden="true">/</span>
                  <strong>{current.title}</strong>
                </>
              )}
            </div>
            <div className="tools">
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
            <div className="auth">
              <Login onDone={() => void checkSession()} />
            </div>
          ) : (
            session && <Page />
          )}
        </div>
      </div>
    </>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
