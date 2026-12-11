import { useState, type FormEvent, type KeyboardEvent } from "react";
import { Icon } from "./Icon";
import { t } from "./i18n";

const errors: Record<string, string> = {
  wrongPassword: t.wrongPassword,
  locked: t.locked,
};

export function Login({ onDone }: { onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [visible, setVisible] = useState(false);
  const [capsLock, setCapsLock] = useState(false);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch("/api/v1/login", {
        method: "POST",
        body: JSON.stringify({ password }),
      });
      if (response.ok) return onDone();
      const result = await response.json();
      setMessage(errors[result.error] ?? t.apiError);
    } catch {
      setMessage(t.apiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <main className="login" id="login">
      <span className="logo" aria-hidden="true">
        <Icon name="logo" />
      </span>
      <h1>{t.login}</h1>
      <p className="login-sub">
        {t.brand} · {t.hostPanel}
      </p>
      <form onSubmit={submit}>
        <label htmlFor="password">{t.password}</label>
        <div className="password">
          <input
            id="password"
            type={visible ? "text" : "password"}
            autoComplete="current-password"
            required
            autoFocus
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            onKeyUp={(e: KeyboardEvent) =>
              setCapsLock(e.getModifierState("CapsLock"))
            }
          />
          <button type="button" onClick={() => setVisible(!visible)}>
            {visible ? t.hidePassword : t.showPassword}
          </button>
        </div>
        {capsLock && <small className="warn">{t.capsLock}</small>}
        <button className="primary" disabled={busy}>
          {t.login}
        </button>
      </form>
      <p role="alert" className="warn">
        {message}
      </p>
    </main>
  );
}
