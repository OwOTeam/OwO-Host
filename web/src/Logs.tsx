import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useAdmin } from "./adminApi";
import { Bar } from "./charts";
import { AdminState } from "./adminUi";
import { fmt, t } from "./i18n";
import { Clip, Notice, PageHeader } from "./ui";
import "./logs.css";

type Kind = "ssh" | "sudo" | "sessions" | "system" | "kernel" | "packages" | "boots";
const kinds: { id: Kind; label: string; ranged: boolean }[] = [
  { id: "ssh", label: t.lgSSH, ranged: true },
  { id: "sudo", label: t.lgSudo, ranged: true },
  { id: "sessions", label: t.lgSessions, ranged: true },
  { id: "system", label: t.lgSystem, ranged: true },
  { id: "kernel", label: t.lgKernel, ranged: true },
  { id: "packages", label: t.lgPackages, ranged: false },
  { id: "boots", label: t.lgBoots, ranged: false },
];
const ranges = [
  ["1h", t.lgRange1h],
  ["24h", t.lgRange24h],
  ["7d", t.lgRange7d],
  ["30d", t.lgRange30d],
] as const;
const priorities = [t.lgP0, t.lgP1, t.lgP2, t.lgP3, t.lgP4, t.lgP5, t.lgP6, t.lgP7];
const sshKinds: Record<string, string> = {
  accepted: t.lgAccepted,
  failed: t.lgFailed,
  invalidUser: t.lgInvalidUser,
  closed: t.lgClosed,
  disconnected: t.lgDisconnected,
};
const time = (s: string) => new Date(s).toLocaleString();

interface SSHEvent {
  at: string;
  kind: string;
  user: string;
  ip: string;
  method?: string;
}
interface SSHReport {
  events: SSHEvent[];
  accepted: number;
  failed: number;
  topIps: { ip: string; failed: number; accepted: number; last: string }[];
}
interface Entry {
  at: string;
  priority: number;
  source: string;
  message: string;
}

interface SudoEvent {
  at: string;
  user: string;
  as?: string;
  command?: string;
  denied: boolean;
  reason?: string;
  retryOk?: boolean;
}
function sudoResult(e: SudoEvent) {
  if (!e.denied) return t.lgAllowed;
  if (e.retryOk) return t.lgRetryOk;
  if (e.reason === "wrong password") return t.lgWrongPassword;
  const tries = e.reason?.match(/^(\d+) incorrect password attempts?$/);
  if (tries) return fmt(t.lgGaveUp, { n: tries[1] });
  if (e.reason?.includes("NOT in sudoers")) return t.lgNotSudoer;
  return fmt(t.lgDenied, { reason: e.reason ?? "" });
}

interface Span {
  id: string;
  user: string;
  start: string | null;
  end: string | null;
}
interface SessionData {
  spans: Span[];
  from: string;
  to: string;
}
interface Boot {
  index: number;
  first: string;
  last: string;
}

/** Each start of the host and how long it ran: the current one up to now, the others up to
 * their last log line (a hard power-off leaves no shutdown line). The bar compares the runs. */
function Boots({ boots }: { boots: Boot[] }) {
  const now = Date.now();
  const runs = boots.map((b) => ({ ...b, ms: Math.max(0, (b.index === 0 ? now : Date.parse(b.last)) - Date.parse(b.first)) }));
  const longest = Math.max(1, ...runs.map((r) => r.ms));
  return (
    <Table
      head={[t.lgBootStart, t.lgBootEnd, t.lgDuration, t.lgBootNote]}
      rows={runs.map((b) => [
        <Clip text={time(b.first)} />,
        <Clip text={b.index === 0 ? t.lgRunning : time(b.last)} />,
        <span className="lg-run">
          <span>{duration(b.ms)}</span>
          <Bar percent={(100 * b.ms) / longest} />
        </span>,
        b.index === 0 ? t.lgCurrentBoot : "",
      ])}
      empty={t.lgNone}
    />
  );
}

function duration(ms: number) {
  const m = Math.round(ms / 60000);
  if (m < 60) return fmt(t.lgMinutes, { m });
  const h = Math.floor(m / 60);
  return h < 48 ? fmt(t.lgHours, { h, m: m % 60 }) : fmt(t.lgDays, { d: Math.floor(h / 24), h: h % 24 });
}

/** Sessions as bars along the chosen period, like a departures board: who, which session, from
 * when to when and for how long, and where it sits in time. */
