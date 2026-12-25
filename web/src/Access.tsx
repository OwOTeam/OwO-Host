import { useCallback, useEffect, useId, useState, type FormEvent } from "react";
import { Modal } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, json, useElevation } from "./Elevate";
import { fmt, t, withNote } from "./i18n";
import { notify } from "./toast";
import { Clip, Notice, PageHeader } from "./ui";
import "./access.css";

export type Section = "monitor" | "vms" | "access" | "system";
export type Level = "none" | "view" | "operate" | "manage";
export const sections: Section[] = ["monitor", "vms", "access", "system"];
export const levelRank: Record<Level, number> = { none: 0, view: 1, operate: 2, manage: 3 };

interface Group {
  name: string;
  permissions: Record<Section, Level>;
  users: string[];
  systemGroups: string[];
}
interface Account {
  name: string;
  groups: string[];
  super: boolean;
}
interface View {
  policy: { groups: Group[] };
  revision: string;
  users: Account[] | null;
  groups: string[] | null;
}

const sectionNames: Record<Section, string> = { monitor: t.accessMonitor, vms: t.accessVMs, access: t.accessHost, system: t.accessSystem };
const levelNames: Record<Level, string> = { none: t.accessNone, view: t.accessView, operate: t.accessOperate, manage: t.accessManage };
// What each level opens, per section: shown under the choice so the words mean something.
const levelHints: Record<Section, string> = {
  monitor: t.accessMonitorHint,
  vms: t.accessVMsHint,
  access: t.accessHostHint,
  system: t.accessSystemHint,
};
const errors = { invalid: t.accessErrInvalid, changed: t.accessErrChanged, saveFailed: t.accessErrSave };
const blank = (): Group => ({ name: "", permissions: { monitor: "view", vms: "view", access: "none", system: "none" }, users: [], systemGroups: [] });
const includes = (g: Group, a: Account) => g.users.includes(a.name) || g.systemGroups.some((s) => a.groups.includes(s));

