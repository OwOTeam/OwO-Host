import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { Modal } from "./adminUi";
import { failure } from "./failure";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import type { Group, Machine } from "./Inventory";
import { call } from "./manageApi";
import { notify } from "./toast";
import { VMClone } from "./VMClone";
import { labels, type Power } from "./VMPower";

const groupErrors: Record<string, string> = {
  groupName: t.gpErrName,
  groupExists: t.gpErrExists,
  groupLimit: t.gpErrLimit,
  notFound: t.gpErrGone,
  saveFailed: t.opSaveFailed,
};
export const groupError = (code: string) => failure(code, groupErrors);

/** Puts a VM into a group, "" for none, and says how it went. */
export async function moveTo(vm: Machine, group: string, groups: Group[]) {
  if (vm.group === group) return true;
  const result = await call("PUT", "/api/v1/vms/" + encodeURIComponent(vm.id) + "/group", { group });
  const name = groups.find((g) => g.id === group)?.name ?? t.gpNone;
  if (result.ok) notify(fmt(t.gpMoved, { vm: vm.name, group: name }));
  else notify(vm.name + " · " + groupError(result.error), true);
  return result.ok;
}

/** The row's other actions. It opens in the top layer, so the table cannot cut it off. */
export function VMMenu({ vm, groups, canGroup, manageable, canCreate, stale, power, reload }: {
  vm: Machine;
  groups: Group[];
  canGroup: boolean;
  manageable: boolean;
  canCreate: boolean;
  stale: boolean;
  power: Power;
  reload: () => void;
}) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);
  const [moving, setMoving] = useState(false);
  const [cloning, setCloning] = useState(false);
  const page = "/vms/" + encodeURIComponent(vm.id);

  useEffect(() => {
    const el = menu.current;
    if (!el) return;
    const place = () => {
      const anchor = button.current!.getBoundingClientRect();
      const gap = 4;
      const { offsetWidth: width, offsetHeight: height } = el;
      const below = anchor.bottom + gap + height <= innerHeight || anchor.top < height;
      el.style.left = Math.max(8, Math.min(anchor.right - width, document.documentElement.clientWidth - width - 8)) + "px";
      el.style.top = Math.max(8, Math.min(below ? anchor.bottom + gap : anchor.top - gap - height, innerHeight - height - 8)) + "px";
    };
    const close = () => el.matches(":popover-open") && el.hidePopover();
    const toggled = (event: Event) => {
      const shown = (event as ToggleEvent).newState === "open";
      setOpen(shown);
      if (!shown) return;
      place();
      el.querySelector<HTMLElement>("[role=menuitem]")?.focus();
    };
    el.addEventListener("toggle", toggled);
    // Stay with the button while the page moves; without it in sight the menu has no place.
    const follow = () => {
      if (!el.matches(":popover-open")) return;
      const { bottom, top } = button.current!.getBoundingClientRect();
      if (bottom < 0 || top > innerHeight) close();
      else place();
    };
    addEventListener("resize", follow);
    addEventListener("scroll", follow, { passive: true });
    return () => {
      el.removeEventListener("toggle", toggled);
      removeEventListener("resize", follow);
      removeEventListener("scroll", follow);
    };
  }, []);

  const close = () => menu.current?.hidePopover();
  function run(action: () => void) {
    close();
    action();
  }
  function onKey(event: React.KeyboardEvent) {
    const items = [...menu.current!.querySelectorAll<HTMLElement>("[role=menuitem]:not(:disabled)")];
    const at = items.indexOf(document.activeElement as HTMLElement);
    const next = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[event.key];
    if (event.key === "Tab") return close();
    if (next === undefined) return;
    event.preventDefault();
    items[(next + items.length) % items.length].focus();
  }
  async function copyPath() {
    try {
      await navigator.clipboard.writeText(vm.path);
      notify(t.gpPathCopied);
    } catch {
      notify(t.copyFailed, true);
    }
  }
  return (
    <>
      <button ref={button} type="button" className="vm-more" popoverTarget={id} aria-haspopup="menu" aria-expanded={open} aria-label={fmt(t.gpMoreOf, { name: vm.name })}>
        <Icon name="more" />
      </button>
      <div ref={menu} id={id} popover="auto" role="menu" aria-label={fmt(t.gpMoreOf, { name: vm.name })} className="vm-menu" onKeyDown={onKey}>
        <a role="menuitem" href={page}>{t.vmDetail}</a>
        {vm.power === "poweredOn" && <a role="menuitem" href={page + "/console"}>{t.console}</a>}
        {manageable && <a role="menuitem" href={page + "/edit"}>{t.editConfig}</a>}
        {manageable && <a role="menuitem" href={page + "#snapshots"}>{t.snapshots}</a>}
        {manageable && (
          <button type="button" role="menuitem" onClick={() => run(() => setCloning(true))}>{t.cloneTitle}</button>
        )}
        {canGroup && (
          <button type="button" role="menuitem" onClick={() => run(() => setMoving(true))}>{t.gpMove}</button>
        )}
        <button type="button" role="menuitem" onClick={() => run(() => void copyPath())}>{t.gpCopyPath}</button>
        {power.risky.length > 0 && <hr />}
        {power.risky.map((action) => (
          <button key={action} type="button" role="menuitem" className="risk" disabled={stale || power.running} onClick={() => run(() => power.choose(action))}>
            {labels[action]}
          </button>
        ))}
      </div>
      {moving && (
        <MoveDialog
          vm={vm}
          groups={groups}
          onClose={(changed) => {
            setMoving(false);
            if (changed) reload();
          }}
        />
      )}
      {cloning && (
        <Modal title={fmt(t.gpCloneOf, { name: vm.name })} onClose={() => setCloning(false)}>
          <VMClone vm={vm} stale={stale} canCreate={canCreate} bare />
        </Modal>
      )}
    </>
  );
}

