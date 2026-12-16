import { useEffect, useState, type ReactNode } from "react";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { call } from "./manageApi";
import type { Device } from "./Devices";

interface Part {
  manufacturer?: string;
  product?: string;
  version?: string;
}
interface Module {
  slot?: string;
  bytes: number;
  type?: string;
  formFactor?: string;
  speed?: number;
  configuredSpeed?: number;
  manufacturer?: string;
  partNumber?: string;
}
interface Hardware {
  system: Part;
  board: Part;
  bios: { vendor?: string; version?: string; date?: string };
  cpu: {
    model?: string;
    sockets?: number;
    cores?: number;
    threads?: number;
    maxMHz?: number;
    baseMHz?: number;
  };
  memory: {
    total?: number;
    slots?: number;
    modules: Module[];
    status: "ready" | "denied" | "unavailable";
  };
}

const join = (...parts: (string | number | undefined | false)[]) =>
  parts.filter((p) => p || p === 0).join(" ");
const ghz = (mhz: number) => Number((mhz / 1000).toFixed(2)) + " GHz";
const unique = (values: (string | undefined)[]) =>
  [...new Set(values.filter(Boolean))].join(" / ");

/** Rated speed, with the speed it runs at when the board set it lower. */
function speed(m: Module) {
  if (!m.speed) return "";
  const rated = m.speed + " MT/s";
  return m.configuredSpeed && m.configuredSpeed !== m.speed
    ? fmt(t.hwRunsAt, { rated, actual: m.configuredSpeed + " MT/s" })
    : rated;
}

/** Base and highest clock; one value when they are the same. */
function clock({ baseMHz, maxMHz }: Hardware["cpu"]) {
  if (baseMHz && maxMHz && baseMHz !== maxMHz)
    return fmt(t.hwBase, { value: ghz(baseMHz) }) + " · " + fmt(t.hwMax, { value: ghz(maxMHz) });
  return baseMHz || maxMHz ? ghz((baseMHz || maxMHz)!) : "";
}

/** A card of label–value rows; rows without a value are left out. */
function Facts({
  title,
  rows,
  className = "",
  children,
}: {
  title: string;
  rows: [string, ReactNode][];
  className?: string;
  children?: ReactNode;
}) {
  const shown = rows.filter(([, value]) => value);
  return (
    <section className={"card hardware-card " + className} aria-label={title}>
      <div className="listHead">
        <h3>{title}</h3>
      </div>
      <div className="card-body">
        {shown.length > 0 && (
          <dl>
            {shown.map(([label, value]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        )}
        {children}
        {!shown.length && !children && <p className="empty">{t.hwUnknown}</p>}
      </div>
    </section>
  );
}

function Memory({ memory }: { memory: Hardware["memory"] }) {
  const modules = memory.modules;
  const installed = modules.reduce((sum, m) => sum + m.bytes, 0);
  const speeds = unique(modules.map(speed));
  return (
    <section className="card hardware-card hardware-memory" aria-label={t.hwMemory}>
      <div className="listHead">
        <h3>{t.hwMemory}</h3>
      </div>
      <div className="card-body">
        <dl>
          <div>
            <dt>{t.hwCapacity}</dt>
            <dd>
              {installed
                ? memory.total
                  ? fmt(t.hwInstalled, { installed: bytes(installed), usable: bytes(memory.total) })
                  : bytes(installed)
                : memory.total
                  ? bytes(memory.total)
                  : "—"}
            </dd>
          </div>
          {memory.slots ? (
            <div>
              <dt>{t.hwSlots}</dt>
              <dd>{fmt(t.hwSlotsUsed, { used: modules.length, total: memory.slots })}</dd>
            </div>
          ) : null}
          {unique(modules.map((m) => m.type)) && (
            <div>
              <dt>{t.hwType}</dt>
              <dd>{unique(modules.map((m) => join(m.type, m.formFactor)))}</dd>
            </div>
          )}
          {speeds && (
            <div>
              <dt>{t.hwClock}</dt>
              <dd>{speeds}</dd>
            </div>
          )}
        </dl>
        {memory.status === "denied" && (
          <p className="hint">
            {t.hwMemoryDenied} <code>sudo owohostctl admin on</code>
          </p>
        )}
        {memory.status === "unavailable" && <p className="hint">{t.hwMemoryUnavailable}</p>}
        {modules.length > 0 && (
          <ul className="hardware-modules" aria-label={t.hwModules}>
            {modules.map((m, i) => (
              <li key={(m.slot ?? "") + i}>
                <strong>{m.slot || fmt(t.hwModuleNo, { n: i + 1 })}</strong>
                <span>{join(bytes(m.bytes), m.type, m.formFactor)}</span>
                <span>{speed(m) || "—"}</span>
                <span>{join(m.manufacturer, m.partNumber) || "—"}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}

/** The device page's summary: board, processor, graphics and memory. gpus come from the live PCI list. */
export function HardwareSummary({ gpus }: { gpus: Device[] | undefined }) {
  const [hardware, setHardware] = useState<Hardware | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    void call<Hardware>("GET", "/api/v1/hardware").then((result) => {
      if (result.ok) setHardware(result.data);
      else setFailed(true);
    });
  }, []);
  const { board, system, bios, cpu } = hardware ?? ({} as Partial<Hardware>);
  return (
    <section className="hardware" aria-labelledby="hardware-title">
      <h2 id="hardware-title">{t.hwTitle}</h2>
      {failed ? (
        <p className="notice" role="status">
          {t.hwError}
        </p>
      ) : !hardware ? (
        <p className="empty">{t.collecting}</p>
      ) : (
        <div className="hardware-grid">
          <Facts
            title={t.hwBoard}
            rows={[
              [t.hwModel, join(board?.manufacturer, board?.product, board?.version)],
              [t.hwSystem, join(system?.manufacturer, system?.product)],
              [t.hwBios, join(bios?.vendor, bios?.version, bios?.date && "· " + bios.date)],
            ]}
          />
          <Facts
            title={t.hwCpu}
            rows={[
              [t.hwModel, cpu?.model],
              [
                t.hwCores,
                cpu?.cores &&
                  join(
                    cpu.sockets && cpu.sockets > 1 && fmt(t.hwSockets, { n: cpu.sockets }),
                    fmt(t.hwCoresValue, { cores: cpu.cores, threads: cpu.threads ?? cpu.cores }),
                  ),
              ],
              [t.hwClock, cpu && clock(cpu)],
            ]}
          />
          <Facts title={t.hwGpu} rows={[]} className="hardware-gpu">
            {!gpus ? (
              <p className="empty">{t.collecting}</p>
            ) : gpus.length === 0 ? (
              <p className="empty">{t.hwNoGpu}</p>
            ) : (
              <ul className="hardware-gpus">
                {gpus.map((g) => (
                  <li key={g.id}>
                    <strong>{g.name || t.unnamedDevice}</strong>
                    {g.manufacturer && <small>{g.manufacturer}</small>}
                  </li>
                ))}
              </ul>
            )}
          </Facts>
          <Memory memory={hardware.memory} />
        </div>
      )}
    </section>
  );
}