function Timeline({ data }: { data: SessionData }) {
  const [all, setAll] = useState(false);
  const from = Date.parse(data.from);
  const to = Date.parse(data.to);
  const span = Math.max(1, to - from);
  const at = (ms: number) => (100 * (Math.min(to, Math.max(from, ms)) - from)) / span;
  const shown = all ? data.spans : data.spans.slice(0, 100);
  const ticks = [0, 0.25, 0.5, 0.75, 1].map((f) => from + f * span);
  if (!data.spans.length) return <p className="card-body">{t.lgNone}</p>;
  return (
    <div className="lg-timeline">
      <div className="lg-tl-row lg-tl-head" aria-hidden="true">
        <span>{t.lgUser}</span>
        <span>{t.lgSession}</span>
        <span>{t.lgStart}</span>
        <span>{t.lgEnd}</span>
        <span>{t.lgDuration}</span>
        <span className="lg-tl-axis">
          {ticks.map((tick, i) => (
            <small key={i} style={{ left: i * 25 + "%" }}>
              {new Date(tick).toLocaleString([], span > 2 * 86400000 ? { month: "numeric", day: "numeric" } : { hour: "2-digit", minute: "2-digit" })}
            </small>
          ))}
        </span>
      </div>
      <ul>
        {shown.map((s, i) => {
          const start = s.start ? Date.parse(s.start) : from;
          const end = s.end ? Date.parse(s.end) : to;
          const left = at(start);
          const width = Math.max(0.4, at(end) - left);
          const label = fmt(t.lgSpanLabel, {
            user: s.user || "—",
            id: s.id,
            start: s.start ? time(s.start) : t.lgBefore,
            end: s.end ? time(s.end) : t.lgStillOpen,
          });
          return (
            <li key={s.id + "-" + i} className="lg-tl-row" aria-label={label}>
              <Clip text={s.user || "—"} />
              <span>{s.id}</span>
              <Clip text={s.start ? time(s.start) : t.lgBefore} />
              <Clip text={s.end ? time(s.end) : t.lgStillOpen} />
              <span>{s.start ? duration(end - start) : "—"}</span>
              <span className="lg-tl-track">
                <span className={"lg-tl-bar" + (s.end ? "" : " open") + (s.start ? "" : " cut")} style={{ left: left + "%", width: width + "%" }} />
              </span>
            </li>
          );
        })}
      </ul>
      {data.spans.length > shown.length && (
        <button className="lg-tl-more" onClick={() => setAll(true)}>
          {fmt(t.lgShowAll, { n: data.spans.length })}
        </button>
      )}
    </div>
  );
}

