import { useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, confirmed, OnceResult, OwnPassword, ResultLine, type OnceFile, type SudoUser } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { fmt, t, locale } from "./i18n";
import { Clip, CopyButton, Dot, Notice, PageHeader } from "./ui";
import "./admin.css";

interface Cert {
  serial: number;
  user: string;
  keyId: string;
  fingerprint: string;
  validAfter: string;
  validBefore: string;
  created: string;
  revokedAt: string | null;
  /** issued before the account became as good as root, and still valid */
  promoted?: boolean;
}
interface View {
  ca: { exists: boolean; fingerprint?: string; publicKey?: string };
  certs: Cert[];
}
interface Users {
  users: SudoUser[];
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const day = new Intl.DateTimeFormat(locale, { dateStyle: "medium" });
const periods = [1, 7, 30, 90, 365];

export function SSHCerts() {
  const load = useAdmin<View>("/certs");
  const accounts = useAdmin<Users>("/accounts");
  const { send, dialog } = useElevation();
  return (
    <main id="ssh-certs" tabIndex={-1}>
      <PageHeader title={t.sshCerts}>
        <small>{t.certHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) => (
          <>
            <Authority view={view} send={send} reload={load.reload} />
            {view.ca.exists && <Issue users={accounts.data?.users ?? []} send={send} reload={load.reload} />}
            <Issued certs={view.certs} send={send} reload={load.reload} />
          </>
        )}
      </AdminState>
      {dialog}
    </main>
  );
}

