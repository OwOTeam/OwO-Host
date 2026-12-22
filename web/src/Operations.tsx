import { useEffect, useState } from "react";
import { labels } from "./VMPower";
import { t, locale } from "./i18n";
import { manageMessages } from "./manageApi";
import { adminMessages } from "./adminApi";
import { ddnsMessages } from "./DDNS";
import { forwardMessages } from "./Forwards";
import { Dot, Notice, PageHeader } from "./ui";

export interface Entry {
  at: string;
  client: string;
  kind: string;
  vmId?: string;
  vm?: string;
  action?: string;
  detail?: string;
  result: string;
}
const terminalActions: Record<string, string> = {
  open: t.opTermOpen,
  close: t.opTermClose,
  saveConnection: t.opSaveConnection,
  deleteConnection: t.opDeleteConnection,
  generate: t.opKeyGenerate,
  delete: t.opKeyDelete,
  authorize: t.opKeyAuthorize,
  unauthorize: t.opKeyUnauthorize,
  download: t.opKeyDownload,
};
const adminActions: Record<string, string> = {
  wgInstall: t.opWgInstall, // journaled before components installed through one route
  componentInstall: t.opComponentInstall,
  usbMount: t.opUsbMount,
  usbUnmount: t.opUsbUnmount,
  usbEject: t.opUsbEject,
  wgCreate: t.opWgCreate,
  wgDelete: t.opWgDelete,
  wgService: t.opWgService,
  wgPeerAdd: t.opWgPeerAdd,
  wgPeerChange: t.opWgPeerChange,
  wgPeerDelete: t.opWgPeerDelete,
  wgPeerExport: t.opWgPeerExport,
  wgPeerRotate: t.opWgPeerRotate,
  wgSettings: t.opWgSettings,
  wgAdopt: t.opWgAdopt,
  wgRepair: t.opWgRepair,
  wgClientCreate: t.opWgClientCreate,
  wgClientImport: t.opWgClientImport,
  wgClientChange: t.opWgClientChange,
  wgClientDelete: t.opWgClientDelete,
  wgClientService: t.opWgClientService,
  wgClientAdopt: t.opWgClientAdopt,
  dnsSettings: t.opDnsSettings,
  dnsRecordAdd: t.opDnsRecordAdd,
  dnsRecordChange: t.opDnsRecordChange,
  dnsRecordDelete: t.opDnsRecordDelete,
  dnsGroupAdd: t.opDnsGroupAdd,
  dnsGroupChange: t.opDnsGroupChange,
  dnsGroupDelete: t.opDnsGroupDelete,
  fwChange: t.opFwChange,
  fwConfirm: t.opFwConfirm,
  fwRevert: t.opFwRevert,
  userCreate: t.opUserCreate,
  userDelete: t.opUserDelete,
  userSSH: t.opUserSSH,
  userPassword: t.opUserPassword,
  userKeys: t.opUserKeys,
  groupCreate: t.opGroupCreate,
  groupDelete: t.opGroupDelete,
  groupMember: t.opGroupMember,
  caCreate: t.opCaCreate,
  certIssue: t.opCertIssue,
  certRevoke: t.opCertRevoke,
  service: t.opService,
};
const forwardActions: Record<string, string> = {
  add: t.opForwardAdd,
  delete: t.opForwardDelete,
  enable: t.opForwardEnable,
  disable: t.opForwardDisable,
};
const groupActions: Record<string, string> = {
  create: t.opGroupNew,
  rename: t.opGroupRename,
  delete: t.opGroupRemove,
  move: t.opGroupMove,
};
const ddnsActions: Record<string, string> = {
  token: t.opDdnsToken,
  forgetToken: t.opDdnsForget,
  interval: t.opDdnsInterval,
  add: t.opDdnsAdd,
  delete: t.opDdnsDelete,
  enable: t.opDdnsEnable,
  disable: t.opDdnsDisable,
  update: t.opDdnsUpdate,
};
const deviceActions: Record<string, string> = {
  usbAdded: t.opUsbAdded,
  usbRemoved: t.opUsbRemoved,
};
/** What a journal entry's action reads as. Delete means a VM or an image, depending on the kind. */
function actionLabel(e: Entry) {
  if (e.kind === "admin" || e.kind === "forward" || e.kind === "ddns" || e.kind === "group" || e.kind === "device") {
    const actions = { admin: adminActions, forward: forwardActions, ddns: ddnsActions, group: groupActions, device: deviceActions }[e.kind];
    const label = actions[e.action ?? ""] ?? e.action ?? "";
    return e.detail ? label + " · " + e.detail : label;
  }
  if (e.kind === "login") return e.action === "elevate" ? t.opElevate : t.opLogin;
  if (e.kind === "terminal" || e.kind === "keys") {
    const label = terminalActions[e.action ?? ""] ?? e.action ?? "";
    // A closed terminal's detail is how long it ran.
    return e.detail ? label + " · " + e.detail : label;
  }
  if (e.kind === "update") return t.opUpdate;
  if (e.kind === "settings") {
    const label = e.action === "test" ? t.opTestMail : e.action === "password" ? t.opPassword : e.action === "listen" ? t.opListen : e.action === "vmrest" ? t.opVMRest : e.action === "places" ? t.opPlaces : e.action === "title" ? t.opTitle : e.action === "notices" ? t.opNotices : t.opSettings;
    return (e.action === "listen" || e.action === "places" || e.action === "title") && e.detail ? label + " · " + e.detail : label;
  }
  const manage: Record<string, string> = {
    create: t.opCreate,
    config: t.opConfig,
    snapshot: t.opSnapshot,
    revert: t.opRevert,
    deleteSnapshot: t.opDeleteSnapshot,
    upload: t.opUpload,
    clone: t.opClone,
    console: t.opConsole,
    consoleClose: t.opConsoleClose,
    register: t.opRegister,
    upgrade: t.opUpgrade,
    installTools: t.opInstallTools,
    defragment: t.opDefragment,
    shrink: t.opShrink,
    setForward: t.opSetForward,
    deleteForward: t.opDeleteForward,
    delete: e.kind === "image" ? t.opImageDelete : t.opVMDelete,
  };
  const label = manage[e.action ?? ""] ?? labels[e.action as keyof typeof labels] ?? e.action;
  return e.detail ? label + " · " + e.detail : label;
}
const results: Record<string, string> = {
  ...adminMessages,
  ...manageMessages,
  ok: t.opOk,
  confirmRequired: t.opBlocked,
  wrongPassword: t.opWrongPassword,
  locked: t.opLocked,
  busy: t.powerBusy,
  stateConflict: t.powerState,
  unsupported: t.powerUnsupported,
  invalid: t.opSettingsInvalid,
  tooShort: t.opTooShort,
  samePassword: t.opSamePassword,
  saveFailed: t.opSaveFailed,
  trying: t.opTrying,
  notConfirmed: t.opNotConfirmed,
  reverted: t.opReverted,
  unauthorized: t.opAuthFailed,
  offline: t.opUnreachable,
  exited: t.termEndExited,
  idle: t.termEndIdle,
  signedOut: t.termEndSignedOut,
  closed: t.termEndClosed,
  disconnected: t.opDisconnected,
  consoleEnded: t.consoleEnded,
  consoleOff: t.consoleNotEnabled,
  notRunning: t.consoleNotRunning,
  notAttached: t.opNotAttached,
  shutdown: t.opPanelStopped,
  unknownHost: t.opUnknownHost,
  hostKeyChanged: t.opHostKeyChanged,
  authFailed: t.opAuthFailed,
  unreachable: t.opUnreachable,
  failed: t.opFailed,
};
/** The same code can mean different things, so these two kinds bring their own words. */
function resultLabel(e: Entry) {
  const own = e.kind === "forward" ? forwardMessages : e.kind === "ddns" ? ddnsMessages : {};
  return own[e.result] ?? results[e.result] ?? t.opFailed + " · " + e.result;
}
/** Settings entries name their target by code; older journals hold the words themselves. */
const settingsTargets: Record<string, string> = { notices: t.opNotices, email: t.opMailTarget, access: t.accessTitle };

