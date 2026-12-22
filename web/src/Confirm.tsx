import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { t } from "./i18n";

/**
 * Modal confirmation. Mount it to ask, unmount it when answered. With name set, the
 * button stays disabled until that exact name is typed; ready={false} keeps it disabled too.
 */
export function Confirm({
  title,
  children,
  name,
  label = t.confirm,
  ready = true,
  onYes,
  onNo,
}: {
  title: string;
  children: ReactNode;
  name?: string;
  label?: string;
  ready?: boolean;
  onYes: () => void;
  onNo: () => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [typed, setTyped] = useState("");
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog
      ref={ref}
      className="confirm"
      aria-labelledby={id}
      onClose={(event) => (event.currentTarget.returnValue === "yes" ? onYes() : onNo())}
    >
      <form method="dialog">
        <h3 id={id}>{title}</h3>
        {children}
        {name !== undefined && (
          <label>
            {t.typeName} <strong>{name}</strong>
            <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
          </label>
        )}
        <div className="buttons">
          <button value="">{t.cancel}</button>
          <button className="danger" value="yes" disabled={!ready || (name !== undefined && typed !== name)}>
            {label}
          </button>
        </div>
      </form>
    </dialog>
  );
}
