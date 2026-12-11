import { useCallback, useEffect, useRef, useState } from "react";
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

const CHANGED = "owovm-update-changed";

/** Update status from this panel; GitHub is asked by the server, never by the browser. */
export function useUpdate() {
  const [status, setStatus] = useState<UpdateStatus | null>(null);
  const refresh = useCallback(async (check = false) => {
    try {
      const response = await fetch("/api/v1/update" + (check ? "/check" : ""), {
        method: check ? "POST" : "GET",
        signal: AbortSignal.timeout(30000),
      });
      if (response.ok) setStatus(await response.json());
    } catch {
      /* The status stays as it was; the next poll tries again. */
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
  const [working, setWorking] = useState(false);
  const [message, setMessage] = useState<{ text: string; failed: boolean }>({ text: "", failed: false });
  const [staged, setStaged] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);

  async function check() {
    setChecking(true);
    await refresh(true);
    setChecking(false);
    window.dispatchEvent(new Event(CHANGED));
  }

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
        setMessage({ text: t.updInstalled, failed: false });
        waitForRestart(tag);
      } else if (result.result === "applying") {
        // A root-owned system service installs it and restarts the panel; no password is needed.
        setMessage({ text: t.updApplying, failed: false });
        waitForRestart(tag, true);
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

  // The panel goes away for a moment while it restarts. Sessions live in memory, so the new
  // program answers 401 until you sign in again: that also means it is back, so reload.
  function waitForRestart(tag: string, watchResult = false) {
    const began = Date.now();
    const timer = window.setInterval(async () => {
      try {
        const response = await fetch("/api/v1/update", { signal: AbortSignal.timeout(2000) });
        if (response.status === 401) {
          clearInterval(timer);
          return location.reload();
        }
        const status = response.ok ? await response.json() : null;
        if (status?.current === tag) {
          clearInterval(timer);
          return location.reload();
        }
        const done = status?.result;
        if (watchResult && done && done.tag === tag && !done.ok) {
          clearInterval(timer);
          const why = failures[done.error ?? ""] ?? done.error ?? t.updFailed;
          setMessage({ text: fmt(t.updApplyFailed, { reason: why }), failed: true });
        }
      } catch {
        /* Still restarting. */
      }
      if (watchResult && Date.now() - began > 120000) {
        clearInterval(timer);
        setMessage({ text: t.updApplyTimeout, failed: true });
      }
    }, 1500);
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
  return (
    <main id="update" tabIndex={-1}>
      <PageHeader title={t.update}>
        <button type="button" disabled={checking || !status?.enabled} onClick={() => void check()}>
          {checking ? t.updChecking : t.updCheckNow}
        </button>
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
        <div>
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
                  disabled={working || status.installing}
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
    </main>
  );
}
