import { useCallback, useEffect, useRef, useState } from "react";

/** Reads a JSON resource now and every few milliseconds. at is when the data arrived. */
export function usePoll<T>(url: string, every: number) {
  const [answer, setAnswer] = useState<{ data: T; at: number } | null>(null);
  const [failed, setFailed] = useState(false);
  const latest = useRef(0);
  const reload = useCallback(async () => {
    const turn = ++latest.current;
    try {
      const response = await fetch(url, { signal: AbortSignal.timeout(8000) });
      const data = await response.json();
      if (!response.ok || data.schemaVersion !== 1) throw Error();
      // A reload after a change may overtake an older poll; the older answer is dropped.
      if (turn !== latest.current) return;
      setAnswer({ data, at: Date.now() });
      setFailed(false);
    } catch {
      if (turn === latest.current) setFailed(true);
    }
  }, [url]);
  useEffect(() => {
    let timer = 0;
    let active = true;
    const loop = async () => {
      await reload();
      if (active) timer = window.setTimeout(loop, every);
    };
    void loop();
    return () => {
      active = false;
      latest.current++;
      clearTimeout(timer);
    };
  }, [reload, every]);
  return { data: answer?.data ?? null, at: answer?.at ?? 0, failed, reload };
}
