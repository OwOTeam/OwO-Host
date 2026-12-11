import { useEffect, useState, type PointerEvent } from "react";
import { bytes, clock, percent } from "./format";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { useInventory } from "./Inventory";
import { Connection, PageHeader } from "./ui";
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
  type: string;
  capacity: {
    total: number;
    used: number;
    free: number;
    percent: number;
  } | null;
}
interface HostView {
  host: { name: string; os: string; arch: string; boot: number; cores: number };
  history: Point[];
  interfaces: Link[] | null;
  storage: { at: string; partial: boolean; volumes: Volume[] } | null;
}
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
const WIDTH = 300;
function Trend({
  title,
  points,
  values,
  max = 100,
  network = false,
}: {
  title: string;
  points: Point[];
  values: (number | null | undefined)[];
  max?: number;
  network?: boolean;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const last = points.at(-1);
  const end = last ? Date.parse(last.at) : 0;
  const show = (v: number | null | undefined) =>
    v == null ? "—" : network ? bytes(v) + "/s" : percent(v);
  let move = true;
  const segments: string[] = [];
  const areas: string[] = [];
  let first = 0;
  let lastX = 0;
  points.forEach((p, i) => {
    const v = values[i];
    if (v == null) {
      if (!move) areas.push("L" + lastX.toFixed(2) + " 63 L" + first.toFixed(2) + " 63Z");
      move = true;
      return;
    }
    const x = WIDTH + (Date.parse(p.at) - end) / 1000;
    const y = 63 - (60 * v) / max;
    segments.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    areas.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    if (move) first = x;
    lastX = x;
    move = false;
  });
  if (!move) areas.push("L" + lastX.toFixed(2) + " 63 L" + first.toFixed(2) + " 63Z");
  const known = values.filter((v): v is number => v != null);
  const peak = known.length ? Math.max(...known) : null;
  function nearest(event: PointerEvent<SVGSVGElement>) {
    const box = event.currentTarget.getBoundingClientRect();
    const at = end + ((event.clientX - box.left) / box.width - 1) * WIDTH * 1000;
    let best: number | null = null;
    points.forEach((p, i) => {
      if (values[i] == null) return;
      if (best == null || Math.abs(Date.parse(p.at) - at) < Math.abs(Date.parse(points[best].at) - at))
        best = i;
    });
    setHover(best);
  }
  const cursor =
    hover != null && hover < points.length
      ? WIDTH + (Date.parse(points[hover].at) - end) / 1000
      : null;
  return (
    <div className="trend">
      <div>
        <strong>{title}</strong>
        <small className="readout">
          {hover != null && hover < points.length
            ? clock(points[hover].at) + " · " + show(values[hover])
            : t.current + " " + show(values.at(-1)) + " · " + t.peak + " " + show(peak)}
        </small>
      </div>
      <svg
        viewBox="0 0 300 66"
        preserveAspectRatio="none"
        role="img"
        aria-label={title + " · " + t.fiveMinutes}
        onPointerMove={nearest}
        onPointerLeave={() => setHover(null)}
      >
        <path className="gridline" d="M0 3H300 M0 33H300 M0 63H300" />
        <path className="area" d={areas.join(" ")} />
        <path className="series" d={segments.join(" ")} />
        {cursor != null && <path className="cursor" d={"M" + cursor + " 0V66"} />}
      </svg>
      <div>
        <small>−5 min</small>
        <small>
          {t.scaleMax} {network ? bytes(max) + "/s" : "100%"}
        </small>
        <small>{t.now}</small>
      </div>
    </div>
  );
}
const circle = 2 * Math.PI * 34;
function levelOf(value: number) {
  return value >= 90 ? "full" : value >= 75 ? "high" : "";
}
function Donut({ percent }: { percent: number }) {
  const value = Math.min(100, Math.max(0, percent));
  return (
    <svg className={"donut " + levelOf(value)} viewBox="0 0 88 88" aria-hidden="true">
      <circle className="donut-track" cx="44" cy="44" r="34" />
      <circle
        className="donut-value"
        cx="44"
        cy="44"
        r="34"
        strokeDasharray={(circle * value) / 100 + " " + circle}
        transform="rotate(-90 44 44)"
      />
      <text x="44" y="49" textAnchor="middle">
        {Math.round(value)}%
      </text>
    </svg>
  );
}
function VMwareSummary({ inventory }: { inventory: ReturnType<typeof useInventory> }) {
  const { snapshot, status } = inventory;
  const vms = snapshot?.updatedAt ? snapshot.vms : null;
  const count = (test: (power: string) => boolean) =>
    vms?.filter((vm) => test(vm.power)).length ?? 0;
  return (
    <section className="vmSummary" aria-labelledby="vmware-title">
      <div>
        <h2 id="vmware-title">VMware Workstation</h2>
        <span>
          {t[status]}
          {vms && " · " + vms.length + " " + t.machines}
        </span>
      </div>
      {vms && (
        <ul className="chips">
          <li className="on">
            {t.running} {count((p) => p === "poweredOn")}
          </li>
          <li>
            {t.off} {count((p) => p === "poweredOff")}
          </li>
          <li className="hold">
            {t.summaryHold} {count((p) => p === "paused" || p === "suspended")}
          </li>
        </ul>
      )}
      <a href="/vms">{t.viewVMs} ›</a>
    </section>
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
  const rate = (p: Point) => (selected ? p.rates[selected.name] : undefined);
  const traffic = point && rate(point);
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
    ...points.flatMap((p) => [rate(p)?.rx ?? 0, rate(p)?.tx ?? 0]),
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
      <PageHeader title={t.overview}>
        <Connection tone={offline ? "warn" : "ok"}>
          {offline ? t.reconnecting : point ? t.live : t.collecting}
        </Connection>
      </PageHeader>
      {host && (
        <p className="meta">
          {host.name} · {host.os} / {host.arch}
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
            <div key={label as string}>
              {typeof ratio === "number" ? (
                <Donut percent={ratio} />
              ) : (
                <span className="donut netmark" aria-hidden="true">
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
          <h2>{t.network}</h2>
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
            <p className="meta">
              {selected.up ? t.linkUp : t.linkDown} ·{" "}
              {selected.addresses?.join(" · ") || t.noAddress}
            </p>
            <div className="charts">
              {(["rx", "tx"] as const).map((key) => (
                <Trend
                  key={key}
                  network
                  max={netMax}
                  title={
                    (key === "rx" ? t.receive : t.send) +
                    " · " +
                    (traffic ? bytes(traffic[key]) + "/s" : t.waitSample)
                  }
                  points={points}
                  values={points.map((p) => rate(p)?.[key])}
                />
              ))}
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
              <strong>{v.path}</strong> <small>{v.type}</small>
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
      <VMwareSummary inventory={inventory} />
    </main>
  );
}
