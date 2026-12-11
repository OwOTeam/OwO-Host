import { useEffect, useState } from "react";
import { Donut, Trend } from "./charts";
import { t } from "./i18n";

interface Series {
  available: boolean;
  reason?: string;
  vcpus: number;
  points: { at: string; cpu: number }[];
}
const reasons: Record<string, string> = {
  notRunning: t.cpuNotRunning,
  unsupported: t.cpuUnsupported,
  unavailable: t.cpuUnavailable,
};

/** CPU use of one running VM, refreshed while its row stays open. */
export function VMCpu({ id }: { id: string }) {
  const [series, setSeries] = useState<Series | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let active = true;
    let timer: number;
    const controller = new AbortController();
    async function poll() {
      try {
        const response = await fetch(
          "/api/v1/vms/" + encodeURIComponent(id) + "/cpu",
          {
            signal: AbortSignal.any([
              controller.signal,
              AbortSignal.timeout(5000),
            ]),
          },
        );
        const data = await response.json();
        if (!response.ok || data.schemaVersion !== 1) throw Error();
        if (active) {
          setSeries(data);
          setFailed(false);
        }
      } catch {
        if (active) setFailed(true);
      }
      if (active) timer = window.setTimeout(poll, 2000);
    }
    void poll();
    return () => {
      active = false;
      controller.abort();
      clearTimeout(timer);
    };
  }, [id]);
  const points = series?.points ?? [];
  const last = points.at(-1);
  const message = failed
    ? t.apiError
    : !series
      ? t.cpuWaiting
      : !series.available
        ? (reasons[series.reason ?? ""] ?? t.cpuUnavailable)
        : last
          ? ""
          : t.cpuWaiting;
  return (
    <div className="vm-cpu">
      <div className="heading">
        <strong>{t.vmCpu}</strong>
        <small>{t.vmCpuHint}</small>
      </div>
      {message ? (
        <div role="status">{message}</div>
      ) : (
        <div className="vm-cpu-body">
          <Donut percent={last!.cpu} />
          <Trend
            title={t.fiveMinutes}
            points={points}
            values={points.map((p) => p.cpu)}
          />
        </div>
      )}
    </div>
  );
}
