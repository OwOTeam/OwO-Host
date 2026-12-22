import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import type { Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, deleteError, manageError } from "./manageApi";
import { Outcome, type Report } from "./toast";
import "./manage.css";

interface Entry {
  name: string;
  depth: number;
}
type Pending = { kind: "revert" | "delete"; name: string };
/** The latest operation on the host. It keeps running when the page is closed. */
interface Task {
  action: "snapshot" | "revert" | "deleteSnapshot";
  name: string;
  running: boolean;
  error: string;
}
const finished = { snapshot: t.snapTaken, revert: t.snapReverted, deleteSnapshot: t.snapDeleted };
const working = { snapshot: t.snapCreating, revert: t.snapReverting, deleteSnapshot: t.snapDeleting };

/** The button of the operation under way, in place of the row's choices. */
function Working({ action }: { action: Task["action"] }) {
  return (
    <button type="button" disabled aria-busy="true">
      <span className="spinner" aria-hidden="true" />
      {working[action]}
    </button>
  );
}

/** Snapshots of one VM, taken and restored with vmrun on the host. */
export function VMSnapshots({ vm, stale }: { vm: Machine; stale: boolean }) {
  const route = "/api/v1/vms/" + encodeURIComponent(vm.id) + "/snapshots";
  const [list, setList] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [posting, setPosting] = useState(false);
  const [refused, setRefused] = useState("");
  const [task, setTask] = useState<Task | null>(null);
  const [pending, setPending] = useState<Pending | null>(null);
  // Only report the outcome of an operation this page started or saw running, not one from days ago.
  const watched = useRef(false);
  const load = useCallback(async () => {
    const result = await call<{ snapshots: Entry[] | null; task: Task | null }>("GET", route);
    setError(result.error);
    if (!result.ok) return;
    if (result.data.snapshots) setList(result.data.snapshots);
    if (result.data.task?.running) watched.current = true;
    setTask(result.data.task);
  }, [route]);
  useEffect(() => void load(), [load]);
  const running = !!task?.running;
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(load, 3000);
    return () => clearInterval(timer);
  }, [running, load]);

  const steady = vm.power === "poweredOn" || vm.power === "poweredOff";
  const busy = posting || running;
  const writesMemory = running && task.action === "snapshot" && vm.power === "poweredOn";
  // Kept between renders: a new object would be reported as a new outcome.
  const message = useMemo<Report>(() => {
    if (refused || !task || !watched.current) return { text: refused, failed: !!refused };
    if (task.running) return { text: writesMemory ? t.snapRunningWait : t.snapWorking, failed: false, busy: true };
    if (task.error) return { text: task.name + " · " + manageError(task.error), failed: true };
    return { text: fmt(finished[task.action], { name: task.name }), failed: false };
  }, [refused, task, writesMemory]);
  async function run(url: string, body: object) {
    setPosting(true);
    setRefused("");
    setTask(null);
    const result = await call("POST", url, body);
    if (result.ok) watched.current = true;
    else setRefused(deleteError(result));
    await load();
    setPosting(false);
    return result.ok;
  }
  async function create(event: FormEvent) {
    event.preventDefault();
    if (await run(route, { name: name.trim() })) setName("");
  }
  async function confirmed(p: Pending) {
    setPending(null);
    const confirm = vm.protected ? vm.name : "";
    await run(route + (p.kind === "revert" ? "/revert" : "/delete"), { name: p.name, confirm });
  }
  // A snapshot being taken may not be listed yet.
  const rows =
    list && task?.running && task.action === "snapshot" && !list.some((s) => s.name === task.name)
      ? [...list, { name: task.name, depth: 0 }]
      : list;
  const nameBad = name.trim() === "" || name.trim().length > 60 || name.trim().startsWith("-") || /[/\\]/.test(name);

  return (
    <section id="snapshots" className="card vm-snapshots" aria-labelledby={"snap-" + vm.id}>
      <div className="listHead">
        <h2 id={"snap-" + vm.id}>{t.snapshots}</h2>
      </div>
      <form className="form-body snap-form" onSubmit={(e) => void create(e)}>
        <div className="field inline grow">
          <label htmlFor="snap-name">{t.snapName}</label>
          <input id="snap-name" value={name} maxLength={60} autoComplete="off" onChange={(e) => setName(e.target.value)} />
        </div>
        <button type="submit" className="primary" disabled={busy || stale || !steady || nameBad}>
          {t.snapCreate}
        </button>
        {!steady && <small>{t.snapNeedSteady}</small>}
        {nameBad && name.trim() && <small role="alert">{t.snapNameBad}</small>}
      </form>
      <Outcome report={message} className="pad result" />
      {error && !list ? (
        <p className="notice pad" role="status">
          {manageError(error)}
        </p>
      ) : !rows ? (
        <p className="empty">{t.collecting}</p>
      ) : rows.length === 0 ? (
        <p className="empty">{t.snapEmpty}</p>
      ) : (
        <ul className="snap-tree">
          {rows.map((s) => (
            <li key={s.name} style={{ "--depth": s.depth } as React.CSSProperties}>
              <span className="snap-name">{s.name}</span>
              <span className="buttons">
                {task?.running && task.name === s.name ? (
                  <Working action={task.action} />
                ) : (
                  <>
                    <button type="button" disabled={busy || stale || !steady} aria-label={t.snapRevert + " " + s.name} onClick={() => setPending({ kind: "revert", name: s.name })}>
                      {t.snapRevert}
                    </button>
                    <button type="button" className="caution" disabled={busy || stale} aria-label={t.snapDelete + " " + s.name} onClick={() => setPending({ kind: "delete", name: s.name })}>
                      {t.snapDelete}
                    </button>
                  </>
                )}
              </span>
            </li>
          ))}
        </ul>
      )}
      {pending && (
        <Confirm
          title={(pending.kind === "revert" ? t.snapRevert : t.snapDelete) + " · " + pending.name}
          label={pending.kind === "revert" ? t.snapRevert : t.snapDelete}
          name={vm.protected ? vm.name : undefined}
          onYes={() => void confirmed(pending)}
          onNo={() => setPending(null)}
        >
          {vm.protected && <p className="notice">{t.protectedWarn}</p>}
          <p>{pending.kind === "revert" ? (vm.power === "poweredOn" ? t.snapRevertRunning : t.snapRevertBody) : t.snapDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}
