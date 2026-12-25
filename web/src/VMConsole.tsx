import { useEffect, useRef, useState } from "react";
import type RFB from "@novnc/novnc";
import { SendKeys, TypeText } from "./ConsoleKeys";
import { ConsoleMouse } from "./ConsoleMouse";
import { fmt, t } from "./i18n";
import { useInventory } from "./Inventory";
import { shift, type Stroke } from "./keymap";
import { setPageTitle } from "./panelTitle";
import { GuestSize, useGuestSize } from "./consoleSize";
import { Dot, Notice } from "./ui";
import "./console.css";

/** checking and connecting lead to connected; the rest say why there is no picture. */
type Phase = "checking" | "connecting" | "connected" | "off" | "stopped" | "failed" | "lost";

/** Whether the console can be opened now, and whether the machine lacks the mouse for it. */
async function readiness(id: string): Promise<{ state: "ready" | "off" | "stopped" | "failed"; noMouse: boolean }> {
  const failed = { state: "failed", noMouse: false } as const;
  try {
    const response = await fetch(`/api/v1/vms/${encodeURIComponent(id)}/console`);
    if (!response.ok) return failed;
    const status: { schemaVersion: number; enabled: boolean; running: boolean; pointer: boolean } = await response.json();
    if (status.schemaVersion !== 1) return failed;
    const state = !status.enabled ? "off" : !status.running ? "stopped" : "ready";
    return { state, noMouse: status.enabled && !status.pointer };
  } catch {
    return failed;
  }
}

const labels: Record<Phase, string> = {
  checking: t.consoleChecking,
  connecting: t.consoleConnecting,
  connected: t.consoleConnected,
  off: t.consoleClosed,
  stopped: t.consoleClosed,
  failed: t.consoleClosed,
  lost: t.consoleClosed,
};
const notices: Partial<Record<Phase, string>> = {
  off: t.consoleOff,
  stopped: t.consoleStopped,
  failed: t.consoleFailed,
  lost: t.consoleLost,
};

/** Chrome and Edge can hand a full-screen page the keys the system would take, Alt+Tab among them. */
const keyboard = (navigator as Navigator & { keyboard?: { lock?: () => Promise<void>; unlock?: () => void } }).keyboard;

/** Holds the keys down in order and lets go in the reverse order. */
function press(rfb: RFB, keys: Stroke[]) {
  for (const k of keys) rfb.sendKey(k.keysym, k.code, true);
  for (const k of [...keys].reverse()) rfb.sendKey(k.keysym, k.code, false);
}