/** A table whose cells are one line each; the full text shows on hover. */
function Table({ head, rows, empty }: { head: string[]; rows: ReactNode[][]; empty: string }) {
  if (!rows.length) return <p className="card-body">{empty}</p>;
  return (
    <table className="ops lg-table">
      <thead>
        <tr>
          {head.map((h) => (
            <th key={h} scope="col">
              {h}
            </th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((cells, i) => (
          <tr key={i}>
            {cells.map((c, j) => (
              <td key={j} data-label={head[j]}>
                {c}
              </td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function SSH({ data }: { data: SSHReport }) {
  return (
    <>
      <div className="lg-summary" role="status">
        <span>{fmt(t.lgSSHAccepted, { n: data.accepted })}</span>
        <span className={data.failed ? "lg-bad" : undefined}>{fmt(t.lgSSHFailed, { n: data.failed })}</span>
      </div>
      {data.topIps.length > 0 && (
        <>
          <h3 className="lg-sub">{t.lgTopIPs}</h3>
          <Table
            head={[t.lgSourceIP, t.lgFailedCount, t.lgAcceptedCount, t.lgLastSeen]}
            rows={data.topIps.map((ip) => [<Clip text={ip.ip} />, ip.failed, ip.accepted, <Clip text={time(ip.last)} />])}
            empty=""
          />
        </>
      )}
      <h3 className="lg-sub">{t.lgEvents}</h3>
      <Table
        head={[t.lgTime, t.lgResult, t.lgUser, t.lgSourceIP, t.lgMethod]}
        rows={data.events.map((e) => [
          <Clip text={time(e.at)} />,
          <span className={e.kind === "accepted" ? undefined : e.kind === "failed" || e.kind === "invalidUser" ? "lg-bad" : "lg-muted"}>{sshKinds[e.kind] ?? e.kind}</span>,
          <Clip text={e.user || "—"} />,
          <Clip text={e.ip} />,
          <Clip text={e.method ?? ""} />,
        ])}
        empty={t.lgNone}
      />
    </>
  );
}

function Entries({ entries }: { entries: Entry[] }) {
  return (
    <Table
      head={[t.lgTime, t.lgPriority, t.lgSource, t.lgMessage]}
      rows={entries.map((e) => [
        <Clip text={time(e.at)} />,
        <span className={e.priority <= 3 ? "lg-bad" : e.priority === 4 ? "lg-warn" : "lg-muted"}>{priorities[e.priority] ?? e.priority}</span>,
        <Clip text={e.source} />,
        <Clip text={e.message} />,
      ])}
      empty={t.lgNone}
    />
  );
}

/** One kind of log, read through the privileged helper. */
function Panel({ kind, query }: { kind: Kind; query: string }) {
  const load = useAdmin<Record<string, unknown>>(`/logs/${kind}?${query}`);
  return (
    <AdminState load={load}>
      {(data) => {
        switch (kind) {
          case "ssh":
            return <SSH data={data as unknown as SSHReport} />;
          case "sudo":
            return (
              <Table
                head={[t.lgTime, t.lgUser, t.lgResult, t.lgAs, t.lgCommand]}
                rows={(data.events as SudoEvent[]).map((e) => [
                  <Clip text={time(e.at)} />,
                  <Clip text={e.user} />,
                  <span className={e.denied && !e.retryOk ? "lg-bad" : e.retryOk ? "lg-warn" : undefined}>{sudoResult(e)}</span>,
                  <Clip text={e.as ?? ""} />,
                  <Clip text={e.command || t.lgNoCommand} />,
                ])}
                empty={t.lgNone}
              />
            );
          case "sessions":
            return <Timeline data={data as unknown as SessionData} />;
          case "packages":
            return (
              <Table
                head={[t.lgTime, t.lgCommand, t.lgBy, t.lgInstalled, t.lgUpgraded, t.lgRemoved]}
                rows={(data.changes as { at: string; command: string; requestedBy?: string; install: string[]; upgrade: string[]; remove: string[] }[]).map((c) => [
                  <Clip text={time(c.at)} />,
                  <Clip text={c.command} />,
                  <Clip text={c.requestedBy ?? ""} />,
                  <Clip text={c.install.join("、") || "—"} />,
                  <Clip text={c.upgrade.join("、") || "—"} />,
                  <Clip text={c.remove.join("、") || "—"} />,
                ])}
                empty={t.lgNone}
              />
            );
          case "boots":
            return <Boots boots={data.boots as Boot[]} />;
        }
        return <Entries entries={data.entries as Entry[]} />;
      }}
    </AdminState>
  );
}

/** The host's own logs: who signed in, what ran as root, the system journal, packages, boots. */
export function Logs() {
  const [kind, setKind] = useState<Kind>("ssh");
  const [range, setRange] = useState("24h");
  const [priority, setPriority] = useState("");
  const [unit, setUnit] = useState("");
  const [text, setText] = useState("");
  const [applied, setApplied] = useState({ priority: "", unit: "", text: "" });
  useEffect(() => setApplied({ priority: "", unit: "", text: "" }), [kind]);
  const current = kinds.find((k) => k.id === kind)!;
  const filtered = kind === "system" || kind === "kernel";
  const params = new URLSearchParams({ range });
  if (filtered) {
    if (applied.priority) params.set("priority", applied.priority);
    if (applied.unit && kind === "system") params.set("unit", applied.unit);
    if (applied.text) params.set("q", applied.text);
  }
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setApplied({ priority, unit, text });
  };

  return (
    <main id="logs" tabIndex={-1}>
      <PageHeader title={t.logs} />
      <Notice>{t.lgIntro}</Notice>
      <section className="card lg-card" aria-label={t.logs}>
        <div className="lg-tabs" role="tablist" aria-label={t.lgKinds}>
          {kinds.map((k) => (
            <button key={k.id} role="tab" aria-selected={k.id === kind} aria-controls="lg-panel" onClick={() => setKind(k.id)}>
              {k.label}
            </button>
          ))}
        </div>
        <form className="lg-filters" onSubmit={submit}>
          {current.ranged && (
            <label>
              {t.lgRange}
              <select value={range} onChange={(e) => setRange(e.target.value)}>
                {ranges.map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
          )}
          {filtered && (
            <>
              <label>
                {t.lgPriority}
                <select value={priority} onChange={(e) => setPriority(e.target.value)}>
                  <option value="">{t.lgAllLevels}</option>
                  {priorities.slice(0, 7).map((p, i) => (
                    <option key={i} value={i}>
                      {fmt(t.lgUpTo, { level: p })}
                    </option>
                  ))}
                </select>
              </label>
              {kind === "system" && (
                <label>
                  {t.lgUnit}
                  <input value={unit} maxLength={128} placeholder="ssh.service" spellCheck={false} onChange={(e) => setUnit(e.target.value)} />
                </label>
              )}
              <label>
                {t.lgSearch}
                <input value={text} maxLength={100} onChange={(e) => setText(e.target.value)} />
              </label>
              <button type="submit">{t.lgApply}</button>
            </>
          )}
        </form>
        <div id="lg-panel" role="tabpanel" aria-label={current.label}>
          <Panel key={kind + params.toString()} kind={kind} query={params.toString()} />
        </div>
      </section>
    </main>
  );
}
