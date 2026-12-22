// Groups on the internal DNS page. A group is the name its records carry; it changes nothing about
// how they are answered.
import { useState, type FormEvent, type ReactNode } from "react";
import { Modal, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, type Rec } from "./dnsApi";
import type { Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { Icon } from "./Icon";
import { none } from "./wgParts";

interface Group {
  /** Empty for the records without a group. */
  name: string;
  records: Rec[];
}

/** The groups in order of their names, the records without one last. */
export function byGroup(records: Rec[]): Group[] {
  const groups = new Map<string, Rec[]>();
  for (const r of records) groups.set(r.group, [...(groups.get(r.group) ?? []), r]);
  return [...groups].map(([name, list]) => ({ name, records: list })).sort((a, b) => Number(!a.name) - Number(!b.name) || a.name.localeCompare(b.name));
}

const foldedKey = "owo-folded-dns-groups";
function folded(): string[] {
  try {
    return JSON.parse(localStorage.getItem(foldedKey) ?? "[]");
  } catch {
    return [];
  }
}

/** One group of the table: a heading that folds it and holds its actions, then its records. */
export function GroupBody({ name, records, all, searching, send, row, onDone, onFailed }: Group & { all: Rec[]; searching: boolean; send: Send; row: (r: Rec) => ReactNode; onDone: (text: string) => Promise<void>; onFailed: (text: string) => void }) {
  const [closed, setClosed] = useState(() => folded().includes(name));
  const [dialog, setDialog] = useState<"edit" | "delete" | null>(null);
  const title = name || t.dnGroupNone;
  // A search shows what it found, folded or not.
  const open = searching || !closed;
  const members = all.filter((r) => r.group === name);

  function toggle() {
    setClosed(open);
    try {
      localStorage.setItem(foldedKey, JSON.stringify([...folded().filter((x) => x !== name), ...(open ? [name] : [])]));
    } catch {
      /* Storage is optional. */
    }
  }
  async function act(method: string, body: unknown, done: string) {
    const result = await change(send, groupPath(name), method, body);
    if (result.ok) await onDone(fmt(done, { name }));
    else onFailed(result.message.text);
  }
  return (
    <tbody className="vm-group">
      <tr className="vm-group-head">
        <th scope="rowgroup" colSpan={6}>
          <div>
            <button type="button" className="vm-toggle" aria-expanded={open} aria-label={fmt(t.dnGroupToggle, { name: title })} disabled={searching} onClick={toggle}>
              <Icon name="chevron" />
            </button>
            <Icon name="folder" />
            <strong>{title}</strong>
            <small>{fmt(t.dnGroupCount, { n: records.length })}</small>
            {name && (
              <span className="vm-group-tools">
                <button type="button" aria-label={fmt(t.dnGroupEditName, { name })} onClick={() => setDialog("edit")}>
                  {t.dnEdit}
                </button>
                {members.some((r) => !r.enabled) && (
                  <button type="button" aria-label={fmt(t.dnGroupEnableName, { name })} onClick={() => void act("PUT", { enabled: true }, t.dnGroupEnabled)}>
                    {t.dnGroupEnable}
                  </button>
                )}
                {members.some((r) => r.enabled) && (
                  <button type="button" aria-label={fmt(t.dnGroupDisableName, { name })} onClick={() => void act("PUT", { enabled: false }, t.dnGroupDisabled)}>
                    {t.dnGroupDisable}
                  </button>
                )}
                <button type="button" className="caution" aria-label={fmt(t.dnGroupDeleteName, { name })} onClick={() => setDialog("delete")}>
                  {t.dnGroupDelete}
                </button>
              </span>
            )}
          </div>
          {dialog === "edit" && (
            <GroupDialog
              group={name}
              all={all}
              send={send}
              onClose={() => setDialog(null)}
              onSaved={async (text) => {
                setDialog(null);
                await onDone(text);
              }}
            />
          )}
          {dialog === "delete" && (
            <Confirm
              title={fmt(t.dnGroupDeleteTitle, { name })}
              label={t.dnGroupDelete}
              onYes={() => {
                setDialog(null);
                void act("DELETE", {}, t.dnGroupDeleted);
              }}
              onNo={() => setDialog(null)}
            >
              <p>{t.dnGroupDeleteBody}</p>
            </Confirm>
          )}
        </th>
      </tr>
      {open && records.map(row)}
    </tbody>
  );
}

const groupPath = (name: string) => "/groups/" + encodeURIComponent(name);

/** A group's name and which records are in it. Without a group it makes a new one. */
export function GroupDialog({ group = "", all, send, onClose, onSaved }: { group?: string; all: Rec[]; send: Send; onClose: () => void; onSaved: (text: string) => Promise<void> }) {
  const [name, setName] = useState(group);
  const [picked, setPicked] = useState(() => new Set(group ? all.filter((r) => r.group === group).map((r) => r.name) : []));
  // Its own records first, then those without a group; the order stays while the window is open.
  const [listed] = useState(() => {
    const place = (r: Rec) => (group && r.group === group ? 0 : r.group ? 2 : 1);
    return [...all].sort((a, b) => place(a) - place(b) || a.name.localeCompare(b.name));
  });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);

  function pick(record: string, on: boolean) {
    const next = new Set(picked);
    if (on) next.add(record);
    else next.delete(record);
    setPicked(next);
    setMessage(none);
  }
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (picked.size === 0) return setMessage({ text: t.dnErrGroupEmpty, failed: true });
    setBusy(true);
    const result = await change(send, group ? groupPath(group) : "/groups", group ? "PUT" : "POST", { name: name.trim(), names: [...picked] });
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onSaved(fmt(group ? t.dnGroupSaved : t.dnGroupCreated, { name: name.trim() }));
  }
  return (
    <Modal title={group ? fmt(t.dnGroupEditName, { name: group }) : t.dnGroupNew} onClose={onClose}>
      <form className="form-grid" onSubmit={submit}>
        <div className="field wide">
          <label htmlFor="dn-group-name">{t.dnGroupName}</label>
          <input id="dn-group-name" required maxLength={30} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} placeholder={t.dnGroupExample} />
        </div>
        <fieldset className="adm-choices wide dn-members">
          <legend>{fmt(t.dnGroupMembers, { n: picked.size })}</legend>
          <div>
            {listed.map((r) => (
              <div key={r.name} className="adm-check">
                <input id={"dn-in-" + r.name} type="checkbox" checked={picked.has(r.name)} onChange={(e) => pick(r.name, e.target.checked)} />
                <label htmlFor={"dn-in-" + r.name}>
                  {r.name} {r.group && r.group !== group && <small>{fmt(t.dnGroupNow, { name: r.group })}</small>}
                </label>
              </div>
            ))}
          </div>
        </fieldset>
        <div className="buttons wide dn-end">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {group ? t.wgSave : t.dnGroupCreate}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}

/** Chooses a group by name or types a new one. */
export function GroupField({ value, groups, onChange }: { value: string; groups: string[]; onChange: (group: string) => void }) {
  return (
    <div className="field">
      <label htmlFor="dn-group">{t.dnGroupOptional}</label>
      <input id="dn-group" list="dn-group-names" maxLength={30} autoComplete="off" value={value} onChange={(e) => onChange(e.target.value)} placeholder={t.dnGroupExample} />
      <datalist id="dn-group-names">
        {groups.map((g) => (
          <option key={g} value={g} />
        ))}
      </datalist>
    </div>
  );
}
