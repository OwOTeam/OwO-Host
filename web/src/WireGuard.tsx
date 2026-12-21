import { useEffect, useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, Modal, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { bytes } from "./format";
import { fmt, t, locale, withNote } from "./i18n";
import { Clip, CopyButton, Dot, download, Notice, PageHeader } from "./ui";
import "./admin.css";
import "./wireguard.css";

interface Peer {
  id?: string;
  name?: string;
  publicKey: string;
  address: string;
  address6?: string;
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
  lanCidr6?: string;
  guardPorts: number[] | null;
}
interface Iface {
  name: string;
  managed: boolean;
  address?: string;
  address6?: string;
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
  qr: boolean;
  version?: string;
  interfaces: Iface[];
}
interface Preview {
  address: string;
  address6?: string;
  listenPort: number;
  extra: string[];
  endpoint: string;
  dns: string[];
  routes: string[];
  gateway: Gateway | null;
  guard: boolean;
  skipped: string[];
  peers: { name: string; address: string; address6?: string; disabled: boolean; hasKey: boolean }[];
}

/** A user's addresses on one line: IPv4, then IPv6 when there is one. */
const addresses = (p: { address: string; address6?: string }) => (p.address6 ? p.address + ", " + p.address6 : p.address);
/** A client configuration as the helper returns it. */
interface ClientConfig {
  name: string;
  config: string;
  hasKey: boolean;
  qr?: string;
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const when = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short" });
/** A peer counts as online when it shook hands this recently, as the old script did. */
const onlineWindow = 180_000;
const list = (s: string) => s.split(/[\s,，]+/).filter(Boolean);
const path = (iface: string) => `/wireguard/interfaces/${encodeURIComponent(iface)}`;

export function WireGuard() {
  // Handshakes and traffic change all the time; the list follows them.
  const load = useAdmin<View>("/wireguard", 5000);
  const { send, dialog } = useElevation();
  return (
    <main id="wireguard" tabIndex={-1}>
      <PageHeader title={t.wireguard}>
        <small>{t.wgHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) =>
          !view.installed ? (
            <Notice role="status">{t.wgNotInstalled}</Notice>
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

function Interface({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState(false);
  const [open, setOpen] = useState<"" | "settings" | "diagnose" | "remove">("");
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
    <section className="card wg-iface" aria-labelledby={titleId}>
      <div className="listHead">
        <h2 id={titleId} className="wg-title">
          {iface.name}
          <span className={"pill " + (iface.active ? "on" : "")}>
            <Dot />
            {iface.active ? t.wgActive : t.wgStopped}
          </span>
          <small className="wg-autostart">{iface.enabled ? t.wgAutostartOn : t.wgAutostartOff}</small>
        </h2>
        <div className="wg-service" role="group" aria-label={t.wgServiceGroup}>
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
        </div>
      </div>
      <div className="card-body">{iface.managed ? <Facts iface={iface} /> : <Adopt name={iface.name} send={send} reload={reload} />}</div>
      <div className="toolbar wg-tools" role="group" aria-label={t.wgManageGroup}>
        {iface.managed && (
          <button type="button" onClick={() => setOpen("settings")}>
            {t.wgEdit}
          </button>
        )}
        <button type="button" onClick={() => setOpen("diagnose")}>
          {t.wgDiagnose}
        </button>
        {iface.managed && (
          <button type="button" disabled={busy} onClick={() => void repair()}>
            {t.wgRepair}
          </button>
        )}
        <button type="button" disabled={busy} onClick={() => void service(iface.enabled ? "disable" : "enable")}>
          {iface.enabled ? t.wgAutostartDisable : t.wgAutostartEnable}
        </button>
        {iface.managed && (
          <button type="button" className="caution wg-push" onClick={() => setOpen("remove")}>
            {t.wgDelete}
          </button>
        )}
      </div>
      <Feedback message={message} />
      <Peers iface={iface} send={send} reload={reload} />
      {open === "settings" && (
        <Settings
          iface={iface}
          send={send}
          onClose={async (text) => {
            setOpen("");
            if (text) setMessage({ text, failed: false });
            await reload();
          }}
        />
      )}
      {open === "diagnose" && <Diagnose name={iface.name} onClose={() => setOpen("")} />}
      {open === "remove" && (
        <Confirm
          title={fmt(t.wgDeleteTitle, { name: iface.name })}
          name={iface.name}
          label={t.wgDelete}
          onYes={() => {
            setOpen("");
            void remove();
          }}
          onNo={() => setOpen("")}
        >
          <p>{t.wgDeleteBody}</p>
          {iface.gateway && <p>{t.wgDeleteGateway}</p>}
        </Confirm>
      )}
    </section>
  );
}

/** The result of the last action, under the part it came from; takes no room while empty. */
function Feedback({ message }: { message: Message }) {
  return (
    <div className="wg-feedback">
      <ResultLine message={message} />
    </div>
  );
}

function Facts({ iface }: { iface: Iface }) {
  return (
    <div className="wg-overview">
      <dl className="adm-facts">
        <div>
          <dt>{t.wgAddress}</dt>
          <dd>
            <code>{iface.address}</code>
          </dd>
        </div>
        {iface.address6 && (
          <div>
            <dt>{t.wgAddress6}</dt>
            <dd>
              <code>{iface.address6}</code>
            </dd>
          </div>
        )}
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
      </dl>
      {iface.extra.length > 0 && <ExtraLines lines={iface.extra} />}
    </div>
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
      {gateway.lanCidr6 && (
        <div>
          <dt>{t.wgLan6}</dt>
          <dd>
            <code>{gateway.lanCidr6}</code>
          </dd>
        </div>
      )}
      <div>
        <dt>{t.wgGuard}</dt>
        <dd>{gateway.guardPorts?.length ? fmt(t.wgGuardValue, { ports: gateway.guardPorts.join(t.listSeparator) }) : t.wgGuardNone}</dd>
      </div>
    </>
  );
}

/** Settings the panel keeps as written, such as PostUp; long, so folded away. */
function ExtraLines({ lines }: { lines: string[] }) {
  return (
    <details className="wg-extra">
      <summary>{fmt(t.wgExtraCount, { n: lines.length })}</summary>
      <pre tabIndex={0} aria-label={t.wgExtra}>
        {lines.join("\n")}
      </pre>
    </details>
  );
}

/** Edit what clients are told and the port, in a window. onClose gets a message after a save. */
function Settings({ iface, send, onClose }: { iface: Iface; send: Send; onClose: (text: string) => Promise<void> }) {
  const [form, setForm] = useState({
    endpoint: iface.endpoint ?? "",
    listenPort: iface.listenPort ?? 51820,
    dns: iface.dns.join(", "),
    routes: iface.routes.join(", "),
    address6: iface.address6 ?? "",
    lanCidr6: iface.gateway?.lanCidr6 ?? "",
  });
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState(false);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));
  const prefix = `wg-${iface.name}-set-`;
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = {
      endpoint: form.endpoint.trim(),
      listenPort: form.listenPort,
      dns: list(form.dns),
      routes: list(form.routes),
      address6: form.address6.trim(),
      ...(iface.gateway ? { lanCidr6: form.lanCidr6.trim() } : {}),
    };
    const result = await adminChange(send, path(iface.name), "PUT", body);
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onClose(form.listenPort !== iface.listenPort ? fmt(t.wgPortChanged, { port: form.listenPort }) : t.wgSaved);
  }
  return (
    <Modal title={fmt(t.wgEditTitle, { name: iface.name })} onClose={() => void onClose("")}>
      <form className="form-grid" onSubmit={submit}>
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
          <label htmlFor={prefix + "address6"}>{t.wgAddress6}</label>
          <input id={prefix + "address6"} spellCheck={false} autoCapitalize="off" value={form.address6} onChange={(e) => set("address6", e.target.value)} aria-describedby={prefix + "address6-hint"} />
          <small id={prefix + "address6-hint"}>{t.wgAddress6Change}</small>
        </div>
        {iface.gateway && (
          <div className="field">
            <label htmlFor={prefix + "lan6"}>{t.wgLan6}</label>
            <input id={prefix + "lan6"} spellCheck={false} autoCapitalize="off" value={form.lanCidr6} onChange={(e) => set("lanCidr6", e.target.value)} aria-describedby={prefix + "lan6-hint"} />
            <small id={prefix + "lan6-hint"}>{t.wgLan6Hint}</small>
          </div>
        )}
        <div className="field">
          <label htmlFor={prefix + "routes"}>{t.wgRoutes}</label>
          <input id={prefix + "routes"} spellCheck={false} value={form.routes} onChange={(e) => set("routes", e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor={prefix + "dns"}>{t.wgDns}</label>
          <input id={prefix + "dns"} spellCheck={false} value={form.dns} onChange={(e) => set("dns", e.target.value)} />
        </div>
        <p className="result wide">{t.wgSettingsHint}</p>
        <div className="buttons wide wg-modal-actions">
          <button type="button" onClick={() => void onClose("")}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {t.wgSave}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}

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
      return setMessage({ text: body?.detail ? withNote(t.wgErrCannotAdopt, body.detail) : t.apiError, failed: true });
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
                <code>{preview.address6 ? preview.address + ", " + preview.address6 : preview.address}</code>
              </dd>
            </div>
            <div>
              <dt>{t.wgPort}</dt>
              <dd>{preview.listenPort}</dd>
            </div>
            {preview.gateway && <GatewayFacts gateway={preview.gateway} />}
          </dl>
          {preview.extra.length > 0 && <ExtraLines lines={preview.extra} />}
          <table className="ops adm-table wg-adopt">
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
                  <td data-label={t.wgPeer}>
                    <Clip text={p.name} />
                  </td>
                  <td data-label={t.wgAddress}>
                    <Clip text={addresses(p)} className="code" />
                  </td>
                  <td data-label={t.wgState}>{p.disabled ? t.wgPeerOff : t.wgPeerOn}</td>
                  <td data-label={t.wgClientConfig}>{p.hasKey ? t.wgAdoptHasKey : t.wgAdoptNoKey}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {preview.skipped.length > 0 && <Notice>{fmt(t.wgAdoptSkipped, { names: preview.skipped.join(t.listSeparator) })}</Notice>}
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
  forwarding6: t.wgCheckForwarding6,
  udpOpen: t.wgCheckUdp,
  guard: t.wgCheckGuard,
  listening: t.wgCheckListening,
  endpoint: t.wgCheckEndpoint,
};

/** What the old script's diagnose and logs showed, in a window. */
function Diagnose({ name, onClose }: { name: string; onClose: () => void }) {
  const [result, setResult] = useState<{ checks: Check[]; logs: string } | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    fetch("/api/v1/admin" + path(name) + "/diagnose")
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then((body) => active && setResult(body), () => active && setFailed(true));
    return () => {
      active = false;
    };
  }, [name]);
  return (
    <Modal title={fmt(t.wgDiagnoseTitle, { name })} onClose={onClose}>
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
          <h4 className="wg-subhead">{t.wgLogs}</h4>
          <pre className="wg-logs" tabIndex={0} aria-label={t.wgLogs}>
            {result.logs || t.wgNoLogs}
          </pre>
        </>
      )}
    </Modal>
  );
}

