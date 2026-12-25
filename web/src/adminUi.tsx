import { useEffect, useId, useRef, type ReactNode } from "react";
import type { Message } from "./Elevate";
import { fmt, t } from "./i18n";
import { CopyButton, download, Notice } from "./ui";
import type { Load } from "./adminApi";
import { Outcome } from "./toast";

/** Loading, helper-off and error states shared by the host access pages; children show once ready. */
export function AdminState<T>({ load, children }: { load: Load<T>; children: (data: T) => ReactNode }) {
  if (load.state === "off")
    return (
      <div className="card card-body adm-off">
        <p>{t.admOffBody}</p>
        <code className="command">sudo owohostctl admin on</code>
      </div>
    );
  if (load.state === "error") return <Notice role="status">{t.apiError}</Notice>;
  if (load.state === "loading" || !load.data) return <p className="result">{t.admLoading}</p>;
  return <>{children(load.data)}</>;
}

/** The card in place of something only the privileged helper can read, while it cannot. */
export function HelperMissing({ code }: { code: string }) {
  const off = code === "agentOff";
  return (
    <div className="card-body adm-stack">
      <p>{off ? t.admOffBody : code === "agentOld" ? t.admOldBody : t.apiError}</p>
      {(off || code === "agentOld") && <code className="command">sudo owohostctl admin on</code>}
      {(off || code === "agentOld") && <small>{t.admWindows}</small>}
    </div>
  );
}

/** How the last change of a form went. */
export function ResultLine({ message }: { message: Message }) {
  return <Outcome report={message} className="result wide" />;
}

/** What a page needs to know about an account to change it; an older helper leaves out sudo or privileged. */
export interface SudoUser {
  name: string;
  hasPassword?: boolean;
  sudo?: boolean;
  /** in a group as good as root, sudo included */
  privileged?: boolean;
}

/** Whoever can sign in as the account is root, so changing it takes its own password. */
export const asRoot = (user: SudoUser) => !!(user.sudo || user.privileged);

/** Whether a change to the account may be sent: one that is as good as root needs its own password. */
export const confirmed = (user: SudoUser, current: string) => !asRoot(user) || (!!user.hasPassword && current !== "");

/** The account's current password, asked for only when it is as good as root. */
export function OwnPassword({ user, value, onChange }: { user: SudoUser; value: string; onChange: (value: string) => void }) {
  const id = useId();
  if (!asRoot(user)) return null;
  if (!user.hasPassword) return <p className="warn">{t.admErrSudoNoPassword}</p>;
  return (
    <div className="field">
      <label htmlFor={id}>{fmt(t.accCurrent, { name: user.name })}</label>
      <input id={id} type="password" autoComplete="off" maxLength={512} value={value} onChange={(e) => onChange(e.target.value)} aria-describedby={id + "-hint"} />
      <small id={id + "-hint"}>{t.accCurrentHint}</small>
    </div>
  );
}

export interface OnceFile {
  name: string;
  label: string;
  text: string;
}

/**
 * Content the server returns only once, such as a private key or a client configuration. It stays
 * until the administrator closes it, with a download and a copy button for each file.
 */
export function OnceResult({ title, files, children, onClose }: { title: string; files: OnceFile[]; children?: ReactNode; onClose: () => void }) {
  const id = useId();
  return (
    <section className="adm-once" aria-labelledby={id}>
      <h3 id={id}>{title}</h3>
      <p className="warn">{t.admOnceWarn}</p>
      {children}
      {files.map((f) => (
        <div className="adm-file" key={f.name}>
          <div className="adm-file-head">
            <strong>{f.label}</strong>
            <code>{f.name}</code>
            <span className="adm-file-actions">
              <button type="button" onClick={() => download(f.name, f.text, "application/octet-stream")}>
                {t.admDownload}
              </button>
              <CopyButton text={f.text} label={`${t.copy} ${f.label}`} />
            </span>
          </div>
          <pre tabIndex={0} aria-label={f.label}>
            {f.text}
          </pre>
        </div>
      ))}
      <div className="buttons">
        <button type="button" onClick={onClose}>
          {t.admOnceClose}
        </button>
      </div>
    </section>
  );
}

/**
 * A modal window for details and forms. Escape and the close button call onClose. The browser keeps
 * focus inside; the window is gone from the page before it could hand focus back, so it returns
 * focus to the control that opened it itself.
 */
export function Modal({ title, children, onClose, wide }: { title: string; children: ReactNode; onClose: () => void; wide?: boolean }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    const opener = document.activeElement as HTMLElement | null;
    dialog?.showModal();
    return () => {
      dialog?.close();
      if (opener?.isConnected) opener.focus();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className={wide ? "adm-modal adm-modal-wide" : "adm-modal"}
      aria-labelledby={id}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
    >
      <div className="adm-modal-head">
        <h3 id={id}>{title}</h3>
        <button type="button" onClick={onClose}>
          {t.close}
        </button>
      </div>
      <div className="adm-modal-body">{children}</div>
    </dialog>
  );
}
