import { useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { bytes, percent } from "./format";
import { fmt, t } from "./i18n";
import { stateLabels, useInventory } from "./Inventory";
import { missing, useNeeds, VMwareReminder } from "./needs";
import { FiguresCard, mainVolume, memoryUse, NetworkCard, StorageCard, TrendCard, useAdapter, useHost, VMwareSummary, vramUse } from "./OverviewCards";
import { Grid, Picker, useHand } from "./OverviewEdit";
import { isStandard, kinds, put, readOverview, saveOverview, standard, type Placed, type Saved, type WakeDevice } from "./overviewLayout";
import { useSamples } from "./overviewSamples";
import { usePanelTitle } from "./panelTitle";
import { ForwardsCard, LightsCard, PowerCard, ServicesCard, WakeCard } from "./QuickCards";
import { ScopeTag } from "./scope";
import { OffersContext, useCan } from "./session";
import { notify } from "./toast";
import { Connection, Notice, PageHeader } from "./ui";
import { AlertsCard, OperationsCard, PeersCard, PlanCard, TunnelsCard } from "./ViewCards";
import { VMComparison } from "./VMUsage";

/** The host's Cockpit console, when one answers; the panel links to it rather than doing package
 * updates itself. */
function useCockpit() {
  const [url, setUrl] = useState("");
  useEffect(() => {
    fetch("/api/v1/cockpit")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => setUrl(d?.url ?? ""), () => setUrl(""));
  }, []);
  return url;
}
const faulty = new Set([
  "partial",
  "offline",
  "certificate",
  "unauthorized",
  "invalid",
  "upstreamError",
  "apiError",
]);

