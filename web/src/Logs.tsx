import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { useAdmin } from "./adminApi";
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
                rows={(data.events as { at: string; user: string; as?: string; command?: string; denied: boolean; reason?: string }[]).map((e) => [
                  <Clip text={time(e.at)} />,
                  <Clip text={e.user} />,
                  e.denied ? <span className="lg-bad">{fmt(t.lgDenied, { reason: e.reason ?? "" })}</span> : t.lgAllowed,
                  <Clip text={e.as ?? ""} />,
                  <Clip text={e.command ?? ""} />,
                ])}
                empty={t.lgNone}
              />
            );
          case "sessions":
            return (
              <Table
                head={[t.lgTime, t.lgResult, t.lgUser, t.lgSession]}
                rows={(data.events as { at: string; kind: string; id: string; user?: string }[]).map((e) => [
                  <Clip text={time(e.at)} />,
                  e.kind === "new" ? t.lgSessionNew : t.lgSessionEnd,
                  <Clip text={e.user ?? "—"} />,
                  e.id,
                ])}
                empty={t.lgNone}
              />
            );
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
            return (
              <Table
                head={[t.lgBootStart, t.lgBootEnd, t.lgBootNote]}
                rows={(data.boots as { index: number; first: string; last: string }[]).map((b) => [
                  <Clip text={time(b.first)} />,
                  <Clip text={b.index === 0 ? t.lgRunning : time(b.last)} />,
                  b.index === 0 ? t.lgCurrentBoot : "",
                ])}
                empty={t.lgNone}
              />
            );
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
