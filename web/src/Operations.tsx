import { useEffect, useState } from "react";
import { t, locale } from "./i18n";
import { actionLabels, ownResults, resultLabels } from "./operationLabels";
import { Dot, Notice, PageHeader } from "./ui";

export interface Entry {
  at: string;
  client: string;
  user?: string;
  kind: string;
  vmId?: string;
  vm?: string;
  action?: string;
  detail?: string;
  result: string;
}
// Settings entries that name what was set; the detail of the others is not worth showing.
const settingsDetail = ["listen", "places", "title", "save", "test"];
/** What a journal entry's action reads as. */
export function actionLabel(e: Entry) {
  const label = actionLabels[e.kind]?.[e.action ?? ""] ?? e.action ?? "";
  return e.detail && (e.kind !== "settings" || settingsDetail.includes(e.action ?? "")) ? label + " · " + e.detail : label;
}
export const resultLabel = (e: Entry) => ownResults[e.kind]?.[e.result] ?? resultLabels[e.result] ?? t.opFailed + " · " + e.result;

/** Settings entries name their target by code; older journals hold the words themselves. */
const settingsTargets: Record<string, string> = { "": t.opUpdateTarget, notices: t.opNotices, email: t.opMailTarget, access: t.accessTitle, thresholds: t.thTitle };
export function targetLabel(e: Entry) {
  const name = e.vm ?? "";
  switch (e.kind) {
    case "login":
      return t.opLogin;
    case "update":
      return t.opUpdateTarget + " " + name;
    case "keys":
      return t.opKeys;
    case "network":
      return t.opNetwork + " " + name;
    case "admin":
      return t.opAdmin;
    case "forward":
      return t.opForward + " " + name;
    case "ddns":
      return name || t.ddns;
    case "schedule":
      return t.schedules;
    case "buzzer":
      return t.opBuzzer;
    case "rgb":
      return name || t.lighting;
    case "peer":
      return name || t.peers;
    case "settings":
      return settingsTargets[name] ?? name;
    default:
      return name;
  }
}
/** Who did it: an account, the schedule, a paired panel, or nobody for the panel's own work. */
export function userLabel(e: Entry) {
  if (e.user === "schedule" && !e.client) return t.opScheduler;
  if (e.user === "peer" && e.kind === "peer") return t.opPeerPanel;
  return e.user || "—";
}

const when = new Intl.DateTimeFormat(locale, {
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});

/** Recent journal entries, newest first. vm limits them to one machine. */
export function useOperations(vm?: string) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let timer: number;
    const controller = new AbortController();
    async function poll() {
      try {
        const query = vm ? "?vm=" + encodeURIComponent(vm) : "";
        const response = await fetch("/api/v1/operations" + query, {
          signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]),
        });
        const data = await response.json();
        if (!response.ok || data.schemaVersion !== 1) throw Error();
        if (active) {
          setEntries(data.entries);
          setFailed(false);
        }
      } catch {
        if (active) setFailed(true);
      }
      if (active) timer = window.setTimeout(poll, 5000);
    }
    void poll();
    return () => {
      active = false;
      controller.abort();
      clearTimeout(timer);
    };
  }, [vm]);
  return { entries, failed };
}

export function OperationTable({
  entries,
  failed,
  showTarget = true,
}: {
  entries: Entry[] | null;
  failed: boolean;
  showTarget?: boolean;
}) {
  if (failed && !entries) return <Notice role="status">{t.opLoadFailed}</Notice>;
  if (!entries) return <p className="empty">{t.collecting}</p>;
  if (!entries.length) return <p className="empty">{t.opEmpty}</p>;
  return (
    <table className="ops">
      <thead>
        <tr>
          <th scope="col">{t.opTime}</th>
          {showTarget && <th scope="col">{t.opTarget}</th>}
          <th scope="col">{t.opAction}</th>
          <th scope="col">{t.opResult}</th>
          <th scope="col">{t.opUser}</th>
          <th scope="col">{t.opClient}</th>
        </tr>
      </thead>
      <tbody>
        {entries.map((e, i) => (
          <tr key={e.at + i}>
            <td data-label={t.opTime}>
              <time dateTime={e.at}>{when.format(new Date(e.at))}</time>
            </td>
            {showTarget && <td data-label={t.opTarget}>{targetLabel(e)}</td>}
            <td data-label={t.opAction}>
              {actionLabel(e)}
            </td>
            <td data-label={t.opResult}>
              <span className={"pill " + (e.result === "ok" ? "on" : "hold")}>
                <Dot />
                {resultLabel(e)}
              </span>
            </td>
            <td data-label={t.opUser}>{userLabel(e)}</td>
            <td data-label={t.opClient}>{e.client || (e.kind === "device" ? t.opHost : t.opPanel)}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function Operations() {
  const { entries, failed } = useOperations();
  return (
    <main id="operations" tabIndex={-1}>
      <PageHeader title={t.operations}>
        <small>{t.opHint}</small>
      </PageHeader>
      <section className="card" aria-labelledby="ops-title">
        <div className="listHead">
          <h2 id="ops-title">{t.operations}</h2>
        </div>
        <OperationTable entries={entries} failed={failed} />
      </section>
    </main>
  );
}
