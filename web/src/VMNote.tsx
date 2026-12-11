import { useState } from "react";
import { t } from "./i18n";

const LIMIT = 200;
const errors: Record<string, string> = {
  tooLong: t.noteTooLong,
  loginRequired: t.sessionExpired,
};

/** The note is kept by the panel, so it works for any VM without touching its files. */
export function VMNote({
  id,
  note,
  editable,
}: {
  id: string;
  note: string;
  editable: boolean;
}) {
  const [draft, setDraft] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const text = draft ?? note;
  async function save() {
    setBusy(true);
    setMessage("");
    try {
      const response = await fetch(
        "/api/v1/vms/" + encodeURIComponent(id) + "/note",
        { method: "PUT", body: JSON.stringify({ text }) },
      );
      if (response.ok) {
        setDraft(null);
        setMessage(t.noteSaved);
      } else {
        const result = await response.json();
        setMessage(errors[result.error] ?? t.noteFailed);
      }
    } catch {
      setMessage(t.apiError);
    } finally {
      setBusy(false);
    }
  }
  return (
    <section className="vm-note" aria-labelledby={"note-" + id}>
      <h2 id={"note-" + id}>{t.note}</h2>
      {editable ? (
        <>
          <label htmlFor={"note-text-" + id}>{t.noteHint}</label>
          <textarea
            id={"note-text-" + id}
            rows={3}
            maxLength={LIMIT}
            value={text}
            onChange={(e) => setDraft(e.target.value)}
          />
          <div className="note-actions">
            <button
              type="button"
              className="primary"
              disabled={busy || draft === null}
              onClick={() => void save()}
            >
              {t.noteSave}
            </button>
            <small>
              {text.length} / {LIMIT}
            </small>
            <span role="status">{message}</span>
          </div>
        </>
      ) : (
        <>
          <p>{note || t.noteEmpty}</p>
          <small>{t.noteReadOnly}</small>
        </>
      )}
    </section>
  );
}
