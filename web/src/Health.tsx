import { useCallback, useEffect, useState } from "react";
import { bytes } from "./format";
import { fmt, t, locale } from "./i18n";
import { usePoll } from "./poll";
import { Clip, Dot, Notice, PageHeader } from "./ui";
import { ScopeTag } from "./scope";
import { HelperMissing, Modal } from "./adminUi";
import { missing, useNeeds } from "./needs";
import { NeedBody } from "./NeedViews";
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
  // Details; missing when the host's helper is older than the panel.
  firmware?: string;
  interface?: string;
  linkSpeed?: string;
  linkSpeedNow?: string;
  formFactor?: string;
  rpm?: number | null;
  powerCycles?: number | null;
  unsafeShutdowns?: number | null;
  read?: number | null;
  crcErrors?: number | null;
  errorLog?: number | null;
  warmMinutes?: number | null;
  hotMinutes?: number | null;
  attributes?: Attribute[] | null;
  selfTests?: SelfTest[] | null;
}
interface Attribute {
  id: number;
  name: string;
  value: number;
  worst: number;
  threshold: number;
  raw: string;
  prefailure: boolean;
  failed: string;
}
interface SelfTest {
  type: string;
  result: string;
  passed: boolean;
  hours: number;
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
const when = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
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

const helperCodes = ["agentOff", "agentOld"];

export function Health() {
  const drives = usePoll<Drives>("/api/v1/host/drives", 15000);
  // Both cards need the privileged helper; one of them explains how to turn it on.
  const told = drives.data && !drives.data.disks.length ? drives.data.code : "";
  return (
    <main id="health" tabIndex={-1}>
      <PageHeader title={t.health}>
        <ScopeTag scope="host" />
      </PageHeader>
      <DriveCards {...drives} />
      <SystemErrors told={told} />
    </main>
  );
}

function DriveCards({ data, failed }: { data: Drives | null; failed: boolean }) {
  const smartctl = missing(useNeeds(), "smartmontools");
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
      ) : !data.installed && !data.disks.length && smartctl ? (
        <NeedBody need={smartctl} />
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
  const [open, setOpen] = useState(false);
  const [tone, label] = levels[d.level];
  const days = d.powerOnHours != null ? Math.floor(d.powerOnHours / 24) : null;
  const facts: [string, string | null][] = [
    [t.hlTemperature, d.temperature != null ? fmt(t.hlDegrees, { n: d.temperature }) : d.standby ? t.hlStandby : null],
    [t.hlPowerOn, days != null ? fmt(t.hlDays, { n: days.toLocaleString(locale) }) : null],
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
      <Facts className="drive-facts" facts={facts} />
      <div className="drive-actions">
        <button type="button" aria-label={fmt(t.hlDetailsFor, { name: d.model || d.device })} onClick={() => setOpen(true)}>
          {t.hlDetails}
        </button>
      </div>
      {open && <DriveDetails drive={d} onClose={() => setOpen(false)} />}
    </li>
  );
}

function Facts({ facts, className = "" }: { facts: [string, string | null | undefined][]; className?: string }) {
  return (
    <dl className={"adm-facts " + className}>
      {facts
        .filter((f): f is [string, string] => f[1] != null && f[1] !== "")
        .map(([name, value]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{value}</dd>
          </div>
        ))}
    </dl>
  );
}

const count = (n: number | null | undefined) => (n != null ? n.toLocaleString(locale) : null);
const testKinds: [RegExp, string][] = [
  [/short/i, t.hlTestShort],
  [/extended|long/i, t.hlTestLong],
  [/conveyance/i, t.hlTestConveyance],
  [/selective/i, t.hlTestSelective],
];

function DriveDetails({ drive: d, onClose }: { drive: Drive; onClose: () => void }) {
  const link = d.linkSpeed && d.linkSpeedNow && d.linkSpeedNow !== d.linkSpeed ? fmt(t.hlLinkNow, { max: d.linkSpeed, now: d.linkSpeedNow }) : d.linkSpeed;
  const basics: [string, string | null | undefined][] = [
    [t.hlDevice, d.device],
    [t.hlModel, d.model],
    [t.hlSerial, d.serial],
    [t.hlFirmware, d.firmware],
    [t.hlKind, kinds[d.kind]],
    [t.hlCapacity, d.capacity ? bytes(d.capacity) : null],
    [t.hlInterface, d.interface],
    [t.hlLink, link],
    [t.hlRpm, d.rpm ? fmt(t.hlRpmValue, { n: count(d.rpm)! }) : null],
    [t.hlFormFactor, d.formFactor],
  ];
  const minutes = (n: number | null | undefined) => (n != null ? fmt(t.hlMinutes, { n: count(n)! }) : null);
  const usage: [string, string | null | undefined][] = [
    [t.hlPowerOn, d.powerOnHours != null ? fmt(t.hlHours, { n: count(d.powerOnHours)!, days: count(Math.floor(d.powerOnHours / 24))! }) : null],
    [t.hlPowerCycles, count(d.powerCycles)],
    [t.hlUnsafe, count(d.unsafeShutdowns)],
    [t.hlTemperature, d.temperature != null ? fmt(t.hlDegrees, { n: d.temperature }) : null],
    [t.hlRead, d.read != null ? bytes(d.read) : null],
    [t.hlWritten, d.written != null ? bytes(d.written) : null],
    [t.hlWear, d.wear != null ? d.wear + "%" : null],
    [t.hlSpare, d.spare != null ? d.spare + "%" : null],
    [t.hlReallocatedCount, count(d.reallocated)],
    [t.hlPendingCount, count(d.pending)],
    [t.hlLostCount, count(d.uncorrectable)],
    [t.hlMediaCount, count(d.mediaErrors)],
    [t.hlCrc, count(d.crcErrors)],
    [t.hlErrorLog, count(d.errorLog)],
    [t.hlWarmTime, minutes(d.warmMinutes)],
    [t.hlHotTime, minutes(d.hotMinutes)],
  ];
  const attributes = d.attributes ?? [];
  const known = (facts: [string, string | null | undefined][]) => facts.some(([, value]) => value != null && value !== "");
  const told = known(basics.slice(1)) || known(usage) || attributes.length > 0 || (d.selfTests?.length ?? 0) > 0;
  return (
    <Modal title={fmt(t.hlDetailsFor, { name: d.model || d.device })} onClose={onClose}>
      {d.standby && <Notice role="status">{t.hlDetailsStandby}</Notice>}
      <section className="drive-section" aria-label={t.hlBasics}>
        <h4>{t.hlBasics}</h4>
        <Facts facts={basics} />
      </section>
      {known(usage) && (
        <section className="drive-section" aria-label={t.hlUsage}>
          <h4>{t.hlUsage}</h4>
          <Facts facts={usage} />
        </section>
      )}
      {attributes.length > 0 && (
        <section className="drive-section" aria-label={t.hlAttributes}>
          <h4>{t.hlAttributes}</h4>
          <p className="result">{t.hlAttributesHint}</p>
          <table className="ops drive-attrs">
            <thead>
              <tr>
                <th scope="col" className="num">
                  ID
                </th>
                <th scope="col">{t.hlAttrName}</th>
                <th scope="col" className="num">
                  {t.hlAttrValue}
                </th>
                <th scope="col" className="num">
                  {t.hlAttrWorst}
                </th>
                <th scope="col" className="num">
                  {t.hlAttrThreshold}
                </th>
                <th scope="col">{t.hlAttrRaw}</th>
              </tr>
            </thead>
            <tbody>
              {attributes.map((a) => (
                <tr key={a.id} className={a.failed ? "drive-failed" : undefined}>
                  <td className="num" data-label="ID">
                    {a.id}
                  </td>
                  <td>
                    <span className="drive-attr-name">
                      <Clip text={a.name || "—"} />
                      {a.failed ? (
                        <span className="pill bad">{a.failed === "now" ? t.hlAttrFailedNow : t.hlAttrFailedPast}</span>
                      ) : (
                        a.prefailure && <span className="badge">{t.hlAttrKey}</span>
                      )}
                    </span>
                  </td>
                  <td className="num" data-label={t.hlAttrValue}>
                    {a.value}
                  </td>
                  <td className="num" data-label={t.hlAttrWorst}>
                    {a.worst}
                  </td>
                  <td className="num" data-label={t.hlAttrThreshold}>
                    {a.threshold}
                  </td>
                  <td data-label={t.hlAttrRaw}>
                    <Clip text={a.raw} className="code" />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
      {told && d.selfTests && (
        <section className="drive-section" aria-label={t.hlSelfTests}>
          <h4>{t.hlSelfTests}</h4>
          {d.selfTests.length === 0 ? (
            <>
              <p className="result">{t.hlNoSelfTests}</p>
              <code className="command">{"sudo smartctl -t short " + d.device}</code>
            </>
          ) : (
            <table className="ops drive-tests">
              <thead>
                <tr>
                  <th scope="col" className="num">
                    {t.hlTestHours}
                  </th>
                  <th scope="col">{t.hlTestType}</th>
                  <th scope="col">{t.hlTestResult}</th>
                </tr>
              </thead>
              <tbody>
                {d.selfTests.map((x, i) => (
                  <tr key={i}>
                    <td className="num" data-label={t.hlTestHours}>
                      {count(x.hours)}
                    </td>
                    <td>{testKinds.find(([pattern]) => pattern.test(x.type))?.[1] ?? x.type}</td>
                    <td data-label={t.hlTestResult}>
                      <span className="drive-attr-name">
                        <span className={"pill " + (x.passed ? "on" : "bad")}>
                          <Dot />
                          {x.passed ? t.hlTestPassed : t.hlTestFailed}
                        </span>
                        <Clip text={x.result} />
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}
      {!told && <p className="result">{t.hlNoDetails}</p>}
    </Modal>
  );
}

function SystemErrors({ told }: { told: string }) {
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
        helperCodes.includes(code) ? (
          told === code ? (
            <p className="empty">{t.hlNeedsHelper}</p>
          ) : (
            <HelperMissing code={code} />
          )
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
              <Notice>{fmt(t.hlUnclean, { n: data.unclean.length, times: data.unclean.slice(0, 5).map(at).join(t.listSeparator) })}</Notice>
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
                  <small>{e.count > 1 ? fmt(t.hlRepeated, { n: e.count.toLocaleString(locale), at: at(e.last) }) : at(e.last)}</small>
                </li>
              ))}
            </ul>
          )}
        </>
      )}
    </section>
  );
}
