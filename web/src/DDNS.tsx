import { useEffect, useState, type FormEvent } from "react";
import { ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, json, useElevation, type Message, type Send } from "./Elevate";
import { fmt, t, locale } from "./i18n";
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
const reason = (code: string, detail?: string) => (ddnsMessages[code] ?? t.apiError) + (detail ? `（${detail}）` : "");

async function ddnsChange(send: Send, path: string, init: RequestInit, done: string) {
  const result = await change(send, api + path, init, ddnsMessages, done);
  if (result.message.failed && result.body.error) result.message.text = reason(result.body.error, result.body.detail);
  return result;
}

export function DDNS() {
  const { data, failed, reload } = usePoll<View>(api, 5000);
  const { send, dialog } = useElevation();
  return (
    <main id="ddns" tabIndex={-1}>
      <PageHeader title={t.ddns}>
        <small>{t.ddnsHint}</small>
      </PageHeader>
      {failed && <Notice role="status">{data ? t.fwdStale : t.apiError}</Notice>}
      {data ? (
        <>
          {!data.tokenSet && <TokenCard send={send} reload={reload} />}
          {(data.tokenSet || data.records.length > 0) && <Records view={data} send={send} reload={reload} />}
          {data.tokenSet && <AddRecord managed={data.records} send={send} reload={reload} />}
          {data.tokenSet && <Options view={data} send={send} reload={reload} />}
        </>
      ) : (
        !failed && <p className="result">{t.admLoading}</p>
      )}
      {dialog}
    </main>
  );
}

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

function Records({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [checking, setChecking] = useState(false);
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState(none);
  const [removing, setRemoving] = useState<DNSRecord | null>(null);
  const active = view.records.some((r) => r.enabled);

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
  return (
    <section className="card reach-list" aria-labelledby="ddns-list">
      <div className="listHead">
        <h2 id="ddns-list">{t.ddnsRecords}</h2>
        <button type="button" disabled={checking || !active || !view.tokenSet} onClick={() => void check()}>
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
      {view.records.length === 0 ? (
        <p className="empty">{t.ddnsEmpty}</p>
      ) : (
        <table className="reach-table ddns-table">
          <thead>
            <tr>
              <th scope="col" className="col-name">{t.ddnsDomain}</th>
              <th scope="col" className="ddns-col-type">{t.netType}</th>
              <th scope="col">{t.ddnsAddress}</th>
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
                  <strong className="fwd-name">{r.name}</strong>
                  {r.proxied && <small className="adm-sub">{t.ddnsProxied}</small>}
                </th>
                <td data-label={t.netType}>{r.type}</td>
                <td data-label={t.ddnsAddress}>
                  <code className="fwd-address">{r.ip || "—"}</code>
                </td>
                <td className="reach-wide" data-label={t.wgState}>
                  <RecordState record={r} />
                </td>
                <td data-label={t.ddnsUpdatedAt}>{at(r.updatedAt)}</td>
                <td className="actions">
                  <div className="fwd-actions">
                    <button
                      type="button"
                      disabled={busy === r.id}
                      aria-label={(r.enabled ? t.fwdDisable : t.fwdEnable) + " " + r.name + " " + r.type}
                      onClick={() => void act(r, json("PUT", { enabled: !r.enabled }), fmt(r.enabled ? t.ddnsPaused : t.ddnsResumed, { name: r.name }))}
                    >
                      {r.enabled ? t.fwdDisable : t.fwdEnable}
                    </button>
                    <button type="button" className="caution" disabled={busy === r.id} aria-label={t.ddnsRemove + " " + r.name + " " + r.type} onClick={() => setRemoving(r)}>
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
    </section>
  );
}

function AddRecord({ managed, send, reload }: { managed: DNSRecord[]; send: Send; reload: Reload }) {
  const [zones, setZones] = useState<Zone[] | null>(null);
  const [zoneRecords, setZoneRecords] = useState<ZoneRecord[] | null>(null);
  const [zoneLoading, setZoneLoading] = useState(false);
  const [zoneError, setZoneError] = useState("");
  const [zoneTick, setZoneTick] = useState(0);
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
    if (!form.zoneId) {
      setZoneRecords(null);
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
        setZoneError(reason(body?.error ?? "", body?.detail));
        return;
      }
      setZoneRecords(Array.isArray(body.records) ? (body.records as ZoneRecord[]) : []);
    })();
    return () => {
      cancelled = true;
    };
  }, [form.zoneId, zoneTick]);
  const zone = zones?.find((z) => z.id === form.zoneId)?.name ?? "";
  const typed = form.name.trim().toLowerCase();
  const full = !typed || typed === "@" || typed === zone ? zone : typed.endsWith("." + zone) ? typed : typed + "." + zone;

  function useZoneRecord(r: ZoneRecord) {
    const lowerName = r.name.toLowerCase();
    const lowerZone = zone.toLowerCase();
    const shortName = lowerName === lowerZone ? "@" : lowerName.endsWith("." + lowerZone) ? r.name.slice(0, r.name.length - zone.length - 1) : r.name;
    setForm((f) => ({ ...f, name: shortName, type: r.type, proxied: r.proxied }));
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
  return (
    <section className="card" aria-labelledby="ddns-add">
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
          <button className="primary" disabled={busy || !zones}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.ddnsAdd}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
      {form.zoneId && (
        <div className="card-body ddns-existing" aria-live="polite">
          <div className="ddns-existing-head">
            <h3>{t.ddnsZoneRecords}</h3>
            <button type="button" disabled={zoneLoading} onClick={() => setZoneTick((n) => n + 1)}>
              {zoneLoading && <span className="spinner" aria-hidden="true" />}
              {t.ddnsZoneRefresh}
            </button>
          </div>
          {zoneError ? (
            <p className="result warn">{zoneError}</p>
          ) : zoneLoading && !zoneRecords ? (
            <p className="ddns-existing-empty">{t.admLoading}</p>
          ) : zoneRecords && zoneRecords.length === 0 ? (
            <p className="ddns-existing-empty">{t.ddnsZoneEmpty}</p>
          ) : (
            zoneRecords && (
              <ul className="ddns-existing-list">
                {zoneRecords.map((r) => {
                  const isManaged = managed.some((m) => m.name.toLowerCase() === r.name.toLowerCase() && m.type === r.type);
                  return (
                    <li key={r.id}>
                      <div className="ddns-existing-main">
                        <strong className="ddns-existing-name">{r.name}</strong>
                        <span className="ddns-existing-type">{r.type}</span>
                        <code className="ddns-existing-ip">{r.content}</code>
                        {r.proxied && <small className="ddns-existing-proxy">{t.ddnsProxied}</small>}
                      </div>
                      {isManaged ? (
                        <span className="ddns-existing-managed">{t.ddnsZoneManaged}</span>
                      ) : (
                        <button type="button" aria-label={`${t.ddnsZoneUse} ${r.name} ${r.type}`} onClick={() => useZoneRecord(r)}>
                          {t.ddnsZoneUse}
                        </button>
                      )}
                    </li>
                  );
                })}
              </ul>
            )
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