function Authority({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState(false);
  async function create() {
    setBusy(true);
    const result = await adminChange(send, "/certs/ca", "POST", {}, t.certCACreated);
    setBusy(false);
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="card" aria-labelledby="cert-ca">
      <div className="listHead">
        <h2 id="cert-ca">{t.certCA}</h2>
      </div>
      <div className="card-body adm-stack">
        {view.ca.exists ? (
          <>
            <p>{t.certCABody}</p>
            <dl className="adm-facts">
              <div className="adm-wide">
                <dt>{t.certFingerprint}</dt>
                <dd>
                  <code>{view.ca.fingerprint}</code>
                </dd>
              </div>
              <div className="adm-wide">
                <dt>{t.certCAPublic}</dt>
                <dd className="adm-key">
                  <code>{view.ca.publicKey}</code>
                  <CopyButton text={view.ca.publicKey ?? ""} label={t.certCopyCA} />
                </dd>
              </div>
            </dl>
          </>
        ) : (
          <>
            <p>{t.certNoCA}</p>
            <div className="buttons">
              <button className="primary" disabled={busy} onClick={() => void create()}>
                {t.certCreateCA}
              </button>
            </div>
          </>
        )}
        <ResultLine message={message} />
      </div>
    </section>
  );
}

function Issue({ users, send, reload }: { users: SudoUser[]; send: Send; reload: Reload }) {
  const [user, setUser] = useState("");
  const [days, setDays] = useState(30);
  const [passphrase, setPassphrase] = useState("");
  const [again, setAgain] = useState("");
  const [current, setCurrent] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [once, setOnce] = useState<{ user: string; files: OnceFile[] } | null>(null);
  const account = users.find((u) => u.name === user) ?? users[0];
  const chosen = account?.name ?? "";
  const short = [...passphrase].length < 10;
  const mismatch = passphrase !== again;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const result = await adminChange(send, "/certs", "POST", { user: chosen, days, passphrase, current: current || undefined });
    setBusy(false);
    setPassphrase("");
    setAgain("");
    setCurrent("");
    if (!result.ok) return setMessage(result.message);
    const file = `id_ed25519_${chosen}`;
    setMessage({ text: fmt(t.certIssued, { user: chosen, serial: result.body.cert.serial }), failed: false });
    setOnce({
      user: chosen,
      files: [
        { name: file, label: t.certPrivate, text: result.body.privateKey },
        { name: `${file}-cert.pub`, label: t.certCertificate, text: result.body.certificate },
        { name: `${file}.pub`, label: t.certPublic, text: result.body.publicKey },
      ],
    });
    await reload();
  }

  return (
    <section className="card" aria-labelledby="cert-issue">
      <div className="listHead">
        <h2 id="cert-issue">{t.certIssue}</h2>
      </div>
      <div className="card-body adm-stack">
        {once && (
          <OnceResult title={fmt(t.certFor, { user: once.user })} files={once.files} onClose={() => setOnce(null)}>
            <p>{t.certUse}</p>
            <code className="command">{`ssh -i ${once.files[0].name} ${once.user}@${location.hostname}`}</code>
          </OnceResult>
        )}
        {users.length === 0 ? (
          <p className="adm-empty">{t.certNoUsers}</p>
        ) : (
          <form className="form-grid" onSubmit={submit}>
            <div className="field">
              <label htmlFor="cert-user">{t.accUser}</label>
              <select id="cert-user" value={chosen} onChange={(e) => {
                  setUser(e.target.value);
                  setCurrent("");
                }}
              >
                {users.map((u) => (
                  <option key={u.name} value={u.name}>
                    {u.name}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label htmlFor="cert-days">{t.certDays}</label>
              <select id="cert-days" value={days} onChange={(e) => setDays(Number(e.target.value))}>
                {periods.map((d) => (
                  <option key={d} value={d}>
                    {fmt(t.certDaysValue, { n: d })}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label htmlFor="cert-pass">{t.certPassphrase}</label>
              <input id="cert-pass" type="password" required autoComplete="new-password" minLength={10} maxLength={128} value={passphrase} onChange={(e) => setPassphrase(e.target.value)} aria-describedby="cert-pass-hint" />
              <small id="cert-pass-hint">{t.certPassphraseHint}</small>
            </div>
            <div className="field">
              <label htmlFor="cert-again">{t.admRepeat}</label>
              <input id="cert-again" type="password" required autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} aria-invalid={mismatch && again !== ""} aria-describedby="cert-again-hint" />
              <small id="cert-again-hint" className={mismatch && again !== "" ? "warn" : ""}>
                {mismatch && again !== "" ? t.admMismatch : " "}
              </small>
            </div>
            <OwnPassword user={account} value={current} onChange={setCurrent} />
            <div className="buttons wide">
              <button className="primary" disabled={busy || short || mismatch || !confirmed(account, current)}>
                {busy && <span className="spinner" aria-hidden="true" />}
                {t.certIssueButton}
              </button>
            </div>
            <ResultLine message={message} />
          </form>
        )}
      </div>
    </section>
  );
}

function state(c: Cert): { tone: string; text: string; hint?: string } {
  if (c.revokedAt) return { tone: "hold", text: t.certRevoked };
  if (new Date(c.validBefore) < new Date()) return { tone: "", text: t.certExpired };
  if (c.promoted) return { tone: "hold", text: t.certPromoted, hint: t.certPromotedHint };
  return { tone: "on", text: t.certValid };
}

function Issued({ certs, send, reload }: { certs: Cert[]; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [revoking, setRevoking] = useState<Cert | null>(null);
  const early = certs.filter((c) => c.promoted).length;
  async function revoke(c: Cert) {
    const result = await adminChange(send, `/certs/${c.serial}/revoke`, "POST", {}, fmt(t.certRevokedOk, { serial: c.serial }));
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="card" aria-labelledby="cert-list">
      <div className="listHead">
        <h2 id="cert-list">{t.certList}</h2>
      </div>
      {early > 0 && (
        <div className="card-body adm-tight">
          <Notice>{fmt(t.certPromotedNotice, { n: early })}</Notice>
        </div>
      )}
      {certs.length === 0 ? (
        <p className="card-body adm-empty">{t.certNone}</p>
      ) : (
        <table className="ops cert-table">
          <thead>
            <tr>
              <th scope="col">{t.certSerial}</th>
              <th scope="col">{t.accUser}</th>
              <th scope="col" className="cert-date">
                {t.certValidUntil}
              </th>
              <th scope="col" className="cert-state">
                {t.wgState}
              </th>
              <th scope="col" className="cert-actions">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {certs.map((c) => {
              const s = state(c);
              return (
                <tr key={c.serial}>
                  <td data-label={t.certSerial}>
                    <span className="adm-serial">#{c.serial}</span>
                    <Clip text={c.fingerprint} className="code" />
                  </td>
                  <td data-label={t.accUser}>
                    <Clip text={c.user} />
                  </td>
                  <td data-label={t.certValidUntil}>
                    <time dateTime={c.validBefore}>{day.format(new Date(c.validBefore))}</time>
                  </td>
                  <td data-label={t.wgState}>
                    <span className={"pill " + s.tone} title={s.hint}>
                      <Dot />
                      {s.text}
                    </span>
                  </td>
                  <td className="adm-actions">
                    {!c.revokedAt && (
                      <button type="button" className="caution" onClick={() => setRevoking(c)}>
                        {t.certRevoke}
                      </button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <div className="card-body adm-tight">
        <ResultLine message={message} />
      </div>
      {revoking && (
        <Confirm
          title={fmt(t.certRevokeTitle, { serial: revoking.serial, user: revoking.user })}
          label={t.certRevoke}
          onYes={() => {
            const c = revoking;
            setRevoking(null);
            void revoke(c);
          }}
          onNo={() => setRevoking(null)}
        >
          <p>{t.certRevokeBody}</p>
        </Confirm>
      )}
    </section>
  );
}
