import { Fragment, useEffect, useRef, useState, type FormEvent } from "react";
import { ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, json, useElevation, type Message, type Send } from "./Elevate";
import { failure } from "./failure";
import { bytes } from "./format";
import { Icon } from "./Icon";
import { fmt, t, locale } from "./i18n";
import { usePoll } from "./poll";
import { Dot, Notice, PageHeader } from "./ui";
import "./admin.css";
import "./reach.css";

interface Client {
  address: string;
  since: string;
  up: number;
  down: number;
}
export interface Forward {
  id: string;
  name: string;
  protocol: "tcp" | "udp";
  listenIp: string;
  listenPort: number;
  targetIp: string;
  targetPort: number;
  enabled: boolean;
  listenCode: string;
  listeningSince: string | null;
  targetCode: string;
  targetCheckedAt: string | null;
  active: number;
  connections: number;
  failed: number;
  refused: number;
  up: number;
  down: number;
  lastActiveAt: string | null;
  clients: Client[];
}
interface View {
  addresses: { ip: string; interface: string }[];
  defaultAddress: string;
  forwards: Forward[];
}
interface Check {
  listen: string;
  process?: string;
  target: string;
}
type Rate = { up: number; down: number };

const everyAddress = "0.0.0.0";
const none: Message = { text: "", failed: false };
const when = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
const at = (time: string | null) => (time ? when.format(new Date(time)) : "—");
export const endpoint = (ip: string, port: number) => (ip.includes(":") ? `[${ip}]` : ip) + ":" + port;
export const forwardName = (f: Forward) => f.name || `${f.protocol.toUpperCase()} ${f.listenPort}`;

/** Why something about a forward did not work, also for the journal. */
export const forwardMessages: Record<string, string> = {
  invalid: t.fwdErrInvalid,
  listenAddress: t.fwdErrListenAddress,
  targetAddress: t.fwdErrTargetAddress,
  ownAddress: t.fwdErrOwnAddress,
  duplicate: t.fwdErrDuplicate,
  portInUse: t.fwdErrPortInUse,
  needsPrivilege: t.fwdErrPrivilege,
  addressMissing: t.fwdErrAddressMissing,
  listenFailed: t.fwdErrListen,
  targetClosed: t.fwdErrClosed,
  targetUnreachable: t.fwdErrUnreachable,
  targetUnknown: t.fwdTargetUnknown,
  tooMany: t.fwdErrTooMany,
  notFound: t.fwdErrNotFound,
  saveFailed: t.opSaveFailed,
};
export const forwardFailure = (code: string, process?: string) =>
  code === "portInUse" && process ? fmt(t.fwdErrPortInUseBy, { process }) : failure(code, forwardMessages);

/** Bytes per second for each forward, from the last two answers. */
function useRates(view: View | null, time: number) {
  const last = useRef<{ time: number; forwards: Forward[] } | null>(null);
  const [rates, setRates] = useState<Record<string, Rate>>({});
  useEffect(() => {
    if (!view) return;
    const before = last.current;
    last.current = { time, forwards: view.forwards };
    if (!before || time - before.time < 500) return;
    const seconds = (time - before.time) / 1000;
    const next: Record<string, Rate> = {};
    for (const f of view.forwards) {
      const old = before.forwards.find((x) => x.id === f.id);
      if (old) next[f.id] = { up: Math.max(0, f.up - old.up) / seconds, down: Math.max(0, f.down - old.down) / seconds };
    }
    setRates(next);
  }, [view, time]);
  return rates;
}

export function Forwards() {
  const { data, at: time, failed, reload } = usePoll<View>("/api/v1/forwards", 2000);
  const { send, dialog } = useElevation();
  const rates = useRates(data, time);
  const [open, setOpen] = useState<string[]>([]);
  const [message, setMessage] = useState(none);
  const toggle = (id: string) => setOpen((ids) => (ids.includes(id) ? ids.filter((x) => x !== id) : [...ids, id]));
  return (
    <main id="forwards" tabIndex={-1}>
      <PageHeader title={t.forwards}>
        <small>{t.fwdHint}</small>
      </PageHeader>
      {failed && <Notice role="status">{data ? t.fwdStale : t.apiError}</Notice>}
      {data ? (
        <>
          <section className="card reach-list" aria-labelledby="fwd-list">
            <div className="listHead">
              <h2 id="fwd-list">{t.fwdList}</h2>
              <ResultLine message={message} />
            </div>
            {data.forwards.length === 0 ? (
              <p className="empty">{t.fwdEmpty}</p>
            ) : (
              <table className="reach-table">
                <thead>
                  <tr>
                    <th scope="col" className="col-name">{t.fwdName}</th>
                    <th scope="col">{t.fwdListen}</th>
                    <th scope="col">{t.fwdTarget}</th>
                    <th scope="col" className="num fwd-col-active">{t.fwdActive}</th>
                    <th scope="col" className="num fwd-col-traffic">{t.fwdTraffic}</th>
                    <th scope="col" className="fwd-col-actions">
                      <span className="sr-only">{t.actions}</span>
                    </th>
                  </tr>
                </thead>
                <tbody>
                  {data.forwards.map((f) => (
                    <Row key={f.id} forward={f} rate={rates[f.id]} open={open.includes(f.id)} onToggle={() => toggle(f.id)} send={send} reload={reload} onMessage={setMessage} />
                  ))}
                </tbody>
              </table>
            )}
          </section>
          <AddForward view={data} send={send} reload={reload} />
        </>
      ) : (
        !failed && <p className="result">{t.admLoading}</p>
      )}
      {dialog}
    </main>
  );
}

