import { Fragment, useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { clock, mebibytes } from "./format";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { call, manageError, useManage } from "./manageApi";
import { Clip, Connection, Dot, Notice, PageHeader } from "./ui";
import { Confirm } from "./Confirm";
import { notify } from "./toast";
import { GroupDialog, groupError, moveTo, VMMenu } from "./VMMenu";
import { VMUsage } from "./VMUsage";
import { VMNetwork } from "./VMNetwork";
import {
  PowerDialog,
  QuickAction,
  RiskActions,
  usePower,
  useTransition,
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
  note: string;
  group: string;
}
/** A folder of the list; it exists only in the panel. */
interface Group {
  id: string;
  name: string;
}
interface Snapshot {
  canOperate: boolean;
  canNote: boolean;
  status: Status;
  source: Source;
  updatedAt: string | null;
  vms: Machine[];
  groups: Group[];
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
export type { Group, Machine, Snapshot };
export const stateLabels = states;
export const stateTone = stateClass;
export function useInventory() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [failed, setFailed] = useState(false);
  const again = useRef(() => {});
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
    again.current = () => {
      clearTimeout(timer);
      void poll();
    };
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
    reload: () => again.current(),
  } as const;
}

function Row({
  vm,
  open,
  onToggle,
  operable,
  stale,
  groups,
  manageable,
  canCreate,
  onDrag,
  reload,
}: {
  vm: Machine;
  open: boolean;
  onToggle: () => void;
  operable: boolean;
  stale: boolean;
  groups: Group[];
  manageable: boolean;
  canCreate: boolean;
  /** Set when rows can be dragged into groups: the machine picked up, null once it is let go. */
  onDrag?: (vm: Machine | null) => void;
  reload: () => void;
}) {
  const { moving, start } = useTransition(vm.power);
  const power = usePower(vm, start);
  return (
    <Fragment>
      <tr className={"row" + (open ? " open" : "")}>
        <th scope="row">
          <div className="vm-title">
            {onDrag && (
              <span
                className="vm-grip"
                draggable
                aria-hidden="true"
                title={t.gpDrag}
                onDragStart={(e) => {
                  const row = e.currentTarget.closest("tr");
                  if (row) e.dataTransfer.setDragImage(row, 16, 16);
                  e.dataTransfer.effectAllowed = "move";
                  e.dataTransfer.setData("text/plain", vm.name);
                  onDrag(vm);
                }}
                onDragEnd={() => onDrag(null)}
              >
                <Icon name="grip" />
              </span>
            )}
            <button
              className="vm-toggle"
              type="button"
              aria-expanded={open}
              aria-label={vm.name + " · " + t.vmDetail}
              onClick={onToggle}
            >
              <Icon name="chevron" />
            </button>
            <Clip text={vm.name} href={"/vms/" + encodeURIComponent(vm.id)} className="vm-name" />
            {vm.protected && (
              <span className="badge lock">
                <Icon name="lock" />
                {t.protected}
              </span>
            )}
          </div>
          <Clip text={vm.path} className="code" />
          {vm.note && <Clip text={vm.note} className="note-line" />}
          {vm.partial && <small className="warn">{t.partialRow}</small>}
        </th>
        <td data-label={t.power}>
          <span className={"pill " + (moving ? "hold" : (stateClass[vm.power] ?? ""))}>
            <Dot />
            {moving ? moving.label : (states[vm.power] ?? vm.power)}
          </span>
        </td>
        <td className="num" data-label={t.cpu}>{vm.cpu ?? "—"}</td>
        <td className="num" data-label={t.memory}>
          {mebibytes(vm.memoryMiB)}
        </td>
        {operable && (
          <td className="actions">
            <div className="vm-actions">
              <QuickAction power={power} stale={stale} />
              <VMMenu vm={vm} groups={groups} canGroup={!!onDrag} manageable={manageable} canCreate={canCreate} stale={stale} power={power} reload={reload} />
            </div>
            <PowerDialog power={power} />
          </td>
        )}
      </tr>
      {open && (
        <tr>
          <td className="detail" colSpan={operable ? 5 : 4}>
            {vm.power === "poweredOn" && <VMUsage vm={vm} compact />}
            {operable && <RiskActions power={power} stale={stale} />}
            <VMNetwork key={vm.id + vm.power} id={vm.id} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

type Filter = "all" | "running" | "off" | "hold";
type Sort = "name" | "state" | "memory";
const filters: { key: Filter; label: string; test: (power: string) => boolean }[] = [
  { key: "all", label: t.filterAll, test: () => true },
  { key: "running", label: t.running, test: (p) => p === "poweredOn" },
  { key: "off", label: t.off, test: (p) => p === "poweredOff" },
  { key: "hold", label: t.summaryHold, test: (p) => p === "paused" || p === "suspended" },
];
const order: Record<string, number> = { poweredOn: 0, paused: 1, suspended: 1, poweredOff: 2 };

/** Every word of the query must appear in the name, path or note. */
function arrange(rows: Machine[], query: string, filter: Filter, sort: Sort) {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const test = filters.find((f) => f.key === filter)!.test;
  const found = rows.filter((vm) => {
    const text = (vm.name + " " + vm.path + " " + vm.note).toLowerCase();
    return test(vm.power) && words.every((w) => text.includes(w));
  });
  return found.sort((a, b) =>
    sort === "memory"
      ? (b.memoryMiB ?? -1) - (a.memoryMiB ?? -1)
      : sort === "state"
        ? (order[a.power] ?? 3) - (order[b.power] ?? 3) || a.name.localeCompare(b.name)
        : a.name.localeCompare(b.name),
  );
}

export function Inventory() {
  const { snapshot, status, reload } = useInventory();
  const caps = useManage();
  const [dragged, setDragged] = useState<Machine | null>(null);
  const [creating, setCreating] = useState(false);
  const manageable = !!snapshot?.canOperate && !!caps;
  const [expanded, setExpanded] = useState<string | null>(null);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("all");
  const [sort, setSort] = useState<Sort>("name");
  const rows = snapshot?.vms ?? [];
  const shown = arrange(rows, query, filter, sort);
  // While searching or filtering, groups without a match only get in the way.
  const groups = snapshot?.groups ?? [];
  const narrowed = !!query.trim() || filter !== "all";
  const known = new Set(groups.map((g) => g.id));
  const sections = [...groups, null]
    .map((group) => ({ group, vms: shown.filter((vm) => (group ? vm.group === group.id : !known.has(vm.group))) }))
    .filter(({ group, vms }) => vms.length > 0 || (group ? !narrowed : !!dragged));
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
        <span className="heading-tools">
          {snapshot && (
            <span className="source">
              {t.source} · {t[snapshot.source]}
            </span>
          )}
          {manageable && <RegisterButton />}
          {manageable && (
            <a className="button primary" href="/vms/new">
              {t.newVM}
            </a>
          )}
        </span>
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
        {rows.length > 0 && (
          <div className="toolbar">
            <label className="search">
              <span className="label-text">{t.search}</span>
              <input
                type="search"
                value={query}
                placeholder={t.searchVmPlaceholder}
                onChange={(e) => setQuery(e.target.value)}
              />
            </label>
            <div className="segments" role="group" aria-label={t.power}>
              {filters.map((f) => (
                <button
                  key={f.key}
                  type="button"
                  aria-pressed={filter === f.key}
                  onClick={() => setFilter(f.key)}
                >
                  {f.label}
                </button>
              ))}
            </div>
            {snapshot?.canNote && (
              <button type="button" onClick={() => setCreating(true)}>
                {t.gpNew}
              </button>
            )}
            <label className="sort">
              {t.sort}
              <select value={sort} onChange={(e) => setSort(e.target.value as Sort)}>
                <option value="name">{t.sortName}</option>
                <option value="state">{t.sortState}</option>
                <option value="memory">{t.sortMemory}</option>
              </select>
            </label>
            <small role="status">
              {fmt(t.shown, { shown: shown.length, total: rows.length })}
            </small>
          </div>
        )}
        {rows.length > 0 && shown.length === 0 && (
          <p className="empty">{t.noVmMatch}</p>
        )}
        {shown.length > 0 ? (
          <table className="vm-list">
            <thead>
              <tr>
                <th scope="col" className="col-name">
                  {t.machine}
                </th>
                <th scope="col" className="col-power">
                  {t.power}
                </th>
                <th scope="col" className="col-cpu num">
                  {t.cpu}
                </th>
                <th scope="col" className="col-memory num">
                  {t.memory}
                </th>
                {operable && (
                  <th scope="col" className="col-actions">
                    {t.actions}
                  </th>
                )}
              </tr>
            </thead>
            {sections.map(({ group, vms }) => (
              <Section
                key={group?.id ?? ""}
                group={group}
                grouped={groups.length > 0}
                vms={vms}
                columns={operable ? 5 : 4}
                editable={!!snapshot?.canNote}
                dragged={dragged}
                onDrop={async () => {
                  const vm = dragged;
                  setDragged(null);
                  if (vm && (await moveTo(vm, group?.id ?? "", groups))) reload();
                }}
                reload={reload}
                row={(vm) => (
                  <Row
                    key={vm.id}
                    vm={vm}
                    open={expanded === vm.id}
                    onToggle={() => setExpanded(expanded === vm.id ? null : vm.id)}
                    operable={operable}
                    stale={stale}
                    groups={groups}
                    manageable={manageable}
                    canCreate={!!caps?.canCreate}
                    onDrag={snapshot?.canNote ? setDragged : undefined}
                    reload={reload}
                  />
                )}
              />
            ))}
          </table>
        ) : rows.length > 0 ? null : status === "loading" ? (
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
      {creating && (
        <GroupDialog
          onClose={(changed) => {
            setCreating(false);
            if (changed) reload();
          }}
        />
      )}
    </main>
  );
}

const foldedKey = "owo-folded-groups";
function folded(): string[] {
  try {
    return JSON.parse(localStorage.getItem(foldedKey) ?? "[]");
  } catch {
    return [];
  }
}

/** One group of the list: a heading that folds it and takes dropped rows, then its machines. */
function Section({ group, grouped, vms, columns, editable, dragged, onDrop, reload, row }: {
  group: Group | null;
  grouped: boolean;
  vms: Machine[];
  columns: number;
  editable: boolean;
  dragged: Machine | null;
  onDrop: () => void;
  reload: () => void;
  row: (vm: Machine) => ReactNode;
}) {
  const id = group?.id ?? "none";
  const [closed, setClosed] = useState(() => folded().includes(id));
  const [over, setOver] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const [removing, setRemoving] = useState(false);
  const name = group?.name ?? t.gpNone;
  if (!grouped) return <tbody>{vms.map(row)}</tbody>;
  const takes = dragged && dragged.group !== (group?.id ?? "");
  function toggle() {
    const next = !closed;
    setClosed(next);
    try {
      localStorage.setItem(foldedKey, JSON.stringify(next ? [...folded(), id] : folded().filter((x) => x !== id)));
    } catch {
      /* Storage is optional. */
    }
  }
  async function remove() {
    const result = await call("DELETE", "/api/v1/groups/" + id);
    if (result.ok) notify(fmt(t.gpDeleted, { name }));
    else notify(groupError(result.error), true);
    reload();
  }
  return (
    <tbody
      className={"vm-group" + (takes ? " takes" : "") + (takes && over ? " drop-here" : "")}
      onDragOver={(e) => {
        if (!takes) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "move";
        setOver(true);
      }}
      onDragLeave={(e) => !e.currentTarget.contains(e.relatedTarget as Node) && setOver(false)}
      onDrop={(e) => {
        if (!takes) return;
        e.preventDefault();
        setOver(false);
        onDrop();
      }}
    >
      <tr className="vm-group-head">
        <th scope="rowgroup" colSpan={columns}>
          <div>
            <button type="button" className="vm-toggle" aria-expanded={!closed} aria-label={fmt(t.gpToggle, { name })} onClick={toggle}>
              <Icon name="chevron" />
            </button>
            <Icon name="folder" />
            <strong>{name}</strong>
            <small>{fmt(t.gpCount, { n: vms.length })}</small>
            {group && editable && (
              <span className="vm-group-tools">
                <button type="button" aria-label={t.gpRename + " " + name} onClick={() => setRenaming(true)}>
                  {t.gpRename}
                </button>
                <button type="button" className="caution" aria-label={t.gpDelete + " " + name} onClick={() => setRemoving(true)}>
                  {t.gpDelete}
                </button>
              </span>
            )}
          </div>
          {renaming && group && (
            <GroupDialog
              group={group}
              onClose={(changed) => {
                setRenaming(false);
                if (changed) reload();
              }}
            />
          )}
          {removing && (
            <Confirm
              title={fmt(t.gpDeleteTitle, { name })}
              label={t.gpDelete}
              onYes={() => {
                setRemoving(false);
                void remove();
              }}
              onNo={() => setRemoving(false)}
            >
              <p>{t.gpDeleteBody}</p>
            </Confirm>
          )}
        </th>
      </tr>
      {!closed && vms.map(row)}
      {!closed && vms.length === 0 && (
        <tr className="vm-group-empty">
          <td colSpan={columns}>{t.gpEmpty}</td>
        </tr>
      )}
    </tbody>
  );
}

/** Adds a .vmx that is already in the VM folder, for example one copied from another host. */
function RegisterButton() {
  const caps = useManage();
  const [open, setOpen] = useState(false);
  const [path, setPath] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    if (open) dialog.current?.showModal();
    else dialog.current?.close();
  }, [open]);
  if (!caps?.canCreate) return null;
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError("");
    const result = await call<{ id: string }>("POST", "/api/v1/vms/register", { path: path.trim() });
    setBusy(false);
    if (!result.ok) return setError(manageError(result.error));
    notify(t.registeredVM);
    location.assign("/vms/" + encodeURIComponent(result.data.id));
  }
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        {t.registerVM}
      </button>
      {open && (
        <dialog ref={dialog} className="confirm" aria-labelledby={id} onClose={() => setOpen(false)}>
          <form onSubmit={submit}>
            <h3 id={id}>{t.registerTitle}</h3>
            <p>{t.registerBody}</p>
            <label>
              {t.registerPath}
              <input required spellCheck={false} value={path} onChange={(e) => setPath(e.target.value)} />
            </label>
            <p role="alert" className="warn">
              {error}
            </p>
            <div className="buttons">
              <button type="button" onClick={() => setOpen(false)}>
                {t.cancel}
              </button>
              <button className="primary" disabled={busy}>
                {t.registerConfirm}
              </button>
            </div>
          </form>
        </dialog>
      )}
    </>
  );
}
