import { useEffect, useId, useState, type FormEvent } from "react";
import { HelperMissing } from "./adminUi";
import { change, json, useElevation } from "./Elevate";
import { t } from "./i18n";
import { notify } from "./toast";
import "./buzzer.css";

interface Note {
  hz: number;
  ms: number;
}
interface Settings {
  enabled: boolean;
  level: "critical" | "warning";
  pattern: string;
  notes?: Note[];
}
interface Answer {
  present: boolean;
  error: string;
  settings: Settings;
  presets: Record<string, Note[]>;
}

const names: Record<string, string> = { triple: t.bzTriple, long: t.bzLong, rising: t.bzRising, sos: t.bzSos, custom: t.bzCustom };
const errors = { invalid: t.bzErrInvalid, noSpeaker: t.bzErrNoSpeaker, agentOff: t.admOffBody, saveFailed: t.bzErrSave };

/** "880:200 0:100" ⇄ notes; null when the text is not a pattern. */
function parse(text: string): Note[] | null {
  const parts = text.trim().split(/[\s,，]+/).filter(Boolean);
  const notes = parts.map((p) => p.match(/^(\d+):(\d+)$/)).map((m) => (m ? { hz: +m[1], ms: +m[2] } : null));
  return notes.length > 0 && notes.length <= 32 && notes.every((n) => n !== null) ? (notes as Note[]) : null;
}
const format = (notes: Note[] = []) => notes.map((n) => `${n.hz}:${n.ms}`).join(" ");

/** Experimental: beep the PC speaker when an alert starts. */
export function BuzzerCard() {
  const id = useId();
  const [answer, setAnswer] = useState<Answer | null>(null);
  const [draft, setDraft] = useState<Settings | null>(null);
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const { send, dialog } = useElevation();
  useEffect(() => {
    fetch("/api/v1/buzzer")
      .then((r) => (r.ok ? r.json() : null))
      .then((data: (Answer & { schemaVersion: number }) | null) => {
        if (data?.schemaVersion !== 1) return;
        setAnswer(data);
        setDraft(data.settings);
        setText(format(data.settings.notes ?? data.presets.triple));
      }, () => setAnswer(null));
  }, []);
  if (!answer || !draft) return null;
  const custom = draft.pattern === "custom";
  const notes = custom ? parse(text) : answer.presets[draft.pattern];

  async function test() {
    if (!notes) return;
    setBusy(true);
    const result = await change(send, "/api/v1/buzzer/test", json("POST", { notes }), errors, t.bzPlayed);
    setBusy(false);
    if (result.message.text) notify(result.message.text, result.message.failed);
  }
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!draft || !notes) return;
    setBusy(true);
    const result = await change(send, "/api/v1/buzzer", json("PUT", { ...draft, notes: custom ? notes : undefined }), errors, t.bzSaved);
    setBusy(false);
    if (result.message.text) notify(result.message.text, result.message.failed);
  }

  return (
    <section className="card bz-card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.bzTitle}</h2>
        <span className="badge">{t.experimental}</span>
      </div>
      {answer.error ? (
        <HelperMissing code={answer.error} />
      ) : (
        <form className="card-body form-grid" onSubmit={save}>
          <p className="form-intro">{answer.present ? t.bzIntro : t.bzMissing}</p>
          <label className="check wide">
            <input type="checkbox" checked={draft.enabled} onChange={(e) => setDraft({ ...draft, enabled: e.target.checked })} />
            {t.bzEnable}
          </label>
          <div className="field">
            <label htmlFor={id + "level"}>{t.rgbAlertLevel}</label>
            <select id={id + "level"} value={draft.level} onChange={(e) => setDraft({ ...draft, level: e.target.value as Settings["level"] })}>
              <option value="critical">{t.rgbAlertCritical}</option>
              <option value="warning">{t.rgbAlertWarning}</option>
            </select>
          </div>
          <div className="field">
            <label htmlFor={id + "pattern"}>{t.bzPattern}</label>
            <select id={id + "pattern"} value={draft.pattern} onChange={(e) => setDraft({ ...draft, pattern: e.target.value })}>
              {[...Object.keys(answer.presets).sort(), "custom"].map((p) => (
                <option key={p} value={p}>
                  {names[p] ?? p}
                </option>
              ))}
            </select>
          </div>
          {custom && (
            <div className="field wide">
              <label htmlFor={id + "notes"}>{t.bzNotes}</label>
              <input
                id={id + "notes"}
                value={text}
                spellCheck={false}
                aria-invalid={!notes || undefined}
                aria-describedby={id + "hint"}
                onChange={(e) => setText(e.target.value)}
              />
              <small id={id + "hint"} className={notes ? undefined : "warn"}>
                {t.bzNotesHint}
              </small>
            </div>
          )}
          <div className="buttons wide">
            <button type="button" disabled={busy || !notes || !answer.present} onClick={test}>
              {t.bzTest}
            </button>
            <button type="submit" disabled={busy || !notes}>
              {t.bzSave}
            </button>
          </div>
        </form>
      )}
      {dialog}
    </section>
  );
}