function ListenState({ forward: f }: { forward: Forward }) {
  if (!f.enabled) return <Pill text={t.fwdOff} />;
  if (f.listenCode) return <Pill tone="hold" text={t.fwdListenFailed} detail={forwardFailure(f.listenCode)} />;
  return <Pill tone="on" text={t.fwdListening} />;
}

function TargetState({ forward: f }: { forward: Forward }) {
  if (!f.enabled) return <Pill text={t.fwdOff} />;
  if (!f.targetCheckedAt) return <Pill text={t.fwdChecking} />;
  if (f.targetCode === "targetUnknown") return <Pill text={t.fwdUnknown} detail={t.fwdTargetUnknown} />;
  if (f.targetCode) return <Pill tone="hold" text={t.fwdTargetFailed} detail={forwardFailure(f.targetCode)} />;
  return <Pill tone="on" text={t.fwdForwarding} />;
}

function Pill({ tone = "", text, detail }: { tone?: "" | "on" | "hold"; text: string; detail?: string }) {
  return (
    <>
      <span className={"pill " + tone}>
        <Dot />
        {text}
      </span>
      {detail && <small className="adm-sub">{detail}</small>}
    </>
  );
}

function Row({ forward: f, rate, open, onToggle, send, reload, onMessage }: {
  forward: Forward;
  rate?: Rate;
  open: boolean;
  onToggle: () => void;
  send: Send;
  reload: () => Promise<void>;
  onMessage: (m: Message) => void;
}) {
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const url = "/api/v1/forwards/" + f.id;
  const name = forwardName(f);
  async function run(init: RequestInit, done: string) {
    setBusy(true);
    const result = await change(send, url, init, forwardMessages, done);
    setBusy(false);
    if (result.message.failed && result.body.error) result.message.text = forwardFailure(result.body.error, result.body.process);
    onMessage(result.message);
    await reload();
  }
  return (
    <Fragment>
      <tr className={"row" + (open ? " open" : "")}>
        <th scope="row" className="reach-title">
          <button className="vm-toggle" type="button" aria-expanded={open} aria-label={fmt(t.fwdDetailsOf, { name })} onClick={onToggle}>
            <Icon name="chevron" />
          </button>
          <strong className="fwd-name">{name}</strong>
        </th>
        <td className="reach-wide" data-label={t.fwdListen}>
          <code className="fwd-address">{f.protocol.toUpperCase() + " " + endpoint(f.listenIp, f.listenPort)}</code>
          <ListenState forward={f} />
        </td>
        <td className="reach-wide" data-label={t.fwdTarget}>
          <code className="fwd-address">{endpoint(f.targetIp, f.targetPort)}</code>
          <TargetState forward={f} />
        </td>
        <td className="num" data-label={t.fwdActive}>{f.active}</td>
        <td className="num" data-label={t.fwdTraffic}>
          <Traffic up={f.up} down={f.down} />
        </td>
        <td className="actions">
          <div className="fwd-actions">
            <button
              type="button"
              disabled={busy}
              aria-label={(f.enabled ? t.fwdDisable : t.fwdEnable) + " " + name}
              onClick={() => void run(json("PUT", { enabled: !f.enabled }), fmt(f.enabled ? t.fwdDisabled : t.fwdEnabled, { name }))}
            >
              {f.enabled ? t.fwdDisable : t.fwdEnable}
            </button>
            <button type="button" className="caution" disabled={busy} aria-label={t.netRemove + " " + name} onClick={() => setRemoving(true)}>
              {t.netRemove}
            </button>
          </div>
          {removing && (
            <Confirm
              title={fmt(t.fwdRemoveTitle, { name })}
              label={t.netRemove}
              onYes={() => {
                setRemoving(false);
                void run({ method: "DELETE" }, fmt(t.fwdRemoved, { name }));
              }}
              onNo={() => setRemoving(false)}
            >
              <p>{f.active ? fmt(t.fwdRemoveActive, { n: f.active }) : t.fwdRemoveBody}</p>
            </Confirm>
          )}
        </td>
      </tr>
      {open && (
        <tr className="reach-detail">
          <td className="detail" colSpan={6}>
            <Details forward={f} rate={rate} name={name} reload={reload} />
          </td>
        </tr>
      )}
    </Fragment>
  );
}

