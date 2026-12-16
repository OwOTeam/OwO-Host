import { Fragment, lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { CLIGuide } from "./CLIGuide";
import { Connections } from "./Connections";
import { DDNS } from "./DDNS";
import { Devices } from "./Devices";
import { Forwards } from "./Forwards";
import { Health } from "./Health";
import { GitHubMark, Icon } from "./Icon";
import logo from "./logo.svg";
import { loadPanelTitle, setPageTitle, usePanelTitle } from "./panelTitle";
import { Inventory } from "./Inventory";
import { Login } from "./Login";
import { ListenTrial } from "./Listen";
import { Alerts, useAlerts } from "./Alerts";
import { Accounts } from "./Accounts";
import { useAdminFeatures } from "./adminApi";
import { Firewall } from "./Firewall";
import { SSHCerts } from "./SSHCerts";
import { WireGuard } from "./WireGuard";
import { Operations } from "./Operations";
import { Settings } from "./Settings";
import { Update, useUpdate } from "./Update";
import { Images } from "./Images";
import { useManage } from "./manageApi";
import { followLinks, useCurrentFirst, usePath, useStartOfPage } from "./nav";
import { NewVM } from "./NewVM";
import { Networks } from "./Networks";
import { Overview } from "./Overview";
import { Processes } from "./Processes";
import { VMDetail } from "./VMDetail";
import { VMEdit } from "./VMEdit";
import { fmt, t } from "./i18n";
import { Toasts } from "./toast";
import "./style.css";
import "./toast.css";

/** The project on GitHub, linked from the header. */
const repository = "https://github.com/OwOTeam/OwO-Host";

// The terminal brings its own renderer; load it only when that page opens.
const Terminal = lazy(() => import("./Terminal").then((m) => ({ default: m.Terminal })));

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
    group: t.navMonitor,
    icon: "health",
    path: "/health",
    title: t.health,
    skip: t.skipHealth,
    target: "#health",
    Page: Health,
    feature: "password",
  },
  {
    group: t.navMonitor,
    icon: "processes",
    path: "/processes",
    title: t.processes,
    skip: t.skipProcesses,
    target: "#processes",
    Page: Processes,
    feature: "password",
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
    icon: "network",
    path: "/networks",
    title: t.networks,
    skip: t.skipNetworks,
    target: "#networks",
    Page: Networks,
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
    group: t.navAccess,
    icon: "users",
    path: "/accounts",
    title: t.accounts,
    skip: t.skipAccounts,
    target: "#accounts",
    Page: Accounts,
    feature: "accounts",
  },
  {
    group: t.navAccess,
    icon: "certificate",
    path: "/ssh-certs",
    title: t.sshCerts,
    skip: t.skipSSHCerts,
    target: "#ssh-certs",
    Page: SSHCerts,
    feature: "certs",
  },
  {
    group: t.navAccess,
    icon: "shield",
    path: "/wireguard",
    title: t.wireguard,
    skip: t.skipWireGuard,
    target: "#wireguard",
    Page: WireGuard,
    feature: "wireguard",
  },
  {
    group: t.navAccess,
    icon: "firewall",
    path: "/firewall",
    title: t.firewall,
    skip: t.skipFirewall,
    target: "#firewall",
    Page: Firewall,
    feature: "firewall",
  },
  {
    group: t.navAccess,
    icon: "forward",
    path: "/forwards",
    title: t.forwards,
    skip: t.skipForwards,
    target: "#forwards",
    Page: Forwards,
    feature: "password",
  },
  {
    group: t.navAccess,
    icon: "globe",
    path: "/ddns",
    title: t.ddns,
    skip: t.skipDdns,
    target: "#ddns",
    Page: DDNS,
    feature: "password",
  },
  {
    group: t.navSystem,
    icon: "settings",
    path: "/settings",
    title: t.settings,
    skip: t.skipSettings,
    target: "#settings",
    Page: Settings,
  },
  {
    group: t.navSystem,
    icon: "terminal",
    path: "/terminal",
    title: t.terminal,
    skip: t.skipTerminal,
    target: "#terminal",
    Page: Terminal,
    feature: "terminal",
  },
  {
    group: t.navSystem,
    icon: "key",
    path: "/connections",
    title: t.connectionsPage,
    skip: t.skipConnections,
    target: "#connections",
    Page: Connections,
    feature: "terminal",
  },
  {
    group: t.navSystem,
    icon: "book",
    path: "/cli",
    title: t.cli,
    skip: t.skipCli,
    target: "#cli",
    Page: CLIGuide,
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
const groups = [t.navMonitor, t.navVirtual, t.navAccess, t.navSystem];
const themes = ["system", "light", "dark"] as const;
type Theme = (typeof themes)[number];

function savedTheme(): Theme {
  const value = stored("owo-theme");
  return themes.find((name) => name === value) ?? "system";
}

function stored(key: string) {
  try {
    return localStorage.getItem(key);
  } catch {
    return null;
  }
}
function store(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    /* Storage is optional. */
  }
}

