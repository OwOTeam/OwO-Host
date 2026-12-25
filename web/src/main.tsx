import { lazy, Suspense, useCallback, useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { PageBoundary } from "./Boundary";
import { CLIGuide } from "./CLIGuide";
import { Connections } from "./Connections";
import { DDNS } from "./DDNS";
import { Devices } from "./Devices";
import { Lighting } from "./Lighting";
import { Cleanup } from "./Cleanup";
import { Schedules } from "./Schedules";
import { Logs } from "./Logs";
import { Peers } from "./Peers";
import { Backups } from "./Backups";
import { Forwards } from "./Forwards";
import { Health } from "./Health";
import { GitHubMark, Icon } from "./Icon";
import logo from "./logo.svg";
import { loadPanelTitle, setPageTitle, usePanelTitle } from "./panelTitle";
import { Inventory } from "./Inventory";
import { Login } from "./Login";
import { ListenTrial } from "./Listen";
import { Alerts, useAlerts } from "./Alerts";
import { Access, levelRank, type Level, type Section } from "./Access";
import { Accounts } from "./Accounts";
import { useAdminFeatures } from "./adminApi";
import { Firewall } from "./Firewall";
import { SSHCerts } from "./SSHCerts";
import { DNS } from "./DNS";
import { WireGuard } from "./WireGuard";
import { Operations } from "./Operations";
import { Settings } from "./Settings";
import { Update, useUpdate } from "./Update";
import { Images } from "./Images";
import { useManage } from "./manageApi";
import { missing, useNeeds, VMwareReminder } from "./needs";
import { NeedPage } from "./NeedViews";
import { followLinks, go, useCurrentFirst, usePath, useQuietScrollbar, useRailLabels, useStartOfPage } from "./nav";
import { NewVM } from "./NewVM";
import { Networks } from "./Networks";
import { Overview } from "./Overview";
import { Processes } from "./Processes";
import { VMDetail } from "./VMDetail";
import { VMEdit } from "./VMEdit";
import { VMConsole } from "./VMConsole";
import { fmt, language, languages, setLanguage, t, type Language } from "./i18n";
import { notify, Toasts } from "./toast";
import { Notice } from "./ui";
import { OffersContext, SessionContext } from "./session";
import { store, stored } from "./storage";
import { followLook, forgetLook, onFollowed, reportLook } from "./lookSync";
import { readOverview } from "./overviewLayout";
import { applyInterface, applyTheme, interfaces, savedInterface, savedTheme, themes, watchGlass, type Interface, type Theme } from "./appearance";
import { GatePage, GuideSummary, TierDialog, ViewOnly, type Reach } from "./Guide";
import { reaches, readGuide, saveGuide, tierNames, TierContext, useInUse, type GuideState, type Tier } from "./tiers";
import { LookNews, WelcomeDialog } from "./Look";
import { advancedSteps, mainSteps, someMachine, Tour } from "./Tour";
import { useUsbChanges } from "./usbChanges";
import "./style.css";
import "./toast.css";
import "./glass.css";

/** The project on GitHub, linked from the header. */
const repository = "https://github.com/OwOTeam/OwO-Host";

// The terminal brings its own renderer; load it only when that page opens.
const Terminal = lazy(() => import("./Terminal").then((m) => ({ default: m.Terminal })));

const pages = [
  {
    group: "common",
    icon: "overview",
    path: "/",
    tier: "basic",
    section: "monitor",
    title: t.overview,
    skip: t.skipOverview,
    target: "#overview",
    Page: Overview,
  },
  {
    group: "common",
    icon: "bell",
    path: "/alerts",
    tier: "basic",
    section: "monitor",
    title: t.alerts,
    skip: t.skipAlerts,
    target: "#alerts",
    Page: Alerts,
  },
  {
    group: "host",
    icon: "devices",
    path: "/devices",
    tier: "basic",
    section: "monitor",
    title: t.devices,
    skip: t.skipDevices,
    target: "#devices",
    Page: Devices,
  },
  {
    group: "host",
    icon: "health",
    path: "/health",
    tier: "basic",
    section: "monitor",
    title: t.health,
    skip: t.skipHealth,
    target: "#health",
    Page: Health,
  },
  {
    group: "host",
    icon: "processes",
    path: "/processes",
    tier: "standard",
    section: "monitor",
    title: t.processes,
    skip: t.skipProcesses,
    target: "#processes",
    Page: Processes,
  },
  {
    group: "host",
    icon: "journal",
    path: "/logs",
    tier: "standard",
    section: "access",
    title: t.logs,
    skip: t.skipLogs,
    target: "#logs",
    Page: Logs,
    feature: "logs",
  },
  {
    group: "host",
    icon: "cleanup",
    path: "/cleanup",
    tier: "standard",
    section: "access",
    title: t.cleanup,
    skip: t.skipCleanup,
    target: "#cleanup",
    Page: Cleanup,
    feature: "cleanup",
  },
  {
    group: "host",
    icon: "light",
    path: "/lighting",
    tier: "standard",
    section: "monitor",
    title: t.lighting,
    skip: t.skipLighting,
    target: "#lighting",
    Page: Lighting,
  },
  {
    group: "virtual",
    icon: "vms",
    path: "/vms",
    tier: "basic",
    section: "vms",
    title: t.title,
    skip: t.skip,
    target: "#inventory",
    Page: Inventory,
    needs: "vmware",
  },
  {
    group: "virtual",
    icon: "disc",
    path: "/images",
    tier: "standard",
    section: "vms",
    title: t.images,
    skip: t.skipImages,
    target: "#images",
    Page: Images,
    manage: true,
    needs: "vmware",
  },
  {
    group: "virtual",
    icon: "network",
    path: "/networks",
    tier: "full",
    section: "vms",
    title: t.networks,
    skip: t.skipNetworks,
    target: "#networks",
    Page: Networks,
    manage: true,
    needs: "vmware",
  },
  {
    group: "virtual",
    icon: "clock",
    path: "/schedules",
    tier: "standard",
    section: "vms",
    title: t.schedules,
    skip: t.skipSchedules,
    target: "#schedules",
    Page: Schedules,
  },
  {
    group: "virtual",
    icon: "tasks",
    path: "/operations",
    tier: "basic",
    section: "vms",
    title: t.operations,
    skip: t.skipOperations,
    target: "#operations",
    Page: Operations,
  },
  {
    group: "network",
    icon: "shield",
    path: "/wireguard",
    tier: "full",
    section: "access",
    title: t.wireguard,
    skip: t.skipWireGuard,
    target: "#wireguard",
    Page: WireGuard,
    feature: "wireguard",
    needs: "wireguard",
  },
  {
    group: "network",
    icon: "names",
    path: "/dns",
    tier: "full",
    section: "access",
    title: t.internalDns,
    skip: t.skipDns,
    target: "#dns",
    Page: DNS,
    feature: "dns",
    needs: "dnsmasq",
  },
  {
    group: "network",
    icon: "firewall",
    path: "/firewall",
    tier: "full",
    section: "access",
    title: t.firewall,
    skip: t.skipFirewall,
    target: "#firewall",
    Page: Firewall,
    feature: "firewall",
    needs: "nftables",
  },
  {
    group: "network",
    icon: "forward",
    path: "/forwards",
    tier: "full",
    section: "access",
    title: t.forwards,
    skip: t.skipForwards,
    target: "#forwards",
    Page: Forwards,
  },
  {
    group: "network",
    icon: "globe",
    path: "/ddns",
    tier: "full",
    section: "access",
    title: t.ddns,
    skip: t.skipDdns,
    target: "#ddns",
    Page: DDNS,
  },
  {
    group: "accounts",
    icon: "users",
    path: "/accounts",
    tier: "full",
    section: "access",
    title: t.accounts,
    skip: t.skipAccounts,
    target: "#accounts",
    Page: Accounts,
    feature: "accounts",
  },
  {
    group: "accounts",
    icon: "certificate",
    path: "/ssh-certs",
    tier: "full",
    section: "access",
    title: t.sshCerts,
    skip: t.skipSSHCerts,
    target: "#ssh-certs",
    Page: SSHCerts,
    feature: "certs",
  },
  {
    group: "accounts",
    icon: "lock",
    path: "/access",
    tier: "full",
    section: "super",
    title: t.accessTitle,
    skip: t.skipAccess,
    target: "#access",
    Page: Access,
  },
  {
    group: "accounts",
    icon: "terminal",
    path: "/terminal",
    tier: "full",
    section: "super",
    title: t.terminal,
    skip: t.skipTerminal,
    target: "#terminal",
    Page: Terminal,
    feature: "terminal",
  },
  {
    group: "accounts",
    icon: "key",
    path: "/connections",
    tier: "full",
    section: "super",
    title: t.connectionsPage,
    skip: t.skipConnections,
    target: "#connections",
    Page: Connections,
    feature: "terminal",
  },
  {
    group: "system",
    icon: "settings",
    path: "/settings",
    tier: "basic",
    section: "system",
    title: t.settings,
    skip: t.skipSettings,
    target: "#settings",
    Page: Settings,
  },
  {
    group: "system",
    icon: "nodes",
    path: "/peers",
    tier: "standard",
    section: "system",
    title: t.peers,
    skip: t.skipPeers,
    target: "#peers",
    Page: Peers,
  },
  {
    group: "system",
    icon: "folder",
    path: "/backups",
    tier: "standard",
    section: "system",
    title: t.backups,
    skip: t.skipBackups,
    target: "#backups",
    Page: Backups,
    feature: "backups",
  },
  {
    group: "system",
    icon: "update",
    path: "/update",
    tier: "basic",
    section: "system",
    title: t.update,
    skip: t.skipUpdate,
    target: "#update",
    Page: Update,
  },
  {
    group: "system",
    icon: "book",
    path: "/cli",
    tier: "standard",
    title: t.cli,
    skip: t.skipCli,
    target: "#cli",
    Page: CLIGuide,
  },
] as const;
/** The navigation's parts. What is needed most often comes first and has no heading. */
const groups = [
  { id: "common", title: "" },
  { id: "host", title: t.navHost },
  { id: "virtual", title: t.navVirtual },
  { id: "network", title: t.navNetwork },
  { id: "accounts", title: t.navAccounts },
  { id: "system", title: t.navSystem },
] as const;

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

/** Appearance, language and sign-out, kept out of the top bar until asked for. Escape or a click elsewhere closes it. */
function UserMenu({
  theme,
  onTheme,
  look,
  onLook,
  user,
  tier,
  onTier,
  onGuide,
  onLogout,
}: {
  theme: Theme;
  onTheme: (theme: Theme) => void;
  look: Interface;
  onLook: (look: Interface) => void;
  user: string | null;
  tier: Tier;
  onTier: () => void;
  onGuide: () => void;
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
        <label>
          {t.look}
          <select value={look} onChange={(e) => onLook(e.target.value as Interface)}>
            {interfaces.map((v) => (
              <option key={v} value={v}>
                {v === "glass" ? t.lookGlass : t.lookClassic}
              </option>
            ))}
          </select>
        </label>
        <label>
          {t.language}
          <select value={language} onChange={(e) => setLanguage(e.target.value as Language)}>
            {Object.entries(languages).map(([value, { name }]) => (
              <option key={value} value={value} lang={value}>
                {name}
              </option>
            ))}
          </select>
        </label>
        {user && (
          <>
            <button type="button" onClick={() => (close(), onTier())}>
              {fmt(t.tierMenu, { name: tierNames[tier] })}
            </button>
            <button type="button" onClick={() => (close(), onGuide())}>
              {t.guideMenu}
            </button>
            <button type="button" onClick={onLogout}>
              {t.logout}
            </button>
          </>
        )}
      </div>
    </details>
  );
}

function App() {
  const path = usePath();
  // /vms/new, /vms/<id>, /vms/<id>/edit and /vms/<id>/console are sub-pages of "Virtual machines", which the navigation keeps marked.
  const sub = path.match(/^\/vms\/([^/]+)(\/edit|\/console)?\/?$/);
  const creating = sub?.[1] === "new" && !sub[2];
  const editId = sub?.[2] === "/edit" ? sub[1] : undefined;
  const consoleId = sub?.[2] === "/console" ? sub[1] : undefined;
  const detailId = sub && !creating && !sub[2] ? sub[1] : undefined;
  const subTitle = creating ? t.newVM : editId ? t.editTitle : consoleId ? t.console : t.vmDetail;
  const current =
    pages.find((page) => page.path === (sub ? "/vms" : path)) ??
    pages[0];
  const { Page } = current;
  const [session, setSession] = useState<{
    authenticated: boolean;
    user?: { name: string; super: boolean };
    permissions?: Record<Section, Level>;
  } | null>(null);
  const [guide, setGuide] = useState<GuideState | null>(null);
  const saves = useRef(0);
  const checkSession = useCallback(async () => {
    // Another tab may have renamed the panel; the title is cheap to read again.
    void loadPanelTitle();
    try {
      const response = await fetch("/api/v1/session");
      if (!response.ok) return;
      const next = await response.json();
      if (next.authenticated) {
        const asked = saves.current;
        const state = await readGuide();
        // What was chosen here meanwhile is newer than the answer. Without one, nothing is hidden.
        if (asked === saves.current) setGuide((last) => state ?? last ?? { tier: "full", done: true, lookSeen: true });
      }
      setSession(next);
    } catch {
      /* The pages report an unreachable server themselves. */
      setSession((last) => last ?? { authenticated: false });
    }
  }, []);
  useEffect(() => {
    void checkSession();
    const timer = window.setInterval(checkSession, 15000);
    return () => clearInterval(timer);
  }, [checkSession]);
  const locked = !!session && !session.authenticated;
  async function logout() {
    await fetch("/api/v1/logout", { method: "POST" });
    await checkSession();
  }
  const panelTitle = usePanelTitle();
  const [theme, setTheme] = useState(savedTheme);
  useEffect(() => applyTheme(theme), [theme]);
  const [look, setLook] = useState(savedInterface);
  useEffect(() => applyInterface(look), [look]);
  useEffect(watchGlass, []);
  // Where the account syncs its look with other panels, this browser follows it.
  const signedIn = !!session?.authenticated;
  useEffect(() => {
    onFollowed((next, style) => {
      setTheme(next);
      setLook(style);
    });
    if (signedIn) void readOverview().then((page) => page && followLook(page));
    else forgetLook();
  }, [signedIn]);
  useEffect(() => void reportLook(), [theme, look]);
  const [collapsed, setCollapsed] = useState(() => stored("owo-side") === "collapsed");
  useEffect(() => store("owo-side", collapsed ? "collapsed" : "open"), [collapsed]);
  const rail = useMatch(railWidths) || collapsed;
  // Groups fold only where their headings show: not in the icon rail or the phone's row.
  const [folded, setFolded] = useState(() => (stored("owo-nav-folded") ?? "").split(",").filter(Boolean));
  useEffect(() => store("owo-nav-folded", folded.join(",")), [folded]);
  const foldable = useMatch("(min-width: 1024px)") && !collapsed;
  useEffect(() => {
    if (!detailId && !editId && !consoleId) setPageTitle(creating ? t.newVM : current.title);
  }, [current, detailId, editId, consoleId, creating]);
  useStartOfPage(path);
  const manage = useManage(!!session && !locked);
  const terminal = useTerminalEnabled(!!session && !locked);
  const admin = useAdminFeatures(!!session?.authenticated);
  const features: string[] = [...(admin ?? []), ...(terminal ? ["terminal"] : [])];
  const needs = useNeeds(!!session?.authenticated);
  const lacking = (page: (typeof pages)[number]) => missing(needs, "needs" in page ? page.needs : undefined);
  // A page whose program is missing shows only how to install it; the navigation leaves it out
  // when the panel cannot install it either (VMware Workstation, or no apt).
  const offered = (page: (typeof pages)[number]) => {
    const need = lacking(page);
    return !need || (need.id !== "vmware" && need.canInstall);
  };
  // A page shows when the account may at least look at its section; "super" pages need a super user.
  const permitted = (page: (typeof pages)[number]) => {
    if (!("section" in page)) return true;
    if (page.section === "super") return !!session?.user?.super;
    return levelRank[session?.permissions?.[page.section as Section] ?? "none"] > 0;
  };
  const available = pages.filter((page) => permitted(page) && (!("manage" in page) || !!manage) && (!("feature" in page) || features.includes(page.feature)) && offered(page));
  const shown = !locked && !!session;

  // The guide: how the panel looks, choosing a level, the tour of its pages, how things stand, and the advanced tour.
  const [phase, setPhase] = useState<"news" | "welcome" | "tier" | "choose" | "tour" | "summary" | "advanced" | null>(null);
  const [wanted, setWanted] = useState<Tier | null>(null); // the level a page suggested
  const [machine, setMachine] = useState<string>();
  const [trial, setTrial] = useState<boolean | null>(null);
  const [peeks, setPeeks] = useState<string[]>([]);
  const asked = useRef(false);
  const reach: Reach = {
    title: (path) => available.find((page) => page.path === path)?.title,
    can: (section, level) => !!session?.user?.super || levelRank[session?.permissions?.[section] ?? "none"] >= levelRank[level],
    super: !!session?.user?.super,
  };
  // The advanced tour shows the panel as the highest level has it; the account's own level stays.
  const tier: Tier = phase === "advanced" ? "full" : (guide?.tier ?? "full");
  const above = available.filter((page) => !reaches(tier, page.tier));
  const used = useInUse(shown ? above.map((page) => page.path) : []);
  const visible = available.filter((page) => !above.includes(page) || used.includes(page.path) || peeks.includes(page.path));
  const hidden = available.length - visible.length;
  // Creating and editing a machine start one level above looking at the list.
  const gateKey = creating || editId ? "vm-edit" : current.path;
  const needed: Tier = gateKey === "vm-edit" ? "standard" : current.tier;
  const enough = reaches(tier, needed) || peeks.includes(gateKey);
  const viewOnly = !enough && used.includes(gateKey);
  // Creating and changing a machine need more than looking at the list does.
  const allowed = permitted(current) && (!(creating || editId) || reach.can("vms", "manage"));
  const gated = !enough && !viewOnly && allowed;

  async function keep(next: Partial<GuideState>, failed = t.tierSaveFailed) {
    saves.current++;
    if (next.tier && next.tier !== guide?.tier) setPeeks([]);
    setGuide((last) => last && { ...last, ...next });
    const saved = await saveGuide(next);
    if (!saved) notify(failed, true);
    return saved;
  }
  async function ignoreVMware(on: boolean) {
    if (!(await keep({ ignoreVmware: on }, t.needIgnoreFailed))) setGuide((last) => last && { ...last, ignoreVmware: !on });
    else if (on && reach.can("system", "view")) notify(t.needIgnored);
  }
  const chooseTier = (needed: Tier | null = null) => {
    setWanted(needed);
    setPhase("tier");
  };
  // Once per sign-in, for an account that has not been through it, and never over a listen trial.
  // An account from before the interface styles hears about them instead.
  useEffect(() => {
    if (!shown) {
      asked.current = false;
      setPhase(null);
      setTrial(null);
      setPeeks([]);
      setGuide(null);
    } else if (guide && !(guide.done && guide.lookSeen) && trial === false && !asked.current) {
      asked.current = true;
      setPhase(guide.done ? "news" : "welcome");
    }
  }, [shown, guide, trial]);
  useEffect(() => {
    if (phase === "tour") void someMachine().then(setMachine);
  }, [phase]);
  const more = guide ? advancedSteps(reach, guide.tier, machine) : [];
  /** Skipping before the tour keeps the level a new account starts with. */
  function skipGuide() {
    if (guide && !guide.done) {
      void keep({ done: true, lookSeen: true });
      notify(fmt(t.tierDefaulted, { name: tierNames[guide.tier] }));
    }
    setPhase(null);
  }
  function endTour(skipped: boolean) {
    if (guide && !guide.done) void keep({ done: true, lookSeen: true });
    if (skipped) notify(t.tourSkipped);
    setPhase(skipped || phase === "advanced" ? null : "summary");
  }
  useUsbChanges(shown && (!!session?.user?.super || levelRank[session?.permissions?.monitor ?? "none"] > 0));
  const nav = useRef<HTMLElement>(null);
  useCurrentFirst(nav, `${path} ${visible.length} ${shown}`);
  useRailLabels(nav, shown);
  useQuietScrollbar(nav, shown);
  const { status: updates } = useUpdate();
  const { view: alertView } = useAlerts();
  const firing = alertView?.active ?? [];
  return (
    <SessionContext.Provider value={{ super: !!session?.user?.super, permissions: session?.permissions ?? {} }}>
    <TierContext.Provider value={tier}>
    <OffersContext.Provider value={{ pages: available.filter((page) => !above.includes(page)).map((page) => page.path), above: above.map((page) => page.path), features, settled: !!admin }}>
    <VMwareReminder.Provider value={{ ignored: !!guide?.ignoreVmware, ignore: (on) => void ignoreVMware(on) }}>
      {!locked && (
        <a className="skip" href={sub && allowed && !lacking(current) ? (creating ? "#new-vm" : editId ? "#vm-edit" : consoleId ? "#vm-console" : "#vm-detail") : current.target}>
          {sub && allowed && !lacking(current) ? (creating ? t.skipNewVM : editId ? t.skipVMEdit : consoleId ? t.skipVMConsole : t.skipVMDetail) : current.skip}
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
                <li>{groups.find((group) => group.id === current.group)?.title}</li>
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
                <Icon name="alert" />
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
              look={look}
              onLook={setLook}
              user={session?.user?.name ?? null}
              tier={guide?.tier ?? "full"}
              onTier={() => chooseTier()}
              onGuide={() => {
                setWanted(null);
                setPhase("welcome");
              }}
              onLogout={() => void logout()}
            />
          </div>
        </header>
        <div className={"body" + (shown ? "" : " locked") + (rail ? " rail" : "")}>
          {shown && (
            <nav className="side" id="side-nav" aria-label={t.navigation} ref={nav}>
              {groups.map(({ id, title }) => {
                const items = visible.filter((page) => page.group === id);
                if (!items.length) return null;
                const closed = foldable && folded.includes(id);
                return (
                  <div className="nav-group" key={id}>
                    {title && (
                      <button
                        type="button"
                        className="nav-title"
                        aria-expanded={!closed}
                        onClick={() => setFolded(closed ? folded.filter((other) => other !== id) : [...folded, id])}
                      >
                        {title}
                        <Icon name="chevron" />
                      </button>
                    )}
                    {items
                      .filter((page) => !closed || page === current)
                      .map((page) => (
                        <a key={page.path} href={page.path} aria-current={page === current ? "page" : undefined}>
                          <Icon name={page.icon} />
                          <span>
                            {page.title}
                            {above.includes(page) && <small>{used.includes(page.path) ? t.tierInUse : t.tierPeeked}</small>}
                          </span>
                        </a>
                      ))}
                  </div>
                );
              })}
              {hidden > 0 && (
                <button type="button" className="side-more" onClick={() => chooseTier()}>
                  <Icon name="more" />
                  <span>{fmt(t.tierHidden, { n: hidden })}</span>
                </button>
              )}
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
            {shown && session?.authenticated && <ListenTrial onPending={setTrial} />}
            {locked ? (
              <div className="auth">
                <Login onDone={() => void checkSession()} />
              </div>
            ) : (
              session && (
                <PageBoundary key={path} title={sub ? subTitle : current.title} target={current.target.slice(1)}>
                  {!allowed ? (
                    <main id={current.target.slice(1)} tabIndex={-1}>
                      <Notice role="status">{t.noPermission}</Notice>
                    </main>
                  ) : gated ? (
                    <GatePage
                      path={current.path}
                      title={gateKey === "vm-edit" ? subTitle : current.title}
                      target={gateKey === "vm-edit" ? (creating ? "new-vm" : "vm-edit") : current.target.slice(1)}
                      needed={needed}
                      onPeek={() => setPeeks([...peeks, gateKey])}
                      onSwitch={() => chooseTier(needed)}
                    />
                  ) : lacking(current) ? (
                    <NeedPage need={lacking(current)!} title={current.title} target={current.target.slice(1)} />
                  ) : creating ? (
                    <NewVM />
                  ) : editId ? (
                    <VMEdit id={decodeURIComponent(editId)} />
                  ) : consoleId ? (
                    <VMConsole id={decodeURIComponent(consoleId)} />
                  ) : detailId ? (
                    <VMDetail id={decodeURIComponent(detailId)} />
                  ) : (
                    <Suspense fallback={null}>
                      {viewOnly ? (
                        <ViewOnly title={current.title} needed={needed} onSwitch={() => chooseTier(needed)}>
                          <Page />
                        </ViewOnly>
                      ) : (
                        <Page />
                      )}
                    </Suspense>
                  )}
                </PageBoundary>
              )
            )}
          </div>
        </div>
      </div>
      {phase === "news" && (
        <LookNews
          look={look}
          onLook={setLook}
          onGuide={() => {
            void keep({ lookSeen: true });
            setPhase("choose");
          }}
          onClose={() => {
            void keep({ lookSeen: true });
            setPhase(null);
          }}
        />
      )}
      {guide && phase === "welcome" && (
        <WelcomeDialog first={!guide.done} theme={theme} onTheme={setTheme} look={look} onLook={setLook} onNext={() => setPhase("choose")} onSkip={skipGuide} />
      )}
      {guide && (phase === "tier" || phase === "choose") && (
        <TierDialog
          key={phase}
          tier={wanted ?? guide.tier}
          reach={reach}
          first={phase === "choose"}
          onClose={() => (phase === "choose" ? skipGuide() : setPhase(null))}
          onDone={(next) => {
            void keep({ tier: next });
            if (phase === "tier") notify(fmt(t.tierSaved, { name: tierNames[next] }));
            setPhase(phase === "tier" ? null : "tour");
          }}
        />
      )}
      {guide && phase === "tour" && <Tour key="main" label={t.tourLabel} steps={mainSteps(reach, guide.tier)} onDone={() => endTour(false)} onSkip={() => endTour(true)} />}
      {guide && phase === "summary" && (
        <GuideSummary
          reach={reach}
          more={more.length > 0}
          onMore={() => setPhase("advanced")}
          onClose={(path) => {
            setPhase(null);
            if (path) go(path);
          }}
        />
      )}
      {guide && phase === "advanced" && <Tour key="advanced" label={t.tourLabelMore} steps={more} onDone={() => endTour(false)} onSkip={() => endTour(true)} />}
      <Toasts />
    </VMwareReminder.Provider>
    </OffersContext.Provider>
    </TierContext.Provider>
    </SessionContext.Provider>
  );
}
followLinks();
createRoot(document.getElementById("root")!).render(<App />);
