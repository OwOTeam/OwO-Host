import { useCallback, useEffect, useState } from "react";
import { createRoot } from "react-dom/client";
import { Devices } from "./Devices";
import { Icon } from "./Icon";
import { Inventory } from "./Inventory";
import { Login } from "./Login";
import { Alerts, useAlerts } from "./Alerts";
import { Operations } from "./Operations";
import { Update, useUpdate } from "./Update";
import { Images } from "./Images";
import { useManage } from "./manageApi";
import { NewVM } from "./NewVM";
import { Overview } from "./Overview";
import { VMDetail } from "./VMDetail";
import { VMEdit } from "./VMEdit";
import { fmt, t } from "./i18n";
import "./style.css";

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
    group: t.navMonitor,
    icon: "devices",
    path: "/devices",
    title: t.devices,
    skip: t.skipDevices,
    target: "#devices",
    Page: Devices,
  },
  {
    group: t.navMonitor,
    icon: "bell",
    path: "/alerts",
    title: t.alerts,
    skip: t.skipAlerts,
    target: "#alerts",
    Page: Alerts,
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
    group: t.navVirtual,
    icon: "disc",
    path: "/images",
    title: t.images,
    skip: t.skipImages,
    target: "#images",
    Page: Images,
    manage: true,
  },
  {
    group: t.navVirtual,
    icon: "journal",
    path: "/operations",
    title: t.operations,
    skip: t.skipOperations,
    target: "#operations",
    Page: Operations,
  },
  {
    group: t.navSystem,
    icon: "update",
    path: "/update",
    title: t.update,
    skip: t.skipUpdate,
    target: "#update",
    Page: Update,
  },
] as const;
const groups = [t.navMonitor, t.navVirtual, t.navSystem];
const themes = ["system", "light", "dark"] as const;
type Theme = (typeof themes)[number];

function savedTheme(): Theme {
  try {
    const value = localStorage.getItem("owo-theme");
    return themes.find((name) => name === value) ?? "system";
  } catch {
    return "system";
  }
}

function App() {
  // /vms/new, /vms/<id> and /vms/<id>/edit are sub-pages of "虚拟机", which the navigation keeps marked.
  const sub = location.pathname.match(/^\/vms\/([^/]+)(\/edit)?\/?$/);
  const creating = sub?.[1] === "new" && !sub[2];
  const editId = sub?.[2] ? sub[1] : undefined;
  const detailId = sub && !creating && !editId ? sub[1] : undefined;
  const subTitle = creating ? t.newVM : editId ? t.editTitle : t.vmDetail;
  const current =
    pages.find((page) => page.path === (sub ? "/vms" : location.pathname)) ??
    pages[0];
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
  const [theme, setTheme] = useState(savedTheme);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem("owo-theme", theme);
    } catch {
      /* Storage is optional. */
    }
  }, [theme]);
  useEffect(() => {
    if (!detailId && !editId) document.title = (creating ? t.newVM : current.title) + " · OwO! VM";
  }, [current, detailId, editId, creating]);
  const manage = useManage(!!session && !locked);
  const shown = !locked && !!session;
  const { status: updates } = useUpdate();
  const { view: alertView } = useAlerts();
  const firing = alertView?.active ?? [];
  return (
    <>
      {!locked && (
        <a className="skip" href={sub ? (creating ? "#new-vm" : editId ? "#vm-edit" : "#vm-detail") : current.target}>
          {sub ? (creating ? t.skipNewVM : editId ? t.skipVMEdit : t.skipVMDetail) : current.skip}
        </a>
      )}
      <div className="app">
        <header className="top glass">
          <strong className="brand">
            <span className="logo" aria-hidden="true">
              <Icon name="logo" />
            </span>
            <span>{t.brand}</span>
            <small>{t.hostPanel}</small>
          </strong>
          {shown && (
            <nav className="crumbs" aria-label={t.breadcrumb}>
              <ol>
                <li>{current.group}</li>
                {sub ? (
                  <>
                    <li>
                      <a href={current.path}>{current.title}</a>
                    </li>
                    <li aria-current="page">{subTitle}</li>
                  </>
                ) : (
                  <li aria-current="page">{current.title}</li>
                )}
              </ol>
            </nav>
          )}
          <div className="tools">
            {shown && firing.length > 0 && (
              <a
                className={"update-chip alert-chip" + (firing.some((a) => a.severity === "critical") ? " critical" : "")}
                href="/alerts"
              >
                {fmt(t.alertChip, { n: firing.length })}
              </a>
            )}
            {shown && updates?.available && updates.latest && (
              <a className="update-chip" href="/update">
                {fmt(t.updateAvailableChip, { tag: updates.latest.tag })}
              </a>
            )}
            <label className="theme">
              <span className="label-text">{t.theme}</span>
              <select
                value={theme}
                onChange={(e) => setTheme(e.target.value as Theme)}
              >
                {themes.map((v) => (
                  <option key={v} value={v}>
                    {t[v]}
                  </option>
                ))}
              </select>
            </label>
            {session?.authenticated && (
              <>
                <span className="user">{t.admin}</span>
                <button type="button" onClick={() => void logout()}>
                  {t.logout}
                </button>
              </>
            )}
          </div>
        </header>
        <div className={"body" + (shown ? "" : " locked")}>
          {shown && (
            <nav className="side glass" aria-label={t.navigation}>
              {groups.map((group) => (
                <div className="nav-group" key={group}>
                  <p className="nav-title">{group}</p>
                  {pages
                    .filter((page) => page.group === group && (!("manage" in page) || !!manage))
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
          )}
          <div className="stage">
            {locked ? (
              <div className="auth">
                <Login onDone={() => void checkSession()} />
              </div>
            ) : (
              session &&
              (creating ? (
                <NewVM />
              ) : editId ? (
                <VMEdit id={decodeURIComponent(editId)} />
              ) : detailId ? (
                <VMDetail id={decodeURIComponent(detailId)} />
              ) : (
                <Page />
              ))
            )}
          </div>
        </div>
      </div>
    </>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