function Traffic({ up, down }: { up: number; down: number }) {
  return (
    <>
      <span className="fwd-line">{fmt(t.fwdUpValue, { n: bytes(up) })}</span>
      <span className="fwd-line">{fmt(t.fwdDownValue, { n: bytes(down) })}</span>
    </>
  );
}

function Details({ forward: f, rate, name, reload }: { forward: Forward; rate?: Rate; name: string; reload: () => Promise<void> }) {
  const [probing, setProbing] = useState(false);
  async function probe() {
    setProbing(true);
    await fetch(`/api/v1/forwards/${f.id}/probe`, { method: "POST" }).catch(() => null);
    await reload();
    setProbing(false);
  }
  const perSecond = (n: number | undefined) => (f.enabled && n !== undefined ? bytes(Math.round(n)) + "/s" : "—");
  const facts: [string, string][] = [
    [t.fwdUpTotal, bytes(f.up)],
    [t.fwdDownTotal, bytes(f.down)],
    [t.fwdUpRate, perSecond(rate?.up)],
    [t.fwdDownRate, perSecond(rate?.down)],
    [t.fwdConnections, String(f.connections)],
    [t.fwdFailedCount, String(f.failed)],
    [t.fwdRefusedCount, String(f.refused)],
    [t.fwdLastActive, at(f.lastActiveAt)],
    [t.fwdSince, at(f.listeningSince)],
    [t.fwdCheckedAt, at(f.targetCheckedAt)],
  ];
  return (
    <div className="adm-stack" role="group" aria-label={fmt(t.fwdDetailsOf, { name })}>
      <dl className="adm-facts fwd-facts">
        {facts.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      {f.enabled && (
        <div className="buttons">
          <button type="button" disabled={probing} onClick={() => void probe()}>
            {probing && <span className="spinner" aria-hidden="true" />}
            {t.fwdProbe}
          </button>
        </div>
      )}
      {f.clients.length === 0 ? (
        <p className="result">{t.fwdNoClients}</p>
      ) : (
        <table className="ops fwd-clients">
          <caption>{f.active > f.clients.length ? fmt(t.fwdClientsSome, { shown: f.clients.length, n: f.active }) : fmt(t.fwdClients, { n: f.active })}</caption>
          <thead>
            <tr>
              <th scope="col">{t.fwdClient}</th>
              <th scope="col">{t.fwdClientSince}</th>
              <th scope="col" className="num">{t.fwdUp}</th>
              <th scope="col" className="num">{t.fwdDown}</th>
            </tr>
          </thead>
          <tbody>
            {f.clients.map((c) => (
              <tr key={c.address + c.since}>
                <td data-label={t.fwdClient}>
                  <code className="fwd-address">{c.address}</code>
                </td>
                <td data-label={t.fwdClientSince}>{at(c.since)}</td>
                <td className="num" data-label={t.fwdUp}>{bytes(c.up)}</td>
                <td className="num" data-label={t.fwdDown}>{bytes(c.down)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}

/** What the last check said about both ends, in words. */
function CheckResult({ check }: { check: Check }) {
  return (
    <ul className="fwd-check">
      <li>
        <strong>{t.fwdListenPort}</strong>
        {check.listen ? <Pill tone="hold" text={t.fwdCheckBad} detail={forwardFailure(check.listen, check.process)} /> : <Pill tone="on" text={t.fwdCheckFree} />}
      </li>
      <li>
        <strong>{t.fwdTargetPort}</strong>
        {check.target === "targetUnknown" ? (
          <Pill text={t.fwdUnknown} detail={t.fwdTargetUnknown} />
        ) : check.target ? (
          <Pill tone="hold" text={t.fwdCheckBad} detail={forwardFailure(check.target)} />
        ) : (
          <Pill tone="on" text={t.fwdCheckOpen} />
        )}
      </li>
    </ul>
  );
}

function AddForward({ view, send, reload }: { view: View; send: Send; reload: () => Promise<void> }) {
  const [form, setForm] = useState({ name: "", protocol: "tcp", listenIp: view.defaultAddress, listenPort: "", targetIp: "", targetPort: "" });
  const [busy, setBusy] = useState("");
  const [message, setMessage] = useState(none);
  const [check, setCheck] = useState<Check | null>(null);
  const [asking, setAsking] = useState("");
  const element = useRef<HTMLFormElement>(null);
  const set = (key: keyof typeof form, value: string) => {
    setForm((f) => ({ ...f, [key]: value }));
    // A result belongs to the values it was made for.
    if (key !== "name") setCheck(null);
    setMessage(none);
  };
  const body = () => ({ ...form, name: form.name.trim(), targetIp: form.targetIp.trim(), listenPort: Number(form.listenPort), targetPort: Number(form.targetPort) });

  async function test() {
    if (!element.current?.reportValidity()) return;
    setBusy("check");
    setCheck(null);
    const result = await change(send, "/api/v1/forwards/check", json("POST", body()), forwardMessages, "");
    setBusy("");
    setMessage(result.message);
    if (result.ok) setCheck(result.body);
  }
  async function add(force: boolean) {
    setBusy("add");
    const sent = body();
    const result = await change(send, "/api/v1/forwards", json("POST", { ...sent, force }), forwardMessages, fmt(t.fwdAdded, { port: sent.listenPort, target: endpoint(sent.targetIp, sent.targetPort) }));
    setBusy("");
    const code: string = result.body.error ?? "";
    if (!force && (code === "targetClosed" || code === "targetUnreachable")) return setAsking(code);
    if (result.message.failed && code) result.message.text = forwardFailure(code, result.body.process);
    setMessage(result.message);
    if (!result.ok) return;
    setCheck(null);
    setForm((f) => ({ ...f, name: "", listenPort: "", targetPort: "" }));
    await reload();
  }
  return (
    <section className="card" aria-labelledby="fwd-add">
      <div className="listHead">
        <h2 id="fwd-add">{t.fwdAdd}</h2>
      </div>
      <form
        ref={element}
        className="form-grid card-body"
        aria-labelledby="fwd-add"
        onSubmit={(event: FormEvent) => {
          event.preventDefault();
          void add(false);
        }}
      >
        <div className="field">
          <label htmlFor="fwd-name">{t.fwdNameLabel}</label>
          <input id="fwd-name" maxLength={60} value={form.name} onChange={(e) => set("name", e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="fwd-protocol">{t.netProtocol}</label>
          <select id="fwd-protocol" value={form.protocol} onChange={(e) => set("protocol", e.target.value)}>
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="fwd-listen-ip">{t.fwdListenAddress}</label>
          <select id="fwd-listen-ip" value={form.listenIp} onChange={(e) => set("listenIp", e.target.value)} aria-describedby={form.listenIp === everyAddress ? "fwd-every" : undefined}>
            {view.addresses.map((a) => (
              <option key={a.ip} value={a.ip}>
                {a.ip + (a.interface ? ` · ${a.interface}` : ` · ${t.fwdLoopback}`)}
              </option>
            ))}
            <option value={everyAddress}>{t.fwdEveryAddress}</option>
          </select>
          {form.listenIp === everyAddress && (
            <small id="fwd-every" className="warn">
              {t.fwdEveryWarn}
            </small>
          )}
        </div>
        <div className="field">
          <label htmlFor="fwd-listen-port">{t.fwdListenPort}</label>
          <input id="fwd-listen-port" type="number" required min={1} max={65535} value={form.listenPort} onChange={(e) => set("listenPort", e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="fwd-target-ip">{t.fwdTargetAddress}</label>
          <input id="fwd-target-ip" required spellCheck={false} autoCapitalize="off" autoComplete="off" value={form.targetIp} onChange={(e) => set("targetIp", e.target.value)} aria-describedby="fwd-target-hint" />
          <small id="fwd-target-hint">{t.fwdTargetHint}</small>
        </div>
        <div className="field">
          <label htmlFor="fwd-target-port">{t.fwdTargetPort}</label>
          <input id="fwd-target-port" type="number" required min={1} max={65535} value={form.targetPort} onChange={(e) => set("targetPort", e.target.value)} />
        </div>
        <p className="result wide">{t.fwdFirewallHint}</p>
        <div className="buttons wide">
          <button className="primary" disabled={!!busy}>
            {busy === "add" && <span className="spinner" aria-hidden="true" />}
            {t.fwdAdd}
          </button>
          <button type="button" disabled={!!busy} onClick={() => void test()}>
            {busy === "check" && <span className="spinner" aria-hidden="true" />}
            {t.fwdCheck}
          </button>
        </div>
        <div className="wide" role="status">
          {check && <CheckResult check={check} />}
        </div>
        <ResultLine message={message} />
      </form>
      {asking && (
        <Confirm
          title={t.fwdAnywayTitle}
          label={t.fwdAnyway}
          onYes={() => {
            setAsking("");
            void add(true);
          }}
          onNo={() => setAsking("")}
        >
          <p>{forwardFailure(asking)}</p>
          <p>{t.fwdAnywayBody}</p>
        </Confirm>
      )}
    </section>
  );
}
