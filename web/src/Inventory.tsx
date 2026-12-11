import { Fragment, useEffect, useState } from "react";

import t from "./locales/zh-CN.json";

import { VMNetwork } from "./VMNetwork";

import { VMPower } from "./VMPower";

type Status =
  | "forbidden"
  | "notFound"
  | "stateConflict"
  | "loading"
  | "connected"
  | "partial"
  | "offline"
  | "certificate"
  | "unauthorized"
  | "invalid"
  | "upstreamError"
  | "unconfigured"
  | "apiError";
type Source = "mock" | "vmware" | "none";
interface Machine {
  id: string;
  name: string;
  path: string;
  power: string;
  cpu: number | null;
  memoryMiB: number | null;
  partial: boolean;
  protected: boolean;
}
interface Snapshot {
  canOperate: boolean;
  status: Status;
  source: Source;
  updatedAt: string | null;
  vms: Machine[];
}
const states: Record<string, string> = {
  poweredOn: t.poweredOn,
  poweredOff: t.poweredOff,
  paused: t.paused,
  suspended: t.suspended,
  unknown: t.unknown,
};
const stateClass: Record<string, string> = {
  poweredOn: "on",
  paused: "hold",
  suspended: "hold",
};
const timeFormat = new Intl.DateTimeFormat("zh-CN", {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});
export function useInventory() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let timer: number;
    const controller = new AbortController();
    async function poll() {
      try {
        const response = await fetch("/api/v1/inventory", {
          signal: AbortSignal.any([
            controller.signal,
            AbortSignal.timeout(6000),
          ]),
        });
        if (!response.ok) throw Error();
        const data = await response.json();
        if (data.schemaVersion !== 1 || !Array.isArray(data.vms)) throw Error();
        if (active) {
          setSnapshot(data);
          setFailed(false);
        }
      } catch {
        if (active) setFailed(true);
      }
      if (active) timer = window.setTimeout(poll, 2000);
    }
    void poll();
    return () => {
      active = false;
      controller.abort();
      clearTimeout(timer);
    };
  }, []);
  return {
    snapshot,
    status: failed ? "apiError" : (snapshot?.status ?? "loading"),
  } as const;
}
export function Inventory() {
  const { snapshot, status } = useInventory();
  const [expanded, setExpanded] = useState<string | null>(null);
  const rows = snapshot?.vms ?? [];
  const valid = !!snapshot?.updatedAt;
  const stale = valid && status !== "connected" && status !== "partial";
  const stamp = snapshot?.updatedAt
    ? timeFormat.format(new Date(snapshot.updatedAt))
    : t.never;
  return (
    <main>
      <div className="heading">
        <h1>{t.title}</h1>
        {snapshot && (
          <span className="source">
            {t.source} · {t[snapshot.source]}
          </span>
        )}
      </div>
      <div
        role="status"
        className={
          "connection " +
          (status === "connected" ? "ok" : status === "loading" ? "" : "warn")
        }
      >
        <i />
        {t[status]}
        {stale && " · " + t.stale}
      </div>
      <dl className="summary">
        {[
          [t.total, rows.length],
          [t.running, rows.filter((r) => r.power === "poweredOn").length],
          [t.off, rows.filter((r) => r.power === "poweredOff").length],
        ].map(([label, count]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{valid ? count : "—"}</dd>
          </div>
        ))}
      </dl>
      <section
        className="card"
        id="inventory"
        tabIndex={-1}
        aria-labelledby="list-title"
      >
        <div className="listHead">
          <h2 id="list-title">{t.inventory}</h2>
          <small>
            {t.updated}{" "}
            <time dateTime={snapshot?.updatedAt ?? undefined}>{stamp}</time>
          </small>
        </div>
        {rows.length > 0 ? (
          <table>
            <thead>
              <tr>
                {[t.machine, t.power, t.cpu, t.memory].map((s) => (
                  <th key={s} scope="col">
                    {s}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((vm) => (
                <Fragment key={vm.id}>
                  <tr className={"row" + (expanded === vm.id ? " open" : "")}>
                    <th scope="row">
                      <button
                        className="vm-toggle"
                        type="button"
                        aria-expanded={expanded === vm.id}
                        aria-label={vm.name + " · " + t.vmNetwork}
                        onClick={() =>
                          setExpanded(expanded === vm.id ? null : vm.id)
                        }
                      >
                        <span>{vm.name}</span>{" "}
                        <span aria-hidden="true">
                          {expanded === vm.id ? "▾" : "▸"}
                        </span>
                      </button>
                      <code>{vm.path}</code>
                      {vm.protected && <small>{t.protected} </small>}
                      {vm.partial && (
                        <small className="warn">{t.partialRow}</small>
                      )}
                    </th>
                    <td>
                      <span
                        className={
                          "pill " + (stateClass[vm.power] ?? "")
                        }
                      >
                        <i />
                        {states[vm.power] ?? vm.power}
                      </span>
                    </td>
                    <td data-label={t.cpu}>{vm.cpu ?? "—"}</td>
                    <td data-label={t.memory}>
                      {vm.memoryMiB == null ? "—" : vm.memoryMiB + " MiB"}
                    </td>
                  </tr>
                  {expanded === vm.id && (
                    <tr>
                      <td className="detail" colSpan={4}>
                        {snapshot?.canOperate && !stale && (
                          <VMPower key={vm.id} {...vm} />
                        )}
                        <VMNetwork key={vm.id + vm.power} id={vm.id} />
                      </td>
                    </tr>
                  )}
                </Fragment>
              ))}
            </tbody>
          </table>
        ) : (
          <p className="empty">
            {status === "loading" ? t.loading : valid ? t.empty : t.noResult}
          </p>
        )}
      </section>
    </main>
  );
}
