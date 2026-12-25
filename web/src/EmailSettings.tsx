import { useCallback, useEffect, useState, type FormEvent } from "react";
import { failure } from "./failure";
import { fmt, t } from "./i18n";
import { Notice } from "./ui";
import { Outcome, type Report } from "./toast";

interface Settings {
  enabled: boolean;
  host: string;
  port: number;
  security: "starttls" | "tls" | "none";
  username: string;
  passwordSet: boolean;
  from: string;
  to: string[];
}
interface Form {
  enabled: boolean;
  host: string;
  port: string;
  security: Settings["security"];
  username: string;
  password: string;
  clearPassword: boolean;
  from: string;
  to: string;
}

const presets: { key: string; label: string; host: string; port: number; security: Settings["security"]; hint: string }[] = [
  { key: "qq", label: t.mailPresetQQ, host: "smtp.qq.com", port: 465, security: "tls", hint: t.mailHintQQ },
  { key: "163", label: t.mailPreset163, host: "smtp.163.com", port: 465, security: "tls", hint: t.mailHint163 },
  { key: "gmail", label: "Gmail", host: "smtp.gmail.com", port: 587, security: "starttls", hint: t.mailHintGmail },
  { key: "outlook", label: "Outlook / Microsoft 365", host: "smtp.office365.com", port: 587, security: "starttls", hint: t.mailHintOutlook },
  { key: "aliyun", label: t.mailPresetAliyun, host: "smtp.qiye.aliyun.com", port: 465, security: "tls", hint: t.mailHintAliyun },
];
const defaultPorts: Record<Settings["security"], number> = { starttls: 587, tls: 465, none: 25 };

const blank: Form = { enabled: false, host: "", port: "587", security: "starttls", username: "", password: "", clearPassword: false, from: "", to: "" };

const toForm = (s: Settings): Form => ({
  enabled: s.enabled,
  host: s.host,
  port: String(s.port),
  security: s.security,
  username: s.username,
  password: "",
  clearPassword: false,
  from: s.from,
  to: s.to.join("\n"),
});

/** The recipients box takes one address per line, or commas and semicolons. */
const recipients = (text: string) => text.split(/[\s,;，；]+/).filter(Boolean);

const body = (f: Form) => ({
  enabled: f.enabled,
  host: f.host.trim(),
  port: Number(f.port),
  security: f.security,
  username: f.username.trim(),
  password: f.password,
  clearPassword: f.clearPassword,
  from: f.from.trim(),
  to: recipients(f.to),
});

