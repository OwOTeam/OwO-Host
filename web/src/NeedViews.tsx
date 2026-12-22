import { useContext, useId, useState } from "react";
import { adminChange } from "./adminApi";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { fmt, t } from "./i18n";
import { loadNeeds, useNeeds, VMwareReminder, type Need } from "./needs";
import { useCan } from "./session";
import { notify } from "./toast";
import { Clip, CopyButton, Dot, PageHeader } from "./ui";
import "./admin.css";
import "./needs.css";

/** Broadcom's own steps for downloading Workstation; the licence is accepted there. */
export const workstationGuide = "https://knowledge.broadcom.com/external/article/344595/downloading-vmware-workstation-pro.html";

const names: Record<string, string> = {
  vmware: "VMware Workstation",
  wireguard: "WireGuard",
  dnsmasq: "dnsmasq",
  nftables: "nftables",
  smartmontools: "smartmontools",
};
const uses: Record<string, string> = {
  vmware: t.needUseVmware,
  wireguard: t.needUseWireguard,
  dnsmasq: t.needUseDnsmasq,
  nftables: t.needUseNftables,
  smartmontools: t.needUseSmartmontools,
};
export const needName = (id: string) => names[id] ?? id;

/** Asks, then has the helper install the need's packages; the pages follow once it is done. */
function useInstall(need: Need, done?: () => void) {
  const may = useCan("access", "manage");
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const { send, dialog } = useElevation();
  async function install() {
    setBusy(true);
    const result = await adminChange(send, `/components/${need.id}/install`, "POST", {}, fmt(t.needInstalled, { name: needName(need.id) }));
    if (result.message.text) notify(result.message.text, result.message.failed);
    if (result.ok) {
      await loadNeeds();
      done?.();
    }
    setBusy(false);
  }
  const ask = (
    <>
      {asking && (
        <Confirm
          title={fmt(t.needConfirmTitle, { name: needName(need.id) })}
          label={t.needInstall}
          onYes={() => {
            setAsking(false);
            void install();
          }}
          onNo={() => setAsking(false)}
        >
          <p>{fmt(t.needConfirmBody, { packages: need.packages.join(t.listSeparator) })}</p>
        </Confirm>
      )}
      {dialog}
    </>
  );
  return { offered: need.canInstall && may, busy, start: () => setAsking(true), ask };
}

function Command({ text }: { text: string }) {
  return (
    <div className="need-command">
      <code className="command">{text}</code>
      <CopyButton text={text} label={t.needCopy} />
    </div>
  );
}

/** What to do about one missing need: Broadcom's steps for VMware, else install or the command. */
export function NeedBody({ need, onInstalled }: { need: Need; onInstalled?: () => void }) {
  const install = useInstall(need, onInstalled);
  return (
    <div className="card-body need-body">
      <p>{fmt(t.needBody, { name: needName(need.id) })}</p>
      <dl className="adm-facts">
        <div className={need.packages.length ? undefined : "adm-wide"}>
          <dt>{t.needColUse}</dt>
          <dd>{uses[need.id] ?? need.id}</dd>
        </div>
        {need.packages.length > 0 && (
          <div>
            <dt>{t.needColPackages}</dt>
            <dd>
              <code>{need.packages.join(" ")}</code>
            </dd>
          </div>
        )}
      </dl>
      {need.id === "vmware" ? (
        <>
          <p>{t.needVmwareSteps}</p>
          <ol className="need-steps">
            <li>
              {t.needVmwareStep1}{" "}
              <a href={workstationGuide} target="_blank" rel="noreferrer">
                {t.needVmwareGuide}
              </a>
            </li>
            <li>{t.needVmwareStep2}</li>
            <li>
              {t.needVmwareStep3}
              <Command text="owohostctl install" />
              <Command text="owohostctl doctor" />
            </li>
          </ol>
        </>
      ) : install.offered ? (
        <div className="buttons">
          <button className="primary" disabled={install.busy} onClick={install.start}>
            {install.busy && <span className="spinner" aria-hidden="true" />}
            {install.busy ? t.needInstalling : fmt(t.needInstallName, { name: needName(need.id) })}
          </button>
        </div>
      ) : (
        <>
          <p>{need.canInstall ? t.needAskAdmin : t.needManual}</p>
          <Command text={"sudo apt install " + need.packages.join(" ")} />
        </>
      )}
      {install.ask}
    </div>
  );
}

function NeedCard({ need }: { need: Need }) {
  const id = useId();
  return (
    <section className="card need-card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{fmt(t.needTitle, { name: needName(need.id) })}</h2>
      </div>
      <NeedBody need={need} />
    </section>
  );
}

/** A page whose need is missing: its title and what to install, none of its controls. */
export function NeedPage({ need, title, target }: { need: Need; title: string; target: string }) {
  return (
    <main id={target} tabIndex={-1}>
      <PageHeader title={title} />
      <NeedCard need={need} />
    </main>
  );
}

function NeedRow({ need }: { need: Need }) {
  const install = useInstall(need);
  const command = "sudo apt install " + need.packages.join(" ");
  const reminder = useContext(VMwareReminder);
  const optional = need.id === "vmware";
  const ignored = optional && !need.installed && reminder.ignored;
  return (
    <tr>
      <td className="row-title">{optional ? fmt(t.needOptional, { name: needName(need.id) }) : needName(need.id)}</td>
      <td data-label={t.needColState}>
        <span className={"pill " + (need.installed ? "on" : optional ? "" : "hold")}>
          <Dot />
          {need.installed ? t.needInstalledState : ignored ? t.needIgnoredState : t.needMissingState}
        </span>
      </td>
      <td data-label={t.needColUse}>
        <Clip text={uses[need.id] ?? ""} />
      </td>
      <td className="row-actions">
        {need.installed ? null : optional ? (
          <>
            {ignored && (
              <button type="button" onClick={() => reminder.ignore(false)}>
                {t.needRemind}
              </button>
            )}
            <a className="button" href="/vms">
              {t.needHowTo}
            </a>
          </>
        ) : install.offered ? (
          <button disabled={install.busy} onClick={install.start}>
            {install.busy ? t.needInstalling : t.needInstall}
          </button>
        ) : (
          <span className="need-manual">
            <Clip text={command} className="need-code" />
            <CopyButton text={command} label={t.needCopy} />
          </span>
        )}
        {install.ask}
      </td>
    </tr>
  );
}

/** Settings: every program the pages need, whether it is there, and how to add it. */
export function NeedsCard() {
  const id = useId();
  const needs = useNeeds();
  if (!needs.length) return null;
  return (
    <section className="card row-cards need-list" id="components" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.needsTitle}</h2>
        <small>{t.needsBody}</small>
      </div>
      <table className="ops need-table">
        <thead>
          <tr>
            <th>{t.needColName}</th>
            <th>{t.needColState}</th>
            <th>{t.needColUse}</th>
            <th>
              <span className="sr-only">{t.needColAction}</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {needs.map((need) => (
            <NeedRow key={need.id} need={need} />
          ))}
        </tbody>
      </table>
    </section>
  );
}
