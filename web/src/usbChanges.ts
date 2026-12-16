import { useEffect } from "react";
import { fmt, t } from "./i18n";
import { notify } from "./toast";

interface Change {
  seq: number;
  kind: "added" | "removed";
  device: { name?: string; manufacturer?: string; id: string };
}

const EVERY = 5000; // as often as the panel scans the bus
const key = "owo-usb-seen";

// Pages are separate documents: the last number seen carries over, so a device that came while the
// next page loaded is still reported.
function seen() {
  try {
    return Number(sessionStorage.getItem(key) ?? 0) || 0;
  } catch {
    return 0;
  }
}
function remember(seq: number) {
  try {
    sessionStorage.setItem(key, String(seq));
  } catch {
    /* Storage is optional. */
  }
}

/** The message for one poll's changes: one line for one device, a count for several. */
export function describe(changes: Change[]) {
  if (changes.length === 1) {
    const [c] = changes;
    const name = c.device.name || c.device.manufacturer || t.usbUnnamed;
    return fmt(c.kind === "added" ? t.usbAddedOne : t.usbRemovedOne, { name });
  }
  const added = changes.filter((c) => c.kind === "added").length;
  return fmt(t.usbChangedMany, { added, removed: changes.length - added });
}

/** Pops up a message on any page when a USB device is plugged in or pulled out. */
export function useUsbChanges(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    let after = seen();
    let timer = 0;
    let active = true;
    const poll = async () => {
      if (document.visibilityState === "visible") {
        try {
          const response = await fetch("/api/v1/devices/usb-changes?after=" + after, { signal: AbortSignal.timeout(EVERY) });
          const data: { schemaVersion: number; latest: number; changes: Change[] } = await response.json();
          if (response.ok && data.schemaVersion === 1 && active) {
            if (data.changes.length) notify(describe(data.changes));
            after = data.latest;
            remember(after);
          }
        } catch {
          /* The pages report an unreachable server themselves. */
        }
      }
      if (active) timer = window.setTimeout(poll, EVERY);
    };
    void poll();
    return () => {
      active = false;
      clearTimeout(timer);
    };
  }, [enabled]);
}
