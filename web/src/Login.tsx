import { useState, type FormEvent, type KeyboardEvent } from "react";
import logo from "./logo.svg";
import { fmt, t } from "./i18n";
import { UPDATED_KEY } from "./Update";

const errors: Record<string, string> = {
  wrongPassword: t.wrongPassword,
  locked: t.locked,
  notAllowed: t.loginNotAllowed,
  authUnavailable: t.loginUnavailable,
};

/** Signing in with an account of this host: the same name and password as SSH or the desktop. */
export function Login({ onDone }: { onDone: () => void }) {
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);
  const [visible, setVisible] = useState(false);
  const [capsLock, setCapsLock] = useState(false);
  // Shown once after an update, which ends every session.
  const [updated] = useState(() => {
    try {
      const tag = sessionStorage.getItem(UPDATED_KEY);
      sessionStorage.removeItem(UPDATED_KEY);
      return tag;
    } catch {
      return null;
    }
  });

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch("/api/v1/login", {
        method: "POST",
        body: JSON.stringify({ user: user.trim(), password }),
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
      <img className="logo" src={logo} alt="" />
      <h1>{t.login}</h1>
      <p className="login-sub">
        {t.brand} · {t.hostPanel}
      </p>
      {updated && <p className="notice">{fmt(t.updLoginAfter, { tag: updated })}</p>}
      <form onSubmit={submit}>
        <p className="login-hint">{t.loginHint}</p>
        <label htmlFor="user">{t.username}</label>
        <input
          id="user"
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          required
          autoFocus
          value={user}
          onChange={(e) => setUser(e.target.value)}
        />
        <label htmlFor="password">{t.password}</label>
        <div className="password">
          <input
            id="password"
            type={visible ? "text" : "password"}
            autoComplete="current-password"
            required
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
