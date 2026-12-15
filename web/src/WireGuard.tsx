import { useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, OnceResult, ResultLine, type OnceFile } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { CopyButton, Dot, Notice, PageHeader } from "./ui";
import "./admin.css";

interface Peer {
  id?: string;
  name?: string;
  publicKey: string;
  address: string;
  disabled: boolean;
  endpoint?: string;
  lastHandshake: string | null;
  received: number;
  sent: number;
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
  active: boolean;
  enabled: boolean;
  peers: Peer[];
}
interface View {
  installed: boolean;
  canInstall: boolean;
  version?: string;
  interfaces: Iface[];
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const when = new Intl.DateTimeFormat("zh-CN", { dateStyle: "short", timeStyle: "short" });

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
            <code className="command">sudo apt install wireguard-tools</code>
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
  const titleId = `wg-${iface.name}`;

  async function service(action: string) {
    setBusy(true);
    const result = await adminChange(send, `/wireguard/interfaces/${encodeURIComponent(iface.name)}/service`, "POST", { action }, t.wgDone);
    setBusy(false);
    setMessage(result.message);
    await reload();
  }
  async function remove() {
    const result = await adminChange(send, `/wireguard/interfaces/${encodeURIComponent(iface.name)}`, "DELETE");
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
        {!iface.managed && <Notice>{t.wgUnmanaged}</Notice>}
        {iface.managed && (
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
                <code>{iface.endpoint}</code>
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
            <div className="adm-wide">
              <dt>{t.wgPublicKey}</dt>
              <dd className="adm-key">
                <code>{iface.publicKey}</code>
                <CopyButton text={iface.publicKey ?? ""} label={fmt(t.wgCopyKey, { name: iface.name })} />
              </dd>
            </div>
          </dl>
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
          {iface.managed && (
            <button type="button" className="caution" onClick={() => setRemoving(true)}>
              {t.wgDelete}
            </button>
          )}
        </div>
        <ResultLine message={message} />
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
        </Confirm>
      )}
    </section>
  );
}

function Peers({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [removing, setRemoving] = useState<Peer | null>(null);
  const base = `/wireguard/interfaces/${encodeURIComponent(iface.name)}/peers/`;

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

  if (iface.peers.length === 0) return <p className="card-body adm-empty">{t.wgNoPeers}</p>;
  return (
    <>
      <table className="ops adm-table">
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
                <span className={"pill " + (p.disabled ? "hold" : p.lastHandshake ? "on" : "")}>
                  <Dot />
                  {p.disabled ? t.wgPeerOff : p.lastHandshake ? t.wgPeerSeen : t.wgPeerNever}
                </span>
                {p.lastHandshake && !p.disabled && (
                  <small className="adm-sub">{fmt(t.wgHandshake, { at: when.format(new Date(p.lastHandshake)) })}</small>
                )}
              </td>
              <td data-label={t.wgTraffic} className="num">
                {fmt(t.wgTrafficValue, { rx: bytes(p.received), tx: bytes(p.sent) })}
              </td>
              {iface.managed && (
                <td className="adm-actions">
                  <button type="button" onClick={() => void toggle(p)}>
                    {p.disabled ? t.wgPeerEnable : t.wgPeerDisable}
                  </button>
                  <button type="button" className="caution" onClick={() => setRemoving(p)}>
                    {t.admDelete}
                  </button>
                </td>
              )}
            </tr>
          ))}
        </tbody>
      </table>
      <div className="card-body adm-tight">
        <ResultLine message={message} />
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
    </>
  );
}

function AddPeer({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [publicKey, setPublicKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [once, setOnce] = useState<{ name: string; file: OnceFile; ownKey: boolean } | null>(null);
  const prefix = `wg-${iface.name}-`;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { name: name.trim(), address: address.trim(), publicKey: publicKey.trim() };
    const result = await adminChange(send, `/wireguard/interfaces/${encodeURIComponent(iface.name)}/peers`, "POST", body);
    setBusy(false);
    setMessage(result.ok ? { text: fmt(t.wgPeerAdded, { name: body.name, address: result.body.address }), failed: false } : result.message);
    if (!result.ok) return;
    const file = `${iface.name}-${body.name.replace(/[^\p{L}\p{N}._-]+/gu, "_")}.conf`;
    setOnce({ name: body.name, file: { name: file, label: t.wgClientConfig, text: result.body.config }, ownKey: body.publicKey !== "" });
    setName("");
    setAddress("");
    setPublicKey("");
    await reload();
  }

  return (
    <div className="card-body adm-stack">
      {once && (
        <OnceResult title={fmt(t.wgConfigFor, { name: once.name })} files={[once.file]} onClose={() => setOnce(null)}>
          <p>{once.ownKey ? t.wgConfigOwnKey : t.wgConfigHint}</p>
        </OnceResult>
      )}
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
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  const list = (s: string) => s.split(/[\s,，]+/).filter(Boolean);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { ...form, name: form.name.trim(), endpoint: form.endpoint.trim(), dns: list(form.dns), routes: list(form.routes) };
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
