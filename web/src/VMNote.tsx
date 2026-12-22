import { useState } from "react";
import { failure } from "./failure";
import { t } from "./i18n";
import { Outcome, type Report } from "./toast";

const LIMIT = 200;
const errors: Record<string, string> = {
  tooLong: t.noteTooLong,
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
  const [report, setReport] = useState<Report>({ text: "", failed: false });
  const text = draft ?? note;
  async function save() {
    setBusy(true);
    setReport({ text: "", failed: false });
    try {
      const response = await fetch(
        "/api/v1/vms/" + encodeURIComponent(id) + "/note",
        { method: "PUT", body: JSON.stringify({ text }) },
      );
      if (response.ok) {
        setDraft(null);
        setReport({ text: t.noteSaved, failed: false });
      } else {
        const result = await response.json();
        setReport({ text: failure(result.error, errors, t.noteFailed), failed: true });
      }
    } catch {
      setReport({ text: t.apiError, failed: true });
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
            <Outcome report={report} />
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
