import { useEffect, useId, useRef, type ReactNode } from "react";
import type { Message } from "./Elevate";
import { t } from "./i18n";
import { CopyButton, download, Notice } from "./ui";
import type { Load } from "./adminApi";

/** Loading, helper-off and error states shared by the host access pages; children show once ready. */
export function AdminState<T>({ load, children }: { load: Load<T>; children: (data: T) => ReactNode }) {
  if (load.state === "off")
    return (
      <div className="card card-body adm-off">
        <p>{t.admOffBody}</p>
        <code className="command">sudo owovmctl admin on</code>
      </div>
    );
  if (load.state === "error") return <Notice role="status">{t.apiError}</Notice>;
  if (load.state === "loading" || !load.data) return <p className="result">{t.admLoading}</p>;
  return <>{children(load.data)}</>;
}

/** The line under a form that says how the last change went. */
export function ResultLine({ message }: { message: Message }) {
  return (
    <div role="status" className={message.failed ? "result warn wide" : "result wide"}>
      {message.text}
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
export function Modal({ title, children, onClose }: { title: string; children: ReactNode; onClose: () => void }) {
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
      className="adm-modal"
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
