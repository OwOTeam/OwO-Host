import { useEffect, useState } from "react";
import t from "./locales/zh-CN.json";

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
function message(code?: string) {
  switch (code) {
    case "forbidden":
      return t.forbidden;
    case "unauthorized":
      return t.unauthorized;
    case "notFound":
      return t.notFound;
    case "invalid":
      return t.invalid;
    case "stateConflict":
      return t.stateConflict;
    case "offline":
      return t.offline;
    case "certificate":
      return t.certificate;
    default:
      return t.upstreamError;
  }
}
export function VMNetwork({ id }: { id: string }) {
  const [revision, setRevision] = useState(0);
  const [data, setData] = useState<Network | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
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
        if (response.ok) setData(result);
        else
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
        <button
          type="button"
          disabled={loading}
          onClick={() => setRevision((n) => n + 1)}
        >
          {t.refreshNetwork}
        </button>
      </div>
      <div role="status">{loading ? t.networkLoading : error}</div>
      {data && (
        <>
          <p>
            {t.guestIP} ·{" "}
            <strong>
              {data.ipError ? message(data.ipError) : data.ip || t.noReportedIP}
            </strong>
          </p>
          {data.adapterError ? (
            <p>{message(data.adapterError)}</p>
          ) : data.adapters?.length ? (
            <ul>
              {data.adapters.map((n) => (
                <li key={n.index}>
                  <strong>
                    {t.interface} {n.index}
                  </strong>{" "}
                  · {n.type || "—"} · {n.vmnet || "—"} · MAC{" "}
                  {n.macAddress || "—"}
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