/**
 * Traffic as two coloured pills, seen from the user: what it uploaded (the server received) and what
 * it downloaded (the server sent). The words are there for screen readers and the hover title.
 */
function Traffic({ received, sent }: { received: number; sent: number }) {
  return (
    <span className="wg-traffic">
      <span className="pill wg-up" title={fmt(t.wgUploaded, { n: bytes(received) })}>
        <span aria-hidden="true">↑</span>
        <span className="sr-only">{t.wgUpload}</span>
        {compact(received)}
      </span>
      <span className="pill wg-down" title={fmt(t.wgDownloaded, { n: bytes(sent) })}>
        <span aria-hidden="true">↓</span>
        <span className="sr-only">{t.wgDownload}</span>
        {compact(sent)}
      </span>
    </span>
  );
}

/** A byte count in at most three digits (152 MiB, 78.3 MiB), so the pills keep one width. */
function compact(n: number) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return (n >= 100 || i === 0 ? Math.round(n) : Number(n.toFixed(1))) + " " + units[i];
}

function online(p: Peer) {
  return !!p.lastHandshake && Date.now() - new Date(p.lastHandshake).getTime() < onlineWindow;
}

type PeerDialog = { kind: "config"; shown: ClientConfig } | { kind: "add" } | { kind: "remove" | "rotate" | "disable"; peer: Peer } | null;

