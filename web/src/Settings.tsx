import { useEffect, useState, type FormEvent, type ReactNode } from "react";
import { AlertChannels } from "./AlertChannels";
import { BuzzerCard } from "./Buzzer";
import { CockpitCard } from "./CockpitCard";
import { useAlerts } from "./Alerts";
import { EmailSettings } from "./EmailSettings";
import { EntryCard } from "./Entry";
import { failure } from "./failure";
import { fmt, t } from "./i18n";
import { ListenCard } from "./Listen";
import { Notice, PageHeader } from "./ui";
import { setPanelTitle, titleMax, usePanelTitle } from "./panelTitle";
import { PlacesCard } from "./places";
import { VMRestAccountCard } from "./VMRestAccount";
import { useQuery } from "./nav";
import { missing, useNeeds } from "./needs";
import { NeedsCard } from "./NeedViews";
import "./settings.css";
import { useCan } from "./session";
import { tierNames, useTier } from "./tiers";
import { Outcome, type Report } from "./toast";

interface SettingsInfo {
  terminal: boolean;
}

const partIds = ["panel", "notices", "vms", "components", "danger"] as const;
type Part = (typeof partIds)[number];
const partNames: Record<Part, string> = {
  panel: t.setPartPanel,
  notices: t.setPartNotices,
  vms: t.setPartVMs,
  components: t.setPartComponents,
  danger: t.setDangerTitle,
};

/**
 * One part at a time, named in the address (/settings?part=notices). Parts that are not shown stay
 * in the page, so changing between them loses nothing that was typed.
 */
export function Settings() {
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [failed, setFailed] = useState(false);
  // One copy of the alert state, so a saved mail setting shows up in the channel list at once.
  const { view, failed: alertsFailed, refresh } = useAlerts();
  // Without Workstation there is no vmrest account to set and no VM folder to choose.
  const vmware = !missing(useNeeds(), "vmware");
  const standard = useTier("standard");
  const full = useTier("full");
  const mayManage = useCan("system", "manage");
  const mayMonitor = useCan("monitor"); // the channels come with the alerts
  useEffect(() => {
    fetch("/api/v1/settings", { signal: AbortSignal.timeout(5000) })
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then(setInfo, () => setFailed(true));
  }, []);
  const parts = partIds.filter((part) => (part !== "vms" || (vmware && standard)) && (part !== "danger" || full || mayManage));
  const asked = useQuery("part");
  const open = parts.find((part) => part === asked) ?? "panel";
  const part = (id: Part, children: ReactNode) => (
    <div className="set-part" hidden={open !== id}>
      {children}
    </div>
  );
  return (
    <main id="settings" tabIndex={-1}>
      <PageHeader title={t.settings} />
      {failed && !info && <Notice role="status">{t.apiError}</Notice>}
      <div className="set-columns">
        <nav className="set-nav" aria-label={t.setParts}>
          {parts.map((id) => (
            <a key={id} href={"/settings" + (id === "panel" ? "" : "?part=" + id)} aria-current={id === open ? "page" : undefined}>
              {partNames[id]}
            </a>
          ))}
        </nav>
        {part(
          "panel",
          <>
            <PanelTitleCard />
            {info && (
              <section className="card" aria-labelledby="terminal-title">
                <div className="listHead">
                  <h2 id="terminal-title">{t.setTerminalTitle}</h2>
                </div>
                <div className="card-body">
                  {info.terminal ? (
                    <p>{t.setTerminalOn}</p>
                  ) : (
                    <>
                      <p>{t.termDisabled}</p>
                      <code className="command">owohostctl config set terminal on</code>
                    </>
                  )}
                </div>
              </section>
            )}
          </>,
        )}
        {part(
          "notices",
          <>
            {mayMonitor && <AlertChannels view={view} failed={alertsFailed} refresh={refresh} />}
            <EmailSettings onChange={() => void refresh()} />
            <BuzzerCard />
          </>,
        )}
        {vmware && standard && part("vms", <PlacesCard />)}
        {part(
          "components",
          <>
            <NeedsCard />
            <CockpitCard />
          </>,
        )}
        {parts.includes("danger") &&
          part(
            "danger",
            full ? (
              <>
                <Notice>{vmware ? t.setDangerBody : t.setDangerBodyHost}</Notice>
                <EntryCard />
                <ListenCard />
                {vmware && <VMRestAccountCard />}
              </>
            ) : (
              <p className="result">{fmt(vmware ? t.setDangerHidden : t.setDangerHiddenHost, { name: tierNames.full })}</p>
            ),
          )}
      </div>
    </main>
  );
}

const errors: Record<string, string> = {
  saveFailed: t.setErrSave,
};

/** The panel's own name, shown in the browser tab, the top bar and the overview. */
function PanelTitleCard() {
  const saved = usePanelTitle();
  const [value, setValue] = useState(saved);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  useEffect(() => setValue(saved), [saved]);
  const changed = value.trim() !== saved;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!changed || busy) return;
    setBusy(true);
    setMessage({ text: t.setSaving, failed: false, busy: true });
    try {
      const response = await fetch("/api/v1/title", { method: "PUT", body: JSON.stringify({ title: value }) });
      const result = await response.json();
      if (response.ok) {
        setPanelTitle(result.title);
        setValue(result.title);
        setMessage({ text: result.title ? t.setTitleSaved : t.setTitleCleared, failed: false });
      } else {
        const text = result.error === "invalidTitle" ? fmt(t.setTitleInvalid, { n: titleMax }) : failure(result.error, errors);
        setMessage({ text, failed: true });
      }
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="card" aria-labelledby="title-title">
      <div className="listHead">
        <h2 id="title-title">{t.setTitleTitle}</h2>
      </div>
      <div className="card-body">
        <form className="form-grid" onSubmit={submit}>
          <div className="field wide">
            <label htmlFor="panel-title">{t.setTitleLabel}</label>
            <input
              id="panel-title"
              value={value}
              maxLength={titleMax}
              autoComplete="off"
              placeholder={t.setTitlePlaceholder}
              aria-describedby="panel-title-hint"
              onChange={(e) => setValue(e.target.value)}
            />
            <small id="panel-title-hint">{t.setTitleHint}</small>
          </div>
          <div className="buttons wide">
            <button type="submit" className="primary" disabled={!changed || busy}>
              {busy ? t.setSaving : t.setTitleSave}
            </button>
          </div>
          <Outcome report={message} className="result wide" />
        </form>
      </div>
    </section>
  );
}