/** Who may sign in and what each permission group may do. Only super users see this page. */
export function Access() {
  const [view, setView] = useState<View | null>(null);
  const [failed, setFailed] = useState(false);
  const [editing, setEditing] = useState<{ index: number; group: Group } | null>(null);
  const [removing, setRemoving] = useState<number | null>(null);
  const { send, dialog } = useElevation();
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/access");
      if (!response.ok) throw Error();
      setView(await response.json());
      setFailed(false);
    } catch {
      setFailed(true);
    }
  }, []);
  useEffect(() => void load(), [load]);

  async function save(groups: Group[], done: string) {
    const result = await change(send, "/api/v1/access", json("PUT", { groups, revision: view?.revision }), errors, done);
    if (result.message.text) notify(result.body.detail && result.message.failed ? withNote(result.message.text, result.body.detail) : result.message.text, result.message.failed);
    const stale = result.body.error === "changed";
    if (stale) {
      setEditing(null); // it was opened on groups that are gone
      setRemoving(null);
    }
    if (result.ok || stale) await load();
    return result.ok;
  }

  const groups = view?.policy.groups ?? [];
  return (
    <main id="access" className="access-page" tabIndex={-1}>
      <PageHeader title={t.accessTitle}>
        <small>{t.accessHint}</small>
      </PageHeader>
      {failed && !view && <Notice role="status">{t.apiError}</Notice>}
      <section className="card row-cards" aria-labelledby="access-groups">
        <div className="listHead">
          <h2 id="access-groups">{t.accessGroups}</h2>
          <button type="button" className="primary" disabled={!view} onClick={() => setEditing({ index: -1, group: blank() })}>
            {t.accessNewGroup}
          </button>
        </div>
        {view && groups.length === 0 ? (
          <p className="card-body access-empty">{t.accessNoGroups}</p>
        ) : (
          <table className="ops access-table">
            <thead>
              <tr>
                <th scope="col">{t.accessGroupName}</th>
                {sections.map((s) => (
                  <th scope="col" key={s}>
                    {sectionNames[s]}
                  </th>
                ))}
                <th scope="col">{t.accessMembers}</th>
                <th scope="col">
                  <span className="sr-only">{t.actions}</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {groups.map((g, i) => (
                <tr key={g.name}>
                  <td className="row-title">
                    <Clip text={g.name} />
                  </td>
                  {sections.map((s) => (
                    <td key={s} data-label={sectionNames[s]} className={g.permissions[s] === "none" ? "access-off" : undefined}>
                      {levelNames[g.permissions[s]]}
                    </td>
                  ))}
                  <td data-label={t.accessMembers}>
                    <Clip text={[...g.users, ...g.systemGroups.map((s) => fmt(t.accessGroupMember, { name: s }))].join(t.listSeparator) || t.accessNobody} />
                  </td>
                  <td className="access-actions row-actions">
                    <button type="button" aria-label={fmt(t.accessEditFor, { name: g.name })} onClick={() => setEditing({ index: i, group: structuredClone(g) })}>
                      {t.accessEdit}
                    </button>
                    <button type="button" className="caution" aria-label={fmt(t.accessDeleteFor, { name: g.name })} onClick={() => setRemoving(i)}>
                      {t.admDelete}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
      {view?.users && <Accounts users={view.users} groups={groups} />}
      {editing && view && (
        <GroupEditor
          group={editing.group}
          creating={editing.index < 0}
          taken={groups.filter((_, i) => i !== editing.index).map((g) => g.name)}
          users={view.users}
          systemGroups={view.groups}
          onClose={() => setEditing(null)}
          onSave={async (g) => {
            const next = editing.index < 0 ? [...groups, g] : groups.map((old, i) => (i === editing.index ? g : old));
            if (await save(next, fmt(t.accessSaved, { name: g.name }))) setEditing(null);
          }}
        />
      )}
      {removing !== null && (
        <Confirm
          title={fmt(t.accessDeleteTitle, { name: groups[removing].name })}
          label={t.admDelete}
          onYes={() => {
            const name = groups[removing].name;
            setRemoving(null);
            void save(
              groups.filter((_, i) => i !== removing),
              fmt(t.accessDeleted, { name }),
            );
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.accessDeleteBody}</p>
        </Confirm>
      )}
      {dialog}
    </main>
  );
}

/** Every account that could sign in, and what lets it in. */
function Accounts({ users, groups }: { users: Account[]; groups: Group[] }) {
  return (
    <section className="card row-cards" aria-labelledby="access-accounts">
      <div className="listHead">
        <h2 id="access-accounts">{t.accessAccounts}</h2>
      </div>
      <table className="ops access-table">
        <thead>
          <tr>
            <th scope="col">{t.accessAccount}</th>
            <th scope="col">{t.accessSystemGroups}</th>
            <th scope="col">{t.accessStanding}</th>
          </tr>
        </thead>
        <tbody>
          {users.map((u) => {
            const via = groups.filter((g) => includes(g, u)).map((g) => g.name);
            return (
              <tr key={u.name}>
                <td className="row-title">
                  <Clip text={u.name} />
                </td>
                <td data-label={t.accessSystemGroups}>
                  <Clip text={u.groups.join(t.listSeparator) || "—"} />
                </td>
                <td data-label={t.accessStanding} className={!u.super && via.length === 0 ? "access-off" : undefined}>
                  <Clip text={u.super ? t.accessSuper : via.length ? via.join(t.listSeparator) : t.accessCannot} />
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </section>
  );
}

/** A permission group's name, levels and members, in a window. */
function GroupEditor({
  group,
  creating,
  taken,
  users,
  systemGroups,
  onClose,
  onSave,
}: {
  group: Group;
  creating: boolean;
  taken: string[];
  users: Account[] | null;
  systemGroups: string[] | null;
  onClose: () => void;
  onSave: (g: Group) => Promise<void>;
}) {
  const [draft, setDraft] = useState(group);
  const [busy, setBusy] = useState(false);
  const id = useId();
  const name = draft.name.trim();
  const clash = taken.includes(name);
  const set = (change: Partial<Group>) => setDraft((d) => ({ ...d, ...change }));

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!name || clash) return;
    setBusy(true);
    await onSave({ ...draft, name });
    setBusy(false);
  }
  // Ordinary accounts only: super users need no group.
  const choices = (users ?? []).filter((u) => !u.super).map((u) => u.name);
  return (
    <Modal title={creating ? t.accessNewGroup : fmt(t.accessEditTitle, { name: group.name })} onClose={onClose}>
      <form className="access-form" onSubmit={submit}>
        <div className="field">
          <label htmlFor={id + "name"}>{t.accessGroupName}</label>
          <input
            id={id + "name"}
            value={draft.name}
            maxLength={40}
            required
            autoComplete="off"
            aria-invalid={clash || undefined}
            aria-describedby={clash ? id + "clash" : undefined}
            onChange={(e) => set({ name: e.target.value })}
          />
          {clash && (
            <small id={id + "clash"} className="warn">
              {t.accessNameTaken}
            </small>
          )}
        </div>
        <fieldset>
          <legend>{t.accessPermissions}</legend>
          {sections.map((s) => (
            <div className="field access-level" key={s}>
              <label htmlFor={id + s}>{sectionNames[s]}</label>
              <select id={id + s} value={draft.permissions[s]} aria-describedby={id + s + "hint"} onChange={(e) => set({ permissions: { ...draft.permissions, [s]: e.target.value as Level } })}>
                {(Object.keys(levelNames) as Level[]).map((l) => (
                  <option key={l} value={l}>
                    {levelNames[l]}
                  </option>
                ))}
              </select>
              <small id={id + s + "hint"}>{levelHints[s]}</small>
            </div>
          ))}
        </fieldset>
        <Members legend={t.accessUsers} hint={t.accessUsersHint} known={choices} chosen={draft.users} onChange={(users) => set({ users })} />
        <Members legend={t.accessSystemGroups} hint={t.accessGroupsHint} known={systemGroups ?? []} chosen={draft.systemGroups} onChange={(systemGroups) => set({ systemGroups })} />
        <div className="buttons">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy || !name || clash}>
            {busy ? t.working : t.accessSave}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Ticks for the names the host offers, and a field for any other name. */
function Members({ legend, hint, known, chosen, onChange }: { legend: string; hint: string; known: string[]; chosen: string[]; onChange: (list: string[]) => void }) {
  const [typed, setTyped] = useState("");
  const id = useId();
  const all = [...known, ...chosen.filter((c) => !known.includes(c))];
  const add = () => {
    const name = typed.trim();
    if (name && !chosen.includes(name)) onChange([...chosen, name]);
    setTyped("");
  };
  return (
    <fieldset>
      <legend>{legend}</legend>
      <small>{hint}</small>
      {all.length > 0 && (
        <div className="access-members">
          {all.map((name) => (
            <label className="check" key={name}>
              <input type="checkbox" checked={chosen.includes(name)} onChange={(e) => onChange(e.target.checked ? [...chosen, name] : chosen.filter((c) => c !== name))} />
              {name}
            </label>
          ))}
        </div>
      )}
      <div className="access-add">
        <label htmlFor={id} className="sr-only">
          {fmt(t.accessAddName, { what: legend })}
        </label>
        <input
          id={id}
          value={typed}
          placeholder={t.accessAddPlaceholder}
          autoComplete="off"
          onChange={(e) => setTyped(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter") {
              e.preventDefault();
              add();
            }
          }}
        />
        <button type="button" disabled={!typed.trim()} onClick={add}>
          {t.accessAdd}
        </button>
      </div>
    </fieldset>
  );
}