function Peers({ iface, send, reload }: { iface: Iface; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [dialog, setDialog] = useState<PeerDialog>(null);
  const base = path(iface.name) + "/peers/";
  const onlineCount = iface.peers.filter((p) => !p.disabled && online(p)).length;
  const headId = `wg-${iface.name}-peers`;

  async function setDisabled(p: Peer, disabled: boolean) {
    const result = await adminChange(send, base + p.id, "PUT", { disabled }, fmt(disabled ? t.wgPeerDisabledName : t.wgPeerEnabledName, { name: p.name ?? "" }));
    setMessage(result.message);
    await reload();
  }
  async function remove(p: Peer) {
    const result = await adminChange(send, base + p.id, "DELETE", {}, fmt(t.wgPeerDeletedName, { name: p.name ?? "" }));
    setMessage(result.message);
    await reload();
  }
  async function show(p: Peer, action: "config" | "rotate") {
    const result = await adminChange(send, base + p.id + "/" + action, "POST");
    setMessage(result.ok ? { text: action === "rotate" ? fmt(t.wgRotated, { name: p.name ?? "" }) : "", failed: false } : result.message);
    if (result.ok) setDialog({ kind: "config", shown: result.body });
    if (action === "rotate") await reload();
  }
  const ask = (kind: "remove" | "rotate" | "disable", peer: Peer) => setDialog({ kind, peer });

  return (
    <div className="wg-peers row-cards" role="region" aria-labelledby={headId}>
      <div className="wg-peers-head">
        <h3 id={headId}>
          {t.wgPeers}
          <small>{fmt(t.wgPeerCount, { n: iface.peers.length, online: onlineCount })}</small>
        </h3>
        {iface.managed && (
          <button type="button" className="primary" onClick={() => setDialog({ kind: "add" })}>
            {t.wgAddPeer}
          </button>
        )}
      </div>
      {iface.peers.length === 0 ? (
        <p className="adm-empty wg-none">{t.wgNoPeers}</p>
      ) : (
        <table className="ops adm-table wg-table">
          <caption className="sr-only">{fmt(t.wgPeersOf, { name: iface.name })}</caption>
          <thead>
            <tr>
              <th scope="col">{t.wgPeer}</th>
              <th scope="col">{t.wgAddress}</th>
              <th scope="col">{t.wgState}</th>
              <th scope="col">{t.wgHandshakeCol}</th>
              <th scope="col">{t.wgTraffic}</th>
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
                <td data-label={t.wgPeer} className="row-title">
                  <Clip text={p.name ?? p.publicKey} className={p.name ? "wg-peer-name" : "wg-peer-name code"} />
                  {p.endpoint && <Clip text={p.endpoint} className="code" />}
                </td>
                <td data-label={t.wgAddress}>
                  <Clip text={addresses(p)} className="code" />
                </td>
                <td data-label={t.wgState}>
                  <span className={"pill " + (p.disabled ? "hold" : online(p) ? "on" : "")}>
                    <Dot />
                    {p.disabled ? t.wgPeerOff : online(p) ? t.wgPeerOnline : p.lastHandshake ? t.wgPeerOffline : t.wgPeerNever}
                  </span>
                </td>
                <td data-label={t.wgHandshakeCol}>
                  <Clip text={p.lastHandshake ? when.format(new Date(p.lastHandshake)) : "—"} />
                </td>
                <td data-label={t.wgTraffic}>
                  <Traffic received={p.received} sent={p.sent} />
                </td>
                {iface.managed && (
                  <td className="wg-actions row-actions">
                    <div>
                      <button type="button" onClick={() => void show(p, "config")}>
                        {t.wgShowConfig}
                      </button>
                      {p.disabled ? (
                        <button type="button" onClick={() => void setDisabled(p, false)}>
                          {t.wgPeerEnable}
                        </button>
                      ) : (
                        <button type="button" onClick={() => ask("disable", p)}>
                          {t.wgPeerDisable}
                        </button>
                      )}
                      <button type="button" onClick={() => ask("rotate", p)}>
                        {t.wgRotate}
                      </button>
                      <button type="button" className="caution" onClick={() => ask("remove", p)}>
                        {t.admDelete}
                      </button>
                    </div>
                  </td>
                )}
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <Feedback message={message} />
      {dialog?.kind === "config" && <ConfigWindow iface={iface.name} shown={dialog.shown} onClose={() => setDialog(null)} />}
      {dialog?.kind === "add" && <AddPeer iface={iface} send={send} reload={reload} onClose={() => setDialog(null)} />}
      {dialog?.kind === "disable" && (
        <Confirm
          title={fmt(t.wgDisableTitle, { name: dialog.peer.name ?? "" })}
          label={t.wgPeerDisable}
          onYes={() => {
            const p = dialog.peer;
            setDialog(null);
            void setDisabled(p, true);
          }}
          onNo={() => setDialog(null)}
        >
          <p>{t.wgDisableBody}</p>
        </Confirm>
      )}
      {dialog?.kind === "remove" && (
        <Confirm
          title={fmt(t.wgPeerDeleteTitle, { name: dialog.peer.name ?? "" })}
          label={t.admDelete}
          onYes={() => {
            const p = dialog.peer;
            setDialog(null);
            void remove(p);
          }}
          onNo={() => setDialog(null)}
        >
          <p>{t.wgPeerDeleteBody}</p>
        </Confirm>
      )}
      {dialog?.kind === "rotate" && (
        <Confirm
          title={fmt(t.wgRotateTitle, { name: dialog.peer.name ?? "" })}
          label={t.wgRotate}
          onYes={() => {
            const p = dialog.peer;
            setDialog(null);
            void show(p, "rotate");
          }}
          onNo={() => setDialog(null)}
        >
          <p>{t.wgRotateBody}</p>
        </Confirm>
      )}
    </div>
  );
}

/** A client's configuration with its QR code, in a window; it can be fetched again later. */
function ConfigWindow({ iface, shown, onClose }: { iface: string; shown: ClientConfig; onClose: () => void }) {
  const file = `${iface}-${shown.name.replace(/[^\p{L}\p{N}._-]+/gu, "_")}.conf`;
  return (
    <Modal title={fmt(t.wgConfigFor, { name: shown.name })} onClose={onClose}>
      <p>{shown.hasKey ? t.wgConfigHint : t.wgConfigOwnKey}</p>
      <div className={"wg-config" + (shown.qr ? " has-qr" : "")}>
        {shown.qr && <img className="wg-qr" src={"data:image/svg+xml;base64," + btoa(shown.qr)} alt={fmt(t.wgQrAlt, { name: shown.name })} />}
        <div className="wg-config-file">
          <div className="wg-config-head">
            <code>{file}</code>
            <span>
              <button type="button" className="copy" onClick={() => download(file, shown.config, "application/octet-stream")}>
                {t.admDownload}
              </button>
              <CopyButton text={shown.config} label={`${t.copy} ${t.wgClientConfig}`} />
            </span>
          </div>
          <pre tabIndex={0} aria-label={t.wgClientConfig}>
            {shown.config}
          </pre>
        </div>
      </div>
    </Modal>
  );
}

/** Adds a user in a window; on success the same window shows the new configuration. */
function AddPeer({ iface, send, reload, onClose }: { iface: Iface; send: Send; reload: Reload; onClose: () => void }) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [publicKey, setPublicKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [shown, setShown] = useState<ClientConfig | null>(null);
  const prefix = `wg-${iface.name}-add-`;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { name: name.trim(), address: address.trim(), publicKey: publicKey.trim() };
    const result = await adminChange(send, path(iface.name) + "/peers", "POST", body);
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    setShown(result.body);
    await reload();
  }

  if (shown) return <ConfigWindow iface={iface.name} shown={shown} onClose={onClose} />;
  return (
    <Modal title={fmt(t.wgAddPeerTo, { name: iface.name })} onClose={onClose}>
      <form className="form-grid" onSubmit={submit}>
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
        <div className="buttons wide wg-modal-actions">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {t.wgAddPeer}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}

function NewInterface({ send, reload }: { send: Send; reload: Reload }) {
  // location.hostname keeps the brackets of an IPv6 address; the endpoint is written without them.
  const [form, setForm] = useState({ name: "wg0", address: "10.8.0.1/24", address6: "", listenPort: 51820, endpoint: location.hostname.replace(/^\[|\]$/g, ""), dns: "", routes: "" });
  const [gateway, setGateway] = useState(false);
  const [lan, setLan] = useState({ lanCidr: "192.168.0.0/24", lanGateway: "192.168.0.1", lanCidr6: "", guardPorts: "22, 3389" });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const set = <K extends keyof typeof form>(key: K, value: (typeof form)[K]) => setForm((f) => ({ ...f, [key]: value }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = {
      ...form,
      name: form.name.trim(),
      address6: form.address6.trim(),
      endpoint: form.endpoint.trim(),
      dns: list(form.dns),
      routes: list(form.routes),
      gateway: gateway ? { lanCidr: lan.lanCidr.trim(), lanGateway: lan.lanGateway.trim(), lanCidr6: lan.lanCidr6.trim(), guardPorts: list(lan.guardPorts).map(Number) } : null,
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
          <label htmlFor="wg-port">{t.wgPort}</label>
          <input id="wg-port" type="number" required min={1} max={65535} value={form.listenPort} onChange={(e) => set("listenPort", Number(e.target.value))} />
        </div>
        <div className="field">
          <label htmlFor="wg-address">{t.wgAddress}</label>
          <input id="wg-address" required spellCheck={false} value={form.address} onChange={(e) => set("address", e.target.value)} aria-describedby="wg-address-hint" />
          <small id="wg-address-hint">{t.wgAddressHint}</small>
        </div>
        <div className="field">
          <label htmlFor="wg-address6">{t.wgAddress6}</label>
          <input id="wg-address6" spellCheck={false} autoCapitalize="off" placeholder="fd42:8::1/64" value={form.address6} onChange={(e) => set("address6", e.target.value)} aria-describedby="wg-address6-hint" />
          <small id="wg-address6-hint">{t.wgAddress6Hint}</small>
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
            <div className="field">
              <label htmlFor="wg-lan6">{t.wgLan6}</label>
              <input id="wg-lan6" spellCheck={false} autoCapitalize="off" value={lan.lanCidr6} onChange={(e) => setLan({ ...lan, lanCidr6: e.target.value })} aria-describedby="wg-lan6-hint" />
              <small id="wg-lan6-hint">{t.wgLan6Hint}</small>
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
