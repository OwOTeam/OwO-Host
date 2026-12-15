import { useCallback, useEffect, useState } from "react";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { usePoll } from "./poll";
import { Dot, Notice, PageHeader } from "./ui";
import { ScopeTag } from "./scope";
import { HelperMissing } from "./adminUi";
import "./admin.css";
import "./diagnostics.css";

interface Drive {
  device: string;
  model: string;
  serial: string;
  kind: string;
  capacity: number;
  level: "ok" | "warning" | "critical" | "unknown";
  problems: string[];
  temperature: number | null;
  tooHot: number;
  powerOnHours: number | null;
  written: number | null;
  wear: number | null;
  spare: number | null;
  reallocated: number | null;
  pending: number | null;
  uncorrectable: number | null;
  mediaErrors: number | null;
  standby: boolean;
}
interface Drives {
  code: string;
  installed: boolean;
  at?: string;
  disks: Drive[];
}
interface SystemEvent {
  level: "critical" | "error";
  source: string;
  message: string;
  count: number;
  first: string;
  last: string;
}
interface Events {
  days: number;
  events: SystemEvent[];
  unclean: string[];
  since?: string;
}
const when = new Intl.DateTimeFormat("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const at = (time?: string) => (time ? when.format(new Date(time)) : "—");

const kinds: Record<string, string> = { hdd: t.hlHdd, ssd: t.hlSsd, nvme: "NVMe" };
const levels: Record<Drive["level"], [string, string]> = {
  ok: ["on", t.hlOk],
  warning: ["hold", t.hlWarning],
  critical: ["bad", t.hlCritical],
  unknown: ["", t.hlUnknown],
};
const problems: Record<string, string> = {
  failing: t.hlFailing,
  pending: t.hlPending,
  uncorrectable: t.hlLost,
  reallocated: t.hlReallocated,
  spare: t.hlSpareLow,
  wear: t.hlWorn,
  media: t.hlMedia,
  hot: t.hlHot,
};

export function Health() {
  return (
    <main id="health" tabIndex={-1}>
      <PageHeader title={t.health}>
        <ScopeTag scope="host" />
      </PageHeader>
      <DriveCards />
      <SystemErrors />
    </main>
  );
}

function DriveCards() {
  const { data, failed } = usePoll<Drives>("/api/v1/host/drives", 15000);
  return (
    <section className="card" aria-labelledby="drives-title">
      <div className="listHead">
        <h2 id="drives-title">{t.hlDrives}</h2>
        {data?.at && <small>{fmt(t.hlReadAt, { at: at(data.at) })}</small>}
      </div>
      {failed && !data ? (
        <Notice role="status">{t.apiError}</Notice>
      ) : !data || (data.code === "loading" && !data.disks.length) ? (
        <p className="empty">{t.collecting}</p>
      ) : data.code && data.code !== "loading" && !data.disks.length ? (
        <HelperMissing code={data.code} />
      ) : !data.installed && !data.disks.length ? (
        <div className="card-body adm-stack">
          <p>{t.hlNoSmartctl}</p>
          <code className="command">sudo apt install smartmontools</code>
          <small>{t.hlNoSmartctlWindows}</small>
        </div>
      ) : data.disks.length === 0 ? (
        <p className="empty">{t.hlNoDrives}</p>
      ) : (
        <ul className="drives">
          {data.disks.map((d) => (
            <DriveCard key={d.device} drive={d} />
          ))}
        </ul>
      )}
    </section>
  );
}

function DriveCard({ drive: d }: { drive: Drive }) {
  const [tone, label] = levels[d.level];
  const days = d.powerOnHours != null ? Math.floor(d.powerOnHours / 24) : null;
  const facts: [string, string | null][] = [
    [t.hlTemperature, d.temperature != null ? fmt(t.hlDegrees, { n: d.temperature }) : d.standby ? t.hlStandby : null],
    [t.hlPowerOn, days != null ? fmt(t.hlDays, { n: days.toLocaleString("zh-CN") }) : null],
    [t.hlWritten, d.written != null ? bytes(d.written) : null],
    [t.hlWear, d.wear != null ? d.wear + "%" : null],
    [t.hlSpare, d.spare != null ? d.spare + "%" : null],
    [t.hlReallocatedCount, d.reallocated != null ? String(d.reallocated) : null],
    [t.hlPendingCount, d.pending != null ? String(d.pending) : null],
    [t.hlLostCount, d.uncorrectable != null ? String(d.uncorrectable) : null],
    [t.hlMediaCount, d.mediaErrors != null ? String(d.mediaErrors) : null],
  ];
  return (
    <li>
      <div className="drive-head">
        <div>
          <strong>{d.model || d.device}</strong>
          <small>{[d.device, kinds[d.kind], d.capacity ? bytes(d.capacity) : "", d.serial].filter(Boolean).join(" · ")}</small>
        </div>
        <span className={"pill " + tone}>
          <Dot />
          {label}
        </span>
      </div>
      {d.problems.length > 0 && (
        <ul className={"drive-problems" + (d.level === "ok" ? " mild" : "")}>
          {d.problems.map((p) => (
            <li key={p}>{problems[p] ?? p}</li>
          ))}
        </ul>
      )}
      {d.level === "unknown" && !d.problems.length && <small>{t.hlUnknownHint}</small>}
      <dl className="adm-facts drive-facts">
        {facts
          .filter((f): f is [string, string] => f[1] != null)
          .map(([name, value]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value}</dd>
            </div>
          ))}
      </dl>
    </li>
  );
}

