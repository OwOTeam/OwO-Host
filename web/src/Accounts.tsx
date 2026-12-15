import { useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { Notice, PageHeader } from "./ui";
import "./admin.css";

interface User {
  name: string;
  uid: number;
  gid: number;
  home: string;
  groups: string[];
  hasPassword: boolean;
  ssh: string;
  self: boolean;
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
  const [denying, setDenying] = useState<User | null>(null);
  const sshReady = view.sshd.installed && view.sshd.includes;

  async function setSSH(u: User, mode: string) {
    const result = await adminChange(send, `/accounts/users/${u.name}/ssh`, "PUT", { mode }, fmt(t.accSSHChanged, { name: u.name, mode: sshLabels[mode] }));
    setMessage(result.message);
    await reload();
  }
  async function remove(u: User, home: boolean) {
    const result = await adminChange(send, `/accounts/users/${u.name}`, "DELETE", { removeHome: home }, fmt(t.accDeleted, { name: u.name }));
    setMessage(result.message);
    await reload();
  }

  return (
    <section className="card" aria-labelledby="acc-users">
      <div className="listHead">
        <h2 id="acc-users">{t.accUsers}</h2>
      </div>
      {view.users.length === 0 ? (
        <p className="card-body adm-empty">{t.accNoUsers}</p>
      ) : (
        <table className="ops adm-table">
          <thead>
            <tr>
              <th scope="col">{t.accUser}</th>
              <th scope="col">{t.accGroups}</th>
              <th scope="col">{t.accPassword}</th>
              <th scope="col">{t.accSSH}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {view.users.map((u) => (
              <tr key={u.name}>
                <td data-label={t.accUser}>
                  <strong>{u.name}</strong>
                  {u.self && <span className="badge adm-badge">{t.accSelf}</span>}
                  <small className="adm-sub">{fmt(t.accUid, { uid: u.uid, home: u.home })}</small>
                </td>
                <td data-label={t.accGroups}>{u.groups.join("、") || "—"}</td>
                <td data-label={t.accPassword}>{u.hasPassword ? t.accHasPassword : t.accNoPassword}</td>
                <td data-label={t.accSSH}>
                  <select
                    aria-label={fmt(t.accSSHFor, { name: u.name })}
                    value={u.ssh}
                    disabled={u.self || !sshReady}
                    onChange={(e) => {
                      const mode = e.target.value;
                      if (mode === "deny") setDenying(u);
                      else void setSSH(u, mode);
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
                <td className="adm-actions">
                  {!u.self && (
                    <button
                      type="button"
                      className="caution"
                      onClick={() => {
                        setRemoveHome(false);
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
          onYes={() => {
            const u = removing;
            setRemoving(null);
            void remove(u, removeHome);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.accDeleteBody}</p>
          <p className="adm-check">
            <input id="acc-remove-home" type="checkbox" checked={removeHome} onChange={(e) => setRemoveHome(e.target.checked)} />
            <label htmlFor="acc-remove-home">{fmt(t.accRemoveHome, { home: removing.home })}</label>
          </p>
        </Confirm>
      )}
      {denying && (
        <Confirm
          title={fmt(t.accDenyTitle, { name: denying.name })}
          label={t.sshDeny}
          onYes={() => {
            const u = denying;
            setDenying(null);
            void setSSH(u, "deny");
          }}
          onNo={() => setDenying(null)}
        >
          <p>{t.accDenyBody}</p>
        </Confirm>
      )}
    </section>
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
  const mismatch = password !== again;

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const body = { name: name.trim(), password, groups, ssh };
    const result = await adminChange(send, "/accounts/users", "POST", body, fmt(t.accCreated, { name: body.name }));
    setBusy(false);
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
    <form className="form-grid card-body adm-form" onSubmit={submit}>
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
  );
}

function Groups({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [message, setMessage] = useState(none);
  const [name, setName] = useState("");
  const [adding, setAdding] = useState<Record<string, string>>({});
  const [removing, setRemoving] = useState<Group | null>(null);
  // Only other users can join: a group that is someone's primary group already holds them.
  const candidates = (g: Group) => view.users.filter((u) => !u.self && !u.groups.includes(g.name));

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
    <section className="card" aria-labelledby="acc-groups">
      <div className="listHead">
        <h2 id="acc-groups">{t.accGroupList}</h2>
      </div>
      <p className="card-body adm-tight result">{t.accGroupHint}</p>
      {view.groups.length === 0 ? (
        <p className="card-body adm-empty">{t.accNoGroups}</p>
      ) : (
        <table className="ops adm-table">
          <thead>
            <tr>
              <th scope="col">{t.accGroup}</th>
              <th scope="col">{t.accMembers}</th>
              <th scope="col">{t.accAddMember}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {view.groups.map((g) => {
              const options = candidates(g);
              const pick = options.some((u) => u.name === adding[g.name]) ? adding[g.name] : (options[0]?.name ?? "");
              return (
                <tr key={g.name}>
                  <td data-label={t.accGroup}>
                    <strong>{g.name}</strong>
                    <small className="adm-sub">{fmt(t.accGid, { gid: g.gid })}</small>
                  </td>
                  <td data-label={t.accMembers}>
                    {g.members.length === 0 ? (
                      "—"
                    ) : (
                      <ul className="adm-members">
                        {g.members.map((m) => (
                          <li key={m}>
                            <span>{m}</span>
                            <button type="button" className="copy" aria-label={fmt(t.accRemoveFrom, { user: m, group: g.name })} onClick={() => void member(g, m, false)}>
                              {t.accRemove}
                            </button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </td>
                  <td data-label={t.accAddMember}>
                    {options.length === 0 ? (
                      "—"
                    ) : (
                      <div className="adm-inline">
                        <select aria-label={fmt(t.accAddTo, { group: g.name })} value={pick} onChange={(e) => setAdding({ ...adding, [g.name]: e.target.value })}>
                          {options.map((u) => (
                            <option key={u.name} value={u.name}>
                              {u.name}
                            </option>
                          ))}
                        </select>
                        <button type="button" onClick={() => void member(g, pick, true)}>
                          {t.accAdd}
                        </button>
                      </div>
                    )}
                  </td>
                  <td className="adm-actions">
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
