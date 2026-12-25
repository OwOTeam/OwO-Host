import { useId, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import { change, json, useElevation } from "./Elevate";
import { fmt, t, locale } from "./i18n";
import { missing, useNeeds } from "./needs";
import { usePoll } from "./poll";
import { useCan } from "./session";
import { notify } from "./toast";
import { Clip, Notice, PageHeader } from "./ui";
import "./schedules.css";

export interface Task {
  id: string;
  name: string;
  kind: "vm" | "wol";
  vmId?: string;
  vmName?: string;
  action?: string;
  mac?: string;
  at: string;
  days: number[];
  enabled: boolean;
  lastRun?: string;
  lastResult?: string;
}
interface VM {
  id: string;
  name: string;
  protected: boolean;
}

export const dayNames = [t.scSun, t.scMon, t.scTue, t.scWed, t.scThu, t.scFri, t.scSat];
const actionNames: Record<string, string> = { on: t.scOn, shutdown: t.scShutdown, suspend: t.scSuspend, restart: t.scRestart };
const results: Record<string, string> = {
  ok: t.scOk,
  wakeFailed: t.scErrWake,
  notFound: t.scErrGone,
  busy: t.scErrBusy,
  stateConflict: t.scErrState,
  unsupported: t.scErrUnsupported,
  noTools: t.powerNoTools,
};
const errors = { invalid: t.scErrInvalid, notFound: t.scErrGone, confirmRequired: t.scErrConfirm, saveFailed: t.scErrSave, wakeFailed: t.scErrWake };
const blank = { name: "", kind: "vm" as const, vmId: "", action: "on", mac: "", at: "08:00", days: [1, 2, 3, 4, 5], enabled: true };

export const target = (task: Task) => (task.kind === "wol" ? fmt(t.scWakeTarget, { mac: task.mac ?? "" }) : `${actionNames[task.action ?? ""] ?? task.action} · ${task.vmName}`);
const when = (task: Task) => (task.days.length === 7 ? t.scEveryDay : task.days.map((d) => dayNames[d]).join(" ")) + " " + task.at;

/** Scheduled power tasks for virtual machines, and Wake-on-LAN for other machines. */
export function Schedules() {
  const id = useId();
  const tasks = usePoll<{ tasks: Task[] }>("/api/v1/schedules", 15000);
  const inventory = usePoll<{ vms: VM[] }>("/api/v1/inventory", 30000);
  const vms = inventory.data?.vms ?? [];
  const { send, dialog } = useElevation();
  const [draft, setDraft] = useState<Omit<Task, "id"> & { id?: string }>(blank);
  const [confirm, setConfirm] = useState("");
  const [deleting, setDeleting] = useState<Task | null>(null);
  const [wakeMac, setWakeMac] = useState("");
  const mayManage = useCan("vms", "manage");
  // Without Workstation only other machines can be woken; tasks for VMs can be paused and deleted.
  const vmware = !missing(useNeeds(), "vmware");
  const kind = vmware ? draft.kind : "wol";
  const vm = vms.find((v) => v.id === draft.vmId);
  const needsConfirm = kind === "vm" && !!vm?.protected && draft.action !== "on";

  async function run(url: string, method: string, body: unknown, done: string) {
    const result = await change(send, url, json(method, body), errors, done);
    if (result.message.text) notify(result.message.text, result.message.failed);
    await tasks.reload();
    return result.ok;
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    const ok = await run(draft.id ? "/api/v1/schedules/" + draft.id : "/api/v1/schedules", draft.id ? "PUT" : "POST", { ...draft, kind, confirm }, t.scSaved);
    if (ok) {
      setDraft(blank);
      setConfirm("");
    }
  }
  // blank fills in what the other kind of task does not have, so the kind can be changed.
  function edit(task: Task) {
    setDraft({ ...blank, ...task });
    setConfirm("");
  }
  const toggleDay = (d: number) => setDraft({ ...draft, days: draft.days.includes(d) ? draft.days.filter((x) => x !== d) : [...draft.days, d] });

  return (
    <main id="schedules" tabIndex={-1}>
      <PageHeader title={t.schedules} />
      <Notice>{vmware ? t.scIntro : t.scIntroHost}</Notice>
      {!tasks.data && <Notice role="status">{tasks.failed ? t.apiError : t.scLoading}</Notice>}
      {tasks.data && (
        <section className="card row-cards" aria-labelledby={id + "list"}>
          <div className="listHead">
            <h2 id={id + "list"}>{t.scList}</h2>
            {!vmware && tasks.data.tasks.some((task) => task.kind === "vm") && <small>{t.scNoVMware}</small>}
          </div>
          {tasks.data.tasks.length === 0 ? (
            <p className="card-body">{t.scNone}</p>
          ) : (
            <table className="ops sc-table">
              <thead>
                <tr>
                  <th>{t.scName}</th>
                  <th>{t.scWhat}</th>
                  <th>{t.scWhen}</th>
                  <th>{t.scLast}</th>
                  {mayManage && (
                    <th>
                      <span className="sr-only">{t.scActions}</span>
                    </th>
                  )}
                </tr>
              </thead>
              <tbody>
                {tasks.data.tasks.map((task) => (
                  <tr key={task.id} className={task.enabled ? undefined : "sc-off"}>
                    <td>
                      <Clip text={task.enabled ? task.name : fmt(t.scPaused, { name: task.name })} />
                    </td>
                    <td>
                      <Clip text={target(task)} />
                    </td>
                    <td>
                      <Clip text={when(task)} />
                    </td>
                    <td>
                      <Clip text={task.lastRun ? `${new Date(task.lastRun).toLocaleString(locale)} · ${results[task.lastResult ?? ""] ?? task.lastResult}` : t.scNever} />
                    </td>
                    {mayManage && (
                      <td className="row-actions sc-buttons">
                        {(vmware || task.kind === "wol" || task.enabled) && (
                          <button onClick={() => run("/api/v1/schedules/" + task.id, "PUT", { ...task, enabled: !task.enabled, confirm: task.vmName }, t.scSaved)}>
                            {task.enabled ? t.scPause : t.scResume}
                          </button>
                        )}
                        {(vmware || task.kind === "wol") && <button onClick={() => edit(task)}>{t.scEdit}</button>}
                        <button onClick={() => setDeleting(task)}>{t.scDelete}</button>
                      </td>
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}
      {mayManage && (
        <>
          <section className="card" aria-labelledby={id + "form"}>
            <div className="listHead">
              <h2 id={id + "form"}>{draft.id ? t.scEditTitle : t.scAddTitle}</h2>
            </div>
            <form className="card-body form-grid" onSubmit={save} aria-labelledby={id + "form"}>
              <div className="field">
                <label htmlFor={id + "name"}>{t.scName}</label>
                <input id={id + "name"} required maxLength={64} value={draft.name} onChange={(e) => setDraft({ ...draft, name: e.target.value })} />
              </div>
              {vmware && (
                <div className="field">
                  <label htmlFor={id + "kind"}>{t.scKind}</label>
                  <select id={id + "kind"} value={kind} onChange={(e) => setDraft({ ...draft, kind: e.target.value as Task["kind"] })}>
                    <option value="vm">{t.scKindVM}</option>
                    <option value="wol">{t.scKindWol}</option>
                  </select>
                </div>
              )}
              {kind === "vm" ? (
                <>
                  <div className="field">
                    <label htmlFor={id + "vm"}>{t.scVM}</label>
                    <select id={id + "vm"} required value={draft.vmId} onChange={(e) => setDraft({ ...draft, vmId: e.target.value })}>
                      <option value="">{t.scPickVM}</option>
                      {vms.map((v) => (
                        <option key={v.id} value={v.id}>
                          {v.name}
                        </option>
                      ))}
                    </select>
                  </div>
                  <div className="field">
                    <label htmlFor={id + "action"}>{t.scAction}</label>
                    <select id={id + "action"} value={draft.action} onChange={(e) => setDraft({ ...draft, action: e.target.value })}>
                      {Object.entries(actionNames).map(([value, label]) => (
                        <option key={value} value={value}>
                          {label}
                        </option>
                      ))}
                    </select>
                  </div>
                </>
              ) : (
                <div className="field">
                  <label htmlFor={id + "mac"}>{t.scMac}</label>
                  <input id={id + "mac"} required spellCheck={false} placeholder="aa:bb:cc:dd:ee:ff" value={draft.mac} onChange={(e) => setDraft({ ...draft, mac: e.target.value })} />
                </div>
              )}
              <div className="field">
                <label htmlFor={id + "at"}>{t.scAt}</label>
                <input id={id + "at"} type="time" required value={draft.at} onChange={(e) => setDraft({ ...draft, at: e.target.value })} />
              </div>
              <fieldset className="wide sc-days">
                <legend>{t.scDays}</legend>
                {[1, 2, 3, 4, 5, 6, 0].map((d) => (
                  <label key={d} className="check">
                    <input type="checkbox" checked={draft.days.includes(d)} onChange={() => toggleDay(d)} />
                    {dayNames[d]}
                  </label>
                ))}
              </fieldset>
              {needsConfirm && (
                <div className="field wide">
                  <label htmlFor={id + "confirm"}>{fmt(t.scConfirm, { name: vm?.name ?? "" })}</label>
                  <input id={id + "confirm"} required autoComplete="off" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
                </div>
              )}
              <div className="buttons wide">
                {draft.id && (
                  <button type="button" onClick={() => setDraft(blank)}>
                    {t.cancel}
                  </button>
                )}
                <button type="submit" className="primary" disabled={draft.days.length === 0 || (needsConfirm && confirm !== vm?.name)}>
                  {draft.id ? t.scSaveEdit : t.scAdd}
                </button>
              </div>
            </form>
          </section>
          <section className="card" aria-labelledby={id + "wake"}>
            <div className="listHead">
              <h2 id={id + "wake"}>{t.scWakeTitle}</h2>
            </div>
            <form
              className="card-body sc-wake"
              onSubmit={async (e) => {
                e.preventDefault();
                await run("/api/v1/schedules/wake", "POST", { mac: wakeMac }, t.scWoken);
              }}
            >
              <label htmlFor={id + "wakemac"}>{t.scMac}</label>
              <input id={id + "wakemac"} required spellCheck={false} placeholder="aa:bb:cc:dd:ee:ff" value={wakeMac} onChange={(e) => setWakeMac(e.target.value)} />
              <button type="submit">{t.scWakeNow}</button>
              <small>{t.scWakeHint}</small>
            </form>
          </section>
        </>
      )}
      {deleting && (
        <Confirm
          title={fmt(t.scDeleteTitle, { name: deleting.name })}
          label={t.scDelete}
          onYes={() => {
            const task = deleting;
            setDeleting(null);
            void run("/api/v1/schedules/" + task.id, "DELETE", {}, t.scDeleted);
          }}
          onNo={() => setDeleting(null)}
        >
          <p>{t.scDeleteBody}</p>
        </Confirm>
      )}
      {dialog}
    </main>
  );
}
