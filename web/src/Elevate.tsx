import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type ReactNode } from "react";
import { t } from "./i18n";
import type { Report } from "./toast";

const errors: Record<string, string> = {
  wrongPassword: t.wrongPassword,
  locked: t.locked,
  loginRequired: t.sessionExpired,
};

/** Asks for the administrator password again; onDone(true) once the server accepts it. */
function ElevateDialog({ onDone }: { onDone: (ok: boolean) => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch("/api/v1/elevate", { method: "POST", body: JSON.stringify({ password }) });
      if (response.ok) return onDone(true);
      const body = await response.json().catch(() => ({}));
      setMessage(errors[body.error] ?? t.apiError);
    } catch {
      setMessage(t.apiError);
    } finally {
      setBusy(false);
    }
  }

  return (
    <dialog ref={ref} className="confirm" aria-labelledby={id} onCancel={() => onDone(false)}>
      <form onSubmit={submit}>
        <h3 id={id}>{t.elevateTitle}</h3>
        <p>{t.elevateBody}</p>
        <label>
          {t.password}
          <input type="password" autoComplete="current-password" required autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <p role="alert" className="warn">
          {message}
        </p>
        <div className="buttons">
          <button type="button" onClick={() => onDone(false)}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy || !password}>
            {t.elevateConfirm}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/**
 * send runs a request; when the server asks for the password again, the dialog asks for it and the
 * request runs once more. Render dialog somewhere on the page.
 */
export function useElevation(): { send: (request: () => Promise<Response>) => Promise<Response>; dialog: ReactNode } {
  const [pending, setPending] = useState<((ok: boolean) => void) | null>(null);
  const ask = useCallback(() => new Promise<boolean>((resolve) => setPending(() => resolve)), []);
  const send = useCallback(
    async (request: () => Promise<Response>) => {
      const response = await request();
      if (response.status !== 403) return response;
      const body = await response.clone().json().catch(() => ({}));
      if (body.error !== "elevationRequired" || !(await ask())) return response;
      return request();
    },
    [ask],
  );
  const dialog = pending && (
    <ElevateDialog
      onDone={(ok) => {
        pending(ok);
        setPending(null);
      }}
    />
  );
  return { send, dialog };
}

export type Message = Report;
export type Send = (request: () => Promise<Response>) => Promise<Response>;
export const json = (method: string, body: unknown) => ({ method, body: JSON.stringify(body) });

/** Runs a change; the reply's error code becomes a message, and a cancelled password prompt says nothing. */
export async function change(send: Send, url: string, init: RequestInit, errors: Record<string, string>, done: string) {
  try {
    const response = await send(() => fetch(url, init));
    const body = await response.json().catch(() => ({}));
    if (response.ok) return { ok: true, body, message: { text: done, failed: false } };
    if (body.error === "elevationRequired") return { ok: false, body, message: { text: "", failed: false } };
    return { ok: false, body, message: { text: errors[body.error] ?? t.apiError, failed: true } };
  } catch {
    return { ok: false, body: {}, message: { text: t.apiError, failed: true } };
  }
}
