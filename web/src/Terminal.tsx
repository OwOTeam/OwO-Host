import { useEffect, useId, useRef, useState, type FormEvent, type KeyboardEvent, type ReactNode } from "react";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal as XTerm, type ITheme } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { useElevation } from "./Elevate";
import { failure } from "./failure";
import { fmt, t, withNote } from "./i18n";
import { Notice, PageHeader, TerminalOff } from "./ui";
import "./terminal.css";

interface Shell {
  id: string;
  name: string;
}
interface Saved {
  id: string;
  name: string;
  kind: "local" | "ssh";
  host?: string;
  user?: string;
  auth?: "key" | "password";
  keyId?: string;
}
interface Tab {
  key: number;
  id: string;
  label: string;
  target: string;
  ended?: string;
}

const MAX_TABS = 4;
const openErrors: Record<string, string> = {
  programMissing: t.termErrProgram,
  unsupported: t.termErrUnsupported,
  startFailed: t.termErrStart,
  authFailed: t.termErrAuth,
  unreachable: t.termErrUnreachable,
  keyMissing: t.termErrKeyMissing,
  hostKeyChanged: t.termErrChanged,
  notFound: t.termErrNotFound,
};
const endings: Record<string, string> = {
  exited: t.termEndExited,
  idle: t.termEndIdle,
  signedOut: t.termEndSignedOut,
  closed: t.termEndClosed,
  inputFull: t.termEndInputFull,
};

/** The theme's terminal colours, resolved through a probe because light-dark() only resolves on a property. */
function themeFromPage(): ITheme {
  const probe = document.createElement("span");
  probe.style.display = "none";
  document.body.append(probe);
  const read = (name: string) => {
    probe.style.color = `var(${name})`;
    return getComputedStyle(probe).color;
  };
  const names = ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"] as const;
  const theme: ITheme = {
    background: read("--term-bg"),
    foreground: read("--term-fg"),
    cursor: read("--primary"),
    cursorAccent: read("--term-bg"),
    selectionBackground: read("--term-selection"),
  };
  names.forEach((name, i) => {
    (theme as Record<string, string>)[name] = read(`--ansi-${i}`);
    (theme as Record<string, string>)["bright" + name[0].toUpperCase() + name.slice(1)] = read(`--ansi-${i + 8}`);
  });
  probe.remove();
  return theme;
}

/** Calls back whenever the page's theme changes: the menu choice or the system setting. */
function onThemeChange(callback: () => void) {
  const observer = new MutationObserver(callback);
  observer.observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
  const media = matchMedia("(prefers-color-scheme: dark)");
  media.addEventListener("change", callback);
  return () => {
    observer.disconnect();
    media.removeEventListener("change", callback);
  };
}

