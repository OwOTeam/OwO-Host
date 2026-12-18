import { useCallback, useEffect, useId, useState } from "react";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { notify } from "./toast";
import { fmt, t } from "./i18n";

interface Address {
  ip: string;
  interface: string;
}
interface ListenInfo {
  current: string;
  port: number;
  options: Address[];
  pending: { seconds: number } | null;
}

async function read(): Promise<ListenInfo | null> {
  try {
    const response = await fetch("/api/v1/settings/listen", { signal: AbortSignal.timeout(5000) });
    return response.ok ? await response.json() : null;
  } catch {
    return null;
  }
}

/**
 * Shown on every page while a new address is on trial: signing in there proved it works, and
 * without "Keep" the panel goes back.
 */
export function ListenTrial() {
  const [info, setInfo] = useState<ListenInfo | null>(null);
  const [left, setLeft] = useState(0);
  const [message, setMessage] = useState("");
  useEffect(() => {
    void read().then((data) => {
      setInfo(data);
      setLeft(data?.pending?.seconds ?? 0);
    });
  }, []);
  useEffect(() => {
    if (left <= 0) return;
    const timer = window.setTimeout(() => setLeft(left - 1), 1000);
    return () => clearTimeout(timer);
  }, [left]);
  if (!info?.pending) return null;

  async function answer(kind: "confirm" | "revert") {
    try {
      const response = await fetch("/api/v1/settings/listen/" + kind, { method: "POST" });
      if (!response.ok) return setMessage(t.apiError);
      notify(kind === "confirm" ? t.listenKept : t.listenTakenBack);
      setInfo(null);
    } catch {
      setMessage(t.apiError);
    }
  }
  return (
    <div className="trial" role="alert">
      <p>{left > 0 ? fmt(t.listenTrial, { address: hostPort(info), n: left }) : t.listenTrialOver}</p>
      {left > 0 && (
        <div className="buttons">
          <button type="button" className="primary" onClick={() => void answer("confirm")}>
            {t.listenKeep}
          </button>
          <button type="button" onClick={() => void answer("revert")}>
            {t.listenRevert}
          </button>
        </div>
      )}
      {message && <p className="warn">{message}</p>}
    </div>
  );
}

/** An address and port as a browser writes them. */
const hostPort = (i: { current: string; port: number }) => (i.current.includes(":") ? `[${i.current}]` : i.current) + ":" + i.port;

const errors: Record<string, string> = {
  port: t.listenPortInvalid,
  unavailable: t.listenUnavailable,
  unchanged: t.listenUnchanged,
  invalid: t.listenInvalid,
  saveFailed: t.listenSaveFailed,
};

/** Which of this host's LAN addresses the panel answers on. */
export function ListenCard() {
  const [info, setInfo] = useState<ListenInfo | null>(null);
  const [address, setAddress] = useState("");
  const [port, setPort] = useState("");
  const [asking, setAsking] = useState(false);
  const [moved, setMoved] = useState<{ url: string; seconds: number } | null>(null);
  const [message, setMessage] = useState("");
  const { send, dialog } = useElevation();
  const id = useId();
  const load = useCallback(async () => {
    const data = await read();
    setInfo(data);
    if (data) {
      setAddress(data.current);
      setPort(String(data.port));
    }
  }, []);
  useEffect(() => void load(), [load]);
  if (!info) return null;

  const portNumber = Number(port);
  const portBad = !Number.isInteger(portNumber) || (portNumber !== info.port && (portNumber < 1024 || portNumber > 65535));
  const label = (a: Address) => (a.interface ? `${a.ip}（${a.interface}）` : `${a.ip}（${t.listenLoopback}）`);
  // The current address may have been set on the command line and not be one of the choices.
  const options = info.options.some((a) => a.ip === info.current) ? info.options : [{ ip: info.current, interface: t.listenOther }, ...info.options];

  async function change() {
    setAsking(false);
    setMessage("");
    try {
      const response = await send(() => fetch("/api/v1/settings/listen", { method: "POST", body: JSON.stringify({ address, port: Number(port) }) }));
      const body = await response.json().catch(() => ({}));
      if (response.ok) return setMoved(body);
      if (body.error !== "elevationRequired") setMessage(errors[body.error] ?? t.apiError);
    } catch {
      setMessage(t.apiError);
    }
  }

  return (
    <section className="card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.listenTitle}</h2>
      </div>
      <div className="card-body">
        <p>{t.listenHint}</p>
        <div className="listen-form">
          <label htmlFor={id + "-address"}>{t.listenAddress}</label>
          <select id={id + "-address"} value={address} onChange={(e) => setAddress(e.target.value)} disabled={!!moved}>
            {options.map((a) => (
              <option key={a.ip} value={a.ip}>
                {label(a)}
              </option>
            ))}
          </select>
          <label htmlFor={id + "-port"}>{t.listenPort}</label>
          <input
            id={id + "-port"}
            className="listen-port"
            type="number"
            inputMode="numeric"
            min={1024}
            max={65535}
            value={port}
            disabled={!!moved}
            aria-invalid={portBad || undefined}
            onChange={(e) => setPort(e.target.value)}
          />
          <button type="button" disabled={!!moved || portBad || (address === info.current && Number(port) === info.port)} onClick={() => setAsking(true)}>
            {t.listenChange}
          </button>
        </div>
        <div role="status" className={moved ? "result" : "result warn"}>
          {moved ? (
            <>
              <span>{fmt(t.listenMoving, { n: moved.seconds })}</span> <a href={moved.url}>{moved.url}</a>
            </>
          ) : (
            message
          )}
        </div>
      </div>
      {asking && (
        <Confirm title={fmt(t.listenConfirmTitle, { address: hostPort({ current: address, port: Number(port) }) })} label={t.listenChange} onYes={() => void change()} onNo={() => setAsking(false)}>
          <p>{fmt(t.listenConfirmBody, { n: 90 })}</p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
