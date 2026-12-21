// The WireGuard page's client-side forms: adding a tunnel from a file or by hand, and changing one.
import { useState, type FormEvent } from "react";
import { adminChange } from "./adminApi";
import { Modal, ResultLine } from "./adminUi";
import type { Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { CopyButton } from "./ui";
import type { Client } from "./WireGuardClient";
import { list, none, type Reload } from "./wgParts";

export const clientPath = (name: string) => `/wireguard/clients/${encodeURIComponent(name)}`;

type Fields = { privateKey: string; addresses: string; dns: string; mtu: string; publicKey: string; presharedKey: string; endpoint: string; allowedIps: string; keepalive: string };

const blank: Fields = { privateKey: "", addresses: "", dns: "", mtu: "", publicKey: "", presharedKey: "", endpoint: "", allowedIps: "", keepalive: "25" };

/** The settings as the helper takes them. */
const settings = (f: Fields) => ({
  privateKey: f.privateKey.trim(),
  addresses: list(f.addresses),
  dns: list(f.dns),
  mtu: Number(f.mtu) || 0,
  publicKey: f.publicKey.trim(),
  presharedKey: f.presharedKey.trim(),
  endpoint: f.endpoint.trim(),
  allowedIps: list(f.allowedIps),
  keepalive: Number(f.keepalive) || 0,
});

/** The fields of a tunnel, for adding one and for changing it; editing leaves the keys empty. */
function SettingsFields({ prefix, form, set, editing }: { prefix: string; form: Fields; set: (key: keyof Fields, value: string) => void; editing: boolean }) {
  const text = (key: keyof Fields, label: string, hint: string, props: { required?: boolean; wide?: boolean; placeholder?: string; type?: string } = {}) => (
    <div className={"field" + (props.wide ? " wide" : "")}>
      <label htmlFor={prefix + key}>{label}</label>
      <input
        id={prefix + key}
        type={props.type ?? "text"}
        required={props.required}
        placeholder={props.placeholder}
        spellCheck={false}
        autoCapitalize="off"
        autoComplete="off"
        value={form[key]}
        onChange={(e) => set(key, e.target.value)}
        aria-describedby={hint ? prefix + key + "-hint" : undefined}
      />
      {hint && <small id={prefix + key + "-hint"}>{hint}</small>}
    </div>
  );
  return (
    <>
      {text("endpoint", t.wgcEndpoint, t.wgcEndpointHint, { required: true, placeholder: "vpn.example.com:51820" })}
      {text("addresses", t.wgcAddresses, t.wgcAddressesHint, { required: true, placeholder: "10.8.0.2/32" })}
      {text("publicKey", t.wgcServerKey, "", { required: true, wide: true })}
      {text("allowedIps", t.wgcAllowed, t.wgcAllowedHint, { required: true, placeholder: "10.8.0.0/24" })}
      {text("dns", t.wgDns, t.wgcDnsHint)}
      {text("keepalive", t.wgcKeepalive, t.wgcKeepaliveHint, { type: "number" })}
      {text("mtu", t.wgcMtu, t.wgcMtuHint, { type: "number" })}
      {text("presharedKey", t.wgcPsk, editing ? t.wgcPskKeep : "", { wide: true })}
      {text("privateKey", t.wgcPrivateKey, editing ? t.wgcPrivateKeyKeep : t.wgcPrivateKeyNew, { wide: true })}
    </>
  );
}

export function EditClient({ tunnel: c, send, onClose }: { tunnel: Client; send: Send; onClose: (text: string) => Promise<void> }) {
  const peer = c.peer!;
  const [form, setForm] = useState<Fields>({
    ...blank,
    addresses: c.addresses.join(", "),
    dns: c.dns.join(", "),
    mtu: c.mtu ? String(c.mtu) : "",
    publicKey: peer.publicKey,
    endpoint: peer.endpoint,
    allowedIps: peer.allowedIps.join(", "),
    keepalive: String(peer.keepalive),
  });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const result = await adminChange(send, clientPath(c.name), "PUT", settings(form));
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onClose(fmt(t.wgcSaved, { name: c.name }));
  }
  return (
    <Modal title={fmt(t.wgcEditTitle, { name: c.name })} onClose={() => void onClose("")}>
      <form className="form-grid" onSubmit={submit}>
        <SettingsFields prefix={`wgc-${c.name}-edit-`} form={form} set={(k, v) => setForm((f) => ({ ...f, [k]: v }))} editing />
        {c.active && <p className="result wide">{t.wgcEditHint}</p>}
        <div className="buttons wide wg-modal-actions">
          <button type="button" onClick={() => void onClose("")}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.wgSave}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}

/**
 * Adding sits above the tunnels and stays folded: importing a file opens below the heading, filling
 * one in opens a window. A generated key's public half then shows in a window too.
 */
