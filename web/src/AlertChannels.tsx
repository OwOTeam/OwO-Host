import { useEffect, useState } from "react";
import type { AlertView } from "./Alerts";
import { failure } from "./failure";
import { clock } from "./format";
import { t } from "./i18n";
import { Dot, Notice } from "./ui";
import { notify, Outcome, type Report } from "./toast";

/**
 * Whether a USB device coming or going also goes to the channels. Saved as soon as it is ticked;
 * hidden without a password, where the panel does not offer it.
 */
function NoticeOptions() {
  const [usb, setUsb] = useState<boolean | null>(null);
  const [saving, setSaving] = useState(false);
  useEffect(() => {
    fetch("/api/v1/alerts/notices")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => setUsb(data?.schemaVersion === 1 ? !!data.options.usb : null), () => setUsb(null));
  }, []);
  async function save(next: boolean) {
    setSaving(true);
    setUsb(next);
    try {
      const response = await fetch("/api/v1/alerts/notices", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ usb: next }),
      });
      if (!response.ok) {
        setUsb(!next);
        return notify(failure((await response.json().catch(() => ({}))).error), true);
      }
      notify(next ? t.noticeSaved : t.noticeOff);
    } catch {
      setUsb(!next);
      notify(t.apiError, true);
    } finally {
      setSaving(false);
    }
  }
  if (usb === null) return null;
  return (
    <div className="notice-options">
      <label className="check">
        <input type="checkbox" checked={usb} disabled={saving} aria-describedby="notice-usb-hint" onChange={(e) => void save(e.target.checked)} />
        {t.noticeUsb}
      </label>
      <small id="notice-usb-hint">{t.noticeUsbHint}</small>
    </div>
  );
}

/** Webhook channels and their last delivery. They come from the panel's environment, not from this page. */
export function AlertChannels({ view, failed, refresh }: { view: AlertView | null; failed: boolean; refresh: () => Promise<void> }) {
  const [testing, setTesting] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });

  async function sendTest() {
    setTesting(true);
    setMessage({ text: t.alertsTesting, failed: false, busy: true });
    try {
      const response = await fetch("/api/v1/alerts/test", { method: "POST" });
      if (!response.ok) {
        const body = await response.json().catch(() => ({}));
        setMessage({ text: response.status === 405 || response.status === 404 ? t.alertsTestUnavailable : failure(body.error), failed: true });
      } else {
        const result = await response.json();
        const bad = (result.results as { ok: boolean }[]).some((r) => !r.ok);
        setMessage({ text: bad ? t.alertsTestPartial : t.alertsTestDone, failed: bad });
      }
      await refresh();
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setTesting(false);
    }
  }

  const channels = view?.channels ?? [];
  return (
    <section className="card" aria-labelledby="channels-title">
      <div className="listHead">
        <h2 id="channels-title">{t.alertsChannels}</h2>
        <button type="button" disabled={testing || channels.length === 0} onClick={() => void sendTest()}>
          {testing ? t.alertsTesting : t.alertsTest}
        </button>
      </div>
      {!view ? (
        failed ? <Notice role="status">{t.alertLoadFailed}</Notice> : <p className="empty">{t.collecting}</p>
      ) : channels.length === 0 ? (
        <div className="release-body">
          <p>{t.alertsNoChannel}</p>
          <p>{t.alertsHowTo}</p>
          <code className="command">owohostctl config alert add wecom=https://…</code>
          <small>{t.alertsFormats}</small>
        </div>
      ) : (
        <table className="ops channels">
          <thead>
            <tr>
              <th scope="col">{t.alertsChannel}</th>
              <th scope="col">{t.alertsLastSend}</th>
              <th scope="col">{t.alertsResult}</th>
            </tr>
          </thead>
          <tbody>
            {channels.map((c) => (
              <tr key={c.label}>
                <td data-label={t.alertsChannel}>{c.label}</td>
                <td data-label={t.alertsLastSend}>
                  {c.lastAt ? <time dateTime={c.lastAt}>{clock(c.lastAt)}</time> : t.alertsNever}
                </td>
                <td data-label={t.alertsResult}>
                  {c.lastAt ? (
                    <span className={"pill " + (c.ok ? "on" : "hold")}>
                      <Dot />
                      {c.ok ? t.alertsSent : t.alertsFailedShort + (c.error ? " · " + c.error : "")}
                    </span>
                  ) : (
                    "—"
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <NoticeOptions />
      <Outcome report={message} className="result alerts-result" />
    </section>
  );
}
