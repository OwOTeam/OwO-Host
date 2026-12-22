// Pieces the WireGuard page's server and client sides share.
import { useEffect, useState } from "react";
import { Modal, ResultLine } from "./adminUi";
import type { Message } from "./Elevate";
import { bytes } from "./format";
import { fmt, locale, t } from "./i18n";
import { Dot } from "./ui";

export const none: Message = { text: "", failed: false };
export const when = new Intl.DateTimeFormat(locale, { dateStyle: "short", timeStyle: "short" });
/** A peer counts as online when it shook hands this recently, as the old script did. */
export const onlineWindow = 180_000;
export const recent = (handshake: string | null | undefined) => !!handshake && Date.now() - new Date(handshake).getTime() < onlineWindow;
export const list = (s: string) => s.split(/[\s,，]+/).filter(Boolean);
export type Reload = () => Promise<void>;

/** The result of the last action, under the part it came from; takes no room while empty. */
export function Feedback({ message }: { message: Message }) {
  return (
    <div className="wg-feedback">
      <ResultLine message={message} />
    </div>
  );
}

interface Check {
  id: string;
  ok: boolean;
  detail?: string;
}
const checkLabels: Record<string, string> = {
  running: t.wgCheckRunning,
  forwarding: t.wgCheckForwarding,
  forwarding6: t.wgCheckForwarding6,
  udpOpen: t.wgCheckUdp,
  guard: t.wgCheckGuard,
  listening: t.wgCheckListening,
  endpoint: t.wgCheckEndpoint,
  handshake: t.wgcCheckHandshake,
  resolvconf: t.wgcCheckResolvconf,
};

/** Checks and the unit's recent log lines for the interface or tunnel at path, in a window. */
export function Diagnose({ path, name, labels, onClose }: { path: string; name: string; labels?: Record<string, string>; onClose: () => void }) {
  const [result, setResult] = useState<{ checks: Check[]; logs: string } | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    fetch("/api/v1/admin" + path + "/diagnose")
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then((body) => active && setResult(body), () => active && setFailed(true));
    return () => {
      active = false;
    };
  }, [path]);
  return (
    <Modal title={fmt(t.wgDiagnoseTitle, { name })} onClose={onClose}>
      {failed && <p className="warn">{t.apiError}</p>}
      {!result && !failed && <p className="result">{t.admLoading}</p>}
      {result && (
        <>
          <ul className="wg-checks">
            {result.checks.map((c) => (
              <li key={c.id + (c.detail ?? "")}>
                <span className={"pill " + (c.ok ? "on" : "hold")}>
                  <Dot />
                  {c.ok ? t.wgCheckOk : t.wgCheckBad}
                </span>
                <span>{labels?.[c.id] ?? checkLabels[c.id] ?? c.id}</span>
                {c.detail && <code>{c.detail}</code>}
              </li>
            ))}
          </ul>
          <h4 className="wg-subhead">{t.wgLogs}</h4>
          <pre className="wg-logs" tabIndex={0} aria-label={t.wgLogs}>
            {result.logs || t.wgNoLogs}
          </pre>
        </>
      )}
    </Modal>
  );
}

/**
 * Traffic as two coloured pills: up and down, seen from the side the titles name. The words are
 * there for screen readers and the hover title.
 */
export function Traffic({ up, down, upTitle, downTitle }: { up: number; down: number; upTitle: string; downTitle: string }) {
  return (
    <span className="wg-traffic">
      <span className="pill wg-up" title={fmt(upTitle, { n: bytes(up) })}>
        <span aria-hidden="true">↑</span>
        <span className="sr-only">{t.wgUpload}</span>
        {compact(up)}
      </span>
      <span className="pill wg-down" title={fmt(downTitle, { n: bytes(down) })}>
        <span aria-hidden="true">↓</span>
        <span className="sr-only">{t.wgDownload}</span>
        {compact(down)}
      </span>
    </span>
  );
}

/** A byte count in at most three digits (152 MiB, 78.3 MiB), so the pills keep one width. */
function compact(n: number) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let i = 0;
  while (n >= 1000 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return (n >= 100 || i === 0 ? Math.round(n) : Number(n.toFixed(1))) + " " + units[i];
}
