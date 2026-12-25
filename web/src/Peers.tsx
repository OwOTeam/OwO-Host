import { useEffect, useId, useState, type FormEvent } from "react";
import { Modal } from "./adminUi";
import { Bar, levelOf } from "./charts";
import { Confirm } from "./Confirm";
import { change, json, PasswordDialog, useElevation, type Send } from "./Elevate";
import { bytes, percent } from "./format";
import { fmt, t, locale } from "./i18n";
import { usePoll } from "./poll";
import { notify, Outcome, type Report } from "./toast";
import { Clip, CopyButton, Dot, Notice, PageHeader } from "./ui";
import "./peers.css";

interface Status {
  name: string;
  version: string;
  cpu: number | null;
  memory: number | null;
  disk: number | null;
  diskPath?: string;
  gpus: { name: string; memoryUsed: number; memoryTotal: number }[];
  vms: { name: string; power: string }[];
  alerts: { severity: string; title: string }[];
  cockpit?: string;
}
export interface Peer {
  id: string;
  name: string;
  url: string;
  fingerprint: string;
  pairedAt: string;
  lastSeen?: string;
  online: boolean;
  status?: Status;
  /** The peer shows this certificate, which is not trusted yet. */
  newFingerprint?: string;
}
interface Message {
  id: string;
  peerId: string;
  peerName: string;
  from: string;
  text: string;
  at: string;
  incoming: boolean;
  read: boolean;
}
interface Answer {
  enabled: boolean;
  self: { name: string; url: string; fingerprint: string };
  peers: Peer[];
  messages: Message[];
  unread: number;
  found: { name: string; url: string; fingerprint: string }[];
  codeActive: boolean;
  codeUntil?: string;
}

const errors = {
  wrongCode: t.prErrCode,
  invalid: t.prErrInvalid,
  samePanel: t.prErrSame,
  unreachable: t.prErrUnreachable,
  refused: t.prErrRefused,
  tooFast: t.prErrTooFast,
  certChanged: t.prErrChanged,
  certMismatch: t.prErrMismatch,
  notFound: t.prErrGone,
  peersOff: t.prOff,
  saveFailed: t.prErrSave,
};
const grouped = (fp: string) => fp.replace(/(.{4})/g, "$1 ").trim();
const short = (fp: string) => grouped(fp.slice(0, 16));
const time = (s?: string) => (s ? new Date(s).toLocaleString(locale) : "—");

/** A whole fingerprint, broken into the same lines wherever two of them are compared. */
function Fingerprint({ fp }: { fp: string }) {
  return <code className="pr-code-inline pr-fp">{grouped(fp)}</code>;
}

function Gauge({ label, value, unavailable }: { label: string; value: number | null; unavailable?: boolean }) {
  return (
    <div className="pr-gauge">
      <span>{label}</span>
      <strong>{unavailable ? "N/A" : value == null ? "—" : percent(value)}</strong>
      {!unavailable && value != null && <Bar percent={value} label={label} level={levelOf(value)} />}
    </div>
  );
}

