import { useId, useState, type ReactNode } from "react";
import { Modal } from "./adminUi";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { useInventory } from "./Inventory";
import { usePoll } from "./poll";
import { reaches, tierNames, tiers, type Tier } from "./tiers";
import { CopyButton, PageHeader } from "./ui";
import { useUpdate } from "./Update";
import { useAlerts } from "./Alerts";
import "./admin.css";
import "./guide.css";

/** What the account may do and which pages this panel has, whatever the level. */
export interface Reach {
  /** The title of a page the account can open, or undefined. */
  title: (path: string) => string | undefined;
  can: (section: "monitor" | "vms" | "access" | "system", level: "view" | "operate" | "manage") => boolean;
  super: boolean;
}

type Row = { path: string; what: string; when?: (reach: Reach) => boolean };
/** Whether the virtual machine pages are there: not without VMware, nor without the right to them. */
const machines = (reach: Reach) => !!reach.title("/vms");
/** host: the same words for a panel without virtual machines. */
const offers: Record<Tier, { who: string; limit: string; host?: { who: string; limit: string }; rows: Row[] }> = {
  basic: {
    who: t.tierWhoBasic,
    limit: t.tierLimitBasic,
    host: { who: t.tierWhoBasicHost, limit: t.tierLimitBasicHost },
    rows: [
      { path: "/", what: t.tierOverview },
      { path: "/devices", what: t.tierDevices },
      { path: "/alerts", what: t.tierAlerts },
      { path: "/health", what: t.tierHealth },
      { path: "/vms", what: t.tierVMs },
      { path: "/operations", what: t.tierOperations },
      { path: "/settings", what: t.tierSettings },
      { path: "/update", what: t.tierUpdate },
    ],
  },
  standard: {
    who: t.tierWhoStandard,
    limit: t.tierLimitStandard,
    host: { who: t.tierWhoStandardHost, limit: t.tierLimitStandard },
    rows: [
      { path: "/vms", what: t.tierVMsManage, when: (r) => r.can("vms", "manage") },
      { path: "/vms", what: t.tierVMsOperate, when: (r) => r.can("vms", "operate") && !r.can("vms", "manage") },
      { path: "/images", what: t.tierImages },
      { path: "/schedules", what: t.tierSchedules, when: machines },
      { path: "/schedules", what: t.tierSchedulesHost, when: (r) => !machines(r) },
      { path: "/processes", what: t.tierProcesses },
      { path: "/logs", what: t.tierLogs },
      { path: "/cleanup", what: t.tierCleanup },
      { path: "/backups", what: t.tierBackups },
      { path: "/peers", what: t.tierPeers },
      { path: "/lighting", what: t.tierLighting },
      { path: "/cli", what: t.tierCli },
    ],
  },
  full: {
    who: t.tierWhoFull,
    limit: t.tierLimitFull,
    rows: [
      { path: "/networks", what: t.tierNetworks },
      { path: "/accounts", what: t.tierAccounts },
      { path: "/ssh-certs", what: t.tierCerts },
      { path: "/wireguard", what: t.tierWireguard },
      { path: "/dns", what: t.tierDns },
      { path: "/firewall", what: t.tierFirewall },
      { path: "/forwards", what: t.tierForwards },
      { path: "/ddns", what: t.tierDdns },
      { path: "/terminal", what: t.tierTerminal },
      { path: "/connections", what: t.tierConnections },
      { path: "/access", what: t.tierAccess },
      { path: "/settings", what: t.tierDanger, when: (r) => r.can("system", "manage") && machines(r) },
      { path: "/settings", what: t.tierDangerHost, when: (r) => r.can("system", "manage") && !machines(r) },
    ],
  },
};

const rowsFor = (tier: Tier, reach: Reach) => offers[tier].rows.filter((r) => reach.title(r.path) && (r.when?.(reach) ?? true));
/** The levels that add something for this account. */
const tiersFor = (reach: Reach) => tiers.filter((tier) => tier === "basic" || rowsFor(tier, reach).length > 0);

/** The levels, each with all it adds; what the account has no permission for is left out. */
function TierCards({ value, onChange, reach }: { value: Tier; onChange: (tier: Tier) => void; reach: Reach }) {
  const id = useId();
  const shown = tiersFor(reach).map((tier) => ({ tier, ...offers[tier], ...(machines(reach) ? {} : offers[tier].host), rows: rowsFor(tier, reach) }));
  const missing = tiers.some((tier) => offers[tier].rows.some((r) => !reach.title(r.path)));
  return (
    <>
      <div className="guide-tiers" role="radiogroup" aria-label={t.tierTitle}>
        {shown.map(({ tier, who, limit, rows }, i) => (
          <label key={tier} className="guide-tier">
            <input type="radio" name={id} value={tier} checked={tier === value} onChange={() => onChange(tier)} aria-labelledby={id + tier} aria-describedby={`${id}${tier}-who ${id}${tier}-limit`} />
            <strong id={id + tier}>{tierNames[tier]}</strong>
            <span id={`${id}${tier}-who`}>{who}</span>
            <small id={`${id}${tier}-limit`} className={tier === "full" ? "warn" : undefined}>
              {limit}
            </small>
            <span className="guide-lead">{i === 0 ? t.tierLeadBasic : fmt(t.tierLeadMore, { name: tierNames[shown[i - 1].tier] })}</span>
            {rows.map((row) => (
              <span key={row.path + row.what} className="guide-row">
                <span>{reach.title(row.path)}</span>
                <span>{row.what}</span>
              </span>
            ))}
          </label>
        ))}
      </div>
      {missing && <p className="result">{t.tierLimited}</p>}
    </>
  );
}

