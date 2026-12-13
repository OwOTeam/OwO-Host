import { useEffect, useState, type FormEvent } from "react";
import { AlertChannels } from "./AlertChannels";
import { useAlerts } from "./Alerts";
import { EmailSettings } from "./EmailSettings";
import { fmt, t } from "./i18n";
import { ListenCard } from "./Listen";
import { Notice, PageHeader } from "./ui";
import { PlacesCard } from "./places";
import { VMRestAccountCard } from "./VMRestAccount";

interface SettingsInfo {
  passwordSet: boolean;
  terminal: boolean;
  minPassword: number;
}

/** The administrator password, then where alerts are sent. */
export function Settings() {
  const [info, setInfo] = useState<SettingsInfo | null>(null);
  const [failed, setFailed] = useState(false);
  // One copy of the alert state, so a saved mail setting shows up in the channel list at once.
  const { view, refresh } = useAlerts();
  useEffect(() => {
    fetch("/api/v1/settings", { signal: AbortSignal.timeout(5000) })
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then(setInfo, () => setFailed(true));
  }, []);
  return (
    <main id="settings" tabIndex={-1}>
      <PageHeader title={t.settings} />
      {failed && !info && <Notice role="status">{t.apiError}</Notice>}
      {info && <PasswordCard info={info} />}
      {info?.passwordSet && <ListenCard />}
      {info?.passwordSet && <VMRestAccountCard />}
      {info?.passwordSet && <PlacesCard />}
      {info?.passwordSet && (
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
                <code className="command">owovmctl config set terminal on</code>
              </>
            )}
          </div>
        </section>
      )}
      <AlertChannels view={view} refresh={refresh} />
      <EmailSettings onChange={() => void refresh()} />
    </main>
  );
}

const errors: Record<string, string> = {
  wrongPassword: t.setErrWrong,
  locked: t.locked,
  samePassword: t.setSame,
  saveFailed: t.setErrSave,
  loginRequired: t.sessionExpired,
};

function PasswordCard({ info }: { info: SettingsInfo }) {
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [repeat, setRepeat] = useState("");
  const [visible, setVisible] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });
  const min = info.minPassword;

  // Say what is wrong before sending, only once the field has something in it.
  const short = next !== "" && [...next].length < min;
  const mismatch = repeat !== "" && repeat !== next;
  const same = next !== "" && next === current;
  const ready = current !== "" && next !== "" && !short && repeat === next && !same;

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready || busy) return;
    setBusy(true);
    setMessage({ text: t.setSaving, failed: false });
    try {
      const response = await fetch("/api/v1/settings/password", {
        method: "POST",
        body: JSON.stringify({ current, new: next }),
      });
      const result = await response.json();
      if (response.ok) {
        setCurrent("");
        setNext("");
        setRepeat("");
        setMessage({ text: t.setSaved, failed: false });
      } else {
        const text = result.error === "tooShort" ? fmt(t.setErrShort, { n: min }) : (errors[result.error] ?? t.apiError);
        setMessage({ text, failed: true });
      }
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setBusy(false);
    }
  }

  const type = visible ? "text" : "password";
  return (
    <section className="card" aria-labelledby="password-title">
      <div className="listHead">
        <h2 id="password-title">{t.setPasswordTitle}</h2>
      </div>
      <div className="card-body">
        {!info.passwordSet ? (
          <>
            <p>{t.setNoPassword}</p>
            <code className="command">owovmctl passwd</code>
          </>
        ) : (
          <form className="form-grid" onSubmit={submit}>
            <p className="form-intro">{t.setPasswordHint}</p>
            <div className="field wide">
              <label htmlFor="pw-current">{t.setCurrent}</label>
              <input
                id="pw-current"
                type={type}
                autoComplete="current-password"
                required
                value={current}
                onChange={(e) => setCurrent(e.target.value)}
              />
            </div>
            <div className="field">
              <label htmlFor="pw-new">{t.setNew}</label>
              <input
                id="pw-new"
                type={type}
                autoComplete="new-password"
                required
                minLength={min}
                value={next}
                aria-invalid={short || same || undefined}
                aria-describedby="pw-new-hint"
                onChange={(e) => setNext(e.target.value)}
              />
              <small id="pw-new-hint" className={short || same ? "warn" : undefined}>
                {same ? t.setSame : fmt(t.setNewHint, { n: min })}
              </small>
            </div>
            <div className="field">
              <label htmlFor="pw-repeat">{t.setRepeat}</label>
              <input
                id="pw-repeat"
                type={type}
                autoComplete="new-password"
                required
                value={repeat}
                aria-invalid={mismatch || undefined}
                aria-describedby={mismatch ? "pw-repeat-hint" : undefined}
                onChange={(e) => setRepeat(e.target.value)}
              />
              {mismatch && (
                <small id="pw-repeat-hint" className="warn">
                  {t.setMismatch}
                </small>
              )}
            </div>
            <label className="check wide">
              <input type="checkbox" checked={visible} onChange={(e) => setVisible(e.target.checked)} />
              {t.setShow}
            </label>
            <div className="buttons wide">
              <button type="submit" className="primary" disabled={!ready || busy}>
                {busy ? t.setSaving : t.setSave}
              </button>
            </div>
            <div role="status" className={message.failed ? "result warn wide" : "result wide"}>
              {message.text}
            </div>
          </form>
        )}
      </div>
    </section>
  );
}