const fresh = " new";
function MoveDialog({ vm, groups, onClose }: { vm: Machine; groups: Group[]; onClose: (changed: boolean) => void }) {
  const id = useId();
  const [group, setGroup] = useState(groups.length ? vm.group : fresh);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setError("");
    let target = group;
    let known = groups;
    if (group === fresh) {
      const made = await call<Group>("POST", "/api/v1/groups", { name });
      if (!made.ok) {
        setBusy(false);
        return setError(groupError(made.error));
      }
      target = made.data.id;
      known = [...groups, made.data];
    }
    await moveTo(vm, target, known);
    onClose(true);
  }
  return (
    <Modal title={fmt(t.gpMoveTitle, { name: vm.name })} onClose={() => onClose(false)}>
      <form className="vm-move" onSubmit={submit}>
        <div className="field">
          <label htmlFor={id}>{t.gpGroup}</label>
          <select id={id} value={group} onChange={(e) => setGroup(e.target.value)}>
            <option value="">{t.gpNone}</option>
            {groups.map((g) => (
              <option key={g.id} value={g.id}>
                {g.name}
              </option>
            ))}
            <option value={fresh}>{t.gpNewOption}</option>
          </select>
        </div>
        {group === fresh && (
          <div className="field">
            <label htmlFor={id + "-name"}>{t.gpName}</label>
            <input id={id + "-name"} required maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
          </div>
        )}
        {error && (
          <p role="alert" className="warn">
            {error}
          </p>
        )}
        <div className="buttons">
          <button type="button" onClick={() => onClose(false)}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {t.gpMoveConfirm}
          </button>
        </div>
      </form>
    </Modal>
  );
}

/** Asks for a group's name, for a new one or to rename one. */
export function GroupDialog({ group, onClose }: { group?: Group; onClose: (changed: boolean) => void }) {
  const id = useId();
  const [name, setName] = useState(group?.name ?? "");
  const [error, setError] = useState("");
  async function submit(event: FormEvent) {
    event.preventDefault();
    const result = await (group ? call("PUT", "/api/v1/groups/" + group.id, { name }) : call("POST", "/api/v1/groups", { name }));
    if (!result.ok) return setError(groupError(result.error));
    notify(fmt(group ? t.gpRenamed : t.gpCreated, { name: name.trim() }));
    onClose(true);
  }
  return (
    <Modal title={group ? t.gpRename : t.gpNew} onClose={() => onClose(false)}>
      <form className="vm-move" onSubmit={submit}>
        <div className="field">
          <label htmlFor={id}>{t.gpName}</label>
          <input id={id} required autoFocus maxLength={40} value={name} onChange={(e) => setName(e.target.value)} placeholder={t.gpNameExample} />
        </div>
        {error && (
          <p role="alert" className="warn">
            {error}
          </p>
        )}
        <div className="buttons">
          <button type="button" onClick={() => onClose(false)}>
            {t.cancel}
          </button>
          <button className="primary">{group ? t.wgSave : t.gpCreate}</button>
        </div>
      </form>
    </Modal>
  );
}
