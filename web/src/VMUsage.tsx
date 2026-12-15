import type { ReactNode } from "react";
import { Donut, levelOf, Trend } from "./charts";
import { bytes, percent } from "./format";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import type { Machine } from "./Inventory";
import { usePoll } from "./poll";
import { ScopeTag } from "./scope";
import "./usage.css";

interface Point {
  at: string;
  cpu: number;
  memory: number;
  diskRead: number | null;
  diskWrite: number | null;
  received: number | null;
  sent: number | null;
}
interface Space {
  disks: number;
  snapshots: number;
  memory: number;
  other: number;
  total: number;
  capacity: number;
}
interface Series {
  available: boolean;
  reason?: string;
  diskReason?: string;
  netReason?: string;
  vcpus: number;
  memoryLimit: number;
  points: Point[];
  space: Space | null;
}
interface Now {
  id: string;
  memoryLimit: number;
  point: Point | null;
  space: Space | null;
}
const reasons: Record<string, string> = {
  notRunning: t.cpuNotRunning,
  unsupported: t.cpuUnsupported,
  unavailable: t.cpuUnavailable,
};
const diskReasons: Record<string, string> = {
  agentOff: t.vuDiskOff,
  agentOld: t.vuDiskOld,
  unsupported: t.vuUnsupported,
};
const netReasons: Record<string, string> = { unsupported: t.vuNetUnsupported, unavailable: t.vuNetNone };

const rate = (n: number) => bytes(Math.round(n)) + "/s";
const packets = (n: number) => fmt(t.vuPackets, { n: n.toLocaleString("zh-CN", { maximumFractionDigits: n < 10 ? 1 : 0 }) });
const share = (part: number, whole: number) => (whole > 0 ? Math.min(100, (part / whole) * 100) : null);

/** What one VM uses on the host. compact leaves out the curves, for the row in the list. */
export function VMUsage({ vm, compact = false }: { vm: Machine; compact?: boolean }) {
  const { data, failed } = usePoll<Series>("/api/v1/vms/" + encodeURIComponent(vm.id) + "/usage", 2000);
  const running = vm.power === "poweredOn";
  const last = data?.points.at(-1);
  const message = failed && !data ? t.apiError : !data || (running && data.available && !last) ? t.cpuWaiting : running && !data.available ? (reasons[data.reason ?? ""] ?? t.cpuUnavailable) : "";
  return (
    <section className={"vm-usage" + (compact ? " compact" : "")} aria-label={fmt(t.vuTitle, { name: vm.name })}>
      <div className="heading">
        {compact ? <strong>{t.vuHeading}</strong> : <h2>{t.vuHeading}</h2>}
        <ScopeTag scope="vm" name={compact ? undefined : vm.name} />
      </div>
      {message && <p role="status">{message}</p>}
      {data && last && running && data.available && <Meters data={data} last={last} />}
      {data && last && running && data.available && !compact && <Curves data={data} last={last} />}
      {data?.space && !compact && <SpaceBar space={data.space} />}
      {!compact && <small className="vm-usage-hint">{t.vuHint}</small>}
    </section>
  );
}

function Meters({ data, last }: { data: Series; last: Point }) {
  const memory = share(last.memory, data.memoryLimit);
  const disk = data.space && share(data.space.disks + data.space.snapshots, data.space.capacity);
  const level = levelOf(last.cpu);
  return (
    <div className="meters">
      <Meter label={t.cpuUsage} value={percent(last.cpu)} detail={fmt(t.vuVcpus, { n: data.vcpus })} ratio={last.cpu} level={level} />
      <Meter label={t.vuMemory} value={bytes(last.memory)} detail={data.memoryLimit ? fmt(t.vuMemoryOf, { total: bytes(data.memoryLimit) }) : ""} ratio={memory} />
      <Meter
        label={t.vuSpace}
        value={data.space ? bytes(data.space.total) : "—"}
        detail={data.space?.capacity ? fmt(t.vuCapacity, { total: bytes(data.space.capacity) }) : t.waitSample}
        ratio={disk}
      />
      <Meter
        label={t.network}
        value={last.received != null && last.sent != null ? packets(last.received + last.sent) : "—"}
        detail={data.netReason ? (netReasons[data.netReason] ?? t.vuNetNone) : last.received != null ? fmt(t.vuNetDetail, { rx: packets(last.received), tx: packets(last.sent ?? 0) }) : t.waitSample}
      />
    </div>
  );
}

/** Only a busy processor is worth a colour: guests keep the memory and disk space they once used. */
function Meter({ label, value, detail, ratio, level = "" }: { label: string; value: string; detail: string; ratio?: number | null; level?: string }) {
  return (
    <div className={level}>
      {ratio != null ? (
        <Donut percent={ratio} plain={!level} />
      ) : (
        <span className="donut mark" aria-hidden="true">
          <Icon name="network" />
        </span>
      )}
      <div>
        <h3>{label}</h3>
        <strong>{value}</strong>
        <small>{detail}</small>
      </div>
    </div>
  );
}

