import { useCallback, useEffect, useId, useRef, useState } from "react";
import { clock } from "./format";
import { fmt, t } from "./i18n";
import { Markdown } from "./Markdown";
import { Connection, Notice, PageHeader } from "./ui";

export interface UpdateStatus {
  current: string;
  enabled: boolean;
  checkedAt: string | null;
  error?: string;
  latest: { tag: string; name: string; notes: string; url: string; publishedAt: string } | null;
  available: boolean;
  blocked?: string;
  staged?: string;
  applyCommand?: string;
  installing: boolean;
  autoApply?: boolean;
  result?: { tag: string; ok: boolean; error?: string; at: string };
}

/** What "立即检查" did: "checked", "throttled" (retryIn seconds) or an error code. */
interface CheckedStatus extends UpdateStatus {
  check?: { result: string; retryIn?: number };
}

const CHANGED = "owovm-update-changed";
/** Read once by the sign-in page after an update, so it can say why you are signing in again. */
export const UPDATED_KEY = "owovm-updated";
/** Keeps the busy state on screen long enough to be seen. */
const MIN_BUSY = 600;

/** Update status from this panel; GitHub is asked by the server, never by the browser. */
export function useUpdate() {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const refresh = useCallback(async (check = false): Promise<CheckedStatus | null> => {
    try {
      const response = await fetch("/api/v1/update" + (check ? "/check" : ""), {
        method: check ? "POST" : "GET",
        signal: AbortSignal.timeout(30000),
      });
      if (!response.ok) return null;
      const data: CheckedStatus = await response.json();
      setStatus(data);
      return data;
    } catch {
      /* The status stays as it was; the next poll tries again. */
      return null;
    }
  }, []);
  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), 60000);
    // The update page and the header each keep their own copy; this keeps them in step.
    const changed = () => void refresh();
    window.addEventListener(CHANGED, changed);
    return () => {
      clearInterval(timer);
      window.removeEventListener(CHANGED, changed);
    };
  }, [refresh]);
  return { status, refresh };
}

const checkErrors: Record<string, string> = {
  offline: t.updErrOffline,
  rateLimited: t.updErrRateLimited,
  noRelease: t.updErrNoRelease,
  badResponse: t.updErrBadResponse,
};
const blocked: Record<string, string> = {
  dev: t.updDev,
  noKey: t.updBlockedNoKey,
  platform: t.updBlockedPlatform,
  noAsset: t.updBlockedNoAsset,
  noSignature: t.updBlockedNoSignature,
  noPassword: t.updNeedPassword,
  disabled: t.updBlockedDisabled,
};
const failures: Record<string, string> = {
  badSignature: t.updFailBadSignature,
  badChecksums: t.updFailBadChecksums,
  hashMismatch: t.updFailHashMismatch,
  downloadFailed: t.updFailDownload,
  untrustedUrl: t.updFailUntrustedUrl,
  badArchive: t.updFailBadArchive,
  verifyFailed: t.updFailVerify,
  stale: t.updFailStale,
  notNewer: t.updFailNotNewer,
  busy: t.updFailBusy,
  blocked: t.updFailBlocked,
  loginRequired: t.sessionExpired,
};
const day = new Intl.DateTimeFormat("zh-CN", { dateStyle: "medium" });

