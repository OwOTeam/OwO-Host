import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent } from "react";
import type { Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, manageError } from "./manageApi";
import { notify, Outcome, type Report } from "./toast";
import { PlaceSelect, usePlaces } from "./places";
import "./manage.css";

interface Task {
  name: string;
  running: boolean;
  error: string;
}

/** Copies a stopped VM into the VM folder; the copy runs on the server and this card follows it. */
export function VMClone({ vm, stale, canCreate, bare = false }: { vm: Machine; stale: boolean; canCreate: boolean; bare?: boolean /* inside a dialog that has the title */ }) {
  const route = "/api/v1/vms/" + encodeURIComponent(vm.id);
  const [name, setName] = useState(vm.name + "-copy");
  const [linked, setLinked] = useState(false);
  const [snapshot, setSnapshot] = useState("");
  const [location, setLocation] = useState("");
  const { places } = usePlaces();
  // A copy stays on the source's disk unless another is chosen.
  const own = places?.filter((p) => vm.path.toLowerCase().startsWith(p.volume.toLowerCase())).sort((a, b) => b.volume.length - a.volume.length)[0];
  const chosen = location || (own?.writable ? own.volume : "");
  const [snapshots, setSnapshots] = useState<string[]>([]);
  const [task, setTask] = useState<Task | null>(null);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const id = useId();

  const poll = useCallback(async () => {
    const result = await call<{ task: Task | null }>("GET", route + "/clone");
    if (result.ok) setTask(result.data.task);
    return result.data.task;
  }, [route]);
  useEffect(() => {
    void poll();
    void call<{ snapshots: { name: string }[] | null }>("GET", route + "/snapshots").then((r) =>
      setSnapshots(r.ok ? (r.data.snapshots ?? []).map((s) => s.name) : []),
    );
  }, [poll, route]);
  useEffect(() => {
    if (!task?.running) return;
    const timer = window.setInterval(() => void poll(), 2000);
    return () => clearInterval(timer);
  }, [task?.running, poll]);

  const running = !!task?.running;
  const reason = !canCreate ? t.cloneNoDir : vm.power !== "poweredOff" ? t.cloneNeedsOff : stale ? t.stalePower : "";
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (linked && !snapshot) return setMessage({ text: t.cloneNeedsSnapshot, failed: true });
    setMessage({ text: "", failed: false });
    const result = await call("POST", route + "/clone", { name: name.trim(), linked, snapshot, location: chosen });
    if (!result.ok) return setMessage({ text: manageError(result.error), failed: true });
    await poll();
  }

  // A copy that ended while this was open is news; one from before only stays readable.
  const watched = useRef(false);
  useEffect(() => {
    if (!task) return;
    if (watched.current && !task.running) notify(task.error ? task.name + " · " + manageError(task.error) : fmt(t.cloneDone, { name: task.name }), !!task.error);
    watched.current = task.running;
  }, [task]);
  const progress = running ? fmt(t.cloneRunning, { name: task!.name }) : "";
  const report = useMemo(() => (progress ? { text: progress, failed: false, busy: true } : message), [progress, message]);
  const past = !task || running || message.text ? "" : task.error ? task.name + " · " + manageError(task.error) : fmt(t.cloneDone, { name: task.name });
  return (
    <section className={bare ? "vm-clone-bare" : "card"} aria-labelledby={bare ? undefined : id}>
      {!bare && (
        <div className="listHead">
          <h2 id={id}>{t.cloneTitle}</h2>
        </div>
      )}
      <form className="form-grid card-body" onSubmit={submit}>
        <p className="form-intro">{t.cloneHint}</p>
        <fieldset className="clone-fields" disabled={!!reason || running}>
          <div className="field">
            <label htmlFor={id + "-name"}>{t.cloneName}</label>
            <input id={id + "-name"} required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor={id + "-from"}>{t.cloneFrom}</label>
            <select id={id + "-from"} value={snapshot} onChange={(e) => setSnapshot(e.target.value)}>
              <option value="">{t.cloneCurrent}</option>
              {snapshots.map((s) => (
                <option key={s} value={s}>
                  {s}
                </option>
              ))}
            </select>
          </div>
          {places && <PlaceSelect places={places} value={chosen} onChange={setLocation} />}
          <fieldset className="choices clone-kind">
            <legend>{t.cloneKind}</legend>
            <label className="choice">
              <input type="radio" name={id + "-kind"} checked={!linked} onChange={() => setLinked(false)} />
              <span>{t.cloneFull}</span>
            </label>
            <label className="choice">
              <input type="radio" name={id + "-kind"} checked={linked} onChange={() => setLinked(true)} />
              <span>{t.cloneLinked}</span>
            </label>
          </fieldset>
          <div className="buttons">
            <button className="primary">
              {running && <span className="spinner" aria-hidden="true" />}
              {t.cloneStart}
            </button>
          </div>
        </fieldset>
        {reason && <small className="wide">{reason}</small>}
        <Outcome report={report} className="result wide" />
        {past && <p className={task?.error ? "result warn wide" : "result wide"}>{past}</p>}
      </form>
    </section>
  );
}
