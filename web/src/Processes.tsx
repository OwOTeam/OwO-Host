import { useCallback, useEffect, useState, type KeyboardEvent } from "react";
import { adminChange, adminError } from "./adminApi";
import { HelperMissing } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Send } from "./Elevate";
import { bytes, percent } from "./format";
import { fmt, t, locale } from "./i18n";
import { useInventory } from "./Inventory";
import { usePoll } from "./poll";
import { Outcome, type Report } from "./toast";
import { Dot, Notice, PageHeader } from "./ui";
import { ScopeTag } from "./scope";
import "./admin.css";
import "./diagnostics.css";

interface Process {
  pid: number;
  name: string;
  user: string;
  cpu: number;
  memory: number;
  started: string;
  vm?: string;
}
export interface Service {
  name: string;
  description: string;
  state: "running" | "done" | "failed" | "changing" | "stopped";
  start: string;
  allowed: boolean;
}
const tabs = [
  { key: "processes", title: t.psTab },
  { key: "services", title: t.svTab },
] as const;
type Tab = (typeof tabs)[number]["key"];
const when = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });

export function Processes() {
  const [active, setActive] = useState<Tab>(location.hash === "#services" ? "services" : "processes");
  function move(event: KeyboardEvent, index: number) {
    const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    event.preventDefault();
    const next = tabs[(index + step + tabs.length) % tabs.length].key;
    setActive(next);
    document.getElementById("tab-" + next)?.focus();
  }
  return (
    <main id="processes" tabIndex={-1}>
      <PageHeader title={t.processes}>
        <ScopeTag scope="host" />
      </PageHeader>
      <div className="diag-tabs segments" role="tablist" aria-label={t.processes}>
        {tabs.map((tab, i) => (
          <button
            key={tab.key}
            type="button"
            role="tab"
            id={"tab-" + tab.key}
            aria-selected={active === tab.key}
            aria-controls={"panel-" + tab.key}
            tabIndex={active === tab.key ? 0 : -1}
            onClick={() => setActive(tab.key)}
            onKeyDown={(e) => move(e, i)}
          >
            {tab.title}
          </button>
        ))}
      </div>
      <div role="tabpanel" id={"panel-" + active} aria-labelledby={"tab-" + active}>
        {active === "processes" ? <ProcessTable /> : <ServiceTable />}
      </div>
    </main>
  );
}