export function Update() {
  const { status, refresh } = useUpdate();
  const [checking, setChecking] = useState(false);
  const [checkNote, setCheckNote] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });
  const [retryUntil, setRetryUntil] = useState(0);
  const [now, setNow] = useState(Date.now);
  const [fresh, setFresh] = useState(false);
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });
  const [staged, setStaged] = useState(false);
  const [restart, setRestart] = useState<{ tag: string; restartIn?: number } | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);

  // Counts down the seconds until another check is allowed.
  const wait = Math.max(0, Math.ceil((retryUntil - now) / 1000));
  useEffect(() => {
    if (!wait) return;
    const timer = window.setTimeout(() => setNow(Date.now()), 1000);
    return () => clearTimeout(timer);
  }, [wait, now]);

  async function check() {
    // Compare with the clock, not with the countdown: timers in a background tab run late.
    if (checking || Date.now() < retryUntil) return;
    setChecking(true);
    setCheckNote({ text: "", failed: false });
    const began = Date.now();
    const data = await refresh(true);
    await new Promise((done) => setTimeout(done, Math.max(0, MIN_BUSY - (Date.now() - began))));
    setChecking(false);
    window.dispatchEvent(new Event(CHANGED));
    const outcome = data?.check;
    if (!data || !outcome) {
      setCheckNote({ text: fmt(t.updCheckFailed, { reason: t.apiError }), failed: true });
    } else if (outcome.result === "throttled") {
      const seconds = outcome.retryIn ?? 15;
      setRetryUntil(Date.now() + seconds * 1000);
      setNow(Date.now());
      setCheckNote({ text: fmt(t.updCheckThrottled, { n: seconds }), failed: false });
    } else if (outcome.result !== "checked") {
      const reason = checkErrors[outcome.result] ?? t.updErrBadResponse;
      setCheckNote({ text: fmt(t.updCheckFailed, { reason }), failed: true });
    } else {
      setCheckNote({ text: fmt(t.updCheckDone, { time: clock(new Date().toISOString()) }), failed: false });
      setFresh(true);
    }
  }
  useEffect(() => {
    if (!fresh) return;
    const timer = window.setTimeout(() => setFresh(false), 1600);
    return () => clearTimeout(timer);
  }, [fresh]);

  async function install(tag: string) {
    setWorking(true);
    setMessage({ text: t.updInstalling, failed: false });
    try {
      const response = await fetch("/api/v1/update/install", {
        method: "POST",
        body: JSON.stringify({ version: tag }),
      });
      const result = await response.json();
      if (!response.ok) {
        setMessage({ text: failures[result.error] ?? t.updFailed, failed: true });
      } else if (result.result === "installed") {
        setMessage({ text: "", failed: false });
        setRestart({ tag, restartIn: result.restartIn ?? 10 });
      } else if (result.result === "applying") {
        // A root-owned system service installs it and restarts the panel; no password is needed.
        setMessage({ text: "", failed: false });
        setRestart({ tag });
      } else {
        setStaged(true);
        setMessage({ text: "", failed: false });
        await refresh();
      }
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setWorking(false);
    }
  }

  useEffect(() => {
    if (status?.staged) setStaged(true);
  }, [status?.staged]);

  const latest = status?.latest;
  const line = !status
    ? t.collecting
    : !status.enabled
      ? t.updDisabled
      : status.available && latest
        ? fmt(t.updNewVersion, { tag: latest.tag })
        : status.error
          ? (checkErrors[status.error] ?? t.updErrBadResponse)
          : status.checkedAt
            ? t.updUpToDate
            : t.updNever;
  const tone = !status || !status.checkedAt ? "idle" : status.available || status.error ? "warn" : "ok";
  const unavailable = checking || wait > 0;
  return (
    <main id="update" tabIndex={-1}>
      <PageHeader title={t.update}>
        <div className="update-check">
          {/* aria-disabled keeps focus on the button while it works, unlike disabled. */}
          <button
            type="button"
            disabled={!status?.enabled}
            aria-disabled={unavailable || undefined}
            aria-busy={checking || undefined}
            title={wait ? fmt(t.updCheckThrottled, { n: wait }) : undefined}
            onClick={() => void check()}
          >
            {checking && <span className="spinner" aria-hidden="true" />}
            {checking ? t.updChecking : wait ? fmt(t.updCheckWait, { n: wait }) : t.updCheckNow}
          </button>
          <p role="status" className={checkNote.failed ? "result warn" : "result"}>
            {checkNote.text}
          </p>
        </div>
      </PageHeader>
      <Connection tone={tone}>{line}</Connection>
      <dl className="facts versions">
        <div>
          <dt>{t.updCurrent}</dt>
          <dd className="text">{status?.current ?? "—"}</dd>
        </div>
        <div>
          <dt>{t.updLatest}</dt>
          <dd className="text">{latest?.tag ?? "—"}</dd>
        </div>
        <div className={fresh ? "fresh" : undefined}>
          <dt>{t.updChecked}</dt>
          <dd className="text">
            {status?.checkedAt ? clock(status.checkedAt) : t.never}
          </dd>
        </div>
      </dl>
      {status?.available && latest && (
        <section className="card release" aria-labelledby="release-title">
          <div className="listHead">
            <h2 id="release-title">{latest.name || latest.tag}</h2>
            <small>
              {t.updPublished} {day.format(new Date(latest.publishedAt))}
            </small>
          </div>
          <div className="release-body">
            <h3>{t.updNotes}</h3>
            {/* Written by whoever publishes: rendered as Markdown into elements, never as HTML. */}
            {latest.notes ? <Markdown text={latest.notes} /> : <p>—</p>}
            <a href={latest.url} target="_blank" rel="noopener noreferrer">
              {t.updOpenRelease}
            </a>
            {status.blocked ? (
              <Notice>{blocked[status.blocked] ?? t.updFailBlocked}</Notice>
            ) : (
              <div className="buttons">
                <button
                  type="button"
                  className="primary"
                  disabled={working || status.installing || !!restart}
                  onClick={() => dialog.current?.showModal()}
                >
                  {t.updInstall}
                </button>
              </div>
            )}
          </div>
        </section>
      )}
      {staged && status?.applyCommand && (
        <section className="card release" aria-labelledby="staged-title">
          <div className="release-body">
            <h2 id="staged-title">{status.staged}</h2>
            <p>{t.updStaged}</p>
            <code className="command">{status.applyCommand}</code>
            <p>{t.updStagedRestart}</p>
            <small>{t.updAutoHint}</small>
          </div>
        </section>
      )}
      <div role="status" className={message.failed ? "result warn" : "result"}>
        {message.text}
      </div>
      <dialog
        ref={dialog}
        className="confirm"
        aria-labelledby="update-confirm"
        onClose={(event) => {
          const yes = event.currentTarget.returnValue === "yes";
          event.currentTarget.returnValue = "";
          if (yes && latest) void install(latest.tag);
        }}
      >
        <form method="dialog">
          <h3 id="update-confirm">{fmt(t.updConfirmTitle, { tag: latest?.tag ?? "" })}</h3>
          <p>{t.updConfirmBody}</p>
          <div className="buttons">
            <button value="">{t.cancel}</button>
            <button className="primary" value="yes">
              {t.updInstall}
            </button>
          </div>
        </form>
      </dialog>
      {restart && (
        <RestartDialog
          tag={restart.tag}
          restartIn={restart.restartIn}
          onFailed={(text) => {
            setRestart(null);
            setMessage({ text, failed: true });
          }}
        />
      )}
    </main>
  );
}