function PeerCard({ peer, onMessage, onRemove, onAccept }: { peer: Peer; onMessage: () => void; onRemove: () => void; onAccept: () => void }) {
  const id = useId();
  const s = peer.status;
  const offline = !peer.online;
  const running = s?.vms.filter((v) => v.power === "poweredOn").length ?? 0;
  return (
    <section className="card pr-peer" aria-labelledby={id}>
      <div className="listHead pr-head">
        <h3 id={id}>{peer.name}</h3>
        <span className={"pill " + (peer.online ? "on" : "hold")}>
          <Dot />
          {peer.online ? t.prOnline : peer.newFingerprint ? t.prChanged : t.prOffline}
        </span>
        <div className="buttons pr-actions">
          {peer.online ? (
            <a className="button" href={peer.url} target="_blank" rel="noreferrer">
              {t.prOpen}
            </a>
          ) : (
            <button type="button" disabled>
              {t.prOpen}
            </button>
          )}
          {s?.cockpit &&
            (peer.online ? (
              <a className="button" href={s.cockpit} target="_blank" rel="noreferrer">
                {t.cockpitOpen}
              </a>
            ) : (
              <button type="button" disabled>
                {t.cockpitOpen}
              </button>
            ))}
          <button type="button" disabled={offline} onClick={onMessage}>
            {t.prMessage}
          </button>
          {!peer.newFingerprint && (
            <button type="button" onClick={onRemove}>
              {t.prUnpair}
            </button>
          )}
        </div>
      </div>
      {peer.newFingerprint && (
        <div className="notice pr-changed">
          <p>{t.prChangedBody}</p>
          <div className="buttons">
            <button type="button" onClick={onAccept}>
              {t.prAccept}
            </button>
            <button type="button" onClick={onRemove}>
              {t.prUnpair}
            </button>
          </div>
        </div>
      )}
      {s ? (
        <div className="pr-body">
          <div className="pr-col">
            <h4>{t.prResources}</h4>
            <div className="pr-gauges">
              <Gauge label={t.cpuUsage} value={offline ? null : s.cpu} unavailable={offline} />
              <Gauge label={t.memoryUsage} value={offline ? null : s.memory} unavailable={offline} />
              <Gauge label={fmt(t.prDisk, { path: s.diskPath ?? "" })} value={offline ? null : s.disk} unavailable={offline} />
              {s.gpus.map((g) => (
                <Gauge key={g.name} label={fmt(t.gpuMeter, { name: g.name })} value={!offline && g.memoryTotal ? (100 * g.memoryUsed) / g.memoryTotal : null} unavailable={offline} />
              ))}
            </div>
          </div>
          <div className="pr-col">
            <h4>{fmt(t.prVMs, { running, total: s.vms.length })}</h4>
            {s.vms.length > 0 && (
              <ul className="pr-vms">
                {s.vms.map((v) => (
                  <li key={v.name} className={v.power === "poweredOn" ? "on" : undefined}>
                    <Dot />
                    <Clip text={v.name} />
                  </li>
                ))}
              </ul>
            )}
            <h4>{t.prAlerts}</h4>
            {s.alerts.length > 0 ? (
              <ul className="pr-alerts">
                {s.alerts.map((a) => (
                  <li key={a.title} className={a.severity}>
                    {a.title}
                  </li>
                ))}
              </ul>
            ) : (
              <p className="pr-muted">{t.prNoAlerts}</p>
            )}
          </div>
        </div>
      ) : (
        <p className="pr-body pr-muted">{t.prWaiting}</p>
      )}
      <p className="pr-foot">
        <Clip text={[peer.url, s?.version, fmt(t.prLastSeen, { time: time(peer.lastSeen) }), fmt(t.prFingerprint, { fp: short(peer.fingerprint) })].filter(Boolean).join(" · ")} />
      </p>
    </section>
  );
}

