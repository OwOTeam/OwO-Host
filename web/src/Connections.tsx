import { useCallback, useEffect, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import { change, json, useElevation, type Message, type Send } from "./Elevate";
import { fmt, t, locale, withNote } from "./i18n";
import { CopyButton, download, Notice, PageHeader, TerminalOff } from "./ui";
import { Outcome } from "./toast";
import "./connections.css";

interface Connection {
  id: string;
  name: string;
  kind: "local" | "ssh";
  program?: string;
  args?: string[];
  host?: string;
  port?: number;
  user?: string;
  auth?: "key" | "password";
  keyId?: string;
}
interface Pair {
  id: string;
  name: string;
  type: string;
  publicKey: string;
  fingerprint: string;
  created: string;
}
interface Entry {
  type: string;
  fingerprint: string;
  comment: string;
  options?: string;
}
interface HostKey {
  id: string;
  name: string;
  type: string;
  fingerprint: string;
  publicKey: string;
  encrypted: boolean;
}
interface Keys {
  pairs: Pair[];
  hostKeys: HostKey[];
  hostKeyDir: string;
  authorized: { path: string; version: string; entries: Entry[] };
}

const when = new Intl.DateTimeFormat(locale, { dateStyle: "medium" });

export function Connections() {
  const [list, setList] = useState<Connection[] | null>(null);
  const [keys, setKeys] = useState<Keys | null>(null);
  const [failed, setFailed] = useState<"" | "off" | "error">("");
  const { send, dialog } = useElevation();
  const load = useCallback(async () => {
    try {
      const [targets, k] = await Promise.all(
        ["/api/v1/terminal/targets", "/api/v1/keys"].map((u) => fetch(u).then((r) => (r.ok ? r.json() : Promise.reject(r.status)))),
      );
      setList(targets.connections);
      setKeys(k);
      setFailed("");
    } catch (status) {
      setFailed(status === 404 ? "off" : "error");
    }
  }, []);
  useEffect(() => void load(), [load]);

  return (
    <main id="connections" tabIndex={-1}>
      <PageHeader title={t.connectionsPage} />
      {failed === "error" && <Notice role="status">{t.apiError}</Notice>}
      {failed === "off" && <TerminalOff />}
      {list && keys && (
        <>
          <SavedConnections list={list} pairs={keys.pairs} hostKeys={keys.hostKeys} send={send} reload={load} />
          <AuthorizedKeys keys={keys} send={send} reload={load} />
          <KeyPairs pairs={keys.pairs} send={send} reload={load} />
          <HostKeys keys={keys} />
        </>
      )}
      {dialog}
    </main>
  );
}

const blank: Connection = { id: "", name: "", kind: "ssh", host: "", port: 22, user: "", auth: "key", keyId: "", program: "", args: [] };
const connErrors: Record<string, string> = {
  programMissing: t.connErrProgram,
  invalid: t.connErrInvalid,
  keyMissing: t.connErrKey,
  notFound: t.termErrNotFound,
};

function SavedConnections({ list, pairs, hostKeys, send, reload }: { list: Connection[]; pairs: Pair[]; hostKeys: HostKey[]; send: Send; reload: () => Promise<void> }) {
  const [form, setForm] = useState<Connection>(blank);
  const [args, setArgs] = useState("");
  const [message, setMessage] = useState<Message>({ text: "", failed: false });
  const [removing, setRemoving] = useState<Connection | null>(null);
  const set = <K extends keyof Connection>(key: K, value: Connection[K]) => setForm((f) => ({ ...f, [key]: value }));
  const editing = form.id !== "";
  // A key made after this form appeared is offered too; until one is picked, the first is used.
  const usable = [...pairs, ...hostKeys];
  const keyId = usable.some((k) => k.id === form.keyId) ? form.keyId : (usable[0]?.id ?? "");

  function edit(c: Connection) {
    setForm({ ...blank, ...c });
    setArgs((c.args ?? []).join("\n"));
    setMessage({ text: "", failed: false });
  }
  function reset() {
    setForm(blank);
    setArgs("");
  }

  async function submit(event: FormEvent) {
    event.preventDefault();
    const body: Partial<Connection> =
      form.kind === "local"
        ? { name: form.name.trim(), kind: "local", program: form.program?.trim(), args: args.split("\n").filter((a) => a !== "") }
        : { name: form.name.trim(), kind: "ssh", host: form.host?.trim(), port: Number(form.port), user: form.user?.trim(), auth: form.auth, keyId: form.auth === "key" ? keyId : "" };
    const url = editing ? `/api/v1/connections/${form.id}` : "/api/v1/connections";
    const result = await change(send, url, json(editing ? "PUT" : "POST", body), connErrors, t.connSavedOk);
    setMessage(result.message);
    if (result.ok) {
      reset();
      await reload();
    }
  }

  async function remove(c: Connection) {
    const result = await change(send, `/api/v1/connections/${c.id}`, { method: "DELETE" }, connErrors, "");
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card" aria-labelledby="conn-title">
      <div className="listHead">
        <h2 id="conn-title">{t.connSaved}</h2>
      </div>
      {list.length === 0 ? (
        <p className="card-body conn-empty">{t.connNone}</p>
      ) : (
        <table className="ops">
          <thead>
            <tr>
              <th scope="col">{t.connName}</th>
              <th scope="col">{t.connTarget}</th>
              <th scope="col">{t.connAuth}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {list.map((c) => (
              <tr key={c.id}>
                <td data-label={t.connName}>{c.name}</td>
                <td data-label={t.connTarget}>
                  <code>{c.kind === "ssh" ? `${c.user}@${c.host}:${c.port}` : [c.program, ...(c.args ?? [])].join(" ")}</code>
                </td>
                <td data-label={t.connAuth}>
                  {c.kind === "local" ? t.connLocal : c.auth === "key" ? (usable.find((k) => k.id === c.keyId)?.name ?? t.connErrKey) : t.connAuthPassword}
                </td>
                <td className="conn-actions">
                  <button type="button" onClick={() => edit(c)}>
                    {t.connEdit}
                  </button>
                  <button type="button" className="caution" onClick={() => setRemoving(c)}>
                    {t.connDelete}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body" onSubmit={submit}>
        <h3 className="form-intro">{editing ? t.connEdit : t.connAdd}</h3>
        <div className="field">
          <label htmlFor="conn-name">{t.connName}</label>
          <input id="conn-name" required maxLength={60} value={form.name} onChange={(e) => set("name", e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor="conn-kind">{t.connKind}</label>
          <select id="conn-kind" value={form.kind} onChange={(e) => set("kind", e.target.value as Connection["kind"])}>
            <option value="ssh">{t.connSSH}</option>
            <option value="local">{t.connLocal}</option>
          </select>
        </div>
        {form.kind === "local" ? (
          <>
            <div className="field wide">
              <label htmlFor="conn-program">{t.connProgram}</label>
              <input id="conn-program" required spellCheck={false} value={form.program} onChange={(e) => set("program", e.target.value)} placeholder="/usr/bin/zsh" />
            </div>
            <div className="field wide">
              <label htmlFor="conn-args">{t.connArgs}</label>
              <textarea id="conn-args" rows={2} spellCheck={false} value={args} onChange={(e) => setArgs(e.target.value)} aria-describedby="conn-args-hint" />
              <small id="conn-args-hint">{t.connArgsHint}</small>
            </div>
          </>
        ) : (
          <>
            <div className="field">
              <label htmlFor="conn-host">{t.connHost}</label>
              <input id="conn-host" required spellCheck={false} autoCapitalize="off" value={form.host} onChange={(e) => set("host", e.target.value)} placeholder="192.168.1.20" />
            </div>
            <div className="field">
              <label htmlFor="conn-port">{t.connPort}</label>
              <input id="conn-port" type="number" required min={1} max={65535} value={form.port} onChange={(e) => set("port", Number(e.target.value))} />
            </div>
            <div className="field">
              <label htmlFor="conn-user">{t.connUser}</label>
              <input id="conn-user" required spellCheck={false} autoCapitalize="off" value={form.user} onChange={(e) => set("user", e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="conn-auth">{t.connAuth}</label>
              <select id="conn-auth" value={form.auth} onChange={(e) => set("auth", e.target.value as Connection["auth"])}>
                <option value="key">{t.connAuthKey}</option>
                <option value="password">{t.connAuthPassword}</option>
              </select>
            </div>
            {form.auth === "key" && (
              <div className="field wide">
                <label htmlFor="conn-key">{t.connKey}</label>
                {usable.length === 0 ? (
                  <small id="conn-key">{t.connNoKey}</small>
                ) : (
                  <select id="conn-key" value={keyId} onChange={(e) => set("keyId", e.target.value)}>
                    {pairs.length > 0 && (
                      <optgroup label={t.keysPairs}>
                        {pairs.map((p) => (
                          <option key={p.id} value={p.id}>
                            {withNote(p.name, p.type)}
                          </option>
                        ))}
                      </optgroup>
                    )}
                    {hostKeys.length > 0 && (
                      <optgroup label={t.keysHost}>
                        {hostKeys.map((k) => (
                          <option key={k.id} value={k.id}>
                            {k.type ? withNote(k.name, k.type) : k.name}
                          </option>
                        ))}
                      </optgroup>
                    )}
                  </select>
                )}
              </div>
            )}
          </>
        )}
        <div className="buttons wide">
          <button className="primary" disabled={form.kind === "ssh" && form.auth === "key" && usable.length === 0}>
            {t.connSave}
          </button>
          {editing && (
            <button type="button" onClick={reset}>
              {t.connCancel}
            </button>
          )}
        </div>
        <Outcome report={message} className="result wide" />
      </form>
      {removing && (
        <Confirm
          title={fmt(t.connDeleteTitle, { name: removing.name })}
          label={t.connDelete}
          onYes={() => {
            const c = removing;
            setRemoving(null);
            void remove(c);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.connDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}

const keyErrors: Record<string, string> = {
  invalidKey: t.keysErrInvalid,
  duplicate: t.keysErrDuplicate,
  changed: t.keysErrChanged,
  invalid: t.keysErrName,
  notFound: t.termErrNotFound,
};

function AuthorizedKeys({ keys, send, reload }: { keys: Keys; send: Send; reload: () => Promise<void> }) {
  const { authorized } = keys;
  const [line, setLine] = useState("");
  const [message, setMessage] = useState<Message>({ text: "", failed: false });
  const [removing, setRemoving] = useState<Entry | null>(null);
  const windows = authorized.path.includes("\\");
  const user = authorized.path.split(/[\\/]/).at(-3) ?? "";

  async function add(event: FormEvent) {
    event.preventDefault();
    const result = await change(send, "/api/v1/keys/authorized", json("POST", { version: authorized.version, line }), keyErrors, t.keysAddOk);
    setMessage(result.message);
    if (result.ok) setLine("");
    await reload();
  }
  async function remove(e: Entry) {
    const body = { version: authorized.version, fingerprint: e.fingerprint };
    const result = await change(send, "/api/v1/keys/authorized/remove", json("POST", body), keyErrors, t.keysRemoveOk);
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card" aria-labelledby="auth-title">
      <div className="listHead">
        <h2 id="auth-title">{t.keysAuthorized}</h2>
        <code className="conn-path">{authorized.path}</code>
      </div>
      <div className="card-body conn-intro">
        <p>{fmt(t.keysAuthorizedHint, { user })}</p>
        {windows && <Notice>{t.keysAuthorizedWindows}</Notice>}
      </div>
      {authorized.entries.length === 0 ? (
        <p className="card-body conn-empty">{t.keysAuthorizedEmpty}</p>
      ) : (
        <table className="ops conn-authorized">
          <thead>
            <tr>
              <th scope="col">{t.keysComment}</th>
              <th scope="col">{t.keysType}</th>
              <th scope="col">{t.keysFingerprint}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {authorized.entries.map((e) => (
              <tr key={e.fingerprint}>
                <td data-label={t.keysComment}>
                  {e.comment || "—"}
                  {e.options && <small className="conn-options">{fmt(t.labelValue, { label: t.keysOptions, value: e.options })}</small>}
                </td>
                <td data-label={t.keysType}>{e.type}</td>
                <td data-label={t.keysFingerprint}>
                  <code>{e.fingerprint}</code>
                </td>
                <td className="conn-actions">
                  <button type="button" className="caution" onClick={() => setRemoving(e)}>
                    {t.connDelete}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body" onSubmit={add}>
        <div className="field wide">
          <label htmlFor="auth-line">{t.keysAddLine}</label>
          <textarea id="auth-line" rows={2} required spellCheck={false} value={line} onChange={(e) => setLine(e.target.value)} aria-describedby="auth-line-hint" />
          <small id="auth-line-hint">{t.keysAddLineHint}</small>
        </div>
        <div className="buttons wide">
          <button className="primary">{t.keysAddLine}</button>
        </div>
        <Outcome report={message} className="result wide" />
      </form>
      {removing && (
        <Confirm
          title={fmt(t.keysRemoveTitle, { name: removing.comment || removing.fingerprint })}
          label={t.connDelete}
          onYes={() => {
            const e = removing;
            setRemoving(null);
            void remove(e);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.keysRemoveBody}</p>
          <p>
            <code>{removing.fingerprint}</code>
          </p>
          {authorized.entries.length === 1 && <p className="warn">{t.keysRemoveLast}</p>}
        </Confirm>
      )}
    </section>
  );
}

function KeyPairs({ pairs, send, reload }: { pairs: Pair[]; send: Send; reload: () => Promise<void> }) {
  const [name, setName] = useState("");
  const [kind, setKind] = useState("ed25519");
  const [authorize, setAuthorize] = useState(false);
  const [save, setSave] = useState(false);
  const [passphrase, setPassphrase] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<Message>({ text: "", failed: false });
  const [removing, setRemoving] = useState<Pair | null>(null);

  async function generate(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setMessage({ text: t.keysGenerating, failed: false, busy: true });
    const body = { name: name.trim(), type: kind, authorize, download: save, passphrase: save ? passphrase : "" };
    const result = await change(send, "/api/v1/keys", json("POST", body), keyErrors, "");
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    const pair: Pair = result.body.pair;
    const notes = [fmt(t.keysGenerated, { name: pair.name })];
    if (result.body.privateKey) {
      download(`owohost-${pair.name.replace(/[^\w.-]+/g, "_")}`, result.body.privateKey);
      notes.push(t.keysDownloaded);
    }
    if (result.body.authorized === "failed") notes.push(t.keysAuthorizeFailed);
    setMessage({ text: notes.join(" "), failed: result.body.authorized === "failed", stay: !!result.body.privateKey });
    setName("");
    setPassphrase("");
    await reload();
  }
  async function remove(p: Pair) {
    const result = await change(send, `/api/v1/keys/${p.id}`, { method: "DELETE" }, keyErrors, "");
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card" aria-labelledby="pairs-title">
      <div className="listHead">
        <h2 id="pairs-title">{t.keysPairs}</h2>
      </div>
      <p className="card-body conn-intro">{t.keysPairsHint}</p>
      {pairs.length === 0 ? (
        <p className="card-body conn-empty">{t.keysPairsEmpty}</p>
      ) : (
        <table className="ops">
          <thead>
            <tr>
              <th scope="col">{t.keysName}</th>
              <th scope="col">{t.keysType}</th>
              <th scope="col">{t.keysFingerprint}</th>
              <th scope="col">{t.keysCreated}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {pairs.map((p) => (
              <tr key={p.id}>
                <td data-label={t.keysName}>{p.name}</td>
                <td data-label={t.keysType}>{p.type}</td>
                <td data-label={t.keysFingerprint}>
                  <code>{p.fingerprint}</code>
                </td>
                <td data-label={t.keysCreated}>{when.format(new Date(p.created))}</td>
                <td className="conn-actions">
                  <CopyButton text={p.publicKey} label={fmt(t.keysCopyPublic, { name: p.name })} />
                  <button type="button" className="caution" onClick={() => setRemoving(p)}>
                    {t.connDelete}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body" onSubmit={generate}>
        <h3 className="form-intro">{t.keysGenerate}</h3>
        <div className="field">
          <label htmlFor="key-name">{t.keysName}</label>
          <input id="key-name" required maxLength={60} value={name} onChange={(e) => setName(e.target.value)} placeholder="owohost@host" />
        </div>
        <div className="field">
          <label htmlFor="key-kind">{t.keysKind}</label>
          <select id="key-kind" value={kind} onChange={(e) => setKind(e.target.value)}>
            <option value="ed25519">Ed25519</option>
            <option value="rsa">RSA 4096</option>
          </select>
        </div>
        <label className="check wide">
          <input type="checkbox" checked={authorize} onChange={(e) => setAuthorize(e.target.checked)} />
          {t.keysAuthorize}
        </label>
        <label className="check wide">
          <input type="checkbox" checked={save} onChange={(e) => setSave(e.target.checked)} />
          {t.keysDownload}
        </label>
        {save && (
          <div className="field wide">
            <label htmlFor="key-pass">{t.keysPassphrase}</label>
            <input id="key-pass" type="password" autoComplete="new-password" value={passphrase} onChange={(e) => setPassphrase(e.target.value)} aria-describedby="key-pass-hint" />
            <small id="key-pass-hint">{t.keysPassphraseHint}</small>
          </div>
        )}
        <div className="buttons wide">
          <button className="primary" disabled={busy}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {busy ? t.keysGenerating : t.keysGenerate}
          </button>
        </div>
        <Outcome report={message} className="result wide" />
      </form>
      {removing && (
        <Confirm
          title={fmt(t.keysDeleteTitle, { name: removing.name })}
          label={t.connDelete}
          onYes={() => {
            const p = removing;
            setRemoving(null);
            void remove(p);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.keysDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}

/** The private keys already on this host. Read only: the files stay where they are. */
function HostKeys({ keys }: { keys: Keys }) {
  return (
    <section className="card" aria-labelledby="hostkeys-title">
      <div className="listHead">
        <h2 id="hostkeys-title">{t.keysHost}</h2>
        <code className="conn-path">{keys.hostKeyDir}</code>
      </div>
      <p className="card-body conn-intro">{t.keysHostHint}</p>
      {keys.hostKeys.length === 0 ? (
        <p className="card-body conn-empty">{t.keysHostEmpty}</p>
      ) : (
        <table className="ops">
          <thead>
            <tr>
              <th scope="col">{t.keysFile}</th>
              <th scope="col">{t.keysType}</th>
              <th scope="col">{t.keysFingerprint}</th>
              <th scope="col">{t.keysProtection}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {keys.hostKeys.map((k) => (
              <tr key={k.id}>
                <td data-label={t.keysFile}>{k.name}</td>
                <td data-label={t.keysType}>{k.type || "—"}</td>
                <td data-label={t.keysFingerprint}>{k.fingerprint ? <code>{k.fingerprint}</code> : "—"}</td>
                <td data-label={t.keysProtection}>{k.encrypted ? t.keysEncrypted : t.keysUnencrypted}</td>
                <td className="conn-actions">{k.publicKey && <CopyButton text={k.publicKey} label={fmt(t.keysCopyPublic, { name: k.name })} />}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