type Phase = "countdown" | "restarting" | "back";

/**
 * Tells the administrator what happens before the panel goes away. Sessions live in memory, so
 * the new program answers 401: that means it is back, and you must sign in again. Escape does not
 * close it, because the restart happens either way. restartIn is missing when a system service
 * installs the update, which restarts the panel when it is done.
 */
function RestartDialog({
  tag,
  restartIn,
  onFailed,
}: {
  tag: string;
  restartIn?: number;
  onFailed: (text: string) => void;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [left, setLeft] = useState(restartIn ?? 0);
  const [phase, setPhase] = useState<Phase>(restartIn ? "countdown" : "restarting");
  const failed = useRef(onFailed);
  failed.current = onFailed;

  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);

  useEffect(() => {
    if (phase !== "countdown") return;
    if (left <= 0) return setPhase("restarting");
    const timer = window.setTimeout(() => setLeft(left - 1), 1000);
    return () => clearTimeout(timer);
  }, [phase, left]);

  // Watch for the new program; with a system service, also for its verdict.
  useEffect(() => {
    if (phase === "back") return;
    const began = Date.now();
    const timer = window.setInterval(async () => {
      try {
        const response = await fetch("/api/v1/update", { signal: AbortSignal.timeout(2000) });
        const status: UpdateStatus | null = response.ok ? await response.json() : null;
        if (response.status === 401 || status?.current === tag) return setPhase("back");
        const done = status?.result;
        if (!restartIn && done && done.tag === tag && !done.ok) {
          const why = failures[done.error ?? ""] ?? done.error ?? t.updFailed;
          return failed.current(fmt(t.updApplyFailed, { reason: why }));
        }
      } catch {
        /* Still restarting. */
      }
      if (!restartIn && Date.now() - began > 120000) failed.current(t.updApplyTimeout);
    }, 1500);
    return () => clearInterval(timer);
  }, [phase, tag, restartIn]);

  function signIn() {
    try {
      sessionStorage.setItem(UPDATED_KEY, tag);
    } catch {
      /* The sign-in page then just asks for the password. */
    }
    location.assign("/");
  }
  useEffect(() => {
    if (phase !== "back") return;
    ref.current?.querySelector<HTMLButtonElement>("button")?.focus();
    const timer = window.setTimeout(signIn, 3000);
    return () => clearTimeout(timer);
  }, [phase]);

  async function restartNow() {
    setPhase("restarting");
    try {
      await fetch("/api/v1/update/restart", { method: "POST" });
    } catch {
      /* It is going away; the watcher above notices when it is back. */
    }
  }

  const title = restartIn ? t.updRestartTitle : t.updApplyingTitle;
  const body =
    phase === "back"
      ? fmt(t.updRestartDone, { tag })
      : phase === "countdown"
        ? fmt(t.updRestartBody, { n: left })
        : restartIn
          ? t.updRestarting
          : t.updApplyingBody;
  return (
    <dialog
      ref={ref}
      className="confirm restart-dialog"
      role="alertdialog"
      aria-labelledby={id}
      aria-describedby={id + "-body"}
      onCancel={(event) => event.preventDefault()}
    >
      <h3 id={id}>{title}</h3>
      <p id={id + "-body"} role="status">
        {phase === "restarting" && <span className="spinner" aria-hidden="true" />}
        {body}
      </p>
      <div className="buttons">
        {phase === "countdown" && (
          <button type="button" className="primary" onClick={() => void restartNow()}>
            {t.updRestartNow}
          </button>
        )}
        {phase === "back" && (
          <button type="button" className="primary" onClick={signIn}>
            {t.updGoLogin}
          </button>
        )}
      </div>
    </dialog>
  );
}
