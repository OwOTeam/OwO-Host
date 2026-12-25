import type { ReactNode } from "react";
import { useAdmin } from "./adminApi";
import { HelperMissing } from "./adminUi";
import { severity, tone, useAlerts, type AlertView } from "./Alerts";
import { percent } from "./format";
import { fmt, locale, t } from "./i18n";
import { actionLabel, resultLabel, targetLabel, useOperations, userLabel, type Entry } from "./Operations";
import type { Peer } from "./Peers";
import { usePoll } from "./poll";
import { Line, Quick, State } from "./QuickCards";
import { dayNames, target, type Task } from "./Schedules";
import { Notice } from "./ui";
import { recent, when } from "./wgParts";
import type { View as Tunnels } from "./WireGuard";

/* The cards of the overview that only show the state of another page. Each turns its data into rows,
   which the picker shows too. */

export interface Row {
  key: string;
  name: string;
  state?: { tone: string; text: string };
  note: string;
}
/** What the picker shows of a row. */
export const brief = (row: Row) => ({ name: row.name, note: row.state?.text ?? row.note });

const day = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit" });
const minute = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const at = (time: string) => minute.format(new Date(time));

function Rows({ title, page, more, rows, empty, stale, action }: { title: string; page: string; more: string; rows?: Row[]; empty: ReactNode; stale?: boolean; action?: (row: Row) => ReactNode }) {
  return (
    <Quick title={title} more={<a href={page}>{more}</a>}>
      {rows && stale && <Notice role="status">{t.ovStale}</Notice>}
      {!rows?.length ? (
        <p className="empty">{rows ? empty : stale ? t.apiError : t.collecting}</p>
      ) : (
        // More than three rows may scroll, which the keyboard can only do from inside.
        <ul className="ov-list" aria-label={title} tabIndex={rows.length > 3 ? 0 : undefined}>
          {rows.map((row) => (
            <Line key={row.key} name={row.name} actions={action?.(row)}>
              {row.state && <State {...row.state} />}
              {row.note && <small>{row.note}</small>}
            </Line>
          ))}
        </ul>
      )}
    </Quick>
  );
}

export const alertRows = (view: AlertView): Row[] =>
  view.active.map((a) => ({ key: a.key, name: a.title, state: { tone: tone(a.severity), text: severity[a.severity] }, note: `${t.alertSince} ${at(a.since)}` }));

export function AlertsCard() {
  const { view, failed } = useAlerts();
  const last = view?.history[0];
  return (
    <Rows
      title={t.alerts}
      page="/alerts"
      more={t.ovAllAlerts}
      rows={view ? alertRows(view) : undefined}
      stale={failed}
      empty={
        <>
          {t.alertsNone}
          {last && <small>{fmt(t.ovLastAlert, { title: last.title, time: at(last.at) })}</small>}
        </>
      }
    />
  );
}

export interface Plan {
  tasks: Task[];
  /** Times on the host's clock, with its offset; tasks that are paused have no next one. */
  now: string;
  next: Record<string, string>;
}
/** The day on the host's calendar, whatever the browser's time zone. */
const dayOf = (time: string) => Date.parse(time.slice(0, 10));
function startsAt(plan: Plan, task: Task) {
  const next = dayOf(plan.next[task.id]);
  const days = (next - dayOf(plan.now)) / 86_400_000;
  const date = new Date(next);
  const name = days === 0 ? t.ovToday : days === 1 ? t.ovTomorrow : dayNames[date.getUTCDay()];
  // A week from now has today's name.
  return (days < 7 ? name : `${name} ${day.format(new Date(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()))}`) + " " + task.at;
}
/** The tasks by when they start next; without VMware only those for other machines. */
export const planRows = (plan: Plan, vmware: boolean): Row[] =>
  plan.tasks
    .filter((task) => plan.next[task.id] && (vmware || task.kind === "wol"))
    .sort((a, b) => Date.parse(plan.next[a.id]) - Date.parse(plan.next[b.id]))
    .map((task) => ({ key: task.id, name: task.name, note: `${startsAt(plan, task)} · ${target(task)}` }));

