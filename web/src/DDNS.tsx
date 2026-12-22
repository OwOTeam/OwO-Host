import { useEffect, useState, type FormEvent } from "react";
import { ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, json, useElevation, type Message, type Send } from "./Elevate";
import { failure } from "./failure";
import { fmt, t, locale, withNote } from "./i18n";
import { usePoll } from "./poll";
import { Dot, Notice, PageHeader } from "./ui";
import "./admin.css";
import "./reach.css";

interface DNSRecord {
  id: string;
  zone: string;
  name: string;
  type: "A" | "AAAA";
  proxied: boolean;
  enabled: boolean;
  ip: string;
  updatedAt?: string;
  checkedAt?: string;
  code: string;
  detail?: string;
}
interface View {
  tokenSet: boolean;
  intervalMinutes: number;
  intervals: number[];
  ipv4: string;
  ipv6: string;
  checkedAt?: string;
  nextAt?: string;
  records: DNSRecord[];
}
interface Zone {
  id: string;
  name: string;
}
interface ZoneRecord {
  id: string;
  type: "A" | "AAAA";
  name: string;
  content: string;
  proxied: boolean;
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const when = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const at = (time?: string) => (time ? when.format(new Date(time)) : "—");
const api = "/api/v1/ddns";

/** Why dynamic DNS did not work, also for the journal. */
export const ddnsMessages: Record<string, string> = {
  noToken: t.ddnsErrNoToken,
  tokenFormat: t.ddnsErrTokenFormat,
  tokenRejected: t.ddnsErrTokenRejected,
  noPermission: t.ddnsErrNoPermission,
  noZones: t.ddnsErrNoZones,
  rateLimited: t.ddnsErrRateLimited,
  providerFailed: t.ddnsErrProvider,
  providerOffline: t.ddnsErrOffline,
  noPublicIP: t.ddnsErrNoPublicIP,
  recordExists: t.ddnsErrExists,
  multipleRecords: t.ddnsErrMultiple,
  invalid: t.ddnsErrInvalid,
  recordName: t.ddnsErrName,
  zone: t.ddnsErrZone,
  duplicate: t.ddnsErrDuplicate,
  tooMany: t.ddnsErrTooMany,
  notFound: t.ddnsErrNotFound,
  saveFailed: t.opSaveFailed,
};
/** The reason with the provider's own words, when it sent some. */
const reason = (code: string, detail?: string) => (detail ? withNote(failure(code, ddnsMessages), detail) : failure(code, ddnsMessages));

async function ddnsChange(send: Send, path: string, init: RequestInit, done: string) {
  const result = await change(send, api + path, init, ddnsMessages, done);
  if (result.message.failed && result.body.error) result.message.text = reason(result.body.error, result.body.detail);
  return result;
}

function toggleInSet(prev: Set<string>, id: string) {
  const next = new Set(prev);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  return next;
}

async function runBatch<T extends { id: string }>(
  items: T[],
  runItem: (item: T) => Promise<Awaited<ReturnType<typeof ddnsChange>>>,
  doneText: string,
): Promise<{ failedIds: Set<string>; message: Message }> {
  const failedIds = new Set<string>();
  let ok = 0;
  let lastError = "";
  for (let i = 0; i < items.length; i++) {
    const result = await runItem(items[i]);
    if (!result.ok && result.body.error === "elevationRequired") {
      for (let j = i; j < items.length; j++) failedIds.add(items[j].id);
      return { failedIds, message: ok > 0 ? { text: fmt(doneText, { n: ok }), failed: false } : none };
    }
    if (result.ok) ok++;
    else {
      failedIds.add(items[i].id);
      lastError = result.message.text;
    }
  }
  if (failedIds.size === 0) return { failedIds, message: { text: fmt(doneText, { n: ok }), failed: false } };
  if (ok === 0) return { failedIds, message: { text: lastError || t.apiError, failed: true } };
  return { failedIds, message: { text: fmt(t.ddnsBulkPartial, { ok, bad: failedIds.size, reason: lastError || t.apiError }), failed: true } };
}

export function DDNS() {
  const { data, failed, reload } = usePoll<View>(api, 5000);
  const { send, dialog } = useElevation();
  const [zoneProxied, setZoneProxied] = useState<string[]>([]);
  const proxiedIPs = new Set<string>(zoneProxied);
  for (const r of data?.records ?? []) {
    if (r.proxied && r.ip) proxiedIPs.add(r.ip.trim().toLowerCase());
  }
  return (
    <main id="ddns" tabIndex={-1}>
      <PageHeader title={t.ddns}>
        <small>{t.ddnsHint}</small>
      </PageHeader>
      {failed && <Notice role="status">{data ? t.fwdStale : t.apiError}</Notice>}
      {data ? (
        <>
          {!data.tokenSet && <TokenCard send={send} reload={reload} />}
          {(data.tokenSet || data.records.length > 0) && <Records view={data} proxiedIPs={proxiedIPs} send={send} reload={reload} />}
          {data.tokenSet && <AddRecord managed={data.records} proxiedIPs={proxiedIPs} onZoneProxied={setZoneProxied} send={send} reload={reload} />}
          {data.tokenSet && <Options view={data} send={send} reload={reload} />}
        </>
      ) : (
        !failed && <p className="result">{t.admLoading}</p>
      )}
      {dialog}
    </main>
  );
}

function ProxyStatus({ proxied, exposed }: { proxied: boolean; exposed: boolean }) {
  return (
    <div className="ddns-proxy-wrap">
      <span className="ddns-proxy">
        <svg className={"ddns-cloud " + (proxied ? "ddns-cloud-on" : "ddns-cloud-off")} width="22" height="14" viewBox="0 0 24 15" fill="currentColor" aria-hidden="true">
          <path d="M19.2 6.4A5.5 5.5 0 0 0 8.8 4.4 4 4 0 0 0 4.5 7.5 3.5 3.5 0 0 0 4.5 14.5h14.3a4.2 4.2 0 0 0 .4-8.1Z" />
        </svg>
        <span>{proxied ? t.ddnsProxiedShort : t.ddnsDnsOnly}</span>
      </span>
      {!proxied && exposed && (
        <span className="ddns-exposed" title={t.ddnsIpExposedHint}>
          <svg width="13" height="13" viewBox="0 0 16 16" fill="currentColor" aria-hidden="true">
            <path d="M8 1.5 1.1 13.8c-.3.5.1 1.2.7 1.2h12.4c.6 0 1-.7.7-1.2L8 1.5Zm-.8 4.5h1.6v4.3H7.2V6Zm0 5.5h1.6V13H7.2v-1.5Z" />
          </svg>
          {t.ddnsIpExposed}
        </span>
      )}
    </div>
  );
}

const isIPExposed = (ip: string, proxied: boolean, proxiedIPs: Set<string>) => !proxied && !!ip && proxiedIPs.has(ip.trim().toLowerCase());

function TokenForm({ send, reload, onDone }: { send: Send; reload: Reload; onDone?: () => void }) {
  const [token, setToken] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const result = await ddnsChange(send, "/token", json("PUT", { token }), t.ddnsTokenSaved);
    setBusy(false);
    setMessage(result.message);
    if (!result.ok) return;
    setToken("");
    await reload();
    onDone?.();
  }
  return (
    <form className="adm-stack" onSubmit={submit}>
      <ol className="ddns-steps">
        <li>
          {t.ddnsStep1}{" "}
          <a href="https://dash.cloudflare.com/profile/api-tokens" target="_blank" rel="noreferrer">
            {t.ddnsTokenLink}
          </a>
        </li>
        <li>{t.ddnsStep2}</li>
        <li>{t.ddnsStep3}</li>
      </ol>
      <div className="ddns-token">
        <label htmlFor="ddns-token">{t.ddnsToken}</label>
        <input id="ddns-token" type="password" autoComplete="off" required value={token} onChange={(e) => setToken(e.target.value)} aria-describedby="ddns-token-hint" />
        <small id="ddns-token-hint">{t.ddnsTokenHint}</small>
      </div>
      <div className="buttons">
        <button className="primary" disabled={busy || !token}>
          {busy && <span className="spinner" aria-hidden="true" />}
          {t.ddnsTokenSave}
        </button>
        {onDone && (
          <button type="button" onClick={onDone}>
            {t.cancel}
          </button>
        )}
      </div>
      <ResultLine message={message} />
    </form>
  );
}

