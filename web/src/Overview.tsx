import { useCan } from "./session";
import { useEffect, useState, useContext } from "react";
import { bytes, clock, percent } from "./format";
import { Bar, levelOf, Meter, Trend } from "./charts";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { usePanelTitle } from "./panelTitle";
import { useInventory } from "./Inventory";
import { ScopeTag } from "./scope";
import { store, stored } from "./storage";
import { Connection, Dot, Notice, PageHeader } from "./ui";
import { VMComparison } from "./VMUsage";
import { missing, useNeeds, VMwareReminder } from "./needs";
import "./overview.css";

interface Rate {
  rx: number;
  tx: number;
}
interface Point {
  at: string;
  cpu: number | null;
  memory: { total: number; available: number } | null;
  rates: Record<string, Rate>;
  gpus?: GPU[];
}
/** A dedicated graphics card; integrated graphics are not reported. */
interface GPU {
  id: string;
  name: string;
  vendor: string;
  memoryUsed: number;
  memoryTotal: number;
  load: number | null;
  temperature: number | null;
  power: number | null;
}
const vramUse = (g?: GPU) => (g?.memoryTotal ? (100 * g.memoryUsed) / g.memoryTotal : null);
/** "显存 · RTX 3070": the maker's name adds nothing and would wrap the line. */
const gpuTitle = (g: GPU) => fmt(t.gpuMeter, { name: g.name.replace(/^(NVIDIA |AMD |Intel )?(GeForce |Radeon )?(?=\S)/, "") });
/** Load, temperature and power, as far as the driver tells. */
function gpuDetail(g: GPU) {
  const parts = [fmt(t.gpuVram, { used: bytes(g.memoryUsed), total: bytes(g.memoryTotal) })];
  if (g.load != null) parts.push(fmt(t.gpuLoad, { value: percent(g.load) }));
  if (g.temperature != null) parts.push(Math.round(g.temperature) + " °C");
  if (g.power != null) parts.push(Math.round(g.power) + " W");
  return parts.join(" · ");
}
interface Link {
  name: string;
  up: boolean;
  loopback: boolean;
  /** Not a network card: VMware, Docker, VPNs, bridges. */
  virtual: boolean;
  addresses: string[] | null;
}
interface Volume {
  path: string;
  device?: string;
  type: string;
  io: { read: number; write: number } | null;
  capacity: {
    total: number;
    used: number;
    free: number;
    percent: number;
  } | null;
}
interface HostView {
  host: {
    name: string;
    os: string;
    system: string;
    kernel: string;
    arch: string;
    boot: number;
    cores: number;
  };
  history: Point[];
  interfaces: Link[] | null;
  storage: { at: string; partial: boolean; volumes: Volume[] } | null;
}
const interfaceKey = "owo-overview-interface";
const rate = (n: number) => bytes(n) + "/s";
function memoryUse(p?: Point) {
  return p?.memory?.total
    ? 100 * (1 - p.memory.available / p.memory.total)
    : null;
}
function useHost() {
  const [view, setView] = useState<HostView | null>(null);
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    let stream: EventSource | undefined;
    async function connect() {
      try {
        const response = await fetch("/api/v1/host", {
          signal: AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(5000),
          ]),
        });
        if (response.ok && !controller.signal.aborted)
          setView(await response.json());
      } catch {
        /* The stream retries and supplies a complete snapshot. */
      }
      if (controller.signal.aborted) return;
      stream = new EventSource("/api/v1/host/events");
      stream.onmessage = (e) => {
        setView(JSON.parse(e.data));
        setOffline(false);
      };
      stream.onerror = () => setOffline(true);
    }
    void connect();
    return () => {
      controller.abort();
      stream?.close();
    };
  }, []);
  return { view, offline };
}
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
const states = [
  { tone: "on", label: t.running, test: (p: string) => p === "poweredOn" },
  { tone: "hold", label: t.summaryHold, test: (p: string) => p === "paused" || p === "suspended" },
  { tone: "", label: t.off, test: (p: string) => p === "poweredOff" },
] as const;

