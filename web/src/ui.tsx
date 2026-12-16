import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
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

/** status sits beside the title; children (tags, actions) go to the far side. */
export function PageHeader({ title, status, children }: { title: string; status?: ReactNode; children?: ReactNode }) {
  return (
    <div className="heading">
      <div className="title">
        <h1>{title}</h1>
        {status}
      </div>
      {children}
    </div>
  );
}

/**
 * Text kept to one line. When it does not fit, it ends in an ellipsis and can be focused; hovering
 * or focusing it shows the whole text in a layer above the page, which stays while the pointer is on
 * it and closes with Escape. The text itself stays whole in the page, so screen readers read all of
 * it; the layer gets a copy only while it is open.
 * With href it is the link itself, which is already focusable.
 */
export function Clip({ text, className, href }: { text: string; className?: string; href?: string }) {
  const ref = useRef<HTMLElement>(null);
  const tip = useRef<HTMLSpanElement>(null);
  const timer = useRef(0);
  const [cut, setCut] = useState(false);

  useLayoutEffect(() => {
    const el = ref.current!;
    const measure = () => setCut(el.scrollWidth > el.clientWidth + 1);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, [text]);

  // While the layer is open, Escape and any scroll close it, so it never floats away from its text.
  useEffect(() => {
    const layer = tip.current!;
    const hide = () => layer.matches(":popover-open") && layer.hidePopover();
    // Escape closes only the layer, not a dialog it sits in. The listener goes away on the toggle
    // event, which comes later, so a second Escape before then must reach the dialog.
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== "Escape" || !layer.matches(":popover-open")) return;
      event.preventDefault();
      event.stopPropagation();
      hide();
    };
    const listen = (on: boolean) => {
      const method = on ? "addEventListener" : "removeEventListener";
      window[method]("keydown", onKey as EventListener, true);
      window[method]("scroll", hide, true);
    };
    const onToggle = (event: Event) => {
      const opened = (event as ToggleEvent).newState === "open";
      listen(opened);
      if (!opened) layer.textContent = ""; // closed, it is empty, so the text is not in the page twice
    };
    layer.addEventListener("toggle", onToggle);
    return () => {
      layer.removeEventListener("toggle", onToggle);
      listen(false);
      window.clearTimeout(timer.current);
    };
  }, []);

  function close() {
    window.clearTimeout(timer.current);
    if (tip.current?.matches(":popover-open")) tip.current.hidePopover();
  }
  function open() {
    window.clearTimeout(timer.current);
    const anchor = ref.current;
    const layer = tip.current;
    if (!cut || !anchor || !layer || layer.matches(":popover-open")) return;
    layer.style.fontFamily = getComputedStyle(anchor).fontFamily;
    layer.textContent = text;
    layer.showPopover();
    // Above the text when there is room, else below; always inside the window.
    const a = anchor.getBoundingClientRect();
    const gap = 6;
    const top = a.top - layer.offsetHeight - gap >= gap ? a.top - layer.offsetHeight - gap : a.bottom + gap;
    layer.style.top = `${top}px`;
    layer.style.left = `${Math.max(gap, Math.min(a.left, innerWidth - layer.offsetWidth - gap))}px`;
  }
  // A short delay lets the pointer move from the text onto the layer without it closing.
  const closeSoon = () => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(close, 150);
  };

  const shared = {
    className: className ? "clip " + className : "clip",
    onMouseEnter: open,
    onMouseLeave: closeSoon,
    onFocus: open,
    onBlur: close,
  };
  return (
    <>
      {href ? (
        <a ref={ref as RefObject<HTMLAnchorElement>} href={href} {...shared}>
          {text}
        </a>
      ) : (
        <span ref={ref} tabIndex={cut ? 0 : undefined} {...shared}>
          {text}
        </span>
      )}
      <span ref={tip} popover="manual" className="clip-tip" aria-hidden="true" onMouseEnter={open} onMouseLeave={closeSoon} />
    </>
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
      <code className="command">owohostctl config set terminal on</code>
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