/** One terminal: the screen, its WebSocket, and the keys a phone keyboard lacks. */
function TerminalView({
  tab,
  active,
  screenReader,
  onEnded,
  onLeave,
}: {
  tab: Tab;
  active: boolean;
  screenReader: boolean;
  onEnded: (reason: string) => void;
  onLeave: () => void;
}) {
  const box = useRef<HTMLDivElement>(null);
  const term = useRef<XTerm | null>(null);
  const fit = useRef<FitAddon | null>(null);
  const socket = useRef<WebSocket | null>(null);
  const [ctrl, setCtrl] = useState(false);
  const ctrlRef = useRef(false);
  ctrlRef.current = ctrl;
  const ended = useRef(onEnded);
  ended.current = onEnded;
  const leave = useRef(onLeave);
  leave.current = onLeave;

  useEffect(() => {
    const encoder = new TextEncoder();
    const xterm = new XTerm({
      cursorBlink: true,
      fontFamily: getComputedStyle(document.documentElement).getPropertyValue("--mono"),
      fontSize: 14,
      scrollback: 5000,
      theme: themeFromPage(),
    });
    const fitter = new FitAddon();
    xterm.loadAddon(fitter);
    xterm.open(box.current!);
    term.current = xterm;
    fit.current = fitter;

    const ws = new WebSocket(location.origin.replace(/^http/, "ws") + `/api/v1/terminal/sessions/${tab.id}/io`);
    ws.binaryType = "arraybuffer";
    socket.current = ws;
    const resize = () => {
      try {
        fitter.fit();
      } catch {
        return; // hidden: no size to fit
      }
      if (ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify({ type: "resize", cols: xterm.cols, rows: xterm.rows }));
    };
    ws.onopen = resize;
    ws.onmessage = (event) => xterm.write(new Uint8Array(event.data as ArrayBuffer));
    // The server says why it closed: the program exited, it sat idle, or the login ended.
    ws.onclose = (event) => ended.current(event.code === 1000 && event.reason ? event.reason : "lost");
    const send = (data: string) => {
      if (ws.readyState !== WebSocket.OPEN) return;
      if (ctrlRef.current && data.length === 1) {
        // The on-screen Ctrl applies to the next key: Ctrl+C is character 3, and so on.
        const code = data.toUpperCase().charCodeAt(0);
        if (code >= 64 && code <= 95) data = String.fromCharCode(code - 64);
        setCtrl(false);
      }
      ws.send(encoder.encode(data));
    };
    xterm.onData(send);
    xterm.onBinary((data) => ws.readyState === WebSocket.OPEN && ws.send(Uint8Array.from(data, (c) => c.charCodeAt(0))));
    xterm.attachCustomKeyEventHandler((event) => {
      if (event.type !== "keydown" || !event.ctrlKey || !event.shiftKey) return true;
      const key = event.key.toLowerCase();
      if (key === "c" && xterm.hasSelection()) {
        void navigator.clipboard.writeText(xterm.getSelection());
        return false;
      }
      if (key === "v") return false; // the browser pastes, and xterm receives the paste event
      if (key === "e") {
        leave.current();
        return false;
      }
      return true;
    });
    const observer = new ResizeObserver(() => requestAnimationFrame(resize));
    observer.observe(box.current!);
    const stopTheme = onThemeChange(() => (xterm.options.theme = themeFromPage()));
    return () => {
      observer.disconnect();
      stopTheme();
      ws.onclose = null;
      ws.close();
      xterm.dispose();
    };
  }, [tab.id]);

  useEffect(() => {
    if (term.current) term.current.options.screenReaderMode = screenReader;
  }, [screenReader]);
  useEffect(() => {
    if (!active) return;
    requestAnimationFrame(() => {
      try {
        fit.current?.fit();
      } catch {
        /* not laid out yet */
      }
      term.current?.focus();
    });
  }, [active]);

  const key = (data: string) => {
    socket.current?.readyState === WebSocket.OPEN && socket.current.send(new TextEncoder().encode(data));
    term.current?.focus();
  };
  return (
    <>
      <div className="term-screen" ref={box} />
      <div className="term-keys" role="group" aria-label={t.termExtraKeys}>
        <button type="button" onClick={() => key("\x1b")}>Esc</button>
        <button type="button" onClick={() => key("\t")}>Tab</button>
        <button type="button" aria-pressed={ctrl} onClick={() => setCtrl(!ctrl)}>
          {t.termCtrl}
        </button>
        <button type="button" aria-label="↑" onClick={() => key("\x1b[A")}>↑</button>
        <button type="button" aria-label="↓" onClick={() => key("\x1b[B")}>↓</button>
        <button type="button" aria-label="←" onClick={() => key("\x1b[D")}>←</button>
        <button type="button" aria-label="→" onClick={() => key("\x1b[C")}>→</button>
      </div>
    </>
  );
}