/** Chooses a level: the first step of the guide, or on its own from the user menu. */
export function TierDialog({ tier, reach, first, onDone, onClose }: { tier: Tier; reach: Reach; first: boolean; onDone: (tier: Tier) => void; onClose: () => void }) {
  const [value, setValue] = useState(() => tiersFor(reach).filter((x) => reaches(tier, x)).at(-1) ?? "basic");
  return (
    <Modal title={t.tierTitle} onClose={onClose} wide>
      <p>{t.tierIntro}</p>
      <TierCards value={value} onChange={setValue} reach={reach} />
      <div className="buttons guide-foot">
        <button type="button" onClick={onClose}>
          {first ? t.guideSkip : t.cancel}
        </button>
        <button type="button" className="primary" onClick={() => onDone(value)}>
          {first ? t.guideNext : t.tierSave}
        </button>
      </div>
    </Modal>
  );
}

interface Check {
  title: string;
  text: ReactNode;
  ok: boolean;
  go?: string;
}

function ProtectCommand() {
  const { data } = usePoll<{ host: { os: string } }>("/api/v1/host", 60000);
  const command = `${data?.host.os === "windows" ? "" : "sudo "}owohostctl config protect add "${t.guideCheckProtectName}"`;
  return (
    <span className="guide-command">
      <code className="command">{command}</code>
      <CopyButton text={command} label={t.needCopy} />
    </span>
  );
}

/** After the tour: how the panel stands now, and whether to go on to the advanced functions. */
export function GuideSummary({ reach, more, onMore, onClose }: { reach: Reach; more: boolean; onMore: () => void; onClose: (path?: string) => void }) {
  const { snapshot, status } = useInventory(reach.can("vms", "view"));
  const { view: alerts } = useAlerts();
  const { status: updates } = useUpdate();
  const checks: Check[] = [];
  if (reach.title("/vms") && status !== "loading") {
    const ok = status === "connected" || status === "partial";
    checks.push({ title: t.guideCheckVMs, ok, text: ok ? fmt(t.guideCheckVMsOk, { n: snapshot?.vms.length ?? 0 }) : fmt(t.guideCheckVMsOff, { state: t[status] }), go: ok ? undefined : "/vms" });
  }
  if (alerts && reach.can("system", "manage")) {
    const n = alerts.channels?.length ?? 0; // null without any
    checks.push({ title: t.guideCheckAlerts, ok: n > 0, text: n > 0 ? fmt(t.guideCheckAlertsOk, { n }) : t.guideCheckAlertsOff, go: n > 0 ? undefined : "/settings?part=notices" });
  }
  if (reach.super && snapshot && snapshot.vms.length > 0) {
    const n = snapshot.vms.filter((vm) => vm.protected).length;
    checks.push({
      title: t.guideCheckProtect,
      ok: n > 0,
      text: n > 0 ? fmt(t.guideCheckProtectOk, { n }) : (
        <>
          {t.guideCheckProtectOff}
          <ProtectCommand />
        </>
      ),
    });
  }
  if (updates?.available && updates.latest) checks.push({ title: t.guideCheckUpdate, ok: false, text: fmt(t.guideCheckUpdateNew, { tag: updates.latest.tag }), go: "/update" });
  else if (updates?.checkedAt && !updates.error) checks.push({ title: t.guideCheckUpdate, ok: true, text: t.guideCheckUpdateOk });
  return (
    <Modal title={t.guideDoneTitle} onClose={() => onClose()}>
      {checks.length > 0 && (
        <section className="guide-checks" aria-labelledby="guide-checks">
          <h4 id="guide-checks">{t.guideCheckTitle}</h4>
          <ul>
            {checks.map((c) => (
              <li key={c.title}>
                <span className={c.ok ? "on" : "warn"}>
                  <Icon name={c.ok ? "check" : "alert"} />
                  <span className="sr-only">{c.ok ? t.guideCheckOk : t.guideCheckTodo}</span>
                </span>
                <div>
                  <strong>{c.title}</strong>
                  <div>{c.text}</div>
                </div>
                {c.go && (
                  <button type="button" aria-label={`${t.guideGo} · ${c.title}`} onClick={() => onClose(c.go)}>
                    {t.guideGo}
                  </button>
                )}
              </li>
            ))}
          </ul>
        </section>
      )}
      {more && <p>{t.guideAsk}</p>}
      <div className="buttons guide-foot">
        <button type="button" className={more ? undefined : "primary"} onClick={() => onClose()}>
          {t.guideStart}
        </button>
        {more && (
          <button type="button" className="primary" onClick={onMore}>
            {t.guideMore}
          </button>
        )}
      </div>
    </Modal>
  );
}