/** Whether the panel offers the terminal, connections and keys (started with -terminal). */
function useTerminalEnabled(enabled: boolean) {
  const [on, setOn] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    fetch("/api/v1/settings")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => setOn(!!data?.terminal), () => setOn(false));
  }, [enabled]);
  return on;
}

/** Tablet widths always use the icon rail; wider screens use it when the user collapses the sidebar. */
const railWidths = "(min-width: 650px) and (max-width: 1023px)";
function useMatch(query: string) {
  const [matches, setMatches] = useState(() => matchMedia(query).matches);
  useEffect(() => {
    const list = matchMedia(query);
    const update = () => setMatches(list.matches);
    list.addEventListener("change", update);
    return () => list.removeEventListener("change", update);
  }, [query]);
  return matches;
}

/** Appearance and sign-out, kept out of the top bar until asked for. Escape or a click elsewhere closes it. */
function UserMenu({
  theme,
  onTheme,
  user,
  onLogout,
}: {
  theme: Theme;
  onTheme: (theme: Theme) => void;
  user: string | null;
  onLogout: () => void;
}) {
  const ref = useRef<HTMLDetailsElement>(null);
  useEffect(() => {
    const away = (e: PointerEvent) => {
      const menu = ref.current;
      if (menu?.open && !menu.contains(e.target as Node)) menu.open = false;
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, []);
  function close() {
    const menu = ref.current;
    if (!menu?.open) return;
    menu.open = false;
    menu.querySelector("summary")?.focus();
  }
  return (
    <details className="user-menu" ref={ref} onKeyDown={(e) => e.key === "Escape" && close()}>
      <summary>
        <Icon name="user" />
        <span>{user ?? t.theme}</span>
      </summary>
      <div className="menu">
        <label>
          {t.theme}
          <select value={theme} onChange={(e) => onTheme(e.target.value as Theme)}>
            {themes.map((v) => (
              <option key={v} value={v}>
                {t[v]}
              </option>
            ))}
          </select>
        </label>
        {user && (
          <button type="button" onClick={onLogout}>
            {t.logout}
          </button>
        )}
      </div>
    </details>
  );
}

function App() {
  const path = usePath();
  // /vms/new, /vms/<id> and /vms/<id>/edit are sub-pages of "虚拟机", which the navigation keeps marked.
  const sub = path.match(/^\/vms\/([^/]+)(\/edit)?\/?$/);
  const creating = sub?.[1] === "new" && !sub[2];
  const editId = sub?.[2] ? sub[1] : undefined;
  const detailId = sub && !creating && !editId ? sub[1] : undefined;
  const subTitle = creating ? t.newVM : editId ? t.editTitle : t.vmDetail;
  const current =
    pages.find((page) => page.path === (sub ? "/vms" : path)) ??
    pages[0];
  const { Page } = current;
  const [session, setSession] = useState<{
    authRequired: boolean;
    authenticated: boolean;
  } | null>(null);
  const checkSession = useCallback(async () => {
    // Another tab may have renamed the panel; the title is cheap to read again.
    void loadPanelTitle();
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
  const panelTitle = usePanelTitle();
  const [theme, setTheme] = useState(savedTheme);
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    store("owo-theme", theme);
  }, [theme]);
  const [collapsed, setCollapsed] = useState(() => stored("owo-side") === "collapsed");
  useEffect(() => store("owo-side", collapsed ? "collapsed" : "open"), [collapsed]);
  const rail = useMatch(railWidths) || collapsed;
  useEffect(() => {
    if (!detailId && !editId) setPageTitle(creating ? t.newVM : current.title);
  }, [current, detailId, editId, creating]);
  useStartOfPage(path);
  const manage = useManage(!!session && !locked);
  const terminal = useTerminalEnabled(!!session && !locked);
  // Host access needs the password: without one the panel has no session to ask again.
  const admin = useAdminFeatures(!!session?.authenticated);
  // "password" pages, such as forwards, dynamic DNS and system health, show on every system, with or without the helper.
  const features: string[] = [...admin, ...(terminal ? ["terminal"] : []), ...(session?.authenticated ? ["password"] : [])];
  const visible = pages.filter((page) => (!("manage" in page) || !!manage) && (!("feature" in page) || features.includes(page.feature)));
  const shown = !locked && !!session;
  const nav = useRef<HTMLElement>(null);
  useCurrentFirst(nav, `${path} ${visible.length} ${shown}`);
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
        <header className={"top" + (rail ? " rail" : "") + (shown ? "" : " locked")}>
          <strong className="brand">
            <span className="brand-mark">
              <img className="logo" src={logo} alt="" />
              <span className="brand-name">{t.brand}</span>
            </span>
            {panelTitle ? (
              <small className="panel-name" title={panelTitle}>
                {panelTitle}
              </small>
            ) : (
              <small>{t.hostPanel}</small>
            )}
          </strong>
          {shown && sub && (
            <nav className="crumbs" aria-label={t.breadcrumb}>
              <ol>
                <li>{current.group}</li>
                <li>
                  <a href={current.path}>{current.title}</a>
                </li>
                <li aria-current="page">{subTitle}</li>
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
            <a className="repo-link" href={repository} target="_blank" rel="noopener noreferrer">
              <GitHubMark />
              <span className="repo-name">OwOTeam/OwO-Host</span>
              <span className="sr-only">{t.repoLinkHint}</span>
            </a>
            <UserMenu
              theme={theme}
              onTheme={setTheme}
              user={session?.authenticated ? t.admin : null}
              onLogout={() => void logout()}
            />
          </div>
        </header>
        <div className={"body" + (shown ? "" : " locked") + (rail ? " rail" : "")}>
          {shown && (
            <nav className="side" id="side-nav" aria-label={t.navigation} ref={nav}>
              {groups.map((group) => {
                const items = visible.filter((page) => page.group === group);
                return (
                  items.length > 0 && (
                    <div className="nav-group" key={group}>
                      <p className="nav-title">{group}</p>
                      {items.map((page) => (
                        <a key={page.path} href={page.path} aria-current={page === current ? "page" : undefined}>
                          <Icon name={page.icon} />
                          <span>{page.title}</span>
                        </a>
                      ))}
                    </div>
                  )
                );
              })}
              <button
                type="button"
                className="side-toggle"
                aria-controls="side-nav"
                aria-expanded={!collapsed}
                onClick={() => setCollapsed(!collapsed)}
              >
                <Icon name="sidebar" />
                <span>{collapsed ? t.expandSidebar : t.collapseSidebar}</span>
              </button>
            </nav>
          )}
          <div className="stage">
            {shown && session?.authenticated && <ListenTrial />}
            {locked ? (
              <div className="auth">
                <Login onDone={() => void checkSession()} />
              </div>
            ) : (
              session && (
                <Fragment key={path}>
                  {creating ? (
                    <NewVM />
                  ) : editId ? (
                    <VMEdit id={decodeURIComponent(editId)} />
                  ) : detailId ? (
                    <VMDetail id={decodeURIComponent(detailId)} />
                  ) : (
                    <Suspense fallback={null}>
                      <Page />
                    </Suspense>
                  )}
                </Fragment>
              )
            )}
          </div>
        </div>
      </div>
      <Toasts />
    </>
  );
}
followLinks();
createRoot(document.getElementById("root")!).render(<App />);
