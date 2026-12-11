import { useCallback, useEffect, useState } from "react";
import { EmailSettings } from "./EmailSettings";
import { clock } from "./format";
import { fmt, t } from "./i18n";
import { Connection, Dot, Notice, PageHeader } from "./ui";

export interface AlertItem {
  key: string;
  severity: "critical" | "warning" | "info";
  title: string;
  detail: string;
  since: string;
}
interface HistoryEntry extends AlertItem {
  kind: "firing" | "resolved";
  at: string;
  delivered: number;
  failed: number;
}
interface Channel {
  label: string;
  lastAt: string | null;
  ok: boolean;
  error?: string;
}
export interface AlertView {
  channels: Channel[];
  active: AlertItem[];
  history: HistoryEntry[];
}

/** Alert state from the panel, refreshed as often as the panel evaluates it. */
export function useAlerts() {
  const [view, setView] = useState<AlertView | null>(null);
  const [failed, setFailed] = useState(false);
  const refresh = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/alerts", { signal: AbortSignal.timeout(5000) });
      if (!response.ok) throw Error();
      const data = await response.json();
      if (data.schemaVersion !== 1) throw Error();
      setView(data);
      setFailed(false);
    } catch {
      setFailed(true);
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), 15000);
    return () => clearInterval(timer);
  }, [refresh]);
  return { view, failed, refresh };
}

const severity: Record<string, string> = {
  critical: t.sevCritical,
  warning: t.sevWarning,
  info: t.sevInfo,
};
const when = new Intl.DateTimeFormat("zh-CN", {
  month: "2-digit",
  day: "2-digit",
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});
const tone = (s: string) => (s === "info" ? "idle" : "hold");

function delivery(r: HistoryEntry) {
  if (r.delivered + r.failed === 0) return t.alertDeliveredNone;
  return r.failed
    ? fmt(t.alertDeliveredFailed, { ok: r.delivered, failed: r.failed })
    : fmt(t.alertDelivered, { ok: r.delivered });
}

export function Alerts() {
  const { view, failed, refresh } = useAlerts();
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
    <main id="alerts" tabIndex={-1}>
      <PageHeader title={t.alerts}>
        <small>{t.alertsHint}</small>
      </PageHeader>
      {failed && !view && <Notice role="status">{t.alertLoadFailed}</Notice>}
      <section className="card" aria-labelledby="active-title">
        <div className="listHead">
          <h2 id="active-title">{t.alertsActive}</h2>
        </div>
        {view && view.active.length === 0 ? (
          <div className="alert-none">
            <Connection tone="ok">{t.alertsNone}</Connection>
          </div>
        ) : (
          <ul className="alert-list">
            {view?.active.map((a) => (
              <li key={a.key} className={a.severity}>
                <span className={"pill " + tone(a.severity)}>
                  <Dot />
                  {severity[a.severity]}
                </span>
                <div>
                  <strong>{a.title}</strong>
                  <p>{a.detail}</p>
                  <small>
                    {t.alertSince} <time dateTime={a.since}>{when.format(new Date(a.since))}</time>
                  </small>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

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

      <EmailSettings onChange={() => void refresh()} />

      <section className="card" aria-labelledby="history-title">
        <div className="listHead">
          <h2 id="history-title">{t.alertsHistory}</h2>
        </div>
        {!view || view.history.length === 0 ? (
          <p className="empty">{t.alertsHistoryEmpty}</p>
        ) : (
          <table className="ops">
            <thead>
              <tr>
                <th scope="col">{t.opTime}</th>
                <th scope="col">{t.alertSeverity}</th>
                <th scope="col">{t.alertTitle}</th>
                <th scope="col">{t.alertState}</th>
                <th scope="col">{t.alertDelivery}</th>
              </tr>
            </thead>
            <tbody>
              {view.history.map((r, i) => (
                <tr key={r.at + r.key + i}>
                  <td data-label={t.opTime}>
                    <time dateTime={r.at}>{when.format(new Date(r.at))}</time>
                  </td>
                  <td data-label={t.alertSeverity}>{severity[r.severity]}</td>
                  <td data-label={t.alertTitle}>{r.title}</td>
                  <td data-label={t.alertState}>
                    <span className={"pill " + (r.kind === "resolved" ? "on" : tone(r.severity))}>
                      <Dot />
                      {r.kind === "resolved" ? t.alertResolved : t.alertFiring}
                    </span>
                  </td>
                  <td data-label={t.alertDelivery}>{delivery(r)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </main>
  );
}
