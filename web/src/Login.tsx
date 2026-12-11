import { useState, type FormEvent } from "react";
import { Icon } from "./Icon";
import t from "./locales/zh-CN.json";

const errors: Record<string, string> = {
  wrongPassword: t.wrongPassword,
  locked: t.locked,
};

export function Login({ onDone }: { onDone: () => void }) {
  const [password, setPassword] = useState("");
  const [message, setMessage] = useState("");
  const [busy, setBusy] = useState(false);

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
      <form onSubmit={submit}>
        <label>
          {t.password}
          <input
            type="password"
            autoComplete="current-password"
            required
            autoFocus
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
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