export function Overview() {
  const panelTitle = usePanelTitle();
  const { view, offline } = useHost();
  const needs = useNeeds();
  const noVMware = !!missing(needs, "vmware");
  const mayVMs = useCan("vms");
  const reminder = useContext(VMwareReminder);
  const seesVMs = mayVMs && !noVMware;
  const inventory = useInventory(seesVMs);
  const point = view?.history.at(-1);
  const host = view?.host;
  const links = view?.interfaces ?? [];
  const [selected, choose] = useAdapter(links);
  const cpu = point?.cpu;
  const memoryPercent = memoryUse(point);
  const age =
    host?.boot && point
      ? Math.max(0, Math.floor((Date.parse(point.at) / 1000 - host.boot) / 60))
      : null;
  const cockpit = useCockpit();
  const issues: string[] = [];
  if (cpu != null && cpu >= 90) issues.push(fmt(t.attentionCpu, { value: percent(cpu) }));
  if (memoryPercent != null && memoryPercent >= 90)
    issues.push(fmt(t.attentionMemory, { value: percent(memoryPercent) }));
  view?.storage?.volumes.forEach((v) => {
    if (v.capacity && v.capacity.percent >= 90)
      issues.push(fmt(t.attentionVolume, { path: v.path, value: percent(v.capacity.percent) }));
  });
  point?.gpus?.forEach((g) => {
    const used = vramUse(g);
    if (used != null && used >= 90) issues.push(fmt(t.attentionGpu, { name: g.name, value: percent(used) }));
  });
  if (links.length && !links.some((n) => n.up && !n.loopback))
    issues.push(t.attentionNoLink);
  if (seesVMs && faulty.has(inventory.status)) issues.push("VMware · " + t[inventory.status]);

  // The account's own arrangement: saved is null until it is known, draft is set while editing.
  const [saved, setSaved] = useState<Saved | null>(null);
  const [unread, setUnread] = useState(false);
  const [draft, setDraft] = useState<Placed[] | null>(null);
  const [adding, setAdding] = useState(false);
  const [saving, setSaving] = useState(false);
  const editing = draft !== null;
  useEffect(() => {
    void readOverview().then((answer) => (answer ? setSaved(answer) : setUnread(true)));
  }, []);

  // What this account may use and this host has; the rest is neither shown nor offered.
  const { pages, features } = useContext(OffersContext);
  const operatesVMs = useCan("vms", "operate");
  const managesVMs = useCan("vms", "manage");
  const operatesHost = useCan("monitor", "operate");
  const managesHost = useCan("access", "manage");
  const offers: Record<string, boolean> = {
    figures: true,
    trend: true,
    network: true,
    storage: true,
    "vm-summary": seesVMs,
    "vm-usage": seesVMs,
    "vm-power": seesVMs && operatesVMs,
    wake: managesVMs && pages.includes("/schedules"),
    forwards: managesHost && pages.includes("/forwards"),
    services: operatesHost && pages.includes("/processes") && features.includes("services"),
    lights: managesHost && pages.includes("/lighting"),
    alerts: pages.includes("/alerts"),
    schedules: pages.includes("/schedules"),
    operations: pages.includes("/operations"),
    wireguard: pages.includes("/wireguard") && !missing(needs, "wireguard"),
    peers: pages.includes("/peers"),
  };
  const samples = useSamples(editing, offers, !noVMware);
  const vms = inventory.snapshot?.vms ?? [];
  const anyRunning = vms.some((vm) => vm.power === "poweredOn");
  const all = draft ?? saved?.widgets ?? standard;
  const shown = all.filter((p) => offers[p.id] && (editing || p.id !== "vm-usage" || anyRunning));
  const placed = shown.map((p) => p.id);
  const offered = kinds.filter((k) => offers[k.id] && (k.id !== "lights" || samples.lights || placed.includes("lights")));

  const change = (edit: (all: Placed[]) => Placed[]) => setDraft((list) => list && edit(list));
  const hand = useHand(shown, (id, target) => change((list) => put(list, id, target)));
  const editButton = useRef<HTMLButtonElement>(null);
  const addButton = useRef<HTMLButtonElement>(null);
  const wasEditing = useRef(false);
  useEffect(() => {
    if (editing !== wasEditing.current) (editing ? addButton : editButton).current?.focus();
    wasEditing.current = editing;
  }, [editing]);
  function edit() {
    if (unread) return notify(t.ovLoadFailed, true);
    if (saved) setDraft(saved.widgets ?? standard);
  }
  async function done() {
    if (!draft) return;
    hand.drop(null);
    setSaving(true);
    const answer = await saveOverview({ widgets: isStandard(draft) ? null : draft });
    setSaving(false);
    if (!answer) return notify(t.ovSaveFailed, true);
    setSaved(answer);
    setDraft(null);
    notify(t.ovSaved);
  }
  async function saveDevices(devices: WakeDevice[]) {
    const answer = await saveOverview({ devices });
    if (answer) setSaved(answer);
    return !!answer;
  }

  const cards: Record<string, () => ReactNode> = {
    figures: () => <FiguresCard view={view} selected={selected} />,
    trend: () => <TrendCard view={view} />,
    network: () => <NetworkCard view={view} selected={selected} choose={choose} />,
    storage: () => <StorageCard view={view} />,
    "vm-summary": () => <VMwareSummary inventory={inventory} />,
    "vm-usage": () => (anyRunning ? <VMComparison vms={vms} /> : <p className="empty">{t.ovNoneRunning}</p>),
    "vm-power": () => <PowerCard inventory={inventory} />,
    wake: () => <WakeCard devices={saved?.devices ?? []} save={saveDevices} />,
    forwards: () => <ForwardsCard />,
    services: () => <ServicesCard />,
    lights: () => <LightsCard />,
    alerts: () => <AlertsCard />,
    schedules: () => <PlanCard vmware={!noVMware} />,
    operations: () => <OperationsCard />,
    wireguard: () => <TunnelsCard />,
    peers: () => <PeersCard />,
  };
  const traffic = selected && point?.rates[selected.name];
  /** What the picker shows of a card: its first values or lines, or nothing when there are none. */
  function preview(id: string): ReactNode {
    if (id === "trend" || id === "network") return <Curves />;
    if (id === "figures")
      return (
        <span className="ov-figures">
          {[
            [t.cpuUsage, percent(cpu)],
            [t.memoryUsage, percent(memoryPercent)],
            [t.storage, percent(mainVolume(view)?.capacity?.percent)],
            [t.network, traffic ? bytes(traffic.rx) + "/s" : "—"],
          ].map(([name, value]) => (
            <span key={name}>
              <small>{name}</small>
              <b>{value}</b>
            </span>
          ))}
        </span>
      );
    const machines = vms.map((vm) => ({ name: vm.name, note: stateLabels[vm.power] ?? vm.power }));
    const lines: Record<string, { name: string; note: string }[] | undefined> = {
      ...samples,
      storage: view?.storage?.volumes.map((v) => ({ name: v.path, note: v.capacity ? percent(v.capacity.percent) : "" })),
      "vm-power": machines,
      "vm-usage": machines,
      wake: saved?.devices.map((d) => ({ name: d.name, note: d.mac })),
    };
    const two = lines[id]?.slice(0, 2);
    return two?.length ? (
      <span className="ov-lines">
        {two.map((line) => (
          <span key={line.name}>
            <b>{line.name}</b>
            <small>{line.note}</small>
          </span>
        ))}
      </span>
    ) : null;
  }

  return (
    <main className="overview" id="overview" tabIndex={-1}>
      <PageHeader
        title={panelTitle || t.overview}
        status={<Connection tone={offline ? "warn" : "ok"}>{offline ? t.reconnecting : point ? t.live : t.collecting}</Connection>}
      >
        <span className="ov-actions">
          {editing ? (
            <span className="ov-actions" data-hand-tools>
              <button
                type="button"
                ref={addButton}
                onClick={() => {
                  hand.drop(null);
                  setAdding(true);
                }}
              >
                {t.ovAdd}
              </button>
              <button
                type="button"
                onClick={() => {
                  hand.drop(null);
                  hand.remember();
                  setDraft(standard);
                }}
              >
                {t.ovReset}
              </button>
              <button
                type="button"
                onClick={() => {
                  hand.drop(null);
                  setDraft(null);
                }}
              >
                {t.cancel}
              </button>
              <button type="button" className="primary" disabled={saving} onClick={() => void done()}>
                {t.ovDone}
              </button>
            </span>
          ) : (
            <button type="button" ref={editButton} onClick={edit}>
              {t.ovEdit}
            </button>
          )}
          {cockpit && !editing && (
            <a className="button" href={cockpit} target="_blank" rel="noreferrer" title={t.cockpitHint}>
              {t.cockpitOpen}
            </a>
          )}
          <ScopeTag scope="host" />
        </span>
      </PageHeader>
      {host && (
        <p className="meta">
          {host.name} · {host.system || host.os}
          {host.kernel &&
            " · " + (host.os === "windows" ? t.osBuild : t.kernel) + " " + host.kernel}
          {" · " + host.arch}
          {age != null &&
            " · " +
              t.uptime +
              " " +
              fmt(t.uptimeValue, { h: Math.floor(age / 60), m: age % 60 })}
        </p>
      )}
      {editing && <p className="ov-hint">{t.ovHint}</p>}
      {issues.length > 0 && (
        <section className="attention" aria-labelledby="attention-title">
          <h2 id="attention-title">{t.attention}</h2>
          <ul>
            {issues.map((text) => (
              <li key={text}>{text}</li>
            ))}
          </ul>
          {editing && <small>{t.ovPinned}</small>}
        </section>
      )}
      {noVMware && mayVMs && !reminder.ignored && (
        <Notice>
          {t.needVmwareMissing} <a href="/vms">{t.needHowTo}</a>{" "}
          <button type="button" onClick={() => reminder.ignore(true)}>
            {t.needIgnore}
          </button>
        </Notice>
      )}
      {(saved || unread) && (
        <Grid
          list={shown}
          editing={editing}
          hand={hand}
          waiting={adding}
          render={(id) => cards[id]()}
          preview={preview}
          onChange={change}
          onRemoved={() => addButton.current?.focus()}
        />
      )}
      {(saved || unread) && !shown.length && <p className="empty">{editing ? t.ovEmptyEditing : t.ovEmpty}</p>}
      {adding && (
        <Picker
          offered={offered}
          placed={placed}
          preview={preview}
          onPick={(id, from, pointer) => hand.hold(id, from, pointer, false)}
          onClose={(picked) => {
            // The page takes the focus only once the dialog is gone.
            flushSync(() => setAdding(false));
            if (!picked) addButton.current?.focus();
          }}
        />
      )}
    </main>
  );
}

/** Stands for a chart where it is too small to read one. */
function Curves() {
  return (
    <svg className="ov-curves" viewBox="0 0 400 150" aria-hidden="true">
      <path d="M0 20H400M0 75H400M0 130H400" />
      <polyline points="0,108 40,90 80,96 120,60 160,78 200,44 240,68 280,40 320,58 360,72 400,54" />
      <polyline points="0,122 100,114 200,116 300,104 400,110" />
    </svg>
  );
}
