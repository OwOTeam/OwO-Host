// The WireGuard page's client side: tunnels from this host to someone else's server.
import { useState } from "react";
import { adminChange, adminError } from "./adminApi";
import { Confirm } from "./Confirm";
import type { Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { CopyButton, Dot, Notice } from "./ui";
import { AddClient, clientPath as path, EditClient } from "./WireGuardClientForms";
import { Diagnose, Feedback, none, recent, Traffic, when, type Reload } from "./wgParts";

export interface Client {
  name: string;
  managed: boolean;
  /** Why a hand-written tunnel cannot be taken over. */
  problem?: { error: string; detail?: string };
  addresses: string[];
  dns: string[];
  mtu?: number;
  listenPort?: number;
  publicKey?: string;
  peer: { publicKey: string; endpoint: string; allowedIps: string[]; keepalive: number; hasPresharedKey: boolean } | null;
  fullTunnel: boolean;
  active: boolean;
  enabled: boolean;
  status: { endpoint?: string; lastHandshake: string | null; received: number; sent: number } | null;
}

const clientChecks = { endpoint: t.wgcCheckEndpoint };

export function Clients({ clients, resolvconf, send, reload }: { clients: Client[]; resolvconf: boolean; send: Send; reload: Reload }) {
  return (
    <>
      <AddClient send={send} reload={reload} />
      {!resolvconf && clients.some((c) => c.dns.length > 0) && <Notice>{t.wgcNoResolvconf}</Notice>}
      {clients.length === 0 && <p className="card card-body adm-empty">{t.wgcNone}</p>}
      {clients.map((c) => (
        <Tunnel key={c.name} tunnel={c} send={send} reload={reload} />
      ))}
    </>
  );
}

function Tunnel({ tunnel: c, send, reload }: { tunnel: Client; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState("");
  const [open, setOpen] = useState<"" | "connect" | "autostart" | "edit" | "diagnose" | "remove">("");
  const titleId = `wgc-${c.name}`;
  const connected = c.active && recent(c.status?.lastHandshake);

  async function service(action: "start" | "stop" | "enable" | "disable", done = t.wgDone) {
    setOpen("");
    setBusy(action);
    const result = await adminChange(send, path(c.name) + "/service", "POST", { action }, done);
    setBusy("");
    setMessage(result.message);
    await reload();
  }
  async function adopt() {
    const result = await adminChange(send, path(c.name) + "/adopt", "POST", {}, fmt(t.wgcAdopted, { name: c.name }));
    setMessage(result.message);
    await reload();
  }
  async function remove() {
    setOpen("");
    const result = await adminChange(send, path(c.name), "DELETE");
    if (!result.ok) setMessage(result.message);
    await reload();
  }
  const connect = () => (c.fullTunnel ? setOpen("connect") : void service("start", fmt(t.wgcConnectedName, { name: c.name })));
  const autostart = () => (c.enabled ? void service("disable") : c.fullTunnel ? setOpen("autostart") : void service("enable"));

  return (
    <section className="card wg-iface" aria-labelledby={titleId}>
      <div className="listHead">
        <h2 id={titleId} className="wg-title">
          {c.name}
          <span className={"pill " + (connected ? "on" : c.active ? "hold" : "")}>
            <Dot />
            {connected ? t.wgcConnected : c.active ? t.wgcWaiting : t.wgcDisconnected}
          </span>
          <small className="wg-autostart">{c.enabled ? t.wgAutostartOn : t.wgAutostartOff}</small>
        </h2>
        <div className="wg-service" role="group" aria-label={t.wgcServiceGroup}>
          {c.active ? (
            <button type="button" className="caution" disabled={!!busy} onClick={() => void service("stop", fmt(t.wgcDisconnectedName, { name: c.name }))}>
              {t.wgcDisconnect}
            </button>
          ) : (
            <button type="button" disabled={!!busy} aria-busy={busy === "start" || undefined} onClick={connect}>
              {busy === "start" && <span className="spinner" aria-hidden="true" />}
              {busy === "start" ? t.wgcConnecting : t.wgcConnect}
            </button>
          )}
        </div>
      </div>
      <div className="card-body">
        <div className="adm-stack">
          {!c.managed && (
            <>
              <Notice>{c.problem ? fmt(t.wgcCannotAdopt, { reason: adminError(c.problem) }) : t.wgcUnmanaged}</Notice>
              {!c.problem && (
                <div className="buttons">
                  <button type="button" onClick={() => void adopt()}>
                    {t.wgcAdopt}
                  </button>
                </div>
              )}
            </>
          )}
          {c.peer && <TunnelFacts tunnel={c} />}
        </div>
      </div>
      <div className="toolbar wg-tools" role="group" aria-label={t.wgcManageGroup}>
        {c.managed && (
          <button type="button" onClick={() => setOpen("edit")}>
            {t.wgEdit}
          </button>
        )}
        <button type="button" onClick={() => setOpen("diagnose")}>
          {t.wgDiagnose}
        </button>
        <button type="button" disabled={!!busy} onClick={autostart}>
          {c.enabled ? t.wgAutostartDisable : t.wgAutostartEnable}
        </button>
        {c.managed && (
          <button type="button" className="caution wg-push" onClick={() => setOpen("remove")}>
            {t.wgcDelete}
          </button>
        )}
      </div>
      <Feedback message={message} />
      {open === "connect" && (
        <Confirm title={fmt(t.wgcConnectTitle, { name: c.name })} label={t.wgcConnect} onYes={() => void service("start", fmt(t.wgcConnectedName, { name: c.name }))} onNo={() => setOpen("")}>
          <p>{t.wgcConnectFull}</p>
          <p>{t.wgcConnectInbound}</p>
          <p>{t.wgcConnectCheck}</p>
        </Confirm>
      )}
      {open === "autostart" && (
        <Confirm title={t.wgAutostartEnable} label={t.wgAutostartEnable} onYes={() => void service("enable")} onNo={() => setOpen("")}>
          <p>{t.wgcAutostartFull}</p>
        </Confirm>
      )}
      {open === "edit" && (
        <EditClient
          tunnel={c}
          send={send}
          onClose={async (text) => {
            setOpen("");
            if (text) setMessage({ text, failed: false });
            await reload();
          }}
        />
      )}
      {open === "diagnose" && <Diagnose path={path(c.name)} name={c.name} labels={clientChecks} onClose={() => setOpen("")} />}
      {open === "remove" && (
        <Confirm title={fmt(t.wgcDeleteTitle, { name: c.name })} name={c.name} label={t.wgcDelete} onYes={() => void remove()} onNo={() => setOpen("")}>
          <p>{t.wgcDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}

function TunnelFacts({ tunnel: c }: { tunnel: Client }) {
  const peer = c.peer!;
  return (
    <dl className="adm-facts">
      <div>
        <dt>{t.wgcServer}</dt>
        <dd>
          <code>{peer.endpoint}</code>
        </dd>
      </div>
      <div>
        <dt>{t.wgcAddresses}</dt>
        <dd>
          <code>{c.addresses.join(", ")}</code>
        </dd>
      </div>
      <div>
        <dt>{t.wgcAllowed}</dt>
        <dd>
          <code>{peer.allowedIps.join(", ")}</code>
          {c.fullTunnel && <small className="adm-sub">{t.wgcFull}</small>}
        </dd>
      </div>
      {c.dns.length > 0 && (
        <div>
          <dt>{t.wgDns}</dt>
          <dd>
            <code>{c.dns.join(", ")}</code>
          </dd>
        </div>
      )}
      <div>
        <dt>{t.wgcHandshake}</dt>
        <dd>{c.status?.lastHandshake ? when.format(new Date(c.status.lastHandshake)) : "—"}</dd>
      </div>
      {c.status && (
        <div>
          <dt>{t.wgcTraffic}</dt>
          <dd>
            <Traffic up={c.status.sent} down={c.status.received} upTitle={t.wgcUploaded} downTitle={t.wgcDownloaded} />
          </dd>
        </div>
      )}
      {c.publicKey && (
        <div className="adm-wide">
          <dt>{t.wgcOwnKey}</dt>
          <dd className="adm-key">
            <code>{c.publicKey}</code>
            <CopyButton text={c.publicKey} label={fmt(t.wgcCopyKey, { name: c.name })} />
          </dd>
        </div>
      )}
    </dl>
  );
}
