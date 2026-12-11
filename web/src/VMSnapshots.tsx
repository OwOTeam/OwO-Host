import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import type { Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, manageError } from "./manageApi";
import "./manage.css";

interface Entry {
  name: string;
  depth: number;
}
type Pending = { kind: "revert" | "delete"; name: string };

/** Snapshots of one VM, taken and restored with vmrun on the host. */
export function VMSnapshots({ vm, stale }: { vm: Machine; stale: boolean }) {
  const route = "/api/v1/vms/" + encodeURIComponent(vm.id) + "/snapshots";
  const [list, setList] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  const [name, setName] = useState("");
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState({ text: "", failed: false });
  const [pending, setPending] = useState<Pending | null>(null);
  const load = useCallback(async () => {
    const result = await call<{ snapshots: Entry[] }>("GET", route);
    setError(result.error);
    if (result.ok) setList(result.data.snapshots);
  }, [route]);
  useEffect(() => void load(), [load]);

  const steady = vm.power === "poweredOn" || vm.power === "poweredOff";
  async function run(action: string, url: string, body: object, done: string) {
    setBusy(action);
    setMessage({ text: action === "snapshot" && vm.power === "poweredOn" ? t.snapRunningWait : t.snapWorking, failed: false });
    const result = await call("POST", url, body);
    setBusy("");
    setMessage(result.ok ? { text: done, failed: false } : { text: manageError(result.error), failed: true });
    await load();
    return result.ok;
  }
  async function create(event: FormEvent) {
    event.preventDefault();
    if (await run("snapshot", route, { name: name.trim() }, fmt(t.snapTaken, { name: name.trim() }))) setName("");
  }
  async function confirmed(p: Pending) {
    setPending(null);
    const confirm = vm.protected ? vm.name : "";
    if (p.kind === "revert") await run("revert", route + "/revert", { name: p.name, confirm }, fmt(t.snapReverted, { name: p.name }));
    else await run("delete", route + "/delete", { name: p.name, confirm }, fmt(t.snapDeleted, { name: p.name }));
  }
  const nameBad = name.trim() === "" || name.trim().length > 60 || name.trim().startsWith("-");

  return (
    <section className="card vm-snapshots" aria-labelledby={"snap-" + vm.id}>
      <div className="listHead">
        <h2 id={"snap-" + vm.id}>{t.snapshots}</h2>
      </div>
      <form className="form-body snap-form" onSubmit={(e) => void create(e)}>
        <div className="field inline grow">
          <label htmlFor="snap-name">{t.snapName}</label>
          <input id="snap-name" value={name} maxLength={60} autoComplete="off" onChange={(e) => setName(e.target.value)} />
        </div>
        <button type="submit" className="primary" disabled={!!busy || stale || !steady || nameBad}>
          {t.snapCreate}
        </button>
        {!steady && <small>{t.snapNeedSteady}</small>}
      </form>
      <div role="status" className={"pad " + (message.failed ? "result warn" : "result")}>
        {message.text}
      </div>
      {error && !list ? (
        <p className="notice pad" role="status">
          {manageError(error)}
        </p>
      ) : !list ? (
        <p className="empty">{t.collecting}</p>
      ) : list.length === 0 ? (
        <p className="empty">{t.snapEmpty}</p>
      ) : (
        <ul className="snap-tree">
          {list.map((s) => (
            <li key={s.name} style={{ "--depth": s.depth } as React.CSSProperties}>
              <span className="snap-name">{s.name}</span>
              <span className="buttons">
                <button type="button" disabled={!!busy || stale || !steady} aria-label={t.snapRevert + " " + s.name} onClick={() => setPending({ kind: "revert", name: s.name })}>
                  {t.snapRevert}
                </button>
                <button type="button" className="caution" disabled={!!busy || stale} aria-label={t.snapDelete + " " + s.name} onClick={() => setPending({ kind: "delete", name: s.name })}>
                  {t.snapDelete}
                </button>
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