/** Mail settings for alerts: edited and tried here, stored by the panel, never shown back. */
export function EmailSettings({ onChange }: { onChange: () => void }) {
  const [saved, setSaved] = useState<Settings | null>(null);
  const [editable, setEditable] = useState(false);
  const [form, setForm] = useState<Form>(blank);
  const [busy, setBusy] = useState<"" | "save" | "test">("");
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const [loadFailed, setLoadFailed] = useState(false);
  const [preset, setPreset] = useState("");

  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/alerts/email", { signal: AbortSignal.timeout(5000) });
      const data = await response.json();
      if (!response.ok || data.schemaVersion !== 1) throw Error();
      setSaved(data.settings);
      setEditable(data.editable);
      setForm(toForm(data.settings));
    } catch {
      setLoadFailed(true);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const set = <K extends keyof Form>(key: K, value: Form[K]) => setForm((f) => ({ ...f, [key]: value }));

  function chooseSecurity(security: Settings["security"]) {
    setForm((f) => {
      // Follow the usual port for the choice, unless a port was typed on purpose.
      const usual = Object.values(defaultPorts).map(String);
      return { ...f, security, port: usual.includes(f.port) ? String(defaultPorts[security]) : f.port };
    });
  }

  function choosePreset(key: string) {
    setPreset(key);
    const p = presets.find((x) => x.key === key);
    if (p) setForm((f) => ({ ...f, host: p.host, port: String(p.port), security: p.security }));
  }

  async function send(kind: "save" | "test") {
    setBusy(kind);
    setMessage({ text: kind === "save" ? t.mailSaving : t.mailTesting, failed: false, busy: true });
    try {
      const response = await fetch(
        kind === "save" ? "/api/v1/alerts/email" : "/api/v1/alerts/email/test",
        { method: kind === "save" ? "PUT" : "POST", body: JSON.stringify(body(form)) },
      );
      const data = await response.json();
      if (kind === "save") {
        if (!response.ok) {
          setMessage({ text: data.message ?? failure(data.error), failed: true });
        } else {
          setSaved(data.settings);
          setForm(toForm(data.settings));
          const to = data.settings.to.join(t.listSeparator);
          setMessage({ text: data.settings.enabled ? fmt(t.mailSavedOn, { to }) : t.mailSavedOff, failed: false });
          onChange();
        }
      } else if (response.status === 429) {
        setMessage({ text: t.mailTestSoon, failed: true });
      } else if (data.ok) {
        setMessage({ text: fmt(t.mailTestOk, { to: recipients(form.to).join(t.listSeparator) }), failed: false });
        onChange();
      } else {
        setMessage({ text: fmt(t.mailTestFailed, { reason: data.message ?? failure(data.error) }), failed: true });
        onChange();
      }
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setBusy("");
    }
  }

  const submit = (event: FormEvent) => {
    event.preventDefault();
    void send("save");
  };
  // The stored password belongs to one server and account; the panel does not send it anywhere else.
  const retype =
    !!saved?.passwordSet &&
    !form.clearPassword &&
    form.username.trim() !== "" &&
    (form.host.trim().toLowerCase() !== saved.host.toLowerCase() || Number(form.port) !== saved.port || form.security !== saved.security || form.username.trim() !== saved.username);
  const hint = presets.find((p) => p.key === preset)?.hint;

  return (
    <section className="card mail" aria-labelledby="mail-title">
      <div className="listHead">
        <h2 id="mail-title">{t.mailTitle}</h2>
      </div>
      <div className="card-body">
        {loadFailed && !saved && <Notice role="status">{t.mailLoadFailed}</Notice>}
        {saved && !editable && (
          <>
            <p>
              {saved.enabled
                ? fmt(t.mailOn, { host: saved.host, to: saved.to.join(t.listSeparator) })
                : t.mailOff}
            </p>
            <Notice>{t.mailRequireLogin}</Notice>
          </>
        )}
        {saved && editable && (
          <form onSubmit={submit} className="form-grid" autoComplete="off">
            <p className="form-intro">{t.mailIntro}</p>
            <label className="check">
              <input type="checkbox" checked={form.enabled} onChange={(e) => set("enabled", e.target.checked)} />
              {t.mailEnable}
            </label>
            <div className="field">
              <label htmlFor="mail-preset">{t.mailPreset}</label>
              <select id="mail-preset" value={preset} onChange={(e) => choosePreset(e.target.value)}>
                <option value="">{t.mailPresetCustom}</option>
                {presets.map((p) => (
                  <option key={p.key} value={p.key}>
                    {p.label}
                  </option>
                ))}
              </select>
              {hint && <small>{hint}</small>}
            </div>
            <div className="field">
              <label htmlFor="mail-host">{t.mailHost}</label>
              <input id="mail-host" value={form.host} onChange={(e) => set("host", e.target.value)} placeholder="smtp.example.com" spellCheck={false} autoCapitalize="off" />
            </div>
            <div className="field narrow">
              <label htmlFor="mail-port">{t.mailPort}</label>
              <input id="mail-port" type="number" min={1} max={65535} value={form.port} onChange={(e) => set("port", e.target.value)} />
            </div>
            <div className="field">
              <label htmlFor="mail-security">{t.mailSecurity}</label>
              <select id="mail-security" value={form.security} onChange={(e) => chooseSecurity(e.target.value as Settings["security"])}>
                <option value="starttls">{t.mailStartTLS}</option>
                <option value="tls">{t.mailTLS}</option>
                <option value="none">{t.mailNone}</option>
              </select>
            </div>
            <div className="field">
              <label htmlFor="mail-user">{t.mailUser}</label>
              <input id="mail-user" value={form.username} onChange={(e) => set("username", e.target.value)} autoComplete="off" spellCheck={false} aria-describedby="mail-user-hint" />
              <small id="mail-user-hint">{t.mailUserHint}</small>
            </div>
            <div className="field">
              <label htmlFor="mail-password">{t.mailPassword}</label>
              <input
                id="mail-password"
                type="password"
                value={form.password}
                onChange={(e) => set("password", e.target.value)}
                autoComplete="new-password"
                placeholder={saved.passwordSet && !form.clearPassword && !retype ? t.mailPasswordSet : ""}
                disabled={form.clearPassword}
                required={retype}
                aria-describedby={retype ? "mail-password-hint" : undefined}
              />
              {retype && (
                <small id="mail-password-hint" role="status">
                  {fmt(t.mailPasswordRetype, { host: saved.host })}
                </small>
              )}
              {saved.passwordSet && (
                <label className="check">
                  <input type="checkbox" checked={form.clearPassword} onChange={(e) => set("clearPassword", e.target.checked)} />
                  {t.mailClearPassword}
                </label>
              )}
            </div>
            <div className="field">
              <label htmlFor="mail-from">{t.mailFrom}</label>
              <input id="mail-from" type="email" value={form.from} onChange={(e) => set("from", e.target.value)} placeholder="owohost@example.com" aria-describedby="mail-from-hint" />
              <small id="mail-from-hint">{t.mailFromHint}</small>
            </div>
            <div className="field wide">
              <label htmlFor="mail-to">{t.mailTo}</label>
              <textarea id="mail-to" rows={3} value={form.to} onChange={(e) => set("to", e.target.value)} placeholder="admin@example.com" spellCheck={false} aria-describedby="mail-to-hint" />
              <small id="mail-to-hint">{t.mailToHint}</small>
            </div>
            <div className="buttons wide">
              <button type="submit" className="primary" disabled={busy !== ""}>
                {t.mailSave}
              </button>
              <button type="button" disabled={busy !== ""} onClick={() => void send("test")}>
                {busy === "test" ? t.mailTesting : t.mailTest}
              </button>
            </div>
            <Outcome report={message} className="result wide" />
          </form>
        )}
      </div>
    </section>
  );
}
