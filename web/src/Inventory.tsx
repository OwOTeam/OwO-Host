import { Fragment, useEffect, useState } from "react";
import { clock } from "./format";
import { Icon } from "./Icon";
import { t } from "./i18n";
import { Connection, Dot, Notice, PageHeader } from "./ui";
import { VMCpu } from "./VMCpu";
import { VMNetwork } from "./VMNetwork";
import {
  PowerDialog,
  QuickAction,
  RiskActions,
  usePower,
  type Transition,
} from "./VMPower";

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

function Row({
  vm,
  open,
  onToggle,
  operable,
  stale,
}: {
  vm: Machine;
  open: boolean;
  onToggle: () => void;
  operable: boolean;
  stale: boolean;
}) {
  const [transition, setTransition] = useState<Transition | null>(null);
  const power = usePower(vm, setTransition);
  // Show "shutting down…" until the next poll reports a new state, or the wait runs out.
  useEffect(() => {
    if (!transition) return;
    const timer = window.setTimeout(() => setTransition(null), transition.ttl);
    return () => clearTimeout(timer);
  }, [transition]);
  const moving = transition && transition.from === vm.power ? transition : null;
  return (
    <Fragment>
      <tr className={"row" + (open ? " open" : "")}>
        <th scope="row">
          <button
            className="vm-toggle"
            type="button"
            aria-expanded={open}
            aria-label={vm.name + " · " + t.vmDetail}
            onClick={onToggle}
          >
            <Icon name="chevron" />
            <span>{vm.name}</span>
          </button>
          {vm.protected && (
            <span className="badge lock">
              <Icon name="lock" />
              {t.protected}
            </span>
          )}
          <code>{vm.path}</code>
          {vm.partial && <small className="warn">{t.partialRow}</small>}
        </th>
        <td data-label={t.power}>
          <span className={"pill " + (moving ? "hold" : (stateClass[vm.power] ?? ""))}>
            <Dot />
            {moving ? moving.label : (states[vm.power] ?? vm.power)}
          </span>
        </td>
        <td data-label={t.cpu}>{vm.cpu ?? "—"}</td>
        <td data-label={t.memory}>
          {vm.memoryMiB == null ? "—" : vm.memoryMiB + " MiB"}
        </td>
        {operable && (
          <td className="actions">
            <QuickAction power={power} stale={stale} />
            <PowerDialog power={power} />
          </td>
        )}
      </tr>
      {open && (
        <tr>
          <td className="detail" colSpan={operable ? 5 : 4}>
            {vm.power === "poweredOn" && <VMCpu id={vm.id} />}
            {operable && <RiskActions power={power} stale={stale} />}
            <VMNetwork key={vm.id + vm.power} id={vm.id} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

export function Inventory() {
  const { snapshot, status } = useInventory();
  const [expanded, setExpanded] = useState<string | null>(null);
  const rows = snapshot?.vms ?? [];
  const valid = !!snapshot?.updatedAt;
  const stale = valid && status !== "connected" && status !== "partial";
  const operable = !!snapshot?.canOperate;
  const stamp = snapshot?.updatedAt ? clock(snapshot.updatedAt) : t.never;
  const counts = [
    { label: t.total, count: rows.length, tone: "" },
    {
      label: t.running,
      count: rows.filter((r) => r.power === "poweredOn").length,
      tone: "on",
    },
    {
      label: t.off,
      count: rows.filter((r) => r.power === "poweredOff").length,
      tone: "idle",
    },
    {
      label: t.summaryHold,
      count: rows.filter((r) => r.power === "paused" || r.power === "suspended")
        .length,
      tone: "hold",
    },
  ];
  return (
    <main>
      <PageHeader title={t.title}>
        {snapshot && (
          <span className="source">
            {t.source} · {t[snapshot.source]}
          </span>
        )}
      </PageHeader>
      <Connection
        tone={status === "connected" ? "ok" : status === "loading" ? "idle" : "warn"}
      >
        {t[status]}
        {stale && " · " + t.stale}
      </Connection>
      <dl className="summary">
        {counts.map(({ label, count, tone }) => (
          <div key={label} className={tone}>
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
                <th scope="col" className="col-name">
                  {t.machine}
                </th>
                <th scope="col" className="col-power">
                  {t.power}
                </th>
                <th scope="col" className="col-cpu">
                  {t.cpu}
                </th>
                <th scope="col" className="col-memory">
                  {t.memory}
                </th>
                {operable && (
                  <th scope="col" className="col-actions">
                    {t.actions}
                  </th>
                )}
              </tr>
            </thead>
            <tbody>
              {rows.map((vm) => (
                <Row
                  key={vm.id}
                  vm={vm}
                  open={expanded === vm.id}
                  onToggle={() => setExpanded(expanded === vm.id ? null : vm.id)}
                  operable={operable}
                  stale={stale}
                />
              ))}
            </tbody>
          </table>
        ) : status === "loading" ? (
          <div className="skeleton" aria-hidden="true">
            <span />
            <span />
            <span />
          </div>
        ) : (
          <div className="empty">
            <p>{valid ? t.empty : t.noResult}</p>
            {status === "unconfigured" && <Notice>{t.emptyHint}</Notice>}
          </div>
        )}
      </section>
    </main>
  );
}
