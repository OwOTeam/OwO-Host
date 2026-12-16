import { useEffect, useId, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import { change, json, useElevation } from "./Elevate";
import { fmt, t } from "./i18n";
import { notify } from "./toast";
import { CopyButton } from "./ui";

const valid = /^[A-Za-z0-9_-]{6,64}$/;
const errors = { entryInvalid: t.entryInvalid, entryTaken: t.entryTaken, saveFailed: t.setErrSave };

/** Ten random letters and digits, like the panel makes on its first start. */
function randomEntry() {
  const letters = "abcdefghijklmnopqrstuvwxyz0123456789";
  return Array.from(crypto.getRandomValues(new Uint8Array(10)), (b) => letters[b % letters.length]).join("");
}

/**
 * The login entry: the path a browser opens first. Changing it signs everybody out, this browser
 * included, which then goes straight to the new address.
 */
export function EntryCard() {
  const [path, setPath] = useState<string | null>(null);
  const [draft, setDraft] = useState("");
  const [asking, setAsking] = useState(false);
  const { send, dialog } = useElevation();
  const id = useId();
  useEffect(() => {
    fetch("/api/v1/settings/entry")
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (data?.schemaVersion !== 1) return;
        setPath(data.path);
        setDraft(data.path);
      }, () => setPath(null));
  }, []);
  if (path === null) return null;
  const next = draft.trim();
  const bad = next !== "" && !valid.test(next);
  const address = (p: string) => location.origin + "/" + p;

  async function save() {
    const result = await change(send, "/api/v1/settings/entry", json("PUT", { path: next }), errors, "");
    if (result.ok) location.assign("/" + next); // the old entry no longer opens anything
    else if (result.message.text) notify(result.message.text, true);
  }
  function submit(event: FormEvent) {
    event.preventDefault();
    if (next && !bad && next !== path) setAsking(true);
  }

  return (
    <section className="card" aria-labelledby={id + "title"}>
      <div className="listHead">
        <h2 id={id + "title"}>{t.entryTitle}</h2>
      </div>
      <div className="card-body">
        <form className="form-grid" onSubmit={submit}>
          <p className="form-intro">{path ? t.entryIntro : t.entryOff}</p>
          {path && (
            <div className="field wide entry-current">
              <span className="label-text">{t.entryCurrent}</span>
              <span className="entry-address">
                <code>{address(path)}</code>
                <CopyButton text={address(path)} label={t.entryCopy} />
              </span>
            </div>
          )}
          <div className="field wide">
            <label htmlFor={id + "path"}>{t.entryNew}</label>
            <input
              id={id + "path"}
              value={draft}
              maxLength={64}
              autoComplete="off"
              spellCheck={false}
              aria-invalid={bad || undefined}
              aria-describedby={id + "hint"}
              onChange={(e) => setDraft(e.target.value)}
            />
            <small id={id + "hint"} className={bad ? "warn" : undefined}>
              {t.entryHint}
            </small>
          </div>
          <div className="buttons wide">
            <button type="button" onClick={() => setDraft(randomEntry())}>
              {t.entryRandom}
            </button>
            <button type="submit" className="primary" disabled={!next || bad || next === path}>
              {t.entrySave}
            </button>
          </div>
        </form>
      </div>
      {asking && (
        <Confirm
          title={t.entryConfirmTitle}
          label={t.entrySave}
          onYes={() => {
            setAsking(false);
            void save();
          }}
          onNo={() => setAsking(false)}
        >
          <p>{t.entryConfirmBody}</p>
          <p>
            <code>{address(next)}</code>
          </p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