export function AddClient({ send, reload }: { send: Send; reload: Reload }) {
  const [importing, setImporting] = useState(false);
  const [manual, setManual] = useState(false);
  const [newKey, setNewKey] = useState<{ name: string; key: string } | null>(null);
  return (
    <section className="card" aria-labelledby="wgc-add">
      <div className="listHead">
        <h2 id="wgc-add">{t.wgcAdd}</h2>
        <div className="wg-service">
          <button type="button" aria-expanded={importing} aria-controls="wgc-import" onClick={() => setImporting(!importing)}>
            {t.wgcImportMode}
            <span className="wg-chevron" aria-hidden="true" />
          </button>
          <button type="button" onClick={() => setManual(true)}>
            {t.wgcManualMode}
          </button>
        </div>
      </div>
      {/* Kept while folded, so what was pasted is still there when it opens again. */}
      <ImportClient send={send} reload={reload} hidden={!importing} />
      {manual && (
        <ManualClient
          send={send}
          onClose={async (added) => {
            setManual(false);
            if (added) {
              if (added.key) setNewKey({ name: added.name, key: added.key });
              await reload();
            }
          }}
        />
      )}
      {newKey && (
        <Modal title={fmt(t.wgcKeyTitle, { name: newKey.name })} onClose={() => setNewKey(null)}>
          <p>{t.wgcKeyBody}</p>
          <p className="adm-key">
            <code>{newKey.key}</code>
            <CopyButton text={newKey.key} label={fmt(t.wgcCopyKey, { name: newKey.name })} />
          </p>
        </Modal>
      )}
    </section>
  );
}

const namePattern = /^[A-Za-z0-9_=+.-]{1,15}$/;

function NameField({ id, value, onChange, wide }: { id: string; value: string; onChange: (value: string) => void; wide?: boolean }) {
  return (
    <div className={"field" + (wide ? " wide" : "")}>
      <label htmlFor={id}>{t.wgcName}</label>
      <input id={id} required maxLength={15} pattern="[A-Za-z0-9_=+.\-]{1,15}" spellCheck={false} autoCapitalize="off" value={value} onChange={(e) => onChange(e.target.value)} aria-describedby={id + "-hint"} />
      <small id={id + "-hint"}>{t.wgcNameHint}</small>
    </div>
  );
}

/** A file chosen from disk or pasted. */
function ImportClient({ send, reload, hidden }: { send: Send; reload: Reload; hidden: boolean }) {
  const [name, setName] = useState("");
  const [config, setConfig] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);

  async function pick(file: File | undefined) {
    if (!file) return;
    setConfig(await file.text());
    // A file named like an interface names the tunnel, as wg-quick would.
    const base = file.name.replace(/\.conf$/i, "");
    if (!name && namePattern.test(base)) setName(base);
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const n = name.trim();
    const result = await adminChange(send, "/wireguard/clients/import", "POST", { name: n, config }, fmt(t.wgcImported, { name: n }));
    setBusy(false);
    setMessage(result.message);
    if (!result.ok) return;
    setName("");
    setConfig("");
    await reload();
  }
  return (
    <form id="wgc-import" className="form-grid card-body wg-import" hidden={hidden} onSubmit={submit}>
      <NameField id="wgc-name" value={name} onChange={setName} />
      <div className="field">
        <label htmlFor="wgc-file">{t.wgcFile}</label>
        <input id="wgc-file" type="file" accept=".conf,text/plain" onChange={(e) => void pick(e.target.files?.[0])} aria-describedby="wgc-file-hint" />
        <small id="wgc-file-hint">{t.wgcFileHint}</small>
      </div>
      <div className="field wide">
        <label htmlFor="wgc-text">{t.wgcText}</label>
        <textarea id="wgc-text" className="wg-paste" required rows={8} spellCheck={false} autoCapitalize="off" value={config} onChange={(e) => setConfig(e.target.value)} placeholder={"[Interface]\nPrivateKey = …\nAddress = 10.8.0.2/32\n\n[Peer]\nPublicKey = …\nEndpoint = vpn.example.com:51820\nAllowedIPs = 10.8.0.0/24"} aria-describedby="wgc-text-hint" />
        <small id="wgc-text-hint">{t.wgcImportHint}</small>
      </div>
      <div className="buttons wide">
        <button className="primary" disabled={busy}>
          {busy && <span className="spinner" aria-hidden="true" />}
          {t.wgcImport}
        </button>
      </div>
      <ResultLine message={message} />
    </form>
  );
}

/** The form in a window. onClose gets the new tunnel, with its public key when the panel made the private one. */
function ManualClient({ send, onClose }: { send: Send; onClose: (added: { name: string; key?: string } | null) => Promise<void> }) {
  const [name, setName] = useState("");
  const [form, setForm] = useState(blank);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const n = name.trim();
    const result = await adminChange(send, "/wireguard/clients", "POST", { name: n, ...settings(form) }, fmt(t.wgcCreated, { name: n }));
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onClose({ name: n, key: form.privateKey.trim() ? undefined : result.body.publicKey });
  }
  return (
    <Modal title={t.wgcManualTitle} onClose={() => void onClose(null)}>
      <form className="form-grid" onSubmit={submit}>
        <NameField id="wgc-new-name" value={name} onChange={setName} wide />
        <SettingsFields prefix="wgc-new-" form={form} set={(k, v) => setForm((f) => ({ ...f, [k]: v }))} editing={false} />
        <div className="buttons wide wg-modal-actions">
          <button type="button" onClick={() => void onClose(null)}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {t.wgcCreate}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}
