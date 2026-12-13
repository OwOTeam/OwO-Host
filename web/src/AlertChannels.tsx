import { useState } from "react";
import type { AlertView } from "./Alerts";
import { clock } from "./format";
import { t } from "./i18n";
import { Dot } from "./ui";

/** Webhook channels and their last delivery. They come from the panel's environment, not from this page. */
export function AlertChannels({ view, refresh }: { view: AlertView | null; refresh: () => Promise<void> }) {
  const [testing, setTesting] = useState(false);
  const [message, setMessage] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });

  async function sendTest() {
    setTesting(true);
    setMessage({ text: t.alertsTesting, failed: false });
    try {
      const response = await fetch("/api/v1/alerts/test", { method: "POST" });
      if (!response.ok) {
        setMessage({ text: response.status === 405 || response.status === 404 ? t.alertsTestUnavailable : t.apiError, failed: true });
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
      {channels.length === 0 ? (
        <div className="release-body">
          <p>{t.alertsNoChannel}</p>
          <p>{t.alertsHowTo}</p>
          <code className="command">owovmctl config alert add wecom=https://…</code>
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
      <div role="status" className={message.failed ? "result warn alerts-result" : "result alerts-result"}>
        {message.text}
      </div>
    </section>
  );
}
