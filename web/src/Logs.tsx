import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useAdmin } from "./adminApi";
import { Bar } from "./charts";
import { AdminState } from "./adminUi";
import { fmt, t, locale } from "./i18n";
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
const time = (s: string) => new Date(s).toLocaleString(locale);

interface Connection {
  user: string;
  ip: string;
  method?: string;
  start: string | null;
  end: string | null;
  failed?: boolean;
  shutdown?: boolean;
}
interface SSHReport {
  connections: Connection[];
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
  shutdown?: boolean;
}
interface SessionData {
  spans: Span[];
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

const DAY = 86400000;
const clock = (ms: number) => new Date(ms).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
const dayOf = (ms: number) => new Date(new Date(ms).toDateString()).getTime(); // local midnight

/** One row of a day timeline: its cells, and when it began and ended (null: before the period,
 * or still going). A failed attempt is a moment, drawn as a mark. */
interface TimelineRow {
  key: string;
  cells: ReactNode[];
  label: string;
  start: number | null;
  end: number | null;
  failed?: boolean;
}

/** Rows grouped by day, each placed on that day's 00–24 scale like a timetable, so an hour is
 * always 1/24 of the width whatever period is chosen. A row that runs past midnight reaches 24:00
 * and says by how many days; one that began before the period starts at 00:00. */
function DayTimeline({ head, widths, rows }: { head: string[]; widths: string[]; rows: TimelineRow[] }) {
  const [all, setAll] = useState(false);
  const now = Date.now();
  if (!rows.length) return <p className="card-body">{t.lgNone}</p>;
  const shown = all ? rows : rows.slice(0, 100);
  const days: { day: number; rows: TimelineRow[] }[] = [];
  for (const row of shown) {
    const day = dayOf(row.start ?? row.end ?? now);
    if (days.at(-1)?.day !== day) days.push({ day, rows: [] });
    days.at(-1)!.rows.push(row);
  }
  // The same widths in every row and every day, so the columns line up like a timetable.
  const columns = { gridTemplateColumns: `${widths.join(" ")} minmax(10rem, 1fr)` };
  return (
    <div className="lg-timeline">
      {days.map(({ day, rows: list }) => (
        <section key={day} className="lg-day" aria-label={new Date(day).toLocaleDateString(locale)}>
          <div className="lg-tl-row lg-tl-head" style={columns} aria-hidden="true">
            {head.map((h, i) => (
              <span key={h}>{i === 0 ? <strong>{new Date(day).toLocaleDateString(locale, { month: "numeric", day: "numeric", weekday: "short" })}</strong> : h}</span>
            ))}
            <span className="lg-tl-axis">
              {[0, 6, 12, 18, 24].map((h) => (
                <small key={h} style={{ left: (h / 24) * 100 + "%" }}>
                  {String(h).padStart(2, "0")}
                </small>
              ))}
            </span>
          </div>
          <ul>
            {list.map((row) => {
              const from = row.start == null ? 0 : (row.start - day) / DAY;
              const until = row.end == null ? (now - day) / DAY : (row.end - day) / DAY;
              const over = Math.floor(until - 1e-9);
              const left = 100 * Math.max(0, from);
              const right = 100 * Math.min(1, Math.max(from, until));
              return (
                <li key={row.key} className="lg-tl-row" style={columns} aria-label={row.label}>
                  {row.cells.map((c, i) => (
                    <span key={i} className="lg-tl-cell">
                      {c}
                    </span>
                  ))}
                  <span className="lg-tl-track">
                    {row.failed ? (
                      <span className="lg-tl-mark" style={{ left: left + "%" }} />
                    ) : (
                      <span
                        className={"lg-tl-bar" + (row.end == null ? " open" : "") + (row.start == null ? " cut" : "") + (over > 0 ? " over" : "")}
                        style={{ left: left + "%", width: Math.max(0.5, right - left) + "%" }}
                      />
                    )}
                    {over > 0 && <small className="lg-tl-over">{fmt(t.lgPlusDays, { n: over })}</small>}
                  </span>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
      {rows.length > shown.length && (
        <button className="lg-tl-more" onClick={() => setAll(true)}>
          {fmt(t.lgShowAll, { n: rows.length })}
        </button>
      )}
    </div>
  );
}

/** When a row ended, as read in its own day: a time, a later date and time, or still going. A
 * reboot that cut it off is said so, with the boot's last log time. */
function endText(start: number | null, end: number | null, shutdown?: boolean) {
  if (end == null) return t.lgStillOpen;
  const at = start != null && dayOf(end) !== dayOf(start) ? new Date(end).toLocaleString(locale, { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit" }) : clock(end);
  return shutdown ? fmt(t.lgShutdownAt, { time: at }) : at;
}
const ms = (s: string | null) => (s ? Date.parse(s) : null);

function Sessions({ data }: { data: SessionData }) {
  const rows = data.spans.map((s, i): TimelineRow => {
    const start = ms(s.start);
    const end = ms(s.end);
    return {
      key: s.id + "-" + i,
      start,
      end,
      label: fmt(t.lgSpanLabel, { user: s.user || "—", id: s.id, start: s.start ? time(s.start) : t.lgBefore, end: s.end ? time(s.end) : t.lgStillOpen }),
      cells: [<Clip text={s.user || "—"} />, s.id, start == null ? t.lgBefore : clock(start), endText(start, end, s.shutdown), start == null ? "—" : duration((end ?? Date.now()) - start)],
    };
  });
  return <DayTimeline head={[t.lgUser, t.lgSession, t.lgStart, t.lgEnd, t.lgDuration]} widths={["8rem", "3.5rem", "4rem", "7rem", "6.5rem"]} rows={rows} />;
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
      <h3 className="lg-sub">{t.lgConnections}</h3>
      <DayTimeline
        head={[t.lgUser, t.lgSourceIP, t.lgResult, t.lgStart, t.lgEnd, t.lgDuration]}
        widths={["7rem", "8.5rem", "7.5rem", "4rem", "7rem", "6.5rem"]}
        rows={data.connections.map((c, i): TimelineRow => {
          const start = ms(c.start);
          const end = ms(c.end);
          const result = c.failed ? (c.method ? fmt(t.lgFailedWith, { method: c.method }) : t.lgInvalidUser) : c.method || t.lgAccepted;
          return {
            key: i + c.ip + (c.start ?? c.end),
            start,
            end,
            failed: c.failed,
            label: fmt(t.lgConnLabel, { user: c.user || "—", ip: c.ip, result, start: c.start ? time(c.start) : t.lgBefore }),
            cells: [
              <Clip text={c.user || "—"} />,
              <Clip text={c.ip} />,
              <span className={c.failed ? "lg-bad" : undefined}>{result}</span>,
              start == null ? t.lgBefore : clock(start),
              c.failed ? "—" : endText(start, end, c.shutdown),
              c.failed || start == null ? "—" : duration((end ?? Date.now()) - start),
            ],
          };
        })}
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
            return <Sessions data={data as unknown as SessionData} />;
          case "packages":
            return (
              <Table
                head={[t.lgTime, t.lgCommand, t.lgBy, t.lgInstalled, t.lgUpgraded, t.lgRemoved]}
                rows={(data.changes as { at: string; command: string; requestedBy?: string; install: string[]; upgrade: string[]; remove: string[] }[]).map((c) => [
                  <Clip text={time(c.at)} />,
                  <Clip text={c.command} />,
                  <Clip text={c.requestedBy ?? ""} />,
                  <Clip text={c.install.join(t.listSeparator) || "—"} />,
                  <Clip text={c.upgrade.join(t.listSeparator) || "—"} />,
                  <Clip text={c.remove.join(t.listSeparator) || "—"} />,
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
  useEffect(() => {
    setPriority("");
    setUnit("");
    setText("");
    setApplied({ priority: "", unit: "", text: "" });
  }, [kind]);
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