const when = new Intl.DateTimeFormat(locale, {
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});

/** Recent journal entries, newest first. vm limits them to one machine. */
export function useOperations(vm?: string) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let timer: number;
    const controller = new AbortController();
    async function poll() {
      try {
        const query = vm ? "?vm=" + encodeURIComponent(vm) : "";
        const response = await fetch("/api/v1/operations" + query, {
          signal: AbortSignal.any([controller.signal, AbortSignal.timeout(5000)]),
        });
        const data = await response.json();
        if (!response.ok || data.schemaVersion !== 1) throw Error();
        if (active) {
          setEntries(data.entries);
          setFailed(false);
        }
      } catch {
        if (active) setFailed(true);
      }
      if (active) timer = window.setTimeout(poll, 5000);
    }
    void poll();
    return () => {
      active = false;
      controller.abort();
      clearTimeout(timer);
    };
  }, [vm]);
  return { entries, failed };
}

export function OperationTable({
  entries,
  failed,
  showTarget = true,
}: {
  entries: Entry[] | null;
  failed: boolean;
  showTarget?: boolean;
}) {
  if (failed && !entries) return <Notice role="status">{t.opLoadFailed}</Notice>;
  if (!entries) return <p className="empty">{t.collecting}</p>;
  if (!entries.length) return <p className="empty">{t.opEmpty}</p>;
  return (
    <table className="ops">
      <thead>
        <tr>
          <th scope="col">{t.opTime}</th>
          {showTarget && <th scope="col">{t.opTarget}</th>}
          <th scope="col">{t.opAction}</th>
          <th scope="col">{t.opResult}</th>
          <th scope="col">{t.opClient}</th>
        </tr>
      </thead>
      <tbody>
        {entries.map((e, i) => (
          <tr key={e.at + i}>
            <td data-label={t.opTime}>
              <time dateTime={e.at}>{when.format(new Date(e.at))}</time>
            </td>
            {showTarget && (
              <td data-label={t.opTarget}>
                {e.kind === "login" ? t.opLogin : e.kind === "update" ? t.opUpdateTarget + " " + e.vm : e.kind === "keys" ? t.opKeys : e.kind === "network" ? t.opNetwork + " " + e.vm : e.kind === "admin" ? t.opAdmin : e.kind === "forward" ? t.opForward + " " + e.vm : e.kind === "ddns" ? e.vm || t.ddns : e.kind === "settings" ? (settingsTargets[e.vm ?? ""] ?? e.vm) : e.vm}
              </td>
            )}
            <td data-label={t.opAction}>
              {actionLabel(e)}
            </td>
            <td data-label={t.opResult}>
              <span className={"pill " + (e.result === "ok" ? "on" : "hold")}>
                <Dot />
                {resultLabel(e)}
              </span>
            </td>
            <td data-label={t.opClient}>{e.client || (e.kind === "ddns" ? t.opPanel : e.kind === "device" ? t.opHost : "—")}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function Operations() {
  const { entries, failed } = useOperations();
  return (
    <main id="operations" tabIndex={-1}>
      <PageHeader title={t.operations}>
        <small>{t.opHint}</small>
      </PageHeader>
      <section className="card" aria-labelledby="ops-title">
        <div className="listHead">
          <h2 id="ops-title">{t.operations}</h2>
        </div>
        <OperationTable entries={entries} failed={failed} />
      </section>
    </main>
  );
}