function SystemErrors() {
  const [data, setData] = useState<Events | null>(null);
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(true);
  const [source, setSource] = useState("");
  // Reading the log takes a few seconds, so it is read on opening and on request, not all the time.
  const load = useCallback(async () => {
    setBusy(true);
    const response = await fetch("/api/v1/admin/events").catch(() => null);
    const body = await response?.json().catch(() => ({}));
    setBusy(false);
    setCode(response?.ok ? "" : (body?.error ?? "apiError"));
    if (response?.ok) setData(body);
  }, []);
  useEffect(() => void load(), [load]);
  const sources = [...new Set(data?.events.map((e) => e.source))].sort();
  const shown = data?.events.filter((e) => !source || e.source === source) ?? [];
  return (
    <section className="card" aria-labelledby="events-title">
      <div className="listHead">
        <h2 id="events-title">{t.hlEvents}</h2>
        <span className="adm-inline">
          {sources.length > 1 && (
            <select aria-label={t.hlSource} value={source} onChange={(e) => setSource(e.target.value)}>
              <option value="">{t.hlAllSources}</option>
              {sources.map((s) => (
                <option key={s}>{s}</option>
              ))}
            </select>
          )}
          <button type="button" disabled={busy} onClick={() => void load()}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.hlReload}
          </button>
        </span>
      </div>
      {code && !data ? (
        code === "agentOff" || code === "agentOld" ? (
          <HelperMissing code={code} />
        ) : (
          <div className="card-body">
            <Notice>{code === "noJournal" ? t.hlNoJournal : t.hlEventsFailed}</Notice>
          </div>
        )
      ) : !data ? (
        <p className="empty">{t.collecting}</p>
      ) : (
        <>
          <div className="card-body adm-stack">
            {data.unclean.length > 0 ? (
              <Notice>{fmt(t.hlUnclean, { n: data.unclean.length, times: data.unclean.slice(0, 5).map(at).join("、") })}</Notice>
            ) : (
              <p className="result">{t.hlCleanStarts}</p>
            )}
            {data.since && <p className="result">{fmt(t.hlTruncated, { at: at(data.since) })}</p>}
          </div>
          {shown.length === 0 ? (
            <p className="empty">{fmt(t.hlNoEvents, { n: data.days })}</p>
          ) : (
            <ul className="sys-events">
              {shown.map((e) => (
                <li key={e.level + e.source + e.first + e.message}>
                  <span className={"pill " + (e.level === "critical" ? "bad" : "hold")}>
                    <Dot />
                    {e.level === "critical" ? t.hlLevelCritical : t.hlLevelError}
                  </span>
                  <div>
                    <strong>{e.source}</strong>
                    <p>{e.message}</p>
                  </div>
                  <small>{e.count > 1 ? fmt(t.hlRepeated, { n: e.count.toLocaleString("zh-CN"), at: at(e.last) }) : at(e.last)}</small>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}