function Curves({ data, last }: { data: Series; last: Point }) {
  const points = data.points;
  const top = (...keys: (keyof Point)[]) => Math.max(1, ...points.flatMap((p) => keys.map((k) => Number(p[k] ?? 0))));
  const pair = (a: keyof Point, b: keyof Point, labels: [string, string], format: (n: number) => string, empty: string, title: string): ReactNode =>
    empty ? (
      <div className="vm-usage-none">
        <h3>{title}</h3>
        <p>{empty}</p>
      </div>
    ) : (
      [a, b].map((key, i) => (
        <div key={key} className={"flow " + (i ? "tx" : "rx")}>
          <Trend
            title={labels[i]}
            format={format}
            max={top(a, b)}
            heading={
              <h3>
                <Icon name={i ? "up" : "down"} />
                {labels[i]}
                <strong>{last[key] == null ? t.waitSample : format(Number(last[key]))}</strong>
              </h3>
            }
            points={points}
            values={points.map((p) => p[key] as number | null)}
          />
        </div>
      ))
    );
  return (
    <div className="charts">
      <Trend title={t.cpuUsage} points={points} values={points.map((p) => p.cpu)} />
      <Trend title={t.vuMemory} points={points} values={points.map((p) => p.memory)} max={Math.max(data.memoryLimit, top("memory"))} format={bytes} />
      {pair("diskRead", "diskWrite", [t.vuDiskRead, t.vuDiskWrite], rate, data.diskReason ? (diskReasons[data.diskReason] ?? t.vuDiskNone) : "", t.vuDisk)}
      {pair("received", "sent", [t.vuReceived, t.vuSent], packets, data.netReason ? (netReasons[data.netReason] ?? t.vuNetNone) : "", t.network)}
    </div>
  );
}

/** Where the space on the host goes, as one bar with its parts named. */
function SpaceBar({ space }: { space: Space }) {
  const parts = [
    { key: "disks", label: t.vuPartDisks, n: space.disks },
    { key: "snapshots", label: t.vuPartSnapshots, n: space.snapshots },
    { key: "memory", label: t.vuPartMemory, n: space.memory },
    { key: "other", label: t.vuPartOther, n: space.other },
  ].filter((p) => p.n > 0);
  return (
    <div className="vm-space">
      <h3>
        {t.vuSpace} <strong>{bytes(space.total)}</strong>
      </h3>
      <div className="vm-space-bar" aria-hidden="true">
        {parts.map((p) => (
          <span key={p.key} className={p.key} style={{ flexGrow: p.n }} />
        ))}
      </div>
      <ul>
        {parts.map((p) => (
          <li key={p.key}>
            <span className={"vm-space-key " + p.key} aria-hidden="true" />
            {p.label} {bytes(p.n)}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Every running VM side by side, for the host overview. */
export function VMComparison({ vms }: { vms: Machine[] }) {
  const running = vms.filter((vm) => vm.power === "poweredOn");
  const { data } = usePoll<{ machines: Now[] }>("/api/v1/vms/usage", 2000);
  if (!running.length) return null;
  const now = new Map(data?.machines.map((m) => [m.id, m]));
  return (
    <section className="card vm-compare row-cards" aria-labelledby="vm-compare">
      <div className="listHead">
        <h2 id="vm-compare">{t.vuCompare}</h2>
        <ScopeTag scope="vm" />
      </div>
      <table className="ops">
        <thead>
          <tr>
            <th scope="col">{t.scopeVM}</th>
            <th scope="col">{t.cpuUsage}</th>
            <th scope="col">{t.vuMemory}</th>
            <th scope="col">{t.vuDiskIO}</th>
            <th scope="col">{t.network}</th>
            <th scope="col">{t.vuSpace}</th>
          </tr>
        </thead>
        <tbody>
          {running.map((vm) => {
            const m = now.get(vm.id);
            const p = m?.point;
            const memory = p && m ? share(p.memory, m.memoryLimit) : null;
            return (
              <tr key={vm.id}>
                <td className="row-title">
                  <a href={"/vms/" + encodeURIComponent(vm.id)}>{vm.name}</a>
                </td>
                <td data-label={t.cpuUsage}>
                  <Bar label={vm.name + " " + t.cpuUsage} value={p?.cpu} text={p ? percent(p.cpu) : "—"} />
                </td>
                <td data-label={t.vuMemory}>
                  <Bar label={vm.name + " " + t.vuMemory} value={memory} text={p ? bytes(p.memory) : "—"} />
                </td>
                <td data-label={t.vuDiskIO}>{p?.diskRead != null && p.diskWrite != null ? rate(p.diskRead + p.diskWrite) : "—"}</td>
                <td data-label={t.network}>{p?.received != null && p.sent != null ? packets(p.received + p.sent) : "—"}</td>
                <td data-label={t.vuSpace}>{m?.space ? bytes(m.space.total) : "—"}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </section>
  );
}

function Bar({ label, value, text }: { label: string; value: number | null | undefined; text: string }) {
  return (
    <span className="vm-bar">
      <span>{text}</span>
      {value != null && (
        <span className="vm-bar-track" role="img" aria-label={label + " " + percent(value)}>
          <span style={{ width: Math.min(100, value) + "%" }} />
        </span>
      )}
    </span>
  );
}
