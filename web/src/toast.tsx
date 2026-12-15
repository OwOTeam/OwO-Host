import { useEffect, useRef, useSyncExternalStore } from "react";
import { Icon } from "./Icon";
import { t } from "./i18n";

interface Toast {
  id: number;
  text: string;
  failed: boolean;
  /** When it goes away, in epoch milliseconds. */
  until: number;
}
/**
 * How an operation went. busy marks one that is still running: it only shows where it was started.
 * stay keeps a success there too, when it says something that must not be missed.
 */
export interface Report {
  text: string;
  failed: boolean;
  busy?: boolean;
  stay?: boolean;
}

const KEEP = 4;
const DONE_MS = 5000;
const FAILED_MS = 10000;
const key = "owo-toasts";

// Pages are separate documents, so a message survives the jump to the next one in the session storage.
let toasts: Toast[] = restore();
const listeners = new Set<() => void>();

function restore(): Toast[] {
  try {
    const saved: Toast[] = JSON.parse(sessionStorage.getItem(key) ?? "[]");
    return saved.filter((x) => x.until - Date.now() > 800);
  } catch {
    return [];
  }
}
function set(next: Toast[]) {
  toasts = next;
  try {
    sessionStorage.setItem(key, JSON.stringify(next));
  } catch {
    /* Storage is optional. */
  }
  listeners.forEach((tell) => tell());
}
const dismiss = (id: number) => set(toasts.filter((x) => x.id !== id));

/** Shows a message in the corner; it goes away by itself. The same text again replaces the old one. */
export function notify(text: string, failed = false) {
  const until = Date.now() + (failed ? FAILED_MS : DONE_MS);
  const id = Math.max(0, ...toasts.map((x) => x.id)) + 1;
  set([{ id, text, failed, until }, ...toasts.filter((x) => x.text !== text)].slice(0, KEEP));
}

/**
 * Reports how an operation went: the outcome pops up in the corner. A failure also stays here, next
 * to what has to be corrected, and so does the progress of a running one.
 */
export function Outcome({ report, className = "result" }: { report: Report; className?: string }) {
  const told = useRef<Report | null>(null);
  useEffect(() => {
    if (told.current === report) return;
    told.current = report;
    if (report.text && !report.busy) notify(report.text, report.failed);
  }, [report]);
  return (
    <div role={report.busy ? "status" : undefined} className={report.failed ? className + " warn" : className}>
      {report.busy || report.failed || report.stay ? report.text : ""}
    </div>
  );
}

/** The corner itself, mounted once. */
export function Toasts() {
  const list = useSyncExternalStore(
    (tell) => (listeners.add(tell), () => void listeners.delete(tell)),
    () => toasts,
  );
  const box = useRef<HTMLDivElement>(null);
  const held = useRef(false);

  // The top layer puts messages above open dialogs too; opening it again raises it over a new one.
  const newest = list[0]?.id;
  useEffect(() => {
    const el = box.current;
    if (!el?.showPopover) return;
    if (el.matches(":popover-open")) el.hidePopover();
    el.showPopover();
  }, [newest]);

  // Stay below the header, whatever its height, and inside what can really be seen: pinch zoom and
  // on-screen keyboards move and shrink that part of the page.
  useEffect(() => {
    const el = box.current;
    const header = document.querySelector(".top");
    const view = window.visualViewport;
    if (!el) return;
    const place = () => {
      const top = view?.offsetTop ?? 0;
      const left = view?.offsetLeft ?? 0;
      const width = view?.width ?? innerWidth;
      const height = view?.height ?? innerHeight;
      const below = Math.max(0, (header?.getBoundingClientRect().bottom ?? 0) - top);
      // A header that fills a low window leaves no room under it.
      el.style.setProperty("--toast-top", top + (below < height / 3 ? below : 0) + "px");
      el.style.setProperty("--toast-right", Math.max(0, document.documentElement.clientWidth - left - width) + "px");
      el.style.setProperty("--toast-width", width + "px");
      el.style.setProperty("--toast-height", height - (below < height / 3 ? below : 0) + "px");
    };
    place();
    const size = new ResizeObserver(place);
    if (header) size.observe(header);
    size.observe(document.documentElement);
    view?.addEventListener("resize", place);
    view?.addEventListener("scroll", place);
    window.addEventListener("scroll", place, { passive: true });
    return () => {
      size.disconnect();
      view?.removeEventListener("resize", place);
      view?.removeEventListener("scroll", place);
      window.removeEventListener("scroll", place);
    };
  }, []);

  // Time stands still while somebody reads, points at or tabs into a message.
  useEffect(() => {
    if (!list.length) return;
    const timer = window.setInterval(() => {
      const now = Date.now();
      if (held.current) {
        toasts.forEach((x) => (x.until = Math.max(x.until, now + 1500)));
        return;
      }
      if (toasts.some((x) => x.until <= now)) set(toasts.filter((x) => x.until > now));
    }, 250);
    return () => clearInterval(timer);
  }, [list]);

  return (
    <div
      ref={box}
      className="toasts"
      popover="manual"
      role="region"
      aria-live="polite"
      aria-label={t.toasts}
      // Moving, not entering: a message that pops up under a resting pointer must still go away.
      onPointerMove={() => (held.current = true)}
      onPointerLeave={() => (held.current = false)}
      onFocus={() => (held.current = true)}
      onBlur={() => (held.current = false)}
    >
      {list.map((x) => (
        <div key={x.id} className={x.failed ? "toast failed" : "toast"}>
          <Icon name={x.failed ? "alert" : "check"} />
          <p>
            <span className="sr-only">{x.failed ? t.toastFailed : t.toastDone}</span>
            <span>{x.text}</span>
          </p>
          <button
            type="button"
            aria-label={t.toastClose}
            onClick={() => {
              held.current = false;
              dismiss(x.id);
            }}
          >
            <Icon name="close" />
          </button>
        </div>
      ))}
    </div>
  );
}
