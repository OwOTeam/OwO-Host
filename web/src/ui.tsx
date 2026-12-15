import { useState, type ReactNode } from "react";
import { t } from "./i18n";

export type Tone = "ok" | "warn" | "idle";

export function Dot() {
  return <span className="dot" aria-hidden="true" />;
}

/** One live status line shared by every page. */
export function Connection({ tone, children }: { tone: Tone; children: ReactNode }) {
  return (
    <div role="status" className={"connection " + tone}>
      <Dot />
      {children}
    </div>
  );
}

/** Page-level message. Use role="status" only for text that changes while the page is open. */
export function Notice({
  children,
  role,
}: {
  children: ReactNode;
  role?: "status";
}) {
  return (
    <p className="notice" role={role}>
      {children}
    </p>
  );
}

export function PageHeader({ title, children }: { title: string; children?: ReactNode }) {
  return (
    <div className="heading">
      <h1>{title}</h1>
      {children}
    </div>
  );
}

/** Copies text and says whether it worked, on the button itself. */
export function CopyButton({ text, label }: { text: string; label: string }) {
  const [state, setState] = useState<"idle" | "done" | "failed">("idle");
  async function copy() {
    try {
      await navigator.clipboard.writeText(text);
      setState("done");
    } catch {
      setState("failed");
    }
    window.setTimeout(() => setState("idle"), 1500);
  }
  return (
    <button type="button" className="copy" aria-label={label} onClick={() => void copy()}>
      {state === "done" ? t.copied : state === "failed" ? t.copyFailed : t.copy}
    </button>
  );
}

/** The page when the panel was started without -terminal. */
export function TerminalOff() {
  return (
    <div className="card card-body">
      <p>{t.termDisabled}</p>
      <code className="command">owovmctl config set terminal on</code>
    </div>
  );
}

/** Saves text as a file the browser downloads. */
export function download(name: string, text: string, type = "application/x-pem-file") {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