interface Found {
  name?: string;
  url: string;
  fingerprint: string;
}
/** The second step of pairing: the code goes only to the certificate compared here. */
function PairDialog({ found, send, onDone }: { found: Found; send: Send; onDone: (name?: string) => void }) {
  const id = useId();
  const [code, setCode] = useState("");
  const [same, setSame] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  async function pair(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    const result = await change(send, "/api/v1/peers", json("POST", { url: found.url, fingerprint: found.fingerprint, code: code.trim() }), errors, "");
    setBusy(false);
    if (result.ok) onDone((result.body as { name: string }).name);
    else setMessage(result.message);
  }
  return (
    <Modal title={fmt(t.prPairWith, { name: found.name ?? found.url.replace("https://", "") })} onClose={() => onDone()}>
      <form className="pr-steps" onSubmit={pair}>
        <section aria-labelledby={id + "compare"}>
          <h4 id={id + "compare"}>{t.prStepCompare}</h4>
          <p>{t.prCompareWhere}</p>
          <Fingerprint fp={found.fingerprint} />
          <p className="pr-muted">{t.prCompareNo}</p>
          <label className="check">
            <input type="checkbox" required checked={same} onChange={(e) => setSame(e.target.checked)} />
            {t.prCompareYes}
          </label>
        </section>
        <section aria-labelledby={id + "code"}>
          <h4 id={id + "code"}>{t.prStepCode}</h4>
          <div className="field">
            <label htmlFor={id + "given"}>{t.prCode}</label>
            <input id={id + "given"} required spellCheck={false} autoComplete="off" maxLength={16} value={code} onChange={(e) => setCode(e.target.value)} aria-describedby={id + "where"} />
            <small id={id + "where"}>{t.prCodeWhere}</small>
          </div>
        </section>
        <Outcome report={message} />
        <div className="buttons">
          <button type="button" onClick={() => onDone()}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {t.prPair}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Other OwO! Host panels on the network: pair with a code, then see their status read-only. */
export function Peers() {
  const id = useId();
  const { data, failed, reload } = usePoll<Answer>("/api/v1/peers", 10000);
  const { send, dialog } = useElevation();
  const [code, setCode] = useState<{ code: string; until: string } | null>(null);
  const [address, setAddress] = useState("");
  const [checked, setChecked] = useState<Found | null>(null);
  const [checking, setChecking] = useState<Report>({ text: "", failed: false });
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState<Peer | null>(null);
  const [accepting, setAccepting] = useState<Peer | null>(null);
  const [writing, setWriting] = useState<Peer | null>(null);
  const [text, setText] = useState("");

  useEffect(() => {
    if (data?.unread) void fetch("/api/v1/peers/read", { method: "POST" });
  }, [data?.unread]);

  async function run(url: string, method: string, body: unknown, done: string) {
    setBusy(true);
    const result = await change(send, url, json(method, body), errors, done);
    setBusy(false);
    if (result.message.text) notify(result.message.text, result.message.failed);
    await reload();
    return result;
  }
  async function makeCode() {
    const result = await run("/api/v1/peers/code", "POST", {}, "");
    if (result.ok) setCode(result.body as { code: string; until: string });
  }
  /** Reads the certificate at an address; one found on the network has to show the one it announced. */
  async function check(url: string, found?: Found) {
    setBusy(true);
    setChecking({ text: t.prChecking, failed: false, busy: true });
    const result = await change(send, "/api/v1/peers/check", json("POST", { url, fingerprint: found?.fingerprint }), errors, "");
    setBusy(false);
    setChecking(result.message);
    if (result.ok) setChecked({ ...(result.body as Found), name: found?.name });
  }
  async function paired(name?: string) {
    setChecked(null);
    if (name === undefined) return;
    notify(fmt(t.prPaired, { name }));
    setAddress("");
    await reload();
  }
  function write(to: Peer) {
    setText(""); // what was meant for another node stays out of this message
    setWriting(to);
  }
  async function sendMessage(e: FormEvent) {
    e.preventDefault();
    if (!writing) return;
    const result = await run(`/api/v1/peers/${writing.id}/messages`, "POST", { text }, fmt(t.prSent, { name: writing.name }));
    if (result.ok) setWriting(null);
  }

  const codeShown = code && data?.codeActive ? code : null;
  return (
    <main id="peers" tabIndex={-1}>
      <PageHeader title={t.peers}>
        <small>{t.prIntro}</small>
      </PageHeader>
      {!data && <Notice role="status">{failed ? t.apiError : t.prLoading}</Notice>}
      {data && !data.enabled && <Notice>{t.prOff}</Notice>}
      {data?.enabled && (
        <>
          <section className="card" aria-labelledby={id + "self"}>
            <div className="listHead">
              <h2 id={id + "self"}>{t.prSelf}</h2>
            </div>
            <div className="card-body pr-self">
              <dl className="pr-facts">
                <div>
                  <dt>{t.prSelfName}</dt>
                  <dd>
                    <strong>{data.self.name}</strong>
                  </dd>
                </div>
                <div>
                  <dt>{t.prSelfAddress}</dt>
                  <dd className="pr-url">
                    <code className="pr-code-inline">{data.self.url}</code>
                    <CopyButton text={data.self.url} label={t.prCopyAddress} />
                  </dd>
                </div>
                <div>
                  <dt>{t.prSelfFingerprint}</dt>
                  <dd>
                    <Fingerprint fp={data.self.fingerprint} />
                  </dd>
                </div>
              </dl>
              <div className="pr-pair-bar">
                {codeShown ? (
                  <div className="pr-code" role="status">
                    <span>{t.prCodeIs}</span>
                    <strong>{codeShown.code}</strong>
                    <small>{fmt(t.prCodeUntil, { time: new Date(codeShown.until).toLocaleTimeString(locale) })}</small>
                    <small>{t.prCodeCompare}</small>
                  </div>
                ) : (
                  <p className="pr-muted">{t.prCodeHint}</p>
                )}
                <div className="buttons pr-pair-actions">
                  <button disabled={busy} onClick={makeCode}>
                    {codeShown ? t.prNewCode : t.prMakeCode}
                  </button>
                </div>
              </div>
            </div>
          </section>

          <section className="card" aria-labelledby={id + "add"}>
            <div className="listHead">
              <h2 id={id + "add"}>{t.prAdd}</h2>
            </div>
            <form
              className="card-body form-grid"
              onSubmit={(e) => {
                e.preventDefault();
                void check(address.trim());
              }}
              aria-labelledby={id + "add"}
            >
              {data.found.length > 0 ? (
                <ul className="wide pr-found">
                  {data.found.map((f) => (
                    <li key={f.url + f.fingerprint}>
                      <Clip text={`${f.name} · ${f.url} · ${short(f.fingerprint)}`} />
                      <button type="button" disabled={busy} aria-label={t.prUse + " · " + f.name} onClick={() => void check(f.url, f)}>
                        {t.prUse}
                      </button>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="wide pr-muted">{t.prNoneFound}</p>
              )}
              <div className="field">
                <label htmlFor={id + "url"}>{t.prAddress}</label>
                <input id={id + "url"} required spellCheck={false} placeholder="https://192.168.0.5:8780" value={address} onChange={(e) => setAddress(e.target.value)} />
              </div>
              <div className="buttons wide">
                <button type="submit" className="primary" disabled={busy}>
                  {t.prNext}
                </button>
              </div>
              <Outcome report={checking} className="result wide" />
            </form>
          </section>

          <section aria-labelledby={id + "list"}>
            <h2 id={id + "list"} className="pr-title">
              {fmt(t.prList, { n: data.peers.length })}
            </h2>
            {data.peers.length === 0 ? (
              <p className="pr-muted">{t.prNone}</p>
            ) : (
              <div className="pr-grid">
                {data.peers.map((p) => (
                  <PeerCard key={p.id} peer={p} onMessage={() => write(p)} onRemove={() => setRemoving(p)} onAccept={() => setAccepting(p)} />
                ))}
              </div>
            )}
          </section>

          <section className="card" aria-labelledby={id + "msgs"}>
            <div className="listHead">
              <h2 id={id + "msgs"}>{t.prMessages}</h2>
            </div>
            {data.messages.length === 0 ? (
              <p className="card-body pr-muted">{t.prNoMessages}</p>
            ) : (
              <ul className="card-body pr-messages">
                {data.messages.map((m) => (
                  <li key={m.id} className={m.incoming && !m.read ? "unread" : undefined}>
                    <small>
                      {fmt(m.incoming ? t.prFrom : t.prTo, { peer: m.peerName, user: m.from })} · {time(m.at)}
                    </small>
                    <p>{m.text}</p>
                  </li>
                ))}
              </ul>
            )}
          </section>
        </>
      )}
      {checked && <PairDialog found={checked} send={send} onDone={(name) => void paired(name)} />}
      {writing && (
        <Modal title={fmt(t.prWriteTo, { name: writing.name })} onClose={() => setWriting(null)}>
          <form onSubmit={sendMessage}>
            <div className="field">
              <label htmlFor={id + "text"}>{t.prText}</label>
              <textarea id={id + "text"} autoFocus required maxLength={1000} rows={4} value={text} onChange={(e) => setText(e.target.value)} />
            </div>
            <div className="buttons">
              <button type="button" onClick={() => setWriting(null)}>
                {t.cancel}
              </button>
              <button className="primary" disabled={busy || !text.trim()}>
                {t.prSend}
              </button>
            </div>
          </form>
        </Modal>
      )}
      {removing && (
        <Confirm
          title={fmt(t.prUnpairTitle, { name: removing.name })}
          label={t.prUnpair}
          onYes={() => {
            const p = removing;
            setRemoving(null);
            void run("/api/v1/peers/" + p.id, "DELETE", {}, fmt(t.prUnpaired, { name: p.name }));
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{removing.online ? t.prUnpairBody : t.prUnpairOffline}</p>
        </Confirm>
      )}
      {accepting && (
        <PasswordDialog
          title={fmt(t.prAcceptTitle, { name: accepting.name })}
          label={t.prAccept}
          errors={errors}
          request={(password) => fetch(`/api/v1/peers/${accepting.id}/certificate`, json("POST", { fingerprint: accepting.newFingerprint, password }))}
          onDone={(ok) => {
            if (ok) notify(fmt(t.prAccepted, { name: accepting.name }));
            setAccepting(null);
            void reload();
          }}
        >
          <p>{t.prAcceptBody}</p>
          <dl className="pr-compare">
            <dt>{t.prOldFingerprint}</dt>
            <dd>
              <Fingerprint fp={accepting.fingerprint} />
            </dd>
            <dt>{t.prNewFingerprint}</dt>
            <dd>
              <Fingerprint fp={accepting.newFingerprint ?? ""} />
            </dd>
          </dl>
        </PasswordDialog>
      )}
      {dialog}
    </main>
  );
}
