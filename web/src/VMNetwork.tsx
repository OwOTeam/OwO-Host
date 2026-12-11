import { useEffect, useState } from "react";
import { clock } from "./format";
import { t } from "./i18n";

interface Adapter {
  index: number;
  type: string;
  vmnet: string;
  macAddress: string;
}
interface Network {
  adapters: Adapter[] | null;
  adapterError?: string;
  ip?: string;
  ipError?: string;
}
const messages: Record<string, string> = {
  forbidden: t.forbidden,
  unauthorized: t.unauthorized,
  notFound: t.notFound,
  invalid: t.invalid,
  stateConflict: t.stateConflict,
  offline: t.offline,
  certificate: t.certificate,
};
const message = (code?: string) => messages[code ?? ""] ?? t.upstreamError;

function CopyButton({ text, label }: { text: string; label: string }) {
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

export function VMNetwork({ id }: { id: string }) {
  const [revision, setRevision] = useState(0);
  const [data, setData] = useState<Network | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [at, setAt] = useState<string | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    async function load() {
      setLoading(true);
      setError("");
      setData(null);
      try {
        const response = await fetch(
          "/api/v1/vms/" + encodeURIComponent(id) + "/network",
          {
            signal: AbortSignal.any([
              controller.signal,
              AbortSignal.timeout(8000),
            ]),
          },
        );
        const result = await response.json();
        if (controller.signal.aborted) return;
        if (response.ok) {
          setData(result);
          setAt(new Date().toISOString());
        } else
          setError(
            result.error === "unconfigured"
              ? t.unconfigured
              : message(result.error),
          );
      } catch {
        if (!controller.signal.aborted) setError(t.apiError);
      } finally {
        if (!controller.signal.aborted) setLoading(false);
      }
    }
    void load();
    return () => controller.abort();
  }, [id, revision]);
  return (
    <div className="vm-network">
      <div className="heading">
        <strong>{t.vmNetwork}</strong>
        <span className="refresh">
          {at && !loading && (
            <small>
              {t.refreshedAt} <time dateTime={at}>{clock(at)}</time>
            </small>
          )}
          <button
            type="button"
            disabled={loading}
            onClick={() => setRevision((n) => n + 1)}
          >
            {t.refreshNetwork}
          </button>
        </span>
      </div>
      <div role="status">{loading ? t.networkLoading : error}</div>
      {data && (
        <>
          <p className="guest-ip">
            {t.guestIP} ·{" "}
            <strong>
              {data.ipError ? message(data.ipError) : data.ip || t.noReportedIP}
            </strong>
            {data.ip && !data.ipError && (
              <CopyButton text={data.ip} label={t.copyIP} />
            )}
          </p>
          {data.adapterError ? (
            <p>{message(data.adapterError)}</p>
          ) : data.adapters?.length ? (
            <ul className="adapters">
              {data.adapters.map((n) => (
                <li key={n.index}>
                  <strong>
                    {t.interface} {n.index}
                  </strong>
                  <span>{n.type || "—"}</span>
                  <span>{n.vmnet || "—"}</span>
                  <span className="mac">
                    MAC {n.macAddress || "—"}
                    {n.macAddress && (
                      <CopyButton text={n.macAddress} label={t.copyMAC + " " + n.index} />
                    )}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p>{t.noAdapters}</p>
          )}
        </>
      )}
    </div>
  );
}
