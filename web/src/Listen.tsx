import { useCallback, useEffect, useId, useState } from "react";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { notify } from "./toast";
import { Notice } from "./ui";
import { fmt, t } from "./i18n";

interface Address {
  ip: string;
  interface: string;
}
interface ListenInfo {
  current: string[];
  port: number;
  /** Addresses the panel should use but cannot open yet, such as one of a network that is down. */
  waiting: string[];
  options: Address[];
  max: number;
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
 * without "Keep" the panel goes back. onPending says whether there is one, so nothing covers it.
 */
export function ListenTrial({ onPending }: { onPending: (pending: boolean) => void }) {
  const [info, setInfo] = useState<ListenInfo | null>(null);
  const [left, setLeft] = useState(0);
  const [message, setMessage] = useState("");
  useEffect(() => {
    void read().then((data) => {
      setInfo(data);
      setLeft(data?.pending?.seconds ?? 0);
      onPending(!!data?.pending);
    });
  }, [onPending]);
  useEffect(() => {
    if (left <= 0) return;
    const timer = window.setTimeout(() => setLeft(left - 1), 1000);
    return () => clearTimeout(timer);
  }, [left]);
  if (!info?.pending) return null;

  async function answer(kind: "confirm" | "revert") {
    try {
      const response = await fetch("/api/v1/settings/listen/" + kind, { method: "POST" });
      if (!response.ok) return setMessage(response.status === 409 ? t.listenNotYet : t.apiError);
      notify(kind === "confirm" ? t.listenKept : t.listenTakenBack);
      setInfo(null);
      onPending(false);
    } catch {
      setMessage(t.apiError);
    }
  }
  return (
    <div className="trial" role="alert">
      <p>{left > 0 ? fmt(t.listenTrial, { address: hostPort(info.current[0], info.port), n: left }) : t.listenTrialOver}</p>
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
const hostPort = (address: string, port: number) => (address.includes(":") ? `[${address}]` : address) + ":" + port;

const errors: Record<string, string> = {
  port: t.listenPortInvalid,
  unavailable: t.listenUnavailable,
  unchanged: t.listenUnchanged,
  invalid: t.listenInvalid,
  saveFailed: t.listenSaveFailed,
};

/** Which of this host's addresses the panel answers on: one, or several at once. */
export function ListenCard() {
  const [info, setInfo] = useState<ListenInfo | null>(null);
  const [chosen, setChosen] = useState<string[]>([]);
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
      setChosen(data.current);
      setPort(String(data.port));
    }
  }, []);
  useEffect(() => void load(), [load]);
  if (!info) return null;

  const portNumber = Number(port);
  const portBad = !Number.isInteger(portNumber) || (portNumber !== info.port && (portNumber < 1024 || portNumber > 65535));
  // The current addresses may have been set on the command line and not be among the choices.
  const options = [...info.current.filter((ip) => !info.options.some((a) => a.ip === ip)).map((ip) => ({ ip, interface: t.listenOther })), ...info.options];
  const unchanged = chosen.length === info.current.length && chosen.every((ip) => info.current.includes(ip)) && portNumber === info.port && info.waiting.length === 0;
  // Keep the order of the list, so the first ticked address is the one links use.
  const toggle = (ip: string, on: boolean) => setChosen(options.map((a) => a.ip).filter((a) => (a === ip ? on : chosen.includes(a))));

  async function change() {
    setAsking(false);
    setMessage("");
    try {
      const response = await send(() => fetch("/api/v1/settings/listen", { method: "POST", body: JSON.stringify({ addresses: chosen, port: portNumber }) }));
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
        <p>{fmt(t.listenHint, { n: info.max })}</p>
        {info.waiting.length > 0 && <Notice>{fmt(t.listenWaiting, { addresses: info.waiting.join(t.listSeparator) })}</Notice>}
        <fieldset className="listen-addresses" disabled={!!moved}>
          <legend>{fmt(t.listenChosen, { n: chosen.length, max: info.max })}</legend>
          <div className="listen-list">
            {options.map((a) => (
              <label key={a.ip} className={chosen.includes(a.ip) ? "listen-option on" : "listen-option"}>
                <input
                  type="checkbox"
                  checked={chosen.includes(a.ip)}
                  disabled={!chosen.includes(a.ip) && chosen.length >= info.max}
                  onChange={(e) => toggle(a.ip, e.target.checked)}
                />
                <span className="listen-text">
                  <span className="listen-ip">{a.ip}</span>
                  <small>{a.interface || t.listenLoopback}</small>
                </span>
              </label>
            ))}
          </div>
        </fieldset>
        <div className="listen-form">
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
          <button type="button" disabled={!!moved || portBad || chosen.length === 0 || unchanged} onClick={() => setAsking(true)}>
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
        <Confirm
          title={fmt(t.listenConfirmTitle, { address: chosen.map((ip) => hostPort(ip, portNumber)).join(t.listSeparator) })}
          label={t.listenChange}
          onYes={() => void change()}
          onNo={() => setAsking(false)}
        >
          <p>{fmt(t.listenConfirmBody, { n: 90 })}</p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