export function PlanCard({ vmware }: { vmware: boolean }) {
  const { data, failed } = usePoll<Plan>("/api/v1/schedules", 15000);
  return <Rows title={t.ovPlan} page="/schedules" more={t.ovAllPlans} rows={data ? planRows(data, vmware) : undefined} stale={failed} empty={t.ovNoPlan} />;
}

export function tunnelRows({ interfaces, clients }: Tunnels): Row[] {
  return [
    ...interfaces.map((i) => {
      const users = i.peers.filter((p) => !p.disabled);
      return {
        key: "server:" + i.name,
        name: i.name,
        state: { tone: i.active ? "on" : "", text: i.active ? t.wgActive : t.wgStopped },
        note: i.active ? fmt(t.ovUsersOnline, { n: users.filter((p) => recent(p.lastHandshake)).length, total: users.length }) : "",
      };
    }),
    ...(clients ?? []).map((c) => {
      const connected = c.active && recent(c.status?.lastHandshake);
      return {
        key: "client:" + c.name,
        name: c.name,
        state: { tone: connected ? "on" : c.active ? "hold" : "", text: connected ? t.wgcConnected : c.active ? t.wgcWaiting : t.wgcDisconnected },
        note: c.status?.lastHandshake ? `${t.wgcHandshake} ${when.format(new Date(c.status.lastHandshake))}` : "",
      };
    }),
  ];
}

export function TunnelsCard() {
  const { data, state } = useAdmin<Tunnels>("/wireguard", 10000);
  if (state === "off" || state === "error")
    return (
      <Quick title={t.wireguard} more={<a href="/wireguard">{t.ovAllTunnels}</a>}>
        <HelperMissing code={state === "off" ? "agentOff" : "apiError"} />
      </Quick>
    );
  return <Rows title={t.wireguard} page="/wireguard" more={t.ovAllTunnels} rows={data ? tunnelRows(data) : undefined} empty={t.ovNoTunnels} />;
}

export const peerRows = (peers: Peer[]): Row[] =>
  peers.map((p) => {
    const s = p.status;
    const row = { key: p.id, name: p.name };
    if (!p.online) return { ...row, state: { tone: "hold", text: p.newFingerprint ? t.prChanged : t.prOffline }, note: p.lastSeen ? fmt(t.prLastSeen, { time: at(p.lastSeen) }) : "" };
    const alerts = s?.alerts.length ?? 0;
    return {
      ...row,
      state: alerts ? { tone: "hold", text: `${t.prOnline} · ${fmt(t.ovPeerAlerts, { n: alerts })}` } : { tone: "on", text: t.prOnline },
      note: s ? fmt(t.ovPeerLoad, { cpu: percent(s.cpu), memory: percent(s.memory), disk: percent(s.disk) }) : t.prWaiting,
    };
  });

export function PeersCard() {
  const { data, failed } = usePoll<{ peers: Peer[] }>("/api/v1/peers", 10000);
  return (
    <Rows
      title={t.peers}
      page="/peers"
      more={t.ovAllPeers}
      rows={data ? peerRows(data.peers) : undefined}
      stale={failed}
      empty={t.prNone}
      action={({ key, name }) => {
        const peer = data?.peers.find((p) => p.id === key);
        return (
          peer?.online && (
            <a className="button" href={peer.url} target="_blank" rel="noreferrer" aria-label={fmt(t.ovOpenPeer, { name })}>
              {t.prOpen}
            </a>
          )
        );
      }}
    />
  );
}

/** The latest entries; only what went wrong is marked. */
export const operationRows = (entries: Entry[]): Row[] =>
  entries.slice(0, 8).map((e, i) => ({
    key: e.at + i,
    name: [...new Set([actionLabel(e), targetLabel(e)])].filter(Boolean).join(" · "), // a sign-in is both
    state: e.result === "ok" ? undefined : { tone: "hold", text: resultLabel(e) },
    note: `${at(e.at)} · ${userLabel(e)}`,
  }));

export function OperationsCard() {
  const { entries, failed } = useOperations();
  return <Rows title={t.ovOperations} page="/operations" more={t.ovAllOperations} rows={entries ? operationRows(entries) : undefined} stale={failed} empty={t.opEmpty} />;
}
