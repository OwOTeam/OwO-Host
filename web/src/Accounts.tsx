import { useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, asRoot, confirmed, OwnPassword, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { Clip, Notice, PageHeader } from "./ui";
import "./admin.css";

interface User {
  name: string;
  uid: number;
  gid: number;
  home: string;
  groups: string[];
  hasPassword: boolean;
  ssh: string;
  keys: number | null;
  self: boolean;
  sudo?: boolean;
  privileged?: boolean;
}
interface Group {
  name: string;
  gid: number;
  members: string[];
}
interface View {
  users: User[];
  groups: Group[];
  sshd: { installed: boolean; includes: boolean };
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
export const sshModes = ["system", "deny", "key", "password", "any", "both"] as const;
export const sshLabels: Record<string, string> = {
  system: t.sshSystem,
  deny: t.sshDeny,
  key: t.sshKey,
  password: t.sshPassword,
  any: t.sshAny,
  both: t.sshBoth,
};

export function Accounts() {
  const load = useAdmin<View>("/accounts");
  const { send, dialog } = useElevation();
  return (
    <main id="accounts" tabIndex={-1}>
      <PageHeader title={t.accounts}>
        <small>{t.accHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) => (
          <>
            {!view.sshd.installed ? <Notice>{t.admErrSshdMissing}</Notice> : !view.sshd.includes && <Notice>{t.admErrInclude}</Notice>}
            <Users view={view} send={send} reload={load.reload} />
            <Groups view={view} send={send} reload={load.reload} />
          </>
        )}
      </AdminState>
      {dialog}
    </main>
  );
}

function Users({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [removing, setRemoving] = useState<User | null>(null);
  const [removeHome, setRemoveHome] = useState(false);
  // A login mode that asks first: denying, or any change to an account that is as good as root.
  const [switching, setSwitching] = useState<{ user: User; mode: string } | null>(null);
  const [current, setCurrent] = useState("");
  const [passwordFor, setPasswordFor] = useState<User | null>(null);
  const [keysFor, setKeysFor] = useState<User | null>(null);
  const sshReady = view.sshd.installed && view.sshd.includes;

  async function setSSH(u: User, mode: string, own?: string) {
    const result = await adminChange(send, `/accounts/users/${u.name}/ssh`, "PUT", { mode, current: own }, fmt(t.accSSHChanged, { name: u.name, mode: sshLabels[mode] }));
    setMessage(result.message);
    await reload();
  }
  async function remove(u: User, home: boolean, own?: string) {
    const result = await adminChange(send, `/accounts/users/${u.name}`, "DELETE", { removeHome: home, current: own }, fmt(t.accDeleted, { name: u.name }));
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card row-cards acc-users" aria-labelledby="acc-users">
      <div className="listHead">
        <h2 id="acc-users">{t.accUsers}</h2>
      </div>
      {view.users.length === 0 ? (
        <p className="card-body adm-empty">{t.accNoUsers}</p>
      ) : (
        <table className="ops acc-table">
          <thead>
            <tr>
              <th scope="col" className="acc-name">
                {t.accName}
              </th>
              <th scope="col" className="acc-uid">
                {t.accUidCol}
              </th>
              <th scope="col" className="acc-type">
                {t.accType}
              </th>
              <th scope="col">{t.accHome}</th>
              <th scope="col">{t.accGroups}</th>
              <th scope="col" className="acc-password">
                {t.accPassword}
              </th>
              <th scope="col" className="acc-keys">
                {t.accKeys}
              </th>
              <th scope="col" className="acc-ssh">
                {t.accSSH}
              </th>
              <th scope="col" className="acc-actions">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {view.users.map((u) => (
              <tr key={u.name}>
                <td className="acc-name row-title">
                  <Clip text={u.name} />
                </td>
                <td data-label={t.accUidCol} className="acc-num">
                  {u.uid}
                </td>
                <td data-label={t.accType}>{u.self ? <span className="badge adm-badge">{t.accSelf}</span> : t.accTypeUser}</td>
                <td data-label={t.accHome}>
                  <Clip text={u.home} className="acc-path" />
                </td>
                <td data-label={t.accGroups}>
                  <Clip text={u.groups.join(t.listSeparator) || "—"} />
                </td>
                <td data-label={t.accPassword}>
                  <span className="acc-cred">
                    {u.hasPassword ? t.accHasPassword : t.accNoPassword}
                    <button type="button" aria-label={fmt(u.hasPassword ? t.accResetPasswordFor : t.accSetPasswordFor, { name: u.name })} onClick={() => setPasswordFor(u)}>
                      {u.hasPassword ? t.accResetPassword : t.accSetPassword}
                    </button>
                  </span>
                </td>
                <td data-label={t.accKeys}>
                  <span className="acc-cred">
                    {u.keys === null ? t.accKeysUnread : fmt(t.accKeyCount, { count: u.keys })}
                    <button type="button" aria-label={fmt(t.accKeysFor, { name: u.name })} onClick={() => setKeysFor(u)}>
                      {t.accKeysButton}
                    </button>
                  </span>
                </td>
                <td data-label={t.accSSH}>
                  <select
                    aria-label={fmt(t.accSSHFor, { name: u.name })}
                    value={u.ssh}
                    disabled={u.self || !sshReady}
                    onChange={(e) => {
                      const mode = e.target.value;
                      if (mode === "deny" || asRoot(u)) {
                        setCurrent("");
                        setSwitching({ user: u, mode });
                      } else void setSSH(u, mode);
                    }}
                  >
                    {sshModes.map((m) => (
                      <option key={m} value={m}>
                        {sshLabels[m]}
                      </option>
                    ))}
                  </select>
                  {!u.hasPassword && (u.ssh === "password" || u.ssh === "both") && <small className="adm-sub adm-alert">{t.accNeedsPassword}</small>}
                </td>
                <td className="adm-actions acc-actions row-actions">
                  {!u.self && (
                    <button
                      type="button"
                      className="caution"
                      onClick={() => {
                        setRemoveHome(false);
                        setCurrent("");
                        setRemoving(u);
                      }}
                    >
                      {t.admDelete}
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <div className="card-body adm-tight">
        <p className="result">{t.accSSHHint}</p>
        <ResultLine message={message} />
      </div>
      <NewUser view={view} send={send} reload={reload} />
      {removing && (
        <Confirm
          title={fmt(t.accDeleteTitle, { name: removing.name })}
          name={removing.name}
          label={t.admDelete}
          ready={confirmed(removing, current)}
          onYes={() => {
            const u = removing;
            setRemoving(null);
            void remove(u, removeHome, current || undefined);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.accDeleteBody}</p>
          <p className="adm-check">
            <input id="acc-remove-home" type="checkbox" checked={removeHome} onChange={(e) => setRemoveHome(e.target.checked)} />
            <label htmlFor="acc-remove-home">{fmt(t.accRemoveHome, { home: removing.home })}</label>
          </p>
          <OwnPassword user={removing} value={current} onChange={setCurrent} />
        </Confirm>
      )}
      {passwordFor && (
        <PasswordDialog
          user={passwordFor}
          send={send}
          onDone={async (text) => {
            setPasswordFor(null);
            if (!text) return;
            setMessage({ text, failed: false });
            await reload();
          }}
        />
      )}
      {keysFor && (
        <KeysDialog
          user={keysFor}
          send={send}
          onDone={async (text) => {
            setKeysFor(null);
            if (!text) return;
            setMessage({ text, failed: false });
            await reload();
          }}
        />
      )}
      {switching && (
        <Confirm
          title={fmt(switching.mode === "deny" ? t.accDenyTitle : t.accSSHTitle, { name: switching.user.name, mode: sshLabels[switching.mode] })}
          label={switching.mode === "deny" ? t.sshDeny : t.accSSHChange}
          ready={confirmed(switching.user, current)}
          onYes={() => {
            const { user, mode } = switching;
            setSwitching(null);
            void setSSH(user, mode, current || undefined);
          }}
          onNo={() => setSwitching(null)}
        >
          {switching.mode === "deny" && <p>{t.accDenyBody}</p>}
          <OwnPassword user={switching.user} value={current} onChange={setCurrent} />
        </Confirm>
      )}
    </section>
  );
}

/** A modal form: opens on mount, closes with Escape or Cancel, and gives focus back to the trigger. */
function Modal({ title, wide, onClose, children }: { title: string; wide?: boolean; onClose: () => void; children: ReactNode }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog ref={ref} className={wide ? "confirm acc-dialog wide" : "confirm acc-dialog"} aria-labelledby={id} onClose={onClose}>
      <h3 id={id}>{title}</h3>
      {children}
    </dialog>
  );
}

/** onDone gets the success message, or nothing when cancelled. */
type Done = (text?: string) => void;

function PasswordDialog({ user, send, onDone }: { user: User; send: Send; onDone: Done }) {
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [current, setCurrent] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const mismatch = password !== again;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const done = fmt(t.accPasswordSet, { name: user.name });
    const result = await adminChange(send, `/accounts/users/${user.name}/password`, "PUT", { password, current: current || undefined }, done);
    setBusy(false);
    setCurrent("");
    if (result.ok) onDone(done);
    else setMessage(result.message);
  }

  return (
    <Modal title={fmt(t.accPasswordTitle, { name: user.name })} onClose={() => onDone()}>
      <form className="acc-dialog-form" onSubmit={submit}>
        <OwnPassword user={user} value={current} onChange={setCurrent} />
        <div className="field">
          <label htmlFor="acc-new-pass">{t.accNewPassword}</label>
          <input id="acc-new-pass" type="password" required autoComplete="new-password" minLength={10} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} aria-describedby="acc-new-pass-hint" />
          <small id="acc-new-pass-hint">{t.accPasswordBody}</small>
        </div>
        <div className="field">
          <label htmlFor="acc-new-again">{t.admRepeat}</label>
          <input id="acc-new-again" type="password" required autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} aria-invalid={mismatch && again !== ""} aria-describedby="acc-new-again-hint" />
          <small id="acc-new-again-hint" className={mismatch && again !== "" ? "warn" : ""}>
            {mismatch && again !== "" ? t.admMismatch : " "}
          </small>
        </div>
        <ResultLine message={message} />
        <div className="buttons">
          <button type="button" onClick={() => onDone()}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy || mismatch || !confirmed(user, current)}>
            {t.accSave}
          </button>
        </div>
      </form>
    </Modal>
  );
}

interface Key {
  type: string;
  fingerprint: string;
  comment: string;
}

function KeysDialog({ user, send, onDone }: { user: User; send: Send; onDone: Done }) {
  const load = useAdmin<{ text: string; keys: Key[] | null; revision?: string }>(`/accounts/users/${user.name}/keys`);
  const [text, setText] = useState<string | null>(null);
  const [current, setCurrent] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const value = text ?? load.data?.text ?? "";

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const result = await adminChange(send, `/accounts/users/${user.name}/keys`, "PUT", { keys: value, current: current || undefined, revision: load.data?.revision });
    setBusy(false);
    setCurrent("");
    if (result.ok) onDone(fmt(t.accKeysSaved, { name: user.name, count: (result.body.keys as Key[]).length }));
    else setMessage(result.message);
  }

  return (
    <Modal title={fmt(t.accKeysTitle, { name: user.name })} wide onClose={() => onDone()}>
      <AdminState load={load}>
        {(data) => (
          <form className="acc-dialog-form" onSubmit={submit}>
            {user.ssh === "password" && <p className="warn">{t.accKeysPasswordOnly}</p>}
            <div className="acc-key-list">
              <h4>{t.accKeysNow}</h4>
              {data.keys === null ? (
                <p className="warn">{t.accKeysHand}</p>
              ) : data.keys.length === 0 ? (
                <p className="adm-empty">{t.accKeysNone}</p>
              ) : (
                <ul>
                  {data.keys.map((k) => (
                    <li key={k.fingerprint}>
                      <span className="acc-key-type">{k.type}</span>
                      <Clip text={k.fingerprint} className="acc-key-print" />
                      {k.comment && <Clip text={k.comment} className="acc-key-comment" />}
                    </li>
                  ))}
                </ul>
              )}
            </div>
            <div className="field">
              <label htmlFor="acc-keys-text">{t.accKeys}</label>
              <textarea id="acc-keys-text" rows={8} spellCheck={false} autoCapitalize="off" value={value} onChange={(e) => setText(e.target.value)} aria-describedby="acc-keys-hint" />
              <small id="acc-keys-hint">{fmt(t.accKeysHint, { file: `${user.home}/.ssh/authorized_keys` })}</small>
            </div>
            <OwnPassword user={user} value={current} onChange={setCurrent} />
            <ResultLine message={message} />
            <div className="buttons">
              <button type="button" onClick={() => onDone()}>
                {t.cancel}
              </button>
              <button className="primary" disabled={busy || !confirmed(user, current)}>
                {t.accSave}
              </button>
            </div>
          </form>
        )}
      </AdminState>
    </Modal>
  );
}

function NewUser({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const [again, setAgain] = useState("");
  const [groups, setGroups] = useState<string[]>([]);
  const [ssh, setSSH] = useState("system");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const [homeLeft, setHomeLeft] = useState(false);
  const mismatch = password !== again;

  async function create(keepHome?: true) {
    setBusy(true);
    const body = { name: name.trim(), password, groups, ssh, keepHome };
    const result = await adminChange(send, "/accounts/users", "POST", body, fmt(t.accCreated, { name: body.name }));
    setBusy(false);
    if (result.body.error === "homeExists") return setHomeLeft(true);
    setMessage(result.message);
    setPassword("");
    setAgain("");
    if (result.ok || result.body.error === "sshFailed") {
      setName("");
      setGroups([]);
      setSSH("system");
      await reload();
    }
  }

  return (
    <>
      <form
        className="form-grid card-body adm-form"
        onSubmit={(event) => {
          event.preventDefault();
          void create();
        }}
      >
        <h3 className="form-intro">{t.accNew}</h3>
        <div className="field">
          <label htmlFor="acc-name">{t.accUser}</label>
          <input id="acc-name" required maxLength={32} spellCheck={false} autoCapitalize="off" autoComplete="off" pattern="[a-z_][a-z0-9_\-]*" value={name} onChange={(e) => setName(e.target.value)} aria-describedby="acc-name-hint" />
          <small id="acc-name-hint">{t.accNameHint}</small>
        </div>
        <div className="field">
          <label htmlFor="acc-ssh">{t.accSSH}</label>
          <select id="acc-ssh" value={ssh} onChange={(e) => setSSH(e.target.value)} disabled={!view.sshd.installed || !view.sshd.includes}>
            {sshModes.map((m) => (
              <option key={m} value={m}>
                {sshLabels[m]}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label htmlFor="acc-pass">{t.accPasswordOptional}</label>
          <input id="acc-pass" type="password" autoComplete="new-password" minLength={10} maxLength={128} value={password} onChange={(e) => setPassword(e.target.value)} aria-describedby="acc-pass-hint" />
          <small id="acc-pass-hint">{t.accPasswordHint}</small>
        </div>
        <div className="field">
          <label htmlFor="acc-again">{t.admRepeat}</label>
          <input id="acc-again" type="password" autoComplete="new-password" value={again} onChange={(e) => setAgain(e.target.value)} aria-invalid={mismatch && again !== ""} aria-describedby="acc-again-hint" />
          <small id="acc-again-hint" className={mismatch && again !== "" ? "warn" : ""}>
            {mismatch && again !== "" ? t.admMismatch : " "}
          </small>
        </div>
        {view.groups.length > 0 && (
          <fieldset className="wide adm-choices">
            <legend>{t.accJoin}</legend>
            {view.groups.map((g) => (
              <label className="check" key={g.name}>
                <input type="checkbox" checked={groups.includes(g.name)} onChange={(e) => setGroups(e.target.checked ? [...groups, g.name] : groups.filter((n) => n !== g.name))} />
                {g.name}
              </label>
            ))}
          </fieldset>
        )}
        <div className="buttons wide">
          <button className="primary" disabled={busy || mismatch}>
            {t.accCreate}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
      {homeLeft && (
        <Confirm
          title={t.accHomeTitle}
          label={t.accHomeKeep}
          onYes={() => {
            setHomeLeft(false);
            void create(true);
          }}
          onNo={() => setHomeLeft(false)}
        >
          <p>{fmt(t.accHomeBody, { name: name.trim() })}</p>
        </Confirm>
      )}
    </>
  );
}

function Groups({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [name, setName] = useState("");
  const [picked, setPicked] = useState<Record<string, string>>({});
  const [removing, setRemoving] = useState<Group | null>(null);
  // The panel's own user is never changed, and a user's primary group already holds them.
  const choices = (g: Group) => view.users.filter((u) => !u.self && u.gid !== g.gid);

  async function member(g: Group, user: string, join: boolean) {
    const result = await adminChange(send, `/accounts/groups/${g.name}/members`, "POST", { user, member: join }, fmt(join ? t.accJoined : t.accLeft, { user, group: g.name }));
    setMessage(result.message);
    await reload();
  }
  async function create(event: FormEvent) {
    event.preventDefault();
    const result = await adminChange(send, "/accounts/groups", "POST", { name: name.trim() }, fmt(t.accGroupCreated, { name: name.trim() }));
    setMessage(result.message);
    if (result.ok) {
      setName("");
      await reload();
    }
  }
  async function remove(g: Group) {
    const result = await adminChange(send, `/accounts/groups/${g.name}`, "DELETE", {}, fmt(t.accGroupDeleted, { name: g.name }));
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card row-cards acc-groups" aria-labelledby="acc-groups">
      <div className="listHead">
        <h2 id="acc-groups">{t.accGroupList}</h2>
      </div>
      <p className="card-body adm-tight result">{t.accGroupHint}</p>
      {view.groups.length === 0 ? (
        <p className="card-body adm-empty">{t.accNoGroups}</p>
      ) : (
        <table className="ops acc-table">
          <thead>
            <tr>
              <th scope="col" className="acc-name">
                {t.accGroup}
              </th>
              <th scope="col" className="acc-uid">
                {t.accGidCol}
              </th>
              <th scope="col">{t.accMembers}</th>
              <th scope="col" className="acc-change">
                {t.accChangeMember}
              </th>
              <th scope="col" className="acc-actions">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {view.groups.map((g) => {
              const options = choices(g);
              const pick = options.find((u) => u.name === picked[g.name]) ?? options[0];
              const inGroup = !!pick && g.members.includes(pick.name);
              return (
                <tr key={g.name}>
                  <td className="acc-name row-title">
                    <Clip text={g.name} />
                  </td>
                  <td data-label={t.accGidCol} className="acc-num">
                    {g.gid}
                  </td>
                  <td data-label={t.accMembers}>
                    <Clip text={g.members.join(t.listSeparator) || "—"} />
                  </td>
                  <td data-label={t.accChangeMember}>
                    {pick ? (
                      <span className="acc-cred acc-pick">
                        <select aria-label={fmt(t.accMemberPick, { group: g.name })} value={pick.name} onChange={(e) => setPicked({ ...picked, [g.name]: e.target.value })}>
                          {options.map((u) => (
                            <option key={u.name} value={u.name}>
                              {g.members.includes(u.name) ? fmt(t.accInGroup, { user: u.name }) : u.name}
                            </option>
                          ))}
                        </select>
                        <button type="button" aria-label={fmt(inGroup ? t.accRemoveFrom : t.accAddInto, { user: pick.name, group: g.name })} onClick={() => void member(g, pick.name, !inGroup)}>
                          {inGroup ? t.accRemove : t.accAdd}
                        </button>
                      </span>
                    ) : (
                      "—"
                    )}
                  </td>
                  <td className="adm-actions acc-actions row-actions">
                    {/* A user's primary group goes with the user. */}
                    {!view.users.some((u) => u.gid === g.gid) && (
                      <button type="button" className="caution" onClick={() => setRemoving(g)}>
                        {t.admDelete}
                      </button>
                    )}
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body adm-form" onSubmit={create}>
        <h3 className="form-intro">{t.accNewGroup}</h3>
        <div className="field">
          <label htmlFor="acc-group">{t.accGroup}</label>
          <input id="acc-group" required maxLength={32} spellCheck={false} autoCapitalize="off" pattern="[a-z_][a-z0-9_\-]*" value={name} onChange={(e) => setName(e.target.value)} aria-describedby="acc-name-hint" />
        </div>
        <div className="buttons wide">
          <button className="primary">{t.accCreateGroup}</button>
        </div>
        <ResultLine message={message} />
      </form>
      {removing && (
        <Confirm
          title={fmt(t.accGroupDeleteTitle, { name: removing.name })}
          label={t.admDelete}
          onYes={() => {
            const g = removing;
            setRemoving(null);
            void remove(g);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.accGroupDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}
