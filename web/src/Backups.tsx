import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { useAdmin } from "./adminApi";
import { AdminState } from "./adminUi";
import { bytes } from "./format";
import { fmt, t, locale } from "./i18n";
import { notify } from "./toast";
import { Clip, Notice, PageHeader } from "./ui";
import "./backups.css";

interface Backup {
  id: string;
  kind: "deploy" | "update" | "migrate" | "upload";
  path: string;
  bytes: number;
  modified: string;
  kept: boolean;
}
const kinds: Record<Backup["kind"], string> = { deploy: t.bkDeploy, update: t.bkUpdate, migrate: t.bkMigrate, upload: t.bkUpload };
const errors: Record<string, string> = {
  wrongPassword: t.wrongPassword,
  locked: t.locked,
  kept: t.bkErrKept,
  notFound: t.bkErrGone,
  deleteFailed: t.bkErrFailed,
  agentOff: t.admOffBody,
};

/** Asks for the password for this one delete; the five-minute grace of other changes does not
 * apply, so it asks every time. */
function DeleteDialog({ backup, onDone }: { backup: Backup; onDone: (deleted: boolean) => void }) {
  const ref = useRef<HTMLDialogElement>(null);
  const id = useId();
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => {
    const dialog = ref.current;
    dialog?.showModal();
    return () => dialog?.close();
  }, []);
  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch("/api/v1/backups/delete", { method: "POST", body: JSON.stringify({ id: backup.id, password }) });
      const body = await response.json().catch(() => ({}));
      if (response.ok) return onDone(true);
      setMessage(errors[body.error] ?? t.apiError);
      setPassword("");
    } catch {
      setMessage(t.apiError);
    } finally {
      setBusy(false);
    }
  }
  return (
    <dialog ref={ref} className="confirm" aria-labelledby={id} onCancel={() => onDone(false)}>
      <form onSubmit={submit}>
        <h3 id={id}>{t.bkConfirmTitle}</h3>
        <p>
          {kinds[backup.kind]} · <code>{backup.path}</code> · {bytes(backup.bytes)}
        </p>
        <p>{t.bkConfirmBody}</p>
        <label>
          {t.password}
          <input type="password" autoComplete="current-password" required autoFocus value={password} onChange={(e) => setPassword(e.target.value)} />
        </label>
        <p role="alert" className="warn">
          {message}
        </p>
        <div className="buttons">
          <button type="button" onClick={() => onDone(false)}>
            {t.cancel}
          </button>
          <button className="primary danger" disabled={busy || !password}>
            {t.bkDelete}
          </button>
        </div>
      </form>
    </dialog>
  );
}

/** The panel's own backups: deploys, updates, migrations and uploads, each deletable with the
 * password. The current rollback and the running version's upload are kept. */
export function Backups() {
  const load = useAdmin<{ backups: Backup[] }>("/backups");
  const [deleting, setDeleting] = useState<Backup | null>(null);
  return (
    <main id="backups" tabIndex={-1}>
      <PageHeader title={t.backups} />
      <Notice>{t.bkIntro}</Notice>
      <AdminState load={load}>
        {(data) => {
          const free = data.backups.filter((b) => !b.kept).reduce((n, b) => n + b.bytes, 0);
          return (
            <section className="card row-cards bk-list" aria-labelledby="bk-title">
              <div className="listHead">
                <h2 id="bk-title">{fmt(t.bkTotal, { n: data.backups.length, size: bytes(data.backups.reduce((n, b) => n + b.bytes, 0)), free: bytes(free) })}</h2>
              </div>
              {data.backups.length === 0 ? (
                <p className="card-body">{t.bkNone}</p>
              ) : (
                <table className="ops bk-table">
                  <thead>
                    <tr>
                      <th>{t.bkKind}</th>
                      <th>{t.bkPath}</th>
                      <th>{t.bkSize}</th>
                      <th>{t.bkTime}</th>
                      <th>
                        <span className="sr-only">{t.bkAction}</span>
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.backups.map((b) => (
                      <tr key={b.id}>
                        <td>{kinds[b.kind] ?? b.kind}</td>
                        <td>
                          <Clip text={b.path} />
                        </td>
                        <td>{bytes(b.bytes)}</td>
                        <td>
                          <Clip text={new Date(b.modified).toLocaleString(locale)} />
                        </td>
                        <td>
                          {b.kept ? (
                            <span className="badge" title={t.bkKeptWhy}>
                              {t.bkKept}
                            </span>
                          ) : (
                            <button onClick={() => setDeleting(b)}>{t.bkDelete}</button>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>
          );
        }}
      </AdminState>
      {deleting && (
        <DeleteDialog
          backup={deleting}
          onDone={async (deleted) => {
            const b = deleting;
            setDeleting(null);
            if (deleted) notify(fmt(t.bkDeleted, { path: b.path, size: bytes(b.bytes) }));
            await load.reload();
          }}
        />
      )}
    </main>
  );
}
