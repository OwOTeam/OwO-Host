import { useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, OnceResult, ResultLine, type OnceFile } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { CopyButton, Dot, Notice, PageHeader } from "./ui";
import "./admin.css";
import "./wireguard.css";

interface Peer {
  id?: string;
  name?: string;
  publicKey: string;
  address: string;
  disabled: boolean;
  hasKey?: boolean;
  endpoint?: string;
  lastHandshake: string | null;
  received: number;
  sent: number;
}
interface Gateway {
  lanCidr: string;
  lanGateway: string;
  guardPorts: number[] | null;
}
interface Iface {
  name: string;
  managed: boolean;
  address?: string;
  listenPort?: number;
  endpoint?: string;
  dns: string[];
  routes: string[];
  publicKey?: string;
  extra: string[];
  gateway: Gateway | null;
  active: boolean;
  enabled: boolean;
  peers: Peer[];
}
interface View {
  installed: boolean;
  canInstall: boolean;
  qr: boolean;
  version?: string;
  interfaces: Iface[];
}
interface Preview {
  address: string;
  listenPort: number;
  extra: string[];
  endpoint: string;
  dns: string[];
  routes: string[];
  gateway: Gateway | null;
  guard: boolean;
  skipped: string[];
  peers: { name: string; address: string; disabled: boolean; hasKey: boolean }[];
}
/** A client configuration as the helper returns it. */
interface ClientConfig {
  name: string;
  config: string;
  hasKey: boolean;
  qr?: string;
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const when = new Intl.DateTimeFormat("zh-CN", { dateStyle: "short", timeStyle: "short" });
/** A peer counts as online when it shook hands this recently, as the old script did. */
const onlineWindow = 180_000;
const list = (s: string) => s.split(/[\s,，]+/).filter(Boolean);
const path = (iface: string) => `/wireguard/interfaces/${encodeURIComponent(iface)}`;

export function WireGuard() {
  const load = useAdmin<View>("/wireguard");
  const { send, dialog } = useElevation();
  return (
    <main id="wireguard" tabIndex={-1}>
      <PageHeader title={t.wireguard}>
        <small>{t.wgHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) =>
          !view.installed ? (
            <Install view={view} send={send} reload={load.reload} />
          ) : (
            <>
              {view.version && <p className="result">{view.version}</p>}
              {!view.qr && <Notice>{t.wgNoQr}</Notice>}
              {view.interfaces.length === 0 && <p className="card card-body adm-empty">{t.wgNoInterfaces}</p>}
              {view.interfaces.map((i) => (
                <Interface key={i.name} iface={i} send={send} reload={load.reload} />
              ))}
              <NewInterface send={send} reload={load.reload} />
            </>
          )
        }
      </AdminState>
      {dialog}
    </main>
  );
}