export function VMConsole({ id }: { id: string }) {
  const { snapshot } = useInventory();
  const vm = snapshot?.vms.find((v) => v.id === id);
  const name = vm?.name;
  const stage = useRef<HTMLDivElement>(null);
  const screen = useRef<HTMLDivElement>(null);
  const client = useRef<RFB | null>(null);
  const [phase, setPhase] = useState<Phase>("checking");
  const [attempt, setAttempt] = useState(0);
  const [fit, setFit] = useState(true);
  const [full, setFull] = useState(false);
  const [noMouse, setNoMouse] = useState(false);

  useEffect(() => {
    setPageTitle(name ? fmt(t.consoleTitle, { name }) : t.console);
  }, [name]);

  useEffect(() => {
    let active = true;
    let rfb: RFB | null = null;
    void (async () => {
      setPhase("checking");
      const { state, noMouse } = await readiness(id);
      if (!active) return;
      setNoMouse(noMouse);
      if (state !== "ready") {
        setPhase(state);
        return;
      }
      setPhase("connecting");
      // noVNC is only needed here, so it loads with this page.
      const { default: Client } = await import("./consoleClient");
      if (!active || !screen.current) return;
      const url = new URL(`/api/v1/vms/${encodeURIComponent(id)}/console/ws`, location.href);
      url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
      rfb = new Client(screen.current, url.href);
      rfb.background = "transparent";
      rfb.scaleViewport = fit;
      rfb.showDotCursor = true;
      let connected = false;
      rfb.addEventListener("connect", () => {
        connected = true;
        if (active) setPhase("connected");
      });
      rfb.addEventListener("disconnect", async () => {
        if (!active) return;
        // The relay cannot say why it ended, so ask the panel what changed.
        const now = await readiness(id);
        if (!active) return;
        setNoMouse(now.noMouse);
        setPhase(now.state !== "ready" ? now.state : connected ? "lost" : "failed");
      });
      client.current = rfb;
    })();
    return () => {
      active = false;
      rfb?.disconnect();
      client.current = null;
    };
    // fit is applied by the effect below; changing it must not reconnect.
  }, [id, attempt]);

  useEffect(() => {
    if (client.current) client.current.scaleViewport = fit;
  }, [fit, phase]);

  useEffect(() => {
    const change = () => {
      const shown = document.fullscreenElement === stage.current;
      setFull(shown);
      if (!shown) keyboard?.unlock?.();
    };
    document.addEventListener("fullscreenchange", change);
    return () => document.removeEventListener("fullscreenchange", change);
  }, []);

  async function enterFullscreen() {
    await stage.current?.requestFullscreen();
    // A long press on Esc still leaves. Refused or missing, the picture is full screen all the same.
    await keyboard?.lock?.().catch(() => undefined);
    client.current?.focus();
  }

  function send(keys: Stroke[]) {
    const rfb = client.current;
    if (!rfb) return;
    press(rfb, keys);
    rfb.focus();
  }

  /** One key after another with a pause, so the machine does not drop any. */
  async function type(keys: Stroke[]) {
    const rfb = client.current;
    for (const k of keys) {
      if (!rfb || client.current !== rfb) return;
      press(rfb, k.shift ? [shift, k] : [k]);
      await new Promise((done) => setTimeout(done, 10));
    }
    rfb?.focus();
  }

  const live = phase === "connected";
  const size = useGuestSize(id, live, stage);
  const busy = phase === "checking" || phase === "connecting";
  const notice = notices[phase];
  return (
    <main id="vm-console" tabIndex={-1} className="console-page">
      <a className="back" href={`/vms/${encodeURIComponent(id)}`}>
        ‹ {t.backToDetail}
      </a>
      <div className="console-bar">
        <h1>{name ?? t.console}</h1>
        <span className={"pill " + (live ? "on" : busy ? "hold" : "")} role="status">
          <Dot />
          {labels[phase]}
        </span>
        <GuestSize choice={size.choice} disabled={!live} onChoose={size.choose} />
        <div className="buttons">
          <button type="button" disabled={!live} onClick={() => client.current?.sendCtrlAltDel()}>
            {t.consoleCtrlAltDel}
          </button>
          <SendKeys disabled={!live} onSend={send} />
          <TypeText disabled={!live} onSend={(keys) => void type(keys)} />
          <button type="button" aria-pressed={fit} onClick={() => setFit(!fit)}>
            {t.consoleFit}
          </button>
          <button type="button" aria-pressed={full} disabled={!live && !full} onClick={() => (full ? document.exitFullscreen() : void enterFullscreen())}>
            {t.consoleFullscreen}
          </button>
          <button type="button" disabled={busy} onClick={() => setAttempt((n) => n + 1)}>
            {t.consoleReconnect}
          </button>
        </div>
      </div>
      {notice ? (
        <Notice>{notice}</Notice>
      ) : (
        <p className="console-hint">
          {t.consoleKeys}
          {keyboard?.lock && t.consoleKeysFull}
        </p>
      )}
      {vm && noMouse && (live || phase === "stopped") && <ConsoleMouse vm={vm} onAdded={() => setNoMouse(false)} />}
      {live && size.message && <Notice role="status">{size.message}</Notice>}
      <div className="console-stage" ref={stage}>
        <div className="console-screen" ref={screen} role="application" aria-label={t.consoleScreen} />
      </div>
    </main>
  );
}