/** Asks for something with a small form; resolves with the value, or null when cancelled. */
function Ask({
  title,
  body,
  children,
  confirm,
  onDone,
}: {
  title: string;
  body: string;
  children?: ReactNode;
  confirm: string;
  onDone: (ok: boolean) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  return (
    <dialog ref={ref} className="confirm" aria-labelledby={id} onCancel={() => onDone(false)}>
      <form
        onSubmit={(e: FormEvent) => {
          e.preventDefault();
          onDone(true);
        }}
      >
        <h3 id={id}>{title}</h3>
        <p>{body}</p>
        {children}
        <div className="buttons">
          <button type="button" onClick={() => onDone(false)}>
            {t.cancel}
          </button>
          <button className="primary">{confirm}</button>
        </div>
      </form>
    </dialog>
  );
}

export function Terminal() {
  const [shells, setShells] = useState<Shell[] | null>(null);
  const [saved, setSaved] = useState<Saved[]>([]);
  const [failed, setFailed] = useState<"" | "off" | "error">("");
  const [target, setTarget] = useState("");
  const [tabs, setTabs] = useState<Tab[]>([]);
  const [active, setActive] = useState(0);
  const [opening, setOpening] = useState(false);
  const [message, setMessage] = useState("");
  const [screenReader, setScreenReader] = useState(false);
  const [question, setQuestion] = useState<null | {
    kind: "password" | "passphrase" | "trust";
    title: string;
    body?: string;
    fingerprint?: string;
    keyType?: string;
    resolve: (value: string | null) => void;
  }>(null);
  const [answer, setAnswer] = useState("");
  const counter = useRef(0);
  const tabButtons = useRef<Record<number, HTMLButtonElement | null>>({});
  const stage = useRef<HTMLDivElement>(null);
  const { send, dialog } = useElevation();
  const selectId = useId();

  useEffect(() => {
    fetch("/api/v1/terminal/targets", { signal: AbortSignal.timeout(5000) })
      .then((r) => (r.ok ? r.json() : Promise.reject(r.status)))
      .then(
        (data) => {
          setShells(data.shells);
          setSaved(data.connections);
          setTarget(data.shells[0]?.id ?? data.connections[0]?.id ?? "");
        },
        (status) => setFailed(status === 404 ? "off" : "error"),
      );
  }, []);

  const ask = (q: Omit<NonNullable<typeof question>, "resolve">) =>
    new Promise<string | null>((resolve) => {
      setAnswer("");
      setQuestion({ ...q, resolve });
    });

  function labelOf(id: string) {
    const shell = shells?.find((s) => s.id === id);
    if (shell) return shell.name;
    const c = saved.find((s) => s.id === id);
    return c ? c.name : id;
  }

  /** replacing: the caller has just closed a tab, which tabs still counts here. */
  async function open(chosen = target, replacing = false) {
    if (!chosen || opening || (tabs.length >= MAX_TABS && !replacing)) return;
    setOpening(true);
    setMessage(t.termOpening);
    const box = stage.current?.getBoundingClientRect();
    const size = { cols: Math.max(40, Math.floor((box?.width ?? 800) / 8.5)), rows: Math.max(10, Math.floor((box?.height ?? 480) / 17)) };
    const extra: { password?: string; passphrase?: string; trust?: string } = {};
    const conn = saved.find((s) => s.id === chosen);
    try {
      if (conn?.kind === "ssh" && conn.auth === "password") {
        const password = await ask({ kind: "password", title: fmt(t.termPasswordTitle, { target: `${conn.user}@${conn.host}` }) });
        if (password === null) return setMessage("");
        extra.password = password;
      }
      for (;;) {
        const response = await send(() =>
          fetch("/api/v1/terminal/sessions", { method: "POST", body: JSON.stringify({ target: chosen, ...size, ...extra }) }),
        );
        const body = await response.json().catch(() => ({}));
        if (response.ok) {
          const key = ++counter.current;
          setTabs((all) => [...all, { key, id: body.id, label: body.label ?? labelOf(chosen), target: chosen }]);
          setActive(key);
          setMessage("");
          return;
        }
        if (body.error === "elevationRequired") return setMessage("");
        if (body.error === "passphraseRequired" || body.error === "badPassphrase") {
          const passphrase = await ask({
            kind: "passphrase",
            title: fmt(t.termPassphraseTitle, { file: conn?.keyId?.replace(/^host:/, "") ?? "" }),
            body: body.error === "badPassphrase" ? t.termPassphraseWrong : undefined,
          });
          if (passphrase === null) return setMessage("");
          extra.passphrase = passphrase;
          continue;
        }
        if (body.error === "unknownHost") {
          const ok = await ask({ kind: "trust", title: fmt(t.termTrustTitle, { host: conn?.host ?? "" }), fingerprint: body.fingerprint, keyType: body.keyType });
          if (ok === null) return setMessage("");
          extra.trust = body.fingerprint;
          continue;
        }
        if (body.error === "tooMany") return setMessage(fmt(t.termErrTooMany, { n: body.max ?? MAX_TABS }));
        return setMessage(failure(body.error, openErrors));
      }
    } catch {
      setMessage(t.apiError);
    } finally {
      setOpening(false);
    }
  }

  function close(tab: Tab) {
    void fetch(`/api/v1/terminal/sessions/${tab.id}`, { method: "DELETE" });
    setTabs((all) => {
      const rest = all.filter((x) => x.key !== tab.key);
      if (active === tab.key) setActive(rest.at(-1)?.key ?? 0);
      return rest;
    });
  }

  function onTabKey(event: KeyboardEvent, index: number) {
    if (event.key === "Delete") {
      event.preventDefault();
      return close(tabs[index]);
    }
    const step = event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step || tabs.length < 2) return;
    event.preventDefault();
    const next = tabs[(index + step + tabs.length) % tabs.length];
    setActive(next.key);
    tabButtons.current[next.key]?.focus();
  }

  const current = tabs.find((x) => x.key === active);
  return (
    <main id="terminal" tabIndex={-1} className="term-page">
      <PageHeader title={t.terminal}>
        <small>{t.termKeys}</small>
      </PageHeader>
      {failed === "error" && <Notice role="status">{t.apiError}</Notice>}
      {failed === "off" && <TerminalOff />}
      {shells && (
        <div className="card term-bar">
          <label htmlFor={selectId}>{t.termTarget}</label>
          <select id={selectId} value={target} onChange={(e) => setTarget(e.target.value)}>
            <optgroup label={t.termGroupLocal}>
              {shells.map((s) => (
                <option key={s.id} value={s.id}>
                  {s.name}
                </option>
              ))}
            </optgroup>
            {saved.length > 0 && (
              <optgroup label={t.termGroupSaved}>
                {saved.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.kind === "ssh" ? withNote(s.name, `${s.user}@${s.host}`) : s.name}
                  </option>
                ))}
              </optgroup>
            )}
          </select>
          <button type="button" className="primary" disabled={!target || opening || tabs.length >= MAX_TABS} onClick={() => void open()}>
            {opening && <span className="spinner" aria-hidden="true" />}
            {t.termNew}
          </button>
          <label className="check">
            <input type="checkbox" checked={screenReader} onChange={(e) => setScreenReader(e.target.checked)} />
            {t.termScreenReader}
          </label>
          <p role="status" className="result">
            {message}
          </p>
        </div>
      )}
      <section className="card term-stage" ref={stage} aria-label={t.termTabs}>
        {tabs.length === 0 ? (
          <p className="empty">{t.termEmpty}</p>
        ) : (
          <>
            <div className="term-tabs" role="tablist" aria-label={t.termTabs}>
              {tabs.map((tab, index) => (
                <button
                  key={tab.key}
                  type="button"
                  role="tab"
                  className="term-tab"
                  id={`term-tab-${tab.key}`}
                  aria-selected={tab.key === active}
                  aria-controls={`term-panel-${tab.key}`}
                  tabIndex={tab.key === active ? 0 : -1}
                  ref={(el) => {
                    tabButtons.current[tab.key] = el;
                  }}
                  onClick={() => setActive(tab.key)}
                  onKeyDown={(e) => onTabKey(e, index)}
                >
                  <span className={"dot" + (tab.ended ? "" : " live")} aria-hidden="true" />
                  {tab.label}
                </button>
              ))}
            </div>
            {tabs.map((tab) => (
              <div
                key={tab.key}
                role="tabpanel"
                id={`term-panel-${tab.key}`}
                aria-labelledby={`term-tab-${tab.key}`}
                className="term-panel"
                hidden={tab.key !== active}
              >
                <TerminalView
                  tab={tab}
                  active={tab.key === active}
                  screenReader={screenReader}
                  onEnded={(reason) => setTabs((all) => all.map((x) => (x.key === tab.key ? { ...x, ended: reason } : x)))}
                  onLeave={() => tabButtons.current[tab.key]?.focus()}
                />
              </div>
            ))}
            {current && (
              <p className="term-status" role="status">
                {current.ended ? fmt(t.termEnded, { reason: endings[current.ended] ?? t.termEndLost }) : fmt(t.termConnected, { label: current.label })}
                {current.ended && (
                  <button
                    type="button"
                    onClick={() => {
                      close(current);
                      void open(current.target, true);
                    }}
                  >
                    {t.termReconnect}
                  </button>
                )}
                <button type="button" onClick={() => close(current)}>
                  {fmt(t.termClose, { label: current.label })}
                </button>
              </p>
            )}
          </>
        )}
      </section>
      {dialog}
      {question && (
        <Ask
          title={question.title}
          body={question.body ?? { password: t.termPasswordBody, passphrase: t.termPassphraseBody, trust: t.termTrustBody }[question.kind]}
          confirm={question.kind === "trust" ? t.termTrustConfirm : t.termConnect}
          onDone={(ok) => {
            question.resolve(ok ? (question.kind === "trust" ? "yes" : answer) : null);
            setQuestion(null);
          }}
        >
          {question.kind !== "trust" ? (
            <label>
              {question.kind === "password" ? t.termPassword : t.termPassphrase}
              <input type="password" autoComplete="off" required autoFocus value={answer} onChange={(e) => setAnswer(e.target.value)} />
            </label>
          ) : (
            <p>
              <code className="term-fingerprint">
                {question.keyType} {question.fingerprint}
              </code>
            </p>
          )}
        </Ask>
      )}
    </main>
  );
}