function Install({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  async function install() {
    setBusy(true);
    setMessage({ text: t.wgInstalling, failed: false });
    const result = await adminChange(send, "/wireguard/install", "POST");
    setBusy(false);
    setMessage(result.message);
    if (result.ok) await reload();
  }
  return (
    <section className="card" aria-labelledby="wg-install">
      <div className="listHead">
        <h2 id="wg-install">{t.wgNotInstalled}</h2>
      </div>
      <div className="card-body adm-stack">
        {view.canInstall ? (
          <>
            <p>{t.wgInstallBody}</p>
            <div className="buttons">
              <button className="primary" disabled={busy} onClick={() => void install()}>
                {busy && <span className="spinner" aria-hidden="true" />}
                {busy ? t.wgInstalling : t.wgInstall}
              </button>
            </div>
          </>
        ) : (
          <>
            <p>{t.wgInstallManual}</p>
            <code className="command">sudo apt install wireguard-tools iptables qrencode</code>
          </>
        )}
        <ResultLine message={message} />
      </div>
    </section>
  );
}

function Interface({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [editing, setEditing] = useState(false);
  const titleId = `wg-${iface.name}`;

  async function service(action: string) {
    setBusy(true);
    const result = await adminChange(send, path(iface.name) + "/service", "POST", { action }, t.wgDone);
    setBusy(false);
    setMessage(result.message);
    await reload();
  }
  async function repair() {
    setBusy(true);
    const result = await adminChange(send, path(iface.name) + "/repair", "POST", {}, t.wgRepaired);
    setBusy(false);
    setMessage(result.message);
    await reload();
  }
  async function remove() {
    const result = await adminChange(send, path(iface.name), "DELETE");
    if (!result.ok) setMessage(result.message);
    await reload();
  }

  return (
    <section className="card" aria-labelledby={titleId}>
      <div className="listHead">
        <h2 id={titleId}>
          {iface.name}
          <span className={"pill adm-pill " + (iface.active ? "on" : "")}>
            <Dot />
            {iface.active ? t.wgActive : t.wgStopped}
          </span>
        </h2>
        <span className="result">{iface.enabled ? t.wgAutostartOn : t.wgAutostartOff}</span>
      </div>
      <div className="card-body adm-stack">
        {iface.managed ? (
          editing ? (
            <Settings
              iface={iface}
              send={send}
              onDone={async (text) => {
                setEditing(false);
                setMessage({ text, failed: false });
                await reload();
              }}
              onCancel={() => setEditing(false)}
            />
          ) : (
            <Facts iface={iface} />
          )
        ) : (
          <Adopt name={iface.name} send={send} reload={reload} />
        )}
        <div className="buttons">
          {iface.active ? (
            <>
              <button type="button" disabled={busy} onClick={() => void service("restart")}>
                {t.wgRestart}
              </button>
              <button type="button" className="caution" disabled={busy} onClick={() => void service("stop")}>
                {t.wgStop}
              </button>
            </>
          ) : (
            <button type="button" className="primary" disabled={busy} onClick={() => void service("start")}>
              {t.wgStart}
            </button>
          )}
          <button type="button" disabled={busy} onClick={() => void service(iface.enabled ? "disable" : "enable")}>
            {iface.enabled ? t.wgAutostartDisable : t.wgAutostartEnable}
          </button>
          {iface.managed && !editing && (
            <button type="button" onClick={() => setEditing(true)}>
              {t.wgEdit}
            </button>
          )}
          {iface.managed && (
            <button type="button" disabled={busy} onClick={() => void repair()}>
              {t.wgRepair}
            </button>
          )}
          {iface.managed && (
            <button type="button" className="caution" onClick={() => setRemoving(true)}>
              {t.wgDelete}
            </button>
          )}
        </div>
        <ResultLine message={message} />
        <Diagnose name={iface.name} />
      </div>
      <Peers iface={iface} send={send} reload={reload} />
      {iface.managed && <AddPeer iface={iface} send={send} reload={reload} />}
      {removing && (
        <Confirm
          title={fmt(t.wgDeleteTitle, { name: iface.name })}
          name={iface.name}
          label={t.wgDelete}
          onYes={() => {
            setRemoving(false);
            void remove();
          }}
          onNo={() => setRemoving(false)}
        >
          <p>{t.wgDeleteBody}</p>
          {iface.gateway && <p>{t.wgDeleteGateway}</p>}
        </Confirm>
      )}
    </section>
  );
}

function Facts({ iface }: { iface: Iface }) {
  return (
    <dl className="adm-facts">
      <div>
        <dt>{t.wgAddress}</dt>
        <dd>
          <code>{iface.address}</code>
        </dd>
      </div>
      <div>
        <dt>{t.wgPort}</dt>
        <dd>{iface.listenPort}</dd>
      </div>
      <div>
        <dt>{t.wgEndpoint}</dt>
        <dd>
          <code>{iface.endpoint || "—"}</code>
        </dd>
      </div>
      <div>
        <dt>{t.wgRoutes}</dt>
        <dd>
          <code>{iface.routes.join(", ")}</code>
        </dd>
      </div>
      {iface.dns.length > 0 && (
        <div>
          <dt>{t.wgDns}</dt>
          <dd>
            <code>{iface.dns.join(", ")}</code>
          </dd>
        </div>
      )}
      {iface.gateway && <GatewayFacts gateway={iface.gateway} />}
      <div className="adm-wide">
        <dt>{t.wgPublicKey}</dt>
        <dd className="adm-key">
          <code>{iface.publicKey}</code>
          <CopyButton text={iface.publicKey ?? ""} label={fmt(t.wgCopyKey, { name: iface.name })} />
        </dd>
      </div>
      {iface.extra.length > 0 && <ExtraLines lines={iface.extra} />}
    </dl>
  );
}

function GatewayFacts({ gateway }: { gateway: Gateway }) {
  return (
    <>
      <div>
        <dt>{t.wgLan}</dt>
        <dd>
          <code>{gateway.lanCidr}</code>
          <small className="adm-sub">{fmt(t.wgLanGatewayValue, { ip: gateway.lanGateway })}</small>
        </dd>
      </div>
      <div>
        <dt>{t.wgGuard}</dt>
        <dd>{gateway.guardPorts?.length ? fmt(t.wgGuardValue, { ports: gateway.guardPorts.join("、") }) : t.wgGuardNone}</dd>
      </div>
    </>
  );
}

function ExtraLines({ lines }: { lines: string[] }) {
  return (
    <div className="adm-wide">
      <dt>{t.wgExtra}</dt>
      <dd>
        <pre className="wg-extra" tabIndex={0} aria-label={t.wgExtra}>
          {lines.join("\n")}
        </pre>
      </dd>
    </div>
  );
}

/** Edit what clients are told and the port. */
function Settings({ iface, send, onDone, onCancel }: { iface: Iface; send: Send; onDone: (text: string) => Promise<void>; onCancel: () => void }) {
  const [form, setForm] = useState({ endpoint: iface.endpoint ?? "", listenPort: iface.listenPort ?? 51820, dns: iface.dns.join(", "), routes: iface.routes.join(", ") });
  const [message, setMessage] = useState(none);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  const prefix = `wg-${iface.name}-set-`;
  async function submit(event: FormEvent) {
    event.preventDefault();
    const body = { endpoint: form.endpoint.trim(), listenPort: form.listenPort, dns: list(form.dns), routes: list(form.routes) };
    const result = await adminChange(send, path(iface.name), "PUT", body);
    if (!result.ok) return setMessage(result.message);
    await onDone(form.listenPort !== iface.listenPort ? fmt(t.wgPortChanged, { port: form.listenPort }) : t.wgSaved);
  }
  return (
    <form className="form-grid" onSubmit={submit}>
      <h3 className="form-intro">{t.wgEdit}</h3>
      <div className="field">
        <label htmlFor={prefix + "endpoint"}>{t.wgEndpoint}</label>
        <input id={prefix + "endpoint"} required spellCheck={false} autoCapitalize="off" value={form.endpoint} onChange={(e) => set("endpoint", e.target.value)} />
      </div>
      <div className="field">
        <label htmlFor={prefix + "port"}>{t.wgPort}</label>
        <input id={prefix + "port"} type="number" required min={1} max={65535} value={form.listenPort} onChange={(e) => set("listenPort", Number(e.target.value))} aria-describedby={prefix + "port-hint"} />
        <small id={prefix + "port-hint"}>{t.wgPortHint}</small>
      </div>
      <div className="field">
        <label htmlFor={prefix + "routes"}>{t.wgRoutes}</label>
        <input id={prefix + "routes"} spellCheck={false} value={form.routes} onChange={(e) => set("routes", e.target.value)} />
      </div>
      <div className="field">
        <label htmlFor={prefix + "dns"}>{t.wgDns}</label>
        <input id={prefix + "dns"} spellCheck={false} value={form.dns} onChange={(e) => set("dns", e.target.value)} />
      </div>
      <p className="result wide">{t.wgSettingsHint}</p>
      <div className="buttons wide">
        <button className="primary">{t.wgSave}</button>
        <button type="button" onClick={onCancel}>
          {t.cancel}
        </button>
      </div>
      <ResultLine message={message} />
    </form>
  );
}

/** Takes over an interface written by hand, after showing what the panel read from it. */
function Adopt({ name, send, reload }: { name: string; send: Send; reload: Reload }) {
  const [open, setOpen] = useState(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [message, setMessage] = useState(none);
  const [form, setForm] = useState({ endpoint: "", dns: "", routes: "" });
  const [busy, setBusy] = useState(false);
  const prefix = `wg-${name}-adopt-`;

  async function look() {
    setOpen(true);
    setMessage(none);
    const response = await fetch("/api/v1/admin" + path(name) + "/adopt").catch(() => null);
    const body = await response?.json().catch(() => ({}));
    if (!response?.ok) {
      setPreview(null);
      return setMessage({ text: body?.detail ? `${t.wgErrCannotAdopt}（${body.detail}）` : t.apiError, failed: true });
    }
    setPreview(body);
    setForm({ endpoint: body.endpoint, dns: body.dns.join(", "), routes: body.routes.join(", ") });
  }
  async function adopt(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { endpoint: form.endpoint.trim(), dns: list(form.dns), routes: list(form.routes) };
    const result = await adminChange(send, path(name) + "/adopt", "POST", body);
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await reload();
  }

  if (!open)
    return (
      <div className="adm-stack">
        <Notice>{t.wgUnmanaged}</Notice>
        <div className="buttons">
          <button type="button" className="primary" onClick={() => void look()}>
            {t.wgAdopt}
          </button>
        </div>
      </div>
    );
  return (
    <div className="adm-stack wg-adopt">
      <h3>{fmt(t.wgAdoptTitle, { name })}</h3>
      {preview && (
        <>
          <p>{t.wgAdoptBody}</p>
          <dl className="adm-facts">
            <div>
              <dt>{t.wgAddress}</dt>
              <dd>
                <code>{preview.address}</code>
              </dd>
            </div>
            <div>
              <dt>{t.wgPort}</dt>
              <dd>{preview.listenPort}</dd>
            </div>
            {preview.gateway && <GatewayFacts gateway={preview.gateway} />}
            {preview.extra.length > 0 && <ExtraLines lines={preview.extra} />}
          </dl>
          <table className="ops adm-table">
            <caption className="sr-only">{fmt(t.wgAdoptPeers, { name })}</caption>
            <thead>
              <tr>
                <th scope="col">{t.wgPeer}</th>
                <th scope="col">{t.wgAddress}</th>
                <th scope="col">{t.wgState}</th>
                <th scope="col">{t.wgClientConfig}</th>
              </tr>
            </thead>
            <tbody>
              {preview.peers.map((p) => (
                <tr key={p.name}>
                  <td data-label={t.wgPeer}>{p.name}</td>
                  <td data-label={t.wgAddress}>
                    <code>{p.address}</code>
                  </td>
                  <td data-label={t.wgState}>{p.disabled ? t.wgPeerOff : t.wgPeerOn}</td>
                  <td data-label={t.wgClientConfig}>{p.hasKey ? t.wgAdoptHasKey : t.wgAdoptNoKey}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {preview.skipped.length > 0 && <Notice>{fmt(t.wgAdoptSkipped, { names: preview.skipped.join("、") })}</Notice>}
          {preview.guard && !preview.gateway && <Notice>{t.wgAdoptGuardOnly}</Notice>}
          <form className="form-grid" onSubmit={adopt}>
            <div className="field">
              <label htmlFor={prefix + "endpoint"}>{t.wgEndpoint}</label>
              <input id={prefix + "endpoint"} required spellCheck={false} autoCapitalize="off" value={form.endpoint} onChange={(e) => setForm({ ...form, endpoint: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor={prefix + "routes"}>{t.wgRoutes}</label>
              <input id={prefix + "routes"} spellCheck={false} value={form.routes} onChange={(e) => setForm({ ...form, routes: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor={prefix + "dns"}>{t.wgDns}</label>
              <input id={prefix + "dns"} spellCheck={false} value={form.dns} onChange={(e) => setForm({ ...form, dns: e.target.value })} />
            </div>
            <p className="result wide">{t.wgAdoptHint}</p>
            <div className="buttons wide">
              <button className="primary" disabled={busy}>
                {busy && <span className="spinner" aria-hidden="true" />}
                {t.wgAdoptConfirm}
              </button>
              <button type="button" onClick={() => setOpen(false)}>
                {t.cancel}
              </button>
            </div>
          </form>
        </>
      )}
      <ResultLine message={message} />
    </div>
  );
}

interface Check {
  id: string;
  ok: boolean;
  detail?: string;
}
const checkLabels: Record<string, string> = {
  running: t.wgCheckRunning,
  forwarding: t.wgCheckForwarding,
  udpOpen: t.wgCheckUdp,
  guard: t.wgCheckGuard,
  listening: t.wgCheckListening,
  endpoint: t.wgCheckEndpoint,
};

/** What the old script's diagnose and logs showed, on request. */
function Diagnose({ name }: { name: string }) {
  const [result, setResult] = useState<{ checks: Check[]; logs: string } | null>(null);
  const [failed, setFailed] = useState(false);
  async function run(event: React.SyntheticEvent<HTMLDetailsElement>) {
    if (!event.currentTarget.open) return;
    setFailed(false);
    const response = await fetch("/api/v1/admin" + path(name) + "/diagnose").catch(() => null);
    if (!response?.ok) return setFailed(true);
    setResult(await response.json());
  }
  return (
    <details className="wg-diagnose" onToggle={(e) => void run(e)}>
      <summary>{t.wgDiagnose}</summary>
      {failed && <p className="warn">{t.apiError}</p>}
      {!result && !failed && <p className="result">{t.admLoading}</p>}
      {result && (
        <>
          <ul className="wg-checks">
            {result.checks.map((c) => (
              <li key={c.id}>
                <span className={"pill " + (c.ok ? "on" : "hold")}>
                  <Dot />
                  {c.ok ? t.wgCheckOk : t.wgCheckBad}
                </span>
                <span>{checkLabels[c.id] ?? c.id}</span>
                {c.detail && <code>{c.detail}</code>}
              </li>
            ))}
          </ul>
          <pre className="wg-logs" tabIndex={0} aria-label={t.wgLogs}>
            {result.logs || t.wgNoLogs}
          </pre>
        </>
      )}
    </details>
  );
}

function online(p: Peer) {
  return !!p.lastHandshake && Date.now() - new Date(p.lastHandshake).getTime() < onlineWindow;
}

function Peers({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [removing, setRemoving] = useState<Peer | null>(null);
  const [rotating, setRotating] = useState<Peer | null>(null);
  const [shown, setShown] = useState<ClientConfig | null>(null);
  const base = path(iface.name) + "/peers/";

  async function toggle(p: Peer) {
    const result = await adminChange(send, base + p.id, "PUT", { disabled: !p.disabled }, p.disabled ? t.wgPeerEnabled : t.wgPeerDisabled);
    setMessage(result.message);
    await reload();
  }
  async function remove(p: Peer) {
    const result = await adminChange(send, base + p.id, "DELETE", {}, t.wgPeerDeleted);
    setMessage(result.message);
    await reload();
  }
  async function show(p: Peer, action: "config" | "rotate") {
    const result = await adminChange(send, base + p.id + "/" + action, "POST");
    setMessage(result.ok ? { text: action === "rotate" ? fmt(t.wgRotated, { name: p.name ?? "" }) : "", failed: false } : result.message);
    if (result.ok) setShown(result.body);
    if (action === "rotate") await reload();
  }

  if (iface.peers.length === 0) return <p className="card-body adm-empty">{t.wgNoPeers}</p>;
  return (
    <>
      <table className="ops adm-table wg-peers">
        <caption className="sr-only">{fmt(t.wgPeersOf, { name: iface.name })}</caption>
        <thead>
          <tr>
            <th scope="col">{t.wgPeer}</th>
            <th scope="col">{t.wgAddress}</th>
            <th scope="col">{t.wgState}</th>
            <th scope="col" className="num">
              {t.wgTraffic}
            </th>
            {iface.managed && (
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            )}
          </tr>
        </thead>
        <tbody>
          {iface.peers.map((p) => (
            <tr key={p.id ?? p.publicKey}>
              <td data-label={t.wgPeer}>
                {p.name ?? <code>{p.publicKey}</code>}
                {p.endpoint && <small className="adm-sub">{p.endpoint}</small>}
              </td>
              <td data-label={t.wgAddress}>
                <code>{p.address}</code>
              </td>
              <td data-label={t.wgState}>
                <span className={"pill " + (p.disabled ? "hold" : online(p) ? "on" : "")}>
                  <Dot />
                  {p.disabled ? t.wgPeerOff : online(p) ? t.wgPeerOnline : p.lastHandshake ? t.wgPeerOffline : t.wgPeerNever}
                </span>
                {p.lastHandshake && !p.disabled && <small className="adm-sub">{fmt(t.wgHandshake, { at: when.format(new Date(p.lastHandshake)) })}</small>}
              </td>
              <td data-label={t.wgTraffic} className="num">
                {fmt(t.wgTrafficValue, { rx: bytes(p.received), tx: bytes(p.sent) })}
              </td>
              {iface.managed && (
                <td className="wg-peer-actions">
                  <div>
                  <button type="button" onClick={() => void show(p, "config")}>
                    {t.wgShowConfig}
                  </button>
                  <button type="button" onClick={() => void toggle(p)}>
                    {p.disabled ? t.wgPeerEnable : t.wgPeerDisable}
                  </button>
                  <button type="button" onClick={() => setRotating(p)}>
                    {t.wgRotate}
                  </button>
                  <button type="button" className="caution" onClick={() => setRemoving(p)}>
                    {t.admDelete}
                  </button>
                  </div>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
      <div className="card-body adm-tight adm-stack">
        <ResultLine message={message} />
        {shown && <ConfigCard iface={iface.name} shown={shown} onClose={() => setShown(null)} />}
      </div>
      {removing && (
        <Confirm
          title={fmt(t.wgPeerDeleteTitle, { name: removing.name ?? "" })}
          label={t.admDelete}
          onYes={() => {
            const p = removing;
            setRemoving(null);
            void remove(p);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.wgPeerDeleteBody}</p>
        </Confirm>
      )}
      {rotating && (
        <Confirm
          title={fmt(t.wgRotateTitle, { name: rotating.name ?? "" })}
          label={t.wgRotate}
          onYes={() => {
            const p = rotating;
            setRotating(null);
            void show(p, "rotate");
          }}
          onNo={() => setRotating(null)}
        >
          <p>{t.wgRotateBody}</p>
        </Confirm>
      )}
    </>
  );
}

/** A client configuration with its QR code; it can be fetched again later. */
function ConfigCard({ iface, shown, onClose }: { iface: string; shown: ClientConfig; onClose: () => void }) {
  const file: OnceFile = { name: `${iface}-${shown.name.replace(/[^\p{L}\p{N}._-]+/gu, "_")}.conf`, label: t.wgClientConfig, text: shown.config };
  return (
    <OnceResult title={fmt(t.wgConfigFor, { name: shown.name })} files={[file]} onClose={onClose} once={false}>
      <p>{shown.hasKey ? t.wgConfigHint : t.wgConfigOwnKey}</p>
      {shown.qr && <img className="wg-qr" src={"data:image/svg+xml;base64," + btoa(shown.qr)} alt={fmt(t.wgQrAlt, { name: shown.name })} />}
    </OnceResult>
  );
}

function AddPeer({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [publicKey, setPublicKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [shown, setShown] = useState<ClientConfig | null>(null);
  const prefix = `wg-${iface.name}-`;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { name: name.trim(), address: address.trim(), publicKey: publicKey.trim() };
    const result = await adminChange(send, path(iface.name) + "/peers", "POST", body);
    setBusy(false);
    setMessage(result.ok ? { text: fmt(t.wgPeerAdded, { name: body.name, address: result.body.address }), failed: false } : result.message);
    if (!result.ok) return;
    setShown(result.body);
    setName("");
    setAddress("");
    setPublicKey("");
    await reload();
  }

  return (
    <div className="card-body adm-stack">
      {shown && <ConfigCard iface={iface.name} shown={shown} onClose={() => setShown(null)} />}
      <form className="form-grid" onSubmit={submit}>
        <h3 className="form-intro">{t.wgAddPeer}</h3>
        <div className="field">
          <label htmlFor={prefix + "name"}>{t.wgPeerName}</label>
          <input id={prefix + "name"} required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} placeholder={t.wgPeerNameExample} />
        </div>
        <div className="field">
          <label htmlFor={prefix + "address"}>{t.wgPeerAddress}</label>
          <input id={prefix + "address"} spellCheck={false} value={address} onChange={(e) => setAddress(e.target.value)} aria-describedby={prefix + "address-hint"} />
          <small id={prefix + "address-hint"}>{t.wgPeerAddressHint}</small>
        </div>
        <div className="field wide">
          <label htmlFor={prefix + "key"}>{t.wgPeerKey}</label>
          <input id={prefix + "key"} spellCheck={false} autoCapitalize="off" value={publicKey} onChange={(e) => setPublicKey(e.target.value)} aria-describedby={prefix + "key-hint"} />
          <small id={prefix + "key-hint"}>{t.wgPeerKeyHint}</small>
        </div>
        <div className="buttons wide">
          <button className="primary" disabled={busy}>
            {t.wgAddPeer}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </div>
  );
}

function NewInterface({ send, reload }: { send: Send; reload: Reload }) {
  const [form, setForm] = useState({ name: "wg0", address: "10.8.0.1/24", listenPort: 51820, endpoint: location.hostname, dns: "", routes: "" });
  const [gateway, setGateway] = useState(false);
  const [lan, setLan] = useState({ lanCidr: "192.168.0.0/24", lanGateway: "192.168.0.1", guardPorts: "22, 3389" });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = {
      ...form,
      name: form.name.trim(),
      endpoint: form.endpoint.trim(),
      dns: list(form.dns),
      routes: list(form.routes),
      gateway: gateway ? { lanCidr: lan.lanCidr.trim(), lanGateway: lan.lanGateway.trim(), guardPorts: list(lan.guardPorts).map(Number) } : null,
    };
    const result = await adminChange(send, "/wireguard/interfaces", "POST", body, fmt(t.wgCreated, { name: body.name }));
    setBusy(false);
    setMessage(result.message);
    if (result.ok) await reload();
  }

  return (
    <section className="card" aria-labelledby="wg-new">
      <div className="listHead">
        <h2 id="wg-new">{t.wgNew}</h2>
      </div>
      <form className="form-grid card-body" onSubmit={submit}>
        <div className="field">
          <label htmlFor="wg-name">{t.wgName}</label>
          <input id="wg-name" required maxLength={15} spellCheck={false} value={form.name} onChange={(e) => set("name", e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="wg-address">{t.wgAddress}</label>
          <input id="wg-address" required spellCheck={false} value={form.address} onChange={(e) => set("address", e.target.value)} aria-describedby="wg-address-hint" />
          <small id="wg-address-hint">{t.wgAddressHint}</small>
        </div>
        <div className="field">
          <label htmlFor="wg-port">{t.wgPort}</label>
          <input id="wg-port" type="number" required min={1} max={65535} value={form.listenPort} onChange={(e) => set("listenPort", Number(e.target.value))} />
        </div>
        <div className="field">
          <label htmlFor="wg-endpoint">{t.wgEndpoint}</label>
          <input id="wg-endpoint" required spellCheck={false} autoCapitalize="off" value={form.endpoint} onChange={(e) => set("endpoint", e.target.value)} aria-describedby="wg-endpoint-hint" />
          <small id="wg-endpoint-hint">{t.wgEndpointHint}</small>
        </div>
        <div className="field">
          <label htmlFor="wg-routes">{t.wgRoutes}</label>
          <input id="wg-routes" spellCheck={false} value={form.routes} onChange={(e) => set("routes", e.target.value)} aria-describedby="wg-routes-hint" />
          <small id="wg-routes-hint">{t.wgRoutesHint}</small>
        </div>
        <div className="field">
          <label htmlFor="wg-dns">{t.wgDns}</label>
          <input id="wg-dns" spellCheck={false} value={form.dns} onChange={(e) => set("dns", e.target.value)} aria-describedby="wg-dns-hint" />
          <small id="wg-dns-hint">{t.wgDnsHint}</small>
        </div>
        <label className="check wide">
          <input type="checkbox" checked={gateway} onChange={(e) => setGateway(e.target.checked)} />
          {t.wgGatewayMode}
        </label>
        {gateway && (
          <>
            <p className="result wide">{t.wgGatewayHint}</p>
            <div className="field">
              <label htmlFor="wg-lan">{t.wgLan}</label>
              <input id="wg-lan" required spellCheck={false} value={lan.lanCidr} onChange={(e) => setLan({ ...lan, lanCidr: e.target.value })} />
            </div>
            <div className="field">
              <label htmlFor="wg-lan-gw">{t.wgLanGateway}</label>
              <input id="wg-lan-gw" required spellCheck={false} value={lan.lanGateway} onChange={(e) => setLan({ ...lan, lanGateway: e.target.value })} />
            </div>
            <div className="field wide">
              <label htmlFor="wg-guard">{t.wgGuardPorts}</label>
              <input id="wg-guard" spellCheck={false} value={lan.guardPorts} onChange={(e) => setLan({ ...lan, guardPorts: e.target.value })} aria-describedby="wg-guard-hint" />
              <small id="wg-guard-hint">{t.wgGuardPortsHint}</small>
            </div>
          </>
        )}
        <div className="buttons wide">
          <button className="primary" disabled={busy}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.wgCreate}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </section>
  );
}