function ProcessTable() {
  const { data, failed } = usePoll<{ at: string; total: number; processes: Process[] }>("/api/v1/host/processes", 3000);
  const { snapshot } = useInventory();
  const [by, setBy] = useState<"cpu" | "memory">("cpu");
  const rows = [...(data?.processes ?? [])].sort((a, b) => b[by] - a[by] || a.pid - b.pid).slice(0, 50);
  const machine = (id?: string) => id && snapshot?.vms.find((vm) => vm.id === id);
  return (
    <section className="card row-cards" aria-labelledby="ps-title">
      <div className="listHead">
        <h2 id="ps-title">{t.psTitle}</h2>
        <span className="adm-inline">
          <span className="segments" role="group" aria-label={t.sort}>
            {(["cpu", "memory"] as const).map((key) => (
              <button key={key} type="button" aria-pressed={by === key} onClick={() => setBy(key)}>
                {key === "cpu" ? t.psByCpu : t.psByMemory}
              </button>
            ))}
          </span>
        </span>
      </div>
      <p className="card-body diag-hint">{data ? fmt(t.psHint, { n: data.total }) : t.collecting}</p>
      {failed && <Notice role="status">{data ? t.fwdStale : t.apiError}</Notice>}
      {rows.length > 0 && (
        <table className="ops ps-table">
          <thead>
            <tr>
              <th scope="col">{t.psName}</th>
              <th scope="col" className="num">{t.psCpu}</th>
              <th scope="col" className="num">{t.psMemory}</th>
              <th scope="col">{t.psUser}</th>
              <th scope="col" className="num">{t.psPid}</th>
              <th scope="col">{t.psStarted}</th>
            </tr>
          </thead>
          <tbody>
            {rows.map((p) => {
              const vm = machine(p.vm);
              return (
                <tr key={p.pid + p.started}>
                  <td className="row-title">
                    {p.name || "—"}
                    {vm && (
                      <small className="adm-sub">
                        {t.psVM} <a href={"/vms/" + encodeURIComponent(vm.id)}>{vm.name}</a>
                      </small>
                    )}
                  </td>
                  <td className="num" data-label={t.psCpu}>{percent(p.cpu)}</td>
                  <td className="num" data-label={t.psMemory}>{bytes(p.memory)}</td>
                  <td data-label={t.psUser}>{p.user || "—"}</td>
                  <td className="num" data-label={t.psPid}>{p.pid}</td>
                  <td data-label={t.psStarted}>{when.format(new Date(p.started))}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
    </section>
  );
}

export const serviceStates: Record<Service["state"], [string, string]> = {
  running: ["on", t.svRunning],
  done: ["", t.svDone],
  failed: ["bad", t.svFailed],
  changing: ["hold", t.svChanging],
  stopped: ["", t.svStopped],
};
const starts: Record<string, string> = { auto: t.svAuto, manual: t.svManual, disabled: t.svDisabled };
type Filter = "attention" | "all";

function ServiceTable() {
  const [data, setData] = useState<{ services: Service[]; logs: boolean } | null>(null);
  const [code, setCode] = useState("");
  const [detail, setDetail] = useState("");
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<Filter>("attention");
  const { send, dialog } = useElevation();
  const load = useCallback(async () => {
    const response = await fetch("/api/v1/admin/services").catch(() => null);
    const body = await response?.json().catch(() => ({}));
    setCode(response?.ok ? "" : (body?.error ?? "apiError"));
    setDetail(response?.ok ? "" : adminError(body ?? {}));
    if (response?.ok) setData(body);
  }, []);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 10000);
    return () => clearInterval(timer);
  }, [load]);
  if (!data)
    return (
      <section className="card">{code === "agentOff" || code === "agentOld" ? <HelperMissing code={code} /> : <p className="empty">{code ? detail : t.collecting}</p>}</section>
    );
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const shown = data.services.filter((s) => {
    const text = (s.name + " " + s.description).toLowerCase();
    // A search looks through all of them; without one, the list starts with what matters.
    return words.length ? words.every((w) => text.includes(w)) : filter === "all" || s.allowed || s.state === "failed";
  });
  const failedCount = data.services.filter((s) => s.state === "failed").length;
  return (
    <section className="card row-cards" aria-labelledby="sv-title">
      <div className="listHead">
        <h2 id="sv-title">{t.svTitle}</h2>
        {failedCount > 0 && <span className="pill bad">{fmt(t.svFailedCount, { n: failedCount })}</span>}
      </div>
      <div className="toolbar">
        <label className="search">
          <span className="label-text">{t.svSearchLabel}</span>
          <input type="search" value={query} placeholder={t.svSearch} onChange={(e) => setQuery(e.target.value)} />
        </label>
        <div className="segments" role="group" aria-label={t.svFilter}>
          {(["attention", "all"] as const).map((key) => (
            <button key={key} type="button" aria-pressed={filter === key} onClick={() => setFilter(key)}>
              {key === "attention" ? t.svAttention : t.filterAll}
            </button>
          ))}
        </div>
        <small role="status">{fmt(t.svShown, { shown: shown.length, total: data.services.length })}</small>
      </div>
      {code && <Notice role="status">{t.fwdStale}</Notice>}
      {!data.services.some((s) => s.allowed) && (
        <div className="card-body adm-stack">
          <p>{t.svNoneAllowed}</p>
          <code className="command">sudo owohostctl services add nginx</code>
        </div>
      )}
      {shown.length === 0 ? (
        <p className="empty">{words.length ? t.noMatch : t.svNothing}</p>
      ) : (
        <table className="ops sv-table">
          <thead>
            <tr>
              <th scope="col">{t.svName}</th>
              <th scope="col" className="sv-state">{t.wgState}</th>
              <th scope="col" className="sv-start">{t.svStart}</th>
              <th scope="col" className="sv-actions">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((s) => (
              <ServiceRow key={s.name} service={s} logs={data.logs} send={send} reload={load} />
            ))}
          </tbody>
        </table>
      )}
      {dialog}
    </section>
  );
}

function ServiceRow({ service: s, logs, send, reload }: { service: Service; logs: boolean; send: Send; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState<"stop" | "restart" | null>(null);
  const [text, setText] = useState<string | null>(null);
  const [report, setReport] = useState<Report>({ text: "", failed: false });
  const [tone, label] = serviceStates[s.state];
  const active = s.state === "running" || s.state === "done" || s.state === "changing";
  const path = "/services/" + encodeURIComponent(s.name);
  const names = { start: t.svDoStart, stop: t.svDoStop, restart: t.svDoRestart };
  async function act(action: keyof typeof names) {
    setBusy(true);
    const result = await adminChange(send, path, "POST", { action }, fmt(t.svDoneAction, { name: s.name, action: names[action] }));
    setBusy(false);
    setReport(result.message);
    await reload();
  }
  async function showLogs() {
    if (text !== null) return setText(null);
    const response = await fetch("/api/v1/admin" + path + "/logs").catch(() => null);
    const body = await response?.json().catch(() => ({}));
    setText(response?.ok ? body.logs.trim() || t.svNoLogs : adminError(body ?? {}));
  }
  return (
    <>
      <tr>
        <td className="row-title">
          <strong>{s.name}</strong>
          {s.description && <small className="adm-sub">{s.description}</small>}
        </td>
        <td data-label={t.wgState}>
          <span className={"pill " + tone}>
            <Dot />
            {label}
          </span>
        </td>
        <td data-label={t.svStart}>{starts[s.start] ?? "—"}</td>
        <td className="row-actions">
          {s.allowed && (
            <div className="sv-buttons">
              {active ? (
                <>
                  <button type="button" disabled={busy} aria-label={t.svDoRestart + " " + s.name} onClick={() => setAsking("restart")}>
                    {t.svDoRestart}
                  </button>
                  <button type="button" className="caution" disabled={busy} aria-label={t.svDoStop + " " + s.name} onClick={() => setAsking("stop")}>
                    {t.svDoStop}
                  </button>
                </>
              ) : (
                <button type="button" className="primary" disabled={busy} aria-label={t.svDoStart + " " + s.name} onClick={() => void act("start")}>
                  {t.svDoStart}
                </button>
              )}
              {logs && (
                <button type="button" aria-expanded={text !== null} aria-label={t.svLogs + " " + s.name} onClick={() => void showLogs()}>
                  {t.svLogs}
                </button>
              )}
            </div>
          )}
          <Outcome report={report} />
          {asking && (
            <Confirm
              title={fmt(asking === "stop" ? t.svStopTitle : t.svRestartTitle, { name: s.name })}
              label={names[asking]}
              onYes={() => {
                const action = asking;
                setAsking(null);
                void act(action);
              }}
              onNo={() => setAsking(null)}
            >
              <p>{asking === "stop" ? t.svStopBody : t.svRestartBody}</p>
            </Confirm>
          )}
        </td>
      </tr>
      {text !== null && (
        <tr>
          <td className="detail" colSpan={4}>
            <pre className="sv-log" tabIndex={0} aria-label={fmt(t.svLogsOf, { name: s.name })}>
              {text}
            </pre>
          </td>
        </tr>
      )}
    </>
  );
}