const notes: Record<string, { use: string; risk: string; fix: string }> = {
  "/processes": { use: t.gateProcessesUse, risk: t.gateProcessesRisk, fix: t.gateProcessesFix },
  "/logs": { use: t.gateLogsUse, risk: t.gateLogsRisk, fix: t.gateLogsFix },
  "/images": { use: t.gateImagesUse, risk: t.gateImagesRisk, fix: t.gateImagesFix },
  "/networks": { use: t.gateNetworksUse, risk: t.gateNetworksRisk, fix: t.gateNetworksFix },
  "/schedules": { use: t.gateSchedulesUse, risk: t.gateSchedulesRisk, fix: t.gateSchedulesFix },
  "/accounts": { use: t.gateAccountsUse, risk: t.gateAccountsRisk, fix: t.gateAccountsFix },
  "/ssh-certs": { use: t.gateCertsUse, risk: t.gateCertsRisk, fix: t.gateCertsFix },
  "/wireguard": { use: t.gateWireguardUse, risk: t.gateWireguardRisk, fix: t.gateWireguardFix },
  "/dns": { use: t.gateDnsUse, risk: t.gateDnsRisk, fix: t.gateDnsFix },
  "/firewall": { use: t.gateFirewallUse, risk: t.gateFirewallRisk, fix: t.gateFirewallFix },
  "/forwards": { use: t.gateForwardsUse, risk: t.gateForwardsRisk, fix: t.gateForwardsFix },
  "/ddns": { use: t.gateDdnsUse, risk: t.gateDdnsRisk, fix: t.gateDdnsFix },
  "/peers": { use: t.gatePeersUse, risk: t.gatePeersRisk, fix: t.gatePeersFix },
  "/lighting": { use: t.gateLightingUse, risk: t.gateLightingRisk, fix: t.gateLightingFix },
  "/cleanup": { use: t.gateCleanupUse, risk: t.gateCleanupRisk, fix: t.gateCleanupFix },
  "/terminal": { use: t.gateTerminalUse, risk: t.gateTerminalRisk, fix: t.gateTerminalFix },
  "/connections": { use: t.gateConnectionsUse, risk: t.gateConnectionsRisk, fix: t.gateConnectionsFix },
  "/access": { use: t.gateAccessUse, risk: t.gateAccessRisk, fix: t.gateAccessFix },
  "/cli": { use: t.gateCliUse, risk: t.gateCliRisk, fix: t.gateCliFix },
  "/backups": { use: t.gateBackupsUse, risk: t.gateBackupsRisk, fix: t.gateBackupsFix },
  // Creating and editing a machine are pages of their own under /vms.
  "/vms": { use: t.gateVmEditUse, risk: t.gateVmEditRisk, fix: t.gateVmEditFix },
};

/** In place of a page above the account's level: what it is for and what can go wrong. */
export function GatePage({ path, title, target, needed, onPeek, onSwitch }: { path: string; title: string; target: string; needed: Tier; onPeek: () => void; onSwitch: () => void }) {
  const id = useId();
  const note = notes[path];
  return (
    <main id={target} tabIndex={-1}>
      <PageHeader title={title} />
      <section className="card" aria-labelledby={id}>
        <div className="listHead">
          <h2 id={id}>{t.gateTitle}</h2>
        </div>
        <div className="card-body guide-gate">
          <p>{fmt(t.gateBody, { page: title, name: tierNames[needed] })}</p>
          {note && (
            <dl>
              <dt>{t.gateUse}</dt>
              <dd>{note.use}</dd>
              <dt>{t.gateRisk}</dt>
              <dd>{note.risk}</dd>
              <dt>{t.gateFix}</dt>
              <dd>{note.fix}</dd>
            </dl>
          )}
          <div className="buttons">
            <button type="button" className="primary" onClick={onPeek}>
              {t.gatePeek}
            </button>
            <button type="button" onClick={onSwitch}>
              {fmt(t.tierSwitchTo, { name: tierNames[needed] })}
            </button>
          </div>
        </div>
      </section>
    </main>
  );
}

/** A page that is in use above the account's level: everything can be read, no control works. */
export function ViewOnly({ title, needed, onSwitch, children }: { title: string; needed: Tier; onSwitch: () => void; children: ReactNode }) {
  return (
    <>
      <div className="guide-view-only" role="note">
        <p>{fmt(t.tierViewOnly, { page: title, name: tierNames[needed] })}</p>
        <button type="button" onClick={onSwitch}>
          {fmt(t.tierSwitchTo, { name: tierNames[needed] })}
        </button>
      </div>
      <fieldset className="guide-locked" disabled>
        {children}
      </fieldset>
    </>
  );
}
