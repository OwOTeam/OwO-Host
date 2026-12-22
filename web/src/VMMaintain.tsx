import { useCallback, useEffect, useId, useMemo, useRef, useState } from "react";
import { Confirm } from "./Confirm";
import type { Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, diskTask, manageError, type DiskTask } from "./manageApi";
import { Outcome, type Report } from "./toast";
import "./manage.css";

type Task = "upgrade" | "installTools" | "defragment" | "shrink";

/** What each task needs and says; permanent ones ask first, with the name for a protected machine. */
const tasks: { id: Task; label: string; hint: string; state: string; confirm?: string; done?: string }[] = [
  { id: "installTools", label: t.maintTools, hint: t.maintToolsHint, state: "poweredOn", done: t.maintToolsDone },
  { id: "defragment", label: t.maintDefrag, hint: t.maintDefragHint, state: "poweredOff" },
  { id: "shrink", label: t.maintShrink, hint: t.maintShrinkHint, state: "poweredOff", confirm: t.maintShrinkBody },
  { id: "upgrade", label: t.maintUpgrade, hint: t.maintUpgradeHint, state: "poweredOff", confirm: t.maintUpgradeBody },
];

const labels: Record<DiskTask["action"], string> = { defragment: t.maintDefrag, shrink: t.maintShrink, growDisk: t.maintGrow };

/** Upkeep with Workstation's own tools: upgrade the hardware, mount VMware Tools, tidy the disks. */
export function VMMaintain({ vm, stale }: { vm: Machine; stale: boolean }) {
  const id = useId();
  const [posting, setPosting] = useState<Task | null>(null);
  const [disk, setDisk] = useState<DiskTask | null>(null);
  const [asking, setAsking] = useState<(typeof tasks)[number] | null>(null);
  const [note, setNote] = useState<Report>({ text: "", failed: false });
  // Only report the outcome of work this page started or saw running, not one from days ago.
  const watched = useRef(false);
  const load = useCallback(async () => {
    const result = await diskTask(vm.id);
    if (!result.ok) return;
    if (result.data.task?.running) watched.current = true;
    setDisk(result.data.task ?? (watched.current ? { action: "defragment", running: false, error: "interrupted" } : null));
  }, [vm.id]);
  useEffect(() => void load(), [load]);
  useEffect(() => {
    if (!disk?.running) return;
    const timer = window.setInterval(() => void load(), 3000);
    return () => clearInterval(timer);
  }, [disk?.running, load]);
  const running = posting ?? (disk?.running ? disk.action : null);
  // Kept between renders: a new object would be reported as a new outcome.
  const report = useMemo<Report>(() => {
    if (note.text || !disk || !watched.current) return note;
    if (disk.running) return { text: fmt(t.maintWorking, { action: labels[disk.action] }), failed: false, busy: true };
    if (disk.error === "interrupted") return { text: manageError(disk.error), failed: true };
    if (disk.error) return { text: labels[disk.action] + " · " + manageError(disk.error), failed: true };
    return { text: fmt(t.maintDone, { action: labels[disk.action] }), failed: false };
  }, [note, disk]);

  async function run(task: (typeof tasks)[number]) {
    setAsking(null);
    setPosting(task.id);
    setNote({ text: fmt(t.maintRunning, { action: task.label }), failed: false, busy: true });
    const result = await call<{ result?: string }>("POST", "/api/v1/vms/" + encodeURIComponent(vm.id) + "/maintenance", {
      action: task.id,
      confirm: task.confirm && vm.protected ? vm.name : "",
    });
    if (result.data.result === "started") {
      watched.current = true;
      await load();
      setPosting(null);
      return setNote({ text: "", failed: false });
    }
    setPosting(null);
    setNote(
      result.ok
        ? { text: task.done ?? fmt(t.maintDone, { action: task.label }), failed: false }
        : { text: task.label + " · " + manageError(result.error), failed: true },
    );
  }

  return (
    <section className="card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.maintTitle}</h2>
        <small>{t.maintHint}</small>
      </div>
      <ul className="maint-list">
        {tasks.map((task) => (
          <li key={task.id}>
            <div>
              <strong>{task.label}</strong>
              <small>{task.hint}</small>
            </div>
            <button
              type="button"
              className={task.confirm ? "caution" : ""}
              disabled={!!running || stale || vm.power !== task.state}
              onClick={() => (task.confirm ? setAsking(task) : void run(task))}
            >
              {running === task.id && <span className="spinner" aria-hidden="true" />}
              {task.label}
            </button>
          </li>
        ))}
      </ul>
      <Outcome report={report} className="result maint-result" />
      {asking && (
        <Confirm
          title={asking.label + " · " + vm.name}
          name={vm.protected ? vm.name : undefined}
          label={asking.label}
          onYes={() => void run(asking)}
          onNo={() => setAsking(null)}
        >
          <p>{asking.confirm}</p>
        </Confirm>
      )}
    </section>
  );
}
