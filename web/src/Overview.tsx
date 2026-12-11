import { useEffect, useState } from "react";
import t from "./locales/zh-CN.json";
import { useInventory } from "./Inventory";
import { Icon } from "./Icon";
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
const clock = (at: string) =>
  new Date(at).toLocaleTimeString("zh-CN", { hour12: false });
function bytes(n: number) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return (
    n.toLocaleString("zh-CN", { maximumFractionDigits: 1 }) + " " + units[i]
  );
}
function percent(n: number | null | undefined) {
  return n == null ? "—" : n.toFixed(1) + "%";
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
  const last = points.at(-1);
  const end = last ? Date.parse(last.at) : 0;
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
    const x = 300 + (Date.parse(p.at) - end) / 1000;
    const y = 63 - (60 * v) / max;
    segments.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    areas.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    if (move) first = x;
    lastX = x;
    move = false;
  });
  if (!move) areas.push("L" + lastX.toFixed(2) + " 63 L" + first.toFixed(2) + " 63Z");
  return (
    <div className="trend">
      <div>
        <strong>{title}</strong>
        <small>{network ? bytes(max) + "/s" : "100%"}</small>
      </div>
      <svg
        viewBox="0 0 300 66"
        preserveAspectRatio="none"
        role="img"
        aria-label={title + " · " + t.fiveMinutes}
      >
        <path className="gridline" d="M0 3H300 M0 33H300 M0 63H300" />
        <path className="area" d={areas.join(" ")} />
        <path className="series" d={segments.join(" ")} />
      </svg>
      <div>
        <small>−5 min</small>
        <small>{t.now}</small>
      </div>
    </div>
  );
}
const circle = 2 * Math.PI * 34;
function Donut({ percent }: { percent: number }) {
  const value = Math.min(100, Math.max(0, percent));
  const level = value >= 90 ? " full" : value >= 75 ? " high" : "";
  return (
    <svg className={"donut" + level} viewBox="0 0 88 88" aria-hidden="true">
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
function VMwareSummary() {
  const { snapshot, status } = useInventory();
  return (
    <a className="vmSummary" href="/vms">
      <strong>VMware Workstation</strong>
      <span>
        {t[status]}
        {snapshot?.updatedAt
          ? " · " + snapshot.vms.length + " " + t.machines
          : ""}
        　›
      </span>
    </a>
  );
}
export function Overview() {
  const { view, offline } = useHost();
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
  return (
    <main className="overview" id="overview" tabIndex={-1}>
      <div className="heading">
        <h1>{t.overview}</h1>
        <span
          role="status"
          className={"connection " + (offline ? "warn" : "ok")}
        >
          <i />
          {offline ? t.reconnecting : point ? t.live : t.collecting}
        </span>
      </div>
      {host && (
        <p className="meta">
          {host.name} · {host.os} / {host.arch}{" "}
          {age != null &&
            " · " +
              t.uptime +
              " " +
              Math.floor(age / 60) +
              " h " +
              (age % 60) +
              " min"}
        </p>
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
            percent(memoryUse(point)),
            mem
              ? t.available +
                " " +
                bytes(mem.available) +
                " / " +
                bytes(mem.total)
              : t.unavailable,
            memoryUse(point),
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
        ].map(([label, value, detail, ratio]) => (
          <div key={label as string}>
            {typeof ratio === "number" ? (
              <Donut percent={ratio} />
            ) : (
              <span className="donut netmark" aria-hidden="true">
                <Icon name="network" />
              </span>
            )}
            <div>
              <h2>{label}</h2>
              <strong>{value}</strong>
              <small>{detail}</small>
            </div>
          </div>
        ))}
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
                  value={v.capacity.percent}
                />
                <div>
                  <b>{percent(v.capacity.percent)}</b> · {t.used}{" "}
                  {bytes(v.capacity.used)} / {bytes(v.capacity.total)} ·{" "}
                  {t.available} {bytes(v.capacity.free)}
                </div>
              </>
            ) : (
              t.unavailable
            )}
          </div>
        ))}
        {storage && !storage.volumes.length && <p>{t.noVolumes}</p>}
      </section>
      <VMwareSummary />
    </main>
  );
}