/** One line: how many machines there are and how they split by power state. */
function VMwareSummary({ inventory }: { inventory: ReturnType<typeof useInventory> }) {
  const { snapshot, status } = inventory;
  const vms = snapshot?.updatedAt ? snapshot.vms : null;
  const split = vms && states.map((state) => ({ ...state, count: vms.filter((vm) => state.test(vm.power)).length }));
  return (
    <section className="card vm-summary" aria-labelledby="vmware-title">
      <div>
        <h2 id="vmware-title">VMware Workstation</h2>
        <small>
          {t[status]}
          {vms && " · " + vms.length + " " + t.machines}
        </small>
      </div>
      {split && (
        <ul>
          {split.map((state) => (
            <li key={state.label}>
              <span className={"pill " + state.tone}>
                <Dot />
                {state.label}
              </span>
              <strong>{state.count}</strong>
            </li>
          ))}
        </ul>
      )}
      <a href="/vms">{t.viewVMs}</a>
    </section>
  );
}
/** IPv4 is what people look for; the longer IPv6 list stays folded. */
function Addresses({ list }: { list: string[] }) {
  if (!list.length) return <p className="meta">{t.noAddress}</p>;
  const v4 = list.filter((a) => !a.includes(":"));
  const v6 = list.filter((a) => a.includes(":"));
  return (
    <div className="addresses">
      {v4.map((a) => (
        <code key={a}>{a}</code>
      ))}
      {v6.length > 0 && (
        <details>
          <summary>{fmt(t.addrV6, { n: v6.length })}</summary>
          <ul>
            {v6.map((a) => (
              <li key={a}>
                <code>{a}</code>
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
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
  const noVMware = !!missing(useNeeds(), "vmware");
  const mayVMs = useCan("vms");
  const reminder = useContext(VMwareReminder);
  const seesVMs = mayVMs && !noVMware;
  const inventory = useInventory(seesVMs);
  const [choice, setChoice] = useState(() => stored(interfaceKey) ?? "");
  const points = view?.history ?? [];
  const point = points.at(-1);
  const host = view?.host;
  const links = view?.interfaces ?? [];
  const cards = links.filter((n) => !n.virtual && !n.loopback);
  const others = links.filter((n) => n.virtual || n.loopback);
  // Without a choice: a card in use, one with an address first; a bridged card has none of its own.
  const selected =
    links.find((n) => n.name === choice) ??
    cards.find((n) => n.up && n.addresses?.length) ??
    cards.find((n) => n.up) ??
    links.find((n) => n.up && !n.loopback && n.addresses?.length) ??
    links[0];
  const flow = (p: Point) => (selected ? p.rates[selected.name] : undefined);
  const traffic = point && flow(point);
  const mem = point?.memory;
  const cpu = point?.cpu;
  const storage = view?.storage;
  const firstVolume =
    storage?.volumes.find((v) => v.path === "/") ??
    storage?.volumes.find((v) => v.capacity);
  const age =
    host?.boot && point
      ? Math.max(0, Math.floor((Date.parse(point.at) / 1000 - host.boot) / 60))
      : null;
  const netMax = Math.max(
    1,
    ...points.flatMap((p) => [flow(p)?.rx ?? 0, flow(p)?.tx ?? 0]),
  );
  const memoryPercent = memoryUse(point);
  const cockpit = useCockpit();
  const issues: string[] = [];
  if (cpu != null && cpu >= 90) issues.push(fmt(t.attentionCpu, { value: percent(cpu) }));
  if (memoryPercent != null && memoryPercent >= 90)
    issues.push(fmt(t.attentionMemory, { value: percent(memoryPercent) }));
  storage?.volumes.forEach((v) => {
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
  return (
    <main className="overview" id="overview" tabIndex={-1}>
      <PageHeader
        title={panelTitle || t.overview}
        status={<Connection tone={offline ? "warn" : "ok"}>{offline ? t.reconnecting : point ? t.live : t.collecting}</Connection>}
      >
        <span className="ov-actions">
          {cockpit && (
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
      {issues.length > 0 && (
        <section className="attention" aria-labelledby="attention-title">
          <h2 id="attention-title">{t.attention}</h2>
          <ul>
            {issues.map((text) => (
              <li key={text}>{text}</li>
            ))}
          </ul>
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
      <div className="meters fill">
        <Meter
          label={t.cpuUsage}
          value={percent(cpu)}
          detail={host ? host.cores + " " + t.cores : t.collecting}
          ratio={cpu}
          level={cpu != null ? levelOf(cpu) : ""}
        />
        <Meter
          label={t.memoryUsage}
          value={percent(memoryPercent)}
          detail={mem ? fmt(t.availableOf, { free: bytes(mem.available), total: bytes(mem.total) }) : t.unavailable}
          ratio={memoryPercent}
          level={memoryPercent != null ? levelOf(memoryPercent) : ""}
        />
        <Meter
          label={t.storage}
          value={percent(firstVolume?.capacity?.percent)}
          detail={
            firstVolume?.capacity
              ? fmt(t.storageDetail, { path: firstVolume.path, free: bytes(firstVolume.capacity.free), total: bytes(firstVolume.capacity.total) })
              : firstVolume?.path ?? t.localVolumes
          }
          ratio={firstVolume?.capacity?.percent}
          level={firstVolume?.capacity ? levelOf(firstVolume.capacity.percent) : ""}
        />
        {point?.gpus?.map((g) => (
          <Meter
            key={g.id}
            label={gpuTitle(g)}
            value={percent(vramUse(g))}
            detail={gpuDetail(g)}
            ratio={vramUse(g)}
            level={levelOf(vramUse(g) ?? 0)}
          />
        ))}
        <Meter
          label={t.network}
          value={
            traffic
              ? (["rx", "tx"] as const).map((key) => (
                  <span key={key} className={"flow " + key}>
                    <Icon name={key === "rx" ? "down" : "up"} />
                    <span className="sr-only">{key === "rx" ? t.receive : t.send} </span>
                    {bytes(traffic[key])}/s
                  </span>
                ))
              : "—"
          }
          detail={selected?.name ?? t.waitSample}
        />
      </div>
      <div className="ov-trends">
        <section className="panel">
          <div className="heading">
            <h2>{t.fiveMinutes}</h2>
            <small>{point ? clock(point.at) : t.collecting}</small>
          </div>
          <div className="charts fill">
            <Trend
              title={t.cpuUsage}
              points={points}
              values={points.map((p) => p.cpu)}
            />
            <Trend
              title={t.memoryUsage}
              points={points}
              values={points.map(memoryUse)}
            />
            {point?.gpus?.map((g) => (
              <Trend
                key={g.id}
                title={gpuTitle(g)}
                points={points}
                values={points.map((p) => vramUse(p.gpus?.find((x) => x.id === g.id)))}
              />
            ))}
          </div>
        </section>
        <section className="panel">
          <div className="heading">
            <h2 className="titled">
              {t.network}
              {selected && (
                <span className={"pill " + (selected.up ? "on" : "hold")}>
                  <Dot />
                  {selected.up ? t.linkUp : t.linkDown}
                </span>
              )}
            </h2>
            {selected && (
              <label>
                {t.interface}
                <select
                  value={selected.name}
                  onChange={(e) => {
                    setChoice(e.target.value);
                    store(interfaceKey, e.target.value);
                  }}
                >
                  {[
                    { title: t.nicPhysical, list: cards },
                    { title: t.nicVirtual, list: others },
                  ].map(
                    ({ title, list }) =>
                      list.length > 0 && (
                        <optgroup key={title} label={title}>
                          {list.map((n) => (
                            <option key={n.name}>{n.name}</option>
                          ))}
                        </optgroup>
                      ),
                  )}
                </select>
              </label>
            )}
          </div>
          {selected ? (
            <>
              <Addresses list={selected.addresses ?? []} />
              <div className="charts">
                {(["rx", "tx"] as const).map((key) => {
                  const label = key === "rx" ? t.receive : t.send;
                  return (
                    <Trend
                      key={key}
                      className={key}
                      format={rate}
                      max={netMax}
                      title={label}
                      heading={
                        <h3>
                          <Icon name={key === "rx" ? "down" : "up"} />
                          {label}
                          <strong>{traffic ? bytes(traffic[key]) + "/s" : t.waitSample}</strong>
                        </h3>
                      }
                      points={points}
                      values={points.map((p) => flow(p)?.[key])}
                    />
                  );
                })}
              </div>
            </>
          ) : (
            <p>{point ? t.noInterfaces : t.collecting}</p>
          )}
        </section>
      </div>
      <section className="panel">
        <div className="heading">
          <h2>{t.storage}</h2>
          <small>{storage ? clock(storage.at) : t.collecting}</small>
        </div>
        {storage?.partial && <p className="warn">{t.diskPartial}</p>}
        {storage?.volumes.map((v) => (
          <div className="volume" key={v.path}>
            <div>
              <strong>{v.path}</strong> <small>{v.device && v.device !== v.path.replace(/\\$/, "") ? v.device + " · " + v.type : v.type}</small>
              <small className="volume-io">
                {v.io ? fmt(t.volumeIO, { read: bytes(v.io.read), write: bytes(v.io.write) }) : t.volumeIONone}
              </small>
            </div>
            {v.capacity ? (
              <>
                <Bar label={v.path} percent={v.capacity.percent} level={levelOf(v.capacity.percent)} />
                <div>
                  <b>{percent(v.capacity.percent)}</b> ·{" "}
                  {fmt(t.volumeLine, {
                    used: bytes(v.capacity.used),
                    total: bytes(v.capacity.total),
                    free: bytes(v.capacity.free),
                  })}
                </div>
              </>
            ) : (
              t.unavailable
            )}
          </div>
        ))}
        {storage && !storage.volumes.length && <p>{t.noVolumes}</p>}
      </section>
      {seesVMs && <VMwareSummary inventory={inventory} />}
      {seesVMs && <VMComparison vms={inventory.snapshot?.vms ?? []} />}
    </main>
  );
}