function TokenCard({ send, reload }: { send: Send; reload: Reload }) {
  return (
    <section className="card" aria-labelledby="ddns-connect">
      <div className="listHead">
        <h2 id="ddns-connect">{t.ddnsConnect}</h2>
      </div>
      <div className="card-body">
        <TokenForm send={send} reload={reload} />
      </div>
    </section>
  );
}

function RecordState({ record: r }: { record: DNSRecord }) {
  const [tone, text] = !r.enabled ? ["", t.fwdOff] : !r.checkedAt ? ["", t.ddnsWaiting] : r.code ? ["hold", t.ddnsFailed] : ["on", t.ddnsOk];
  return (
    <>
      <span className={"pill " + tone}>
        <Dot />
        {text}
      </span>
      {r.enabled && r.code && <small className="adm-sub">{reason(r.code, r.detail)}</small>}
    </>
  );
}

function Records({ view, proxiedIPs, send, reload }: { view: View; proxiedIPs: Set<string>; send: Send; reload: Reload }) {
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState("");
  const [bulkBusy, setBulkBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [removing, setRemoving] = useState<DNSRecord | null>(null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [bulkRemoving, setBulkRemoving] = useState(false);
  const active = view.records.some((r) => r.enabled);
  const validIds = new Set(view.records.map((r) => r.id));
  const picked = view.records.filter((r) => selected.has(r.id));
  const allChecked = view.records.length > 0 && picked.length === view.records.length;
  const someChecked = picked.length > 0 && picked.length < view.records.length;
  const hasDisabledPicked = picked.some((r) => !r.enabled);
  const hasEnabledPicked = picked.some((r) => r.enabled);

  useEffect(() => {
    setSelected((prev) => {
      if (prev.size === 0) return prev;
      const next = new Set([...prev].filter((id) => validIds.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [view.records]);

  async function check() {
    setChecking(true);
    const result = await ddnsChange(send, "/check", { method: "POST" }, "");
    setChecking(false);
    const bad = result.ok && (result.body.records as DNSRecord[]).filter((r) => r.enabled && r.code).length;
    setMessage(!result.ok ? result.message : bad ? { text: fmt(t.ddnsCheckedBad, { n: bad }), failed: true } : { text: t.ddnsChecked, failed: false });
    await reload();
  }
  async function act(r: DNSRecord, init: RequestInit, done: string) {
    setBusy(r.id);
    const result = await ddnsChange(send, "/records/" + r.id, init, done);
    setBusy("");
    setMessage(result.message);
    await reload();
  }
  async function bulkToggle(enable: boolean) {
    const targets = picked.filter((r) => r.enabled !== enable);
    if (targets.length === 0) return;
    setBulkBusy(true);
    const { failedIds, message: msg } = await runBatch(
      targets,
      (r) => ddnsChange(send, "/records/" + r.id, json("PUT", { enabled: enable }), ""),
      enable ? t.ddnsBulkEnabled : t.ddnsBulkDisabled,
    );
    setBulkBusy(false);
    setMessage(msg);
    setSelected(failedIds);
    await reload();
  }
  async function bulkRemove() {
    const targets = [...picked];
    if (targets.length === 0) return;
    setBulkBusy(true);
    const { failedIds, message: msg } = await runBatch(targets, (r) => ddnsChange(send, "/records/" + r.id, { method: "DELETE" }, ""), t.ddnsBulkRemoved);
    setBulkBusy(false);
    setMessage(msg);
    setSelected(failedIds);
    await reload();
  }
  return (
    <section className="card reach-list" aria-labelledby="ddns-list">
      <div className="listHead">
        <h2 id="ddns-list">{t.ddnsRecords}</h2>
        <button type="button" disabled={checking || bulkBusy || !active || !view.tokenSet} onClick={() => void check()}>
          {checking && <span className="spinner" aria-hidden="true" />}
          {t.ddnsCheckNow}
        </button>
      </div>
      <div className="card-body adm-stack">
        <dl className="adm-facts fwd-facts">
          <div>
            <dt>{t.ddnsIPv4}</dt>
            <dd>{view.ipv4 || t.ddnsNotRead}</dd>
          </div>
          <div>
            <dt>{t.ddnsIPv6}</dt>
            <dd>{view.ipv6 || t.ddnsNotRead}</dd>
          </div>
          <div>
            <dt>{t.ddnsCheckedAt}</dt>
            <dd>{at(view.checkedAt)}</dd>
          </div>
          <div>
            <dt>{t.ddnsNextAt}</dt>
            <dd>{active && view.tokenSet ? at(view.nextAt) : "—"}</dd>
          </div>
        </dl>
        <ResultLine message={message} />
      </div>
      {picked.length > 0 && (
        <div className="ddns-bulk-bar" role="region" aria-label={fmt(t.ddnsSelectedCount, { n: picked.length })}>
          <span>{fmt(t.ddnsSelectedCount, { n: picked.length })}</span>
          <div className="ddns-bulk-actions">
            <button type="button" disabled={bulkBusy || !hasDisabledPicked} onClick={() => void bulkToggle(true)}>
              {t.fwdEnable}
            </button>
            <button type="button" disabled={bulkBusy || !hasEnabledPicked} onClick={() => void bulkToggle(false)}>
              {t.fwdDisable}
            </button>
            <button type="button" className="caution" disabled={bulkBusy} onClick={() => setBulkRemoving(true)}>
              {t.ddnsRemove}
            </button>
            <button type="button" disabled={bulkBusy} onClick={() => setSelected(new Set())}>
              {t.ddnsClearSelect}
            </button>
          </div>
        </div>
      )}
      {view.records.length === 0 ? (
        <p className="empty">{t.ddnsEmpty}</p>
      ) : (
        <table className="reach-table ddns-table">
          <thead>
            <tr>
              <th scope="col" className="col-name">
                <label className="ddns-col-head">
                  <input
                    type="checkbox"
                    checked={allChecked}
                    ref={(el) => {
                      if (el) el.indeterminate = someChecked;
                    }}
                    disabled={bulkBusy}
                    aria-label={t.ddnsSelectAll}
                    onChange={() => setSelected(allChecked ? new Set() : new Set(view.records.map((r) => r.id)))}
                  />
                  {t.ddnsDomain}
                </label>
              </th>
              <th scope="col" className="ddns-col-type">{t.netType}</th>
              <th scope="col" className="ddns-col-ip">{t.ddnsAddress}</th>
              <th scope="col" className="ddns-col-proxy">{t.ddnsProxyStatus}</th>
              <th scope="col">{t.wgState}</th>
              <th scope="col" className="ddns-col-time">{t.ddnsUpdatedAt}</th>
              <th scope="col" className="fwd-col-actions">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {view.records.map((r) => (
              <tr key={r.id}>
                <th scope="row" className="reach-title">
                  <div className="ddns-row-title">
                    <input
                      type="checkbox"
                      checked={selected.has(r.id)}
                      disabled={bulkBusy}
                      aria-label={fmt(t.ddnsSelectOne, { name: `${r.name} ${r.type}` })}
                      onChange={() => setSelected((prev) => toggleInSet(prev, r.id))}
                    />
                    <strong className="fwd-name">{r.name}</strong>
                  </div>
                </th>
                <td data-label={t.netType}>
                  <span className="ddns-existing-type">{r.type}</span>
                </td>
                <td data-label={t.ddnsAddress}>
                  <code className="fwd-address">{r.ip || "—"}</code>
                </td>
                <td className="reach-wide" data-label={t.ddnsProxyStatus}>
                  <ProxyStatus proxied={r.proxied} exposed={isIPExposed(r.ip, r.proxied, proxiedIPs)} />
                </td>
                <td className="reach-wide" data-label={t.wgState}>
                  <RecordState record={r} />
                </td>
                <td data-label={t.ddnsUpdatedAt}>{at(r.updatedAt)}</td>
                <td className="actions">
                  <div className="fwd-actions">
                    <button
                      type="button"
                      disabled={busy === r.id || bulkBusy}
                      aria-label={(r.enabled ? t.fwdDisable : t.fwdEnable) + " " + r.name + " " + r.type}
                      onClick={() => void act(r, json("PUT", { enabled: !r.enabled }), fmt(r.enabled ? t.ddnsPaused : t.ddnsResumed, { name: r.name }))}
                    >
                      {r.enabled ? t.fwdDisable : t.fwdEnable}
                    </button>
                    <button type="button" className="caution" disabled={busy === r.id || bulkBusy} aria-label={t.ddnsRemove + " " + r.name + " " + r.type} onClick={() => setRemoving(r)}>
                      {t.ddnsRemove}
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {removing && (
        <Confirm
          title={fmt(t.ddnsRemoveTitle, { name: removing.name })}
          label={t.ddnsRemove}
          onYes={() => {
            const r = removing;
            setRemoving(null);
            void act(r, { method: "DELETE" }, fmt(t.ddnsRemoved, { name: r.name }));
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.ddnsRemoveBody}</p>
        </Confirm>
      )}
      {bulkRemoving && (
        <Confirm
          title={fmt(t.ddnsBulkRemoveTitle, { n: picked.length })}
          label={t.ddnsRemove}
          onYes={() => {
            setBulkRemoving(false);
            void bulkRemove();
          }}
          onNo={() => setBulkRemoving(false)}
        >
          <p>{t.ddnsRemoveBody}</p>
          <ul className="ddns-confirm-list">
            {picked.map((r) => (
              <li key={r.id}>
                {r.name} ({r.type})
              </li>
            ))}
          </ul>
        </Confirm>
      )}
    </section>
  );
}

function AddRecord({
  managed,
  proxiedIPs,
  onZoneProxied,
  send,
  reload,
}: {
  managed: DNSRecord[];
  proxiedIPs: Set<string>;
  onZoneProxied: (ips: string[]) => void;
  send: Send;
  reload: Reload;
}) {
  const [zones, setZones] = useState<Zone[] | null>(null);
  const [zoneRecords, setZoneRecords] = useState<ZoneRecord[] | null>(null);
  const [zoneLoading, setZoneLoading] = useState(false);
  const [zoneError, setZoneError] = useState("");
  const [zoneTick, setZoneTick] = useState(0);
  const [selectedZone, setSelectedZone] = useState<Set<string>>(() => new Set());
  const [adopting, setAdopting] = useState(false);
  const [bulkBusy, setBulkBusy] = useState(false);
  const [bulkMessage, setBulkMessage] = useState(none);
  const [form, setForm] = useState({ zoneId: "", name: "", type: "A", proxied: false });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [existing, setExisting] = useState("");
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  useEffect(() => {
    void (async () => {
      const response = await fetch(api + "/zones").catch(() => null);
      const body = await response?.json().catch(() => ({}));
      if (!response?.ok) return setMessage({ text: reason(body?.error ?? "", body?.detail), failed: true });
      setZones(body.zones);
      setForm((f) => ({ ...f, zoneId: body.zones[0]?.id ?? "" }));
    })();
  }, []);
  useEffect(() => {
    setSelectedZone(new Set());
    setBulkMessage(none);
    if (!form.zoneId) {
      setZoneRecords(null);
      onZoneProxied([]);
      setZoneError("");
      setZoneLoading(false);
      return;
    }
    let cancelled = false;
    setZoneLoading(true);
    setZoneError("");
    void (async () => {
      const response = await fetch(`${api}/zones/${encodeURIComponent(form.zoneId)}/records`).catch(() => null);
      const body = await response?.json().catch(() => ({}));
      if (cancelled) return;
      setZoneLoading(false);
      if (!response?.ok) {
        setZoneRecords([]);
        onZoneProxied([]);
        setZoneError(reason(body?.error ?? "", body?.detail));
        return;
      }
      const list = Array.isArray(body.records) ? (body.records as ZoneRecord[]) : [];
      setZoneRecords(list);
      onZoneProxied(list.filter((r) => r.proxied && r.content).map((r) => r.content.trim().toLowerCase()));
    })();
    return () => {
      cancelled = true;
    };
  }, [form.zoneId, zoneTick]);
  const zone = zones?.find((z) => z.id === form.zoneId)?.name ?? "";
  const typed = form.name.trim().toLowerCase();
  const full = !typed || typed === "@" || typed === zone ? zone : typed.endsWith("." + zone) ? typed : typed + "." + zone;
  const isManagedRecord = (r: ZoneRecord) => managed.some((m) => m.name.toLowerCase() === r.name.toLowerCase() && m.type === r.type);
  const availableZone = (zoneRecords ?? []).filter((r) => !isManagedRecord(r));
  const pickedZone = availableZone.filter((r) => selectedZone.has(r.id));
  const allZoneChecked = availableZone.length > 0 && pickedZone.length === availableZone.length;
  const someZoneChecked = pickedZone.length > 0 && pickedZone.length < availableZone.length;

  useEffect(() => {
    setSelectedZone((prev) => {
      if (prev.size === 0) return prev;
      const availIds = new Set(availableZone.map((r) => r.id));
      const next = new Set([...prev].filter((id) => availIds.has(id)));
      return next.size === prev.size ? prev : next;
    });
  }, [zoneRecords, managed]);

  function shortRecordName(r: ZoneRecord) {
    const lowerName = r.name.toLowerCase();
    const lowerZone = zone.toLowerCase();
    return lowerName === lowerZone ? "@" : lowerName.endsWith("." + lowerZone) ? r.name.slice(0, r.name.length - zone.length - 1) : r.name;
  }

  function useZoneRecord(r: ZoneRecord) {
    setForm((f) => ({ ...f, name: shortRecordName(r), type: r.type, proxied: r.proxied }));
  }

  async function add(overwrite: boolean) {
    setBusy(true);
    const result = await ddnsChange(send, "/records", json("POST", { ...form, overwrite }), fmt(t.ddnsAdded, { name: full }));
    setBusy(false);
    if (!overwrite && result.body.error === "recordExists") return setExisting(result.body.detail);
    setMessage(result.message);
    if (!result.ok) return;
    set("name", "");
    setZoneTick((n) => n + 1);
    await reload();
  }

  async function bulkAdopt() {
    const targets = [...pickedZone];
    if (targets.length === 0) return;
    setBulkBusy(true);
    const { failedIds, message: msg } = await runBatch(
      targets,
      (r) => ddnsChange(send, "/records", json("POST", { zoneId: form.zoneId, name: shortRecordName(r), type: r.type, proxied: r.proxied, overwrite: true }), ""),
      t.ddnsBulkAdopted,
    );
    setBulkBusy(false);
    setBulkMessage(msg);
    setSelectedZone(failedIds);
    setZoneTick((n) => n + 1);
    await reload();
  }

  return (
    <section className="card reach-list" aria-labelledby="ddns-add">
      <div className="listHead">
        <h2 id="ddns-add">{t.ddnsAdd}</h2>
      </div>
      <form
        className="form-grid card-body"
        aria-labelledby="ddns-add"
        onSubmit={(event) => {
          event.preventDefault();
          void add(false);
        }}
      >
        <div className="field">
          <label htmlFor="ddns-name">{t.ddnsName}</label>
          <input id="ddns-name" spellCheck={false} autoCapitalize="off" autoComplete="off" placeholder="home" value={form.name} onChange={(e) => set("name", e.target.value)} aria-describedby="ddns-name-hint" />
          <small id="ddns-name-hint">{zone ? fmt(t.ddnsNameHint, { name: full }) : t.ddnsNameEmpty}</small>
        </div>
        <div className="field">
          <label htmlFor="ddns-zone">{t.ddnsZone}</label>
          <select id="ddns-zone" required disabled={!zones} value={form.zoneId} onChange={(e) => set("zoneId", e.target.value)}>
            {!zones && <option value="">{t.admLoading}</option>}
            {zones?.map((z) => (
              <option key={z.id} value={z.id}>
                {z.name}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor="ddns-type">{t.ddnsType}</label>
          <select id="ddns-type" value={form.type} onChange={(e) => set("type", e.target.value)}>
            <option value="A">{t.ddnsTypeA}</option>
            <option value="AAAA">{t.ddnsTypeAAAA}</option>
          </select>
        </div>
        <div className="field">
          <label className="check">
            <input type="checkbox" checked={form.proxied} onChange={(e) => set("proxied", e.target.checked)} aria-describedby="ddns-proxy-hint" />
            {t.ddnsProxy}
          </label>
          <small id="ddns-proxy-hint">{t.ddnsProxyHint}</small>
        </div>
        <div className="buttons wide">
          <button className="primary" disabled={busy || bulkBusy || !zones}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.ddnsAdd}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
      {form.zoneId && (
        <div className="ddns-existing" aria-live="polite">
          <div className="card-body ddns-existing-top">
            <div className="ddns-existing-head">
              <h3>{t.ddnsZoneRecords}</h3>
              <button type="button" disabled={zoneLoading || bulkBusy} onClick={() => setZoneTick((n) => n + 1)}>
                {zoneLoading && <span className="spinner" aria-hidden="true" />}
                {t.ddnsZoneRefresh}
              </button>
            </div>
            {pickedZone.length > 0 && (
              <div className="ddns-bulk-bar" role="region" aria-label={fmt(t.ddnsSelectedCount, { n: pickedZone.length })}>
                <span>{fmt(t.ddnsSelectedCount, { n: pickedZone.length })}</span>
                <div className="ddns-bulk-actions">
                  <button type="button" className="primary" disabled={bulkBusy} onClick={() => setAdopting(true)}>
                    {bulkBusy && <span className="spinner" aria-hidden="true" />}
                    {fmt(t.ddnsBulkAdopt, { n: pickedZone.length })}
                  </button>
                  <button type="button" disabled={bulkBusy} onClick={() => setSelectedZone(new Set())}>
                    {t.ddnsClearSelect}
                  </button>
                </div>
              </div>
            )}
            <ResultLine message={bulkMessage} />
            {zoneError ? (
              <p className="result warn">{zoneError}</p>
            ) : zoneLoading && !zoneRecords ? (
              <p className="ddns-existing-empty">{t.admLoading}</p>
            ) : (
              zoneRecords && zoneRecords.length === 0 && <p className="ddns-existing-empty">{t.ddnsZoneEmpty}</p>
            )}
          </div>
          {zoneRecords && zoneRecords.length > 0 && (
            <table className="reach-table ddns-zone-table">
              <thead>
                <tr>
                  <th scope="col" className="col-name">
                    {availableZone.length > 0 ? (
                      <label className="ddns-col-head">
                        <input
                          type="checkbox"
                          checked={allZoneChecked}
                          ref={(el) => {
                            if (el) el.indeterminate = someZoneChecked;
                          }}
                          disabled={bulkBusy}
                          aria-label={t.ddnsSelectAll}
                          onChange={() => setSelectedZone(allZoneChecked ? new Set() : new Set(availableZone.map((r) => r.id)))}
                        />
                        {t.ddnsDomain}
                      </label>
                    ) : (
                      t.ddnsDomain
                    )}
                  </th>
                  <th scope="col" className="ddns-col-type">{t.netType}</th>
                  <th scope="col" className="ddns-col-ip">{t.ddnsAddress}</th>
                  <th scope="col" className="ddns-col-proxy">{t.ddnsProxyStatus}</th>
                  <th scope="col" className="ddns-col-zone-actions">
                    <span className="sr-only">{t.actions}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {zoneRecords.map((r) => {
                  const isManaged = isManagedRecord(r);
                  return (
                    <tr key={r.id}>
                      <th scope="row" className="reach-title">
                        <div className="ddns-row-title">
                          {!isManaged && (
                            <input
                              type="checkbox"
                              checked={selectedZone.has(r.id)}
                              disabled={bulkBusy}
                              aria-label={fmt(t.ddnsSelectOne, { name: `${r.name} ${r.type}` })}
                              onChange={() => setSelectedZone((prev) => toggleInSet(prev, r.id))}
                            />
                          )}
                          <strong className="fwd-name">{r.name}</strong>
                        </div>
                      </th>
                      <td data-label={t.netType}>
                        <span className="ddns-existing-type">{r.type}</span>
                      </td>
                      <td data-label={t.ddnsAddress}>
                        <code className="ddns-existing-ip">{r.content}</code>
                      </td>
                      <td className="reach-wide" data-label={t.ddnsProxyStatus}>
                        <ProxyStatus proxied={r.proxied} exposed={isIPExposed(r.content, r.proxied, proxiedIPs)} />
                      </td>
                      <td className="actions">
                        <div className="fwd-actions">
                          {isManaged ? (
                            <span className="ddns-existing-managed">{t.ddnsZoneManaged}</span>
                          ) : (
                            <button type="button" disabled={bulkBusy} aria-label={`${t.ddnsZoneUse} ${r.name} ${r.type}`} onClick={() => useZoneRecord(r)}>
                              {t.ddnsZoneUse}
                            </button>
                          )}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </div>
      )}
      {existing && (
        <Confirm
          title={fmt(t.ddnsOverwriteTitle, { name: full })}
          label={t.ddnsOverwrite}
          onYes={() => {
            setExisting("");
            void add(true);
          }}
          onNo={() => setExisting("")}
        >
          <p>{fmt(t.ddnsOverwriteBody, { ip: existing })}</p>
        </Confirm>
      )}
      {adopting && (
        <Confirm
          title={fmt(t.ddnsBulkAdoptTitle, { n: pickedZone.length })}
          label={fmt(t.ddnsBulkAdopt, { n: pickedZone.length })}
          onYes={() => {
            setAdopting(false);
            void bulkAdopt();
          }}
          onNo={() => setAdopting(false)}
        >
          <p>{t.ddnsBulkAdoptBody}</p>
          <ul className="ddns-confirm-list">
            {pickedZone.map((r) => (
              <li key={r.id}>
                {r.name} ({r.type} · {r.content})
              </li>
            ))}
          </ul>
        </Confirm>
      )}
    </section>
  );
}

function Options({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [replacing, setReplacing] = useState(false);
  const [forgetting, setForgetting] = useState(false);
  async function run(path: string, init: RequestInit, done: string) {
    const result = await ddnsChange(send, path, init, done);
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="card" aria-labelledby="ddns-options">
      <div className="listHead">
        <h2 id="ddns-options">{t.settings}</h2>
      </div>
      <div className="card-body adm-stack">
        {replacing ? (
          <TokenForm send={send} reload={reload} onDone={() => setReplacing(false)} />
        ) : (
          <div className="ddns-options">
            <label>
              {t.ddnsInterval}
              <select value={view.intervalMinutes} onChange={(e) => void run("/interval", json("PUT", { minutes: Number(e.target.value) }), t.ddnsIntervalSaved)}>
                {view.intervals.map((n) => (
                  <option key={n} value={n}>
                    {fmt(t.ddnsMinutes, { n })}
                  </option>
                ))}
              </select>
            </label>
            <button type="button" onClick={() => setReplacing(true)}>
              {t.ddnsTokenReplace}
            </button>
            <button type="button" className="caution" onClick={() => setForgetting(true)}>
              {t.ddnsTokenForget}
            </button>
          </div>
        )}
        <ResultLine message={message} />
      </div>
      {forgetting && (
        <Confirm
          title={t.ddnsForgetTitle}
          label={t.ddnsTokenForget}
          onYes={() => {
            setForgetting(false);
            void run("/token", { method: "DELETE" }, "");
          }}
          onNo={() => setForgetting(false)}
        >
          <p>{t.ddnsForgetBody}</p>
        </Confirm>
      )}
    </section>
  );
}
