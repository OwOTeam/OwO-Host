import type { ReactNode } from "react";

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
