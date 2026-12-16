import { useEffect, useState } from "react";
import { bytes, clock, percent } from "./format";
import { Donut, levelOf, Trend } from "./charts";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { usePanelTitle } from "./panelTitle";
import { useInventory } from "./Inventory";
import { ScopeTag } from "./scope";
import { Connection, Dot, PageHeader } from "./ui";
import { VMComparison } from "./VMUsage";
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
}
interface Link {
  name: string;
  up: boolean;
  loopback: boolean;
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
const states = [
  { tone: "on", icon: "play", label: t.running, test: (p: string) => p === "poweredOn" },
  { tone: "idle", icon: "power", label: t.off, test: (p: string) => p === "poweredOff" },
  { tone: "hold", icon: "pause", label: t.summaryHold, test: (p: string) => p === "paused" || p === "suspended" },
] as const;

/** One card per power state, shaped like the host's meter cards so it is read at the same glance. */
function VMwareSummary({ inventory }: { inventory: ReturnType<typeof useInventory> }) {
  const { snapshot, status } = inventory;
  const vms = snapshot?.updatedAt ? snapshot.vms : null;
  return (
    <section className="vmSummary" aria-labelledby="vmware-title">
      <div className="heading">
        <div>
          <h2 id="vmware-title">VMware Workstation</h2>
          <span>
            {t[status]}
            {vms && " · " + vms.length + " " + t.machines}
          </span>
        </div>
        <a href="/vms">{t.viewVMs} ›</a>
      </div>
      {vms && (
        <ul className="meters vmStates">
          {states.map((state) => (
            <li key={state.tone} className={state.tone}>
              <span className="donut mark" aria-hidden="true">
                <Icon name={state.icon} />
              </span>
              <div>
                <h3>{state.label}</h3>
                <strong>{vms.filter((vm) => state.test(vm.power)).length}</strong>
              </div>
            </li>
          ))}
        </ul>
      )}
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
  const inventory = useInventory();
  const [choice, setChoice] = useState("");
  const points = view?.history ?? [];
  const point = points.at(-1);
  const host = view?.host;
  const links = view?.interfaces ?? [];
  const selected =
    links.find((n) => n.name === choice) ??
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
  const issues: string[] = [];
  if (cpu != null && cpu >= 90) issues.push(fmt(t.attentionCpu, { value: percent(cpu) }));
  if (memoryPercent != null && memoryPercent >= 90)
    issues.push(fmt(t.attentionMemory, { value: percent(memoryPercent) }));
  storage?.volumes.forEach((v) => {
    if (v.capacity && v.capacity.percent >= 90)
      issues.push(fmt(t.attentionVolume, { path: v.path, value: percent(v.capacity.percent) }));
  });
  if (links.length && !links.some((n) => n.up && !n.loopback))
    issues.push(t.attentionNoLink);
  if (faulty.has(inventory.status)) issues.push("VMware · " + t[inventory.status]);
  return (
    <main className="overview" id="overview" tabIndex={-1}>
      <PageHeader title={panelTitle || t.overview}>
        <span className="heading-tags">
          <ScopeTag scope="host" />
          <Connection tone={offline ? "warn" : "ok"}>{offline ? t.reconnecting : point ? t.live : t.collecting}</Connection>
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
      <VMwareSummary inventory={inventory} />
      <VMComparison vms={inventory.snapshot?.vms ?? []} />
      <div className="meters">
        {[
          [
            t.cpuUsage,
            percent(cpu),
            host ? host.cores + " " + t.cores : t.collecting,
            cpu,
          ],
          [
            t.memoryUsage,
            percent(memoryPercent),
            mem
              ? fmt(t.availableOf, {
                  free: bytes(mem.available),
                  total: bytes(mem.total),
                })
              : t.unavailable,
            memoryPercent,
          ],
          [
            t.storage,
            firstVolume?.capacity ? bytes(firstVolume.capacity.free) : "—",
            firstVolume
              ? firstVolume.path +
                " · " +
                t.available +
                (firstVolume.capacity
                  ? " · " + t.used + " " + percent(firstVolume.capacity.percent)
                  : "")
              : t.localVolumes,
            firstVolume?.capacity?.percent,
          ],
          [
            t.network,
            traffic ? bytes(traffic.rx) + "/s" : "—",
            selected
              ? selected.name +
                " · " +
                t.receive +
                (traffic ? " · " + t.send + " " + bytes(traffic.tx) + "/s" : "")
              : t.waitSample,
            undefined,
          ],
        ].map(([label, value, detail, ratio]) => {
          const level = typeof ratio === "number" ? levelOf(ratio) : "";
          return (
            <div key={label as string} className={level}>
              {typeof ratio === "number" ? (
                <Donut percent={ratio} />
              ) : (
                <span className="donut mark" aria-hidden="true">
                  <Icon name="network" />
                </span>
              )}
              <div>
                <h2>
                  {label}
                  {level && (
                    <span className={"level " + level}>
                      {level === "full" ? t.levelFull : t.levelHigh}
                    </span>
                  )}
                </h2>
                <strong>{value}</strong>
                <small>{detail}</small>
              </div>
            </div>
          );
        })}
      </div>
      <section className="panel">
        <div className="heading">
          <h2>{t.fiveMinutes}</h2>
          <small>{point ? clock(point.at) : t.collecting}</small>
        </div>
        <div className="charts">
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
                onChange={(e) => setChoice(e.target.value)}
              >
                {links.map((n) => (
                  <option key={n.name}>{n.name}</option>
                ))}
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
                  <div key={key} className={"flow " + key}>
                    <Trend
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
                  </div>
                );
              })}
            </div>
          </>
        ) : (
          <p>{point ? t.noInterfaces : t.collecting}</p>
        )}
      </section>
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
                <meter
                  aria-label={v.path}
                  min={0}
                  max={100}
                  low={75}
                  high={90}
                  optimum={0}
                  value={v.capacity.percent}
                />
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
    </main>
  );
}
