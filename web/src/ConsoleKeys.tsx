import { useId, useState, type FormEvent } from "react";
import { Modal } from "./adminUi";
import { fmt, t } from "./i18n";
import { combos, strokes, type Stroke } from "./keymap";
import { useMenu } from "./useMenu";

/** Presses keys in the machine that the browser or the viewer's own system would take for itself. */
export function SendKeys({ disabled, onSend }: { disabled: boolean; onSend: (keys: Stroke[]) => void }) {
  const id = useId();
  const { button, menu, open, close, onKey } = useMenu();
  return (
    <>
      <button ref={button} type="button" disabled={disabled} popoverTarget={id} aria-haspopup="menu" aria-expanded={open}>
        {t.consoleSendKeys} <span aria-hidden="true">▾</span>
      </button>
      <div ref={menu} id={id} popover="auto" role="menu" aria-label={t.consoleSendKeys} className="vm-menu" onKeyDown={onKey}>
        {combos.map((combo) => (
          <button
            key={combo.name}
            type="button"
            role="menuitem"
            onClick={() => {
              close();
              onSend(combo.keys);
            }}
          >
            {combo.name}
          </button>
        ))}
      </div>
    </>
  );
}

// Enough for a long command or a key; a whole file belongs in a shared folder.
const limit = 2000;

/** Types a piece of text into the machine, which needs no VMware Tools. */
export function TypeText({ disabled, onSend }: { disabled: boolean; onSend: (keys: Stroke[]) => void }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" disabled={disabled} onClick={() => setOpen(true)}>
        {t.consoleType}
      </button>
      {open && (
        <TypeDialog
          onClose={(keys) => {
            setOpen(false);
            if (keys) onSend(keys);
          }}
        />
      )}
    </>
  );
}

/** The text may be a password: it stays in this dialog, and spell checking must not send it anywhere. */
function TypeDialog({ onClose }: { onClose: (keys?: Stroke[]) => void }) {
  const id = useId();
  const [text, setText] = useState("");
  const { keys, unknown } = strokes(text);
  function submit(event: FormEvent) {
    event.preventDefault();
    onClose(keys);
  }
  return (
    <Modal title={t.consoleType} onClose={() => onClose()}>
      <form className="console-type" onSubmit={submit}>
        <div className="field">
          <label htmlFor={id}>{t.consoleTypeLabel}</label>
          <textarea id={id} rows={5} autoFocus maxLength={limit} spellCheck={false} autoComplete="off" aria-describedby={id + "-note"} value={text} onChange={(e) => setText(e.target.value)} />
        </div>
        <p id={id + "-note"}>{t.consoleTypeNote}</p>
        {unknown.length > 0 && (
          <p role="alert" className="warn">
            {fmt(t.consoleTypeUnknown, { chars: unknown.slice(0, 10).join(" ") })}
          </p>
        )}
        <div className="buttons">
          <button type="button" onClick={() => onClose()}>
            {t.cancel}
          </button>
          <button className="primary" disabled={keys.length === 0 || unknown.length > 0}>
            {t.consoleTypeSend}
          </button>
        </div>
      </form>
    </Modal>
  );
}
