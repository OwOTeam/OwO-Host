import { useEffect, useId, useRef, useState } from "react";
import { Modal } from "./adminUi";
import { fmt, locale, t } from "./i18n";
import { reportLook } from "./lookSync";
import { askSync, kindOf, type Saved, type SyncAnswer, type SyncLink, type SyncNode } from "./overviewLayout";
import { store, stored } from "./storage";
import { notify } from "./toast";
import { Connection } from "./ui";

const when = new Intl.DateTimeFormat(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false });
const time = (at: string | undefined) => (at ? when.format(new Date(at)) : t.ovSyncNever);

/** Cards of the layout this host cannot show, by what is missing for them. */
export interface Lost {
  why: string;
  ids: string[];
}

function LostList({ lost }: { lost: Lost[] }) {
  return (
    <div className="ov-lost">
      <strong>{t.ovLostTitle}</strong>
      <ul>
        {lost.map(({ why, ids }) => (
          <li key={why}>{fmt(t.ovLostLine, { why, cards: new Intl.ListFormat(locale, { type: "conjunction", style: "narrow" }).format(ids.map((id) => kindOf(id).name)) })}</li>
        ))}
      </ul>
      <small>{t.ovLostStay}</small>
    </div>
  );
}

const seenKey = "owo-overview-lost";
/** The list until it was read once; it comes back when it changes. */
export function useUnseen(lost: Lost[]) {
  const list = JSON.stringify(lost.map(({ ids }) => ids));
  const [seen, setSeen] = useState(() => stored(seenKey));
  const dismiss = () => {
    store(seenKey, list);
    setSeen(list);
  };
  return [seen === list ? [] : lost, dismiss] as const;
}
/** Says which synced cards this host cannot show. */
export function LostNotice({ lost, onSeen }: { lost: Lost[]; onSeen: () => void }) {
  return (
    <div className="notice">
      <LostList lost={lost} />
      {lost.some(({ why }) => why === t.ovLostVMware) && <a href="/vms">{t.needHowTo}</a>}
      <button type="button" onClick={onSeen}>
        {t.ovLostSeen}
      </button>
    </div>
  );
}

const problems: Record<string, string> = {
  noAccount: t.ovSyncNoAccount,
  outdated: t.ovSyncOutdated,
  unreached: t.ovSyncUnreached,
  tooFast: t.prErrTooFast,
  clockAhead: t.ovSyncClock,
  notFound: t.prErrGone,
  syncInvalid: t.opSyncInvalid,
};
const why = (error: string, name: string) => fmt(problems[error] ?? t.ovSaveFailed, { name });

interface Question {
  link: SyncLink;
  mineAt?: string;
  theirsAt?: string;
}

/** One paired panel: keeping the overview the same there, or copying it once. */
function Node({ node, onPage }: { node: SyncNode; onPage: (page: Saved) => void }) {
  const id = useId();
  const [picked, setPicked] = useState<SyncLink>({ look: true, devices: false });
  const [question, setQuestion] = useState<Question | null>(null);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const first = useRef<HTMLButtonElement>(null);
  const auto = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (question) first.current?.focus();
  }, [question]);
  const { name } = node;
  const link: SyncLink = node.auto ? { look: node.look, devices: node.devices } : picked;
  const path = "sync/" + encodeURIComponent(node.id);

  async function run(ask: () => Promise<SyncAnswer>, done: string) {
    setBusy(true);
    setProblem("");
    await reportLook(); // the other panel gets what is on the screen
    const answer = await ask();
    setBusy(false);
    if (answer.page) {
      onPage(answer.page);
      notify(fmt(done, { name }));
    } else if (answer.error !== "differs") setProblem(why(answer.error ?? "", name));
    return answer;
  }
  async function connect(next: SyncLink, use = "") {
    setQuestion(null);
    const answer = await run(() => askSync("PUT", path, { ...next, use }), node.auto ? t.ovSyncChanged : t.ovSyncOn);
    if (answer.error === "differs") setQuestion({ link: next, mineAt: answer.mineAt, theirsAt: answer.theirsAt });
    else if (use) auto.current?.focus();
  }
  const pick = (next: SyncLink) => (node.auto ? void connect(next) : setPicked(next));
  return (
    <li className="ov-node">
      <div className="ov-node-head">
        <h4 id={id}>{name}</h4>
        <Connection tone={node.online ? "ok" : "idle"}>{node.online ? t.ovSyncOnline : t.ovSyncOffline}</Connection>
      </div>
      <label className="ov-switch">
        <input
          ref={auto}
          type="checkbox"
          checked={node.auto}
          disabled={busy}
          aria-describedby={id + "auto"}
          onChange={() => (node.auto ? void run(() => askSync("DELETE", path), t.ovSyncOff) : void connect(link))}
        />
        <span>
          {t.ovSyncAuto}
          <small id={id + "auto"}>
            {!node.auto
              ? t.ovSyncAutoWhat
              : node.problem
                ? why(node.problem, name)
                : node.at
                  ? fmt(t.ovSyncAt, { time: time(node.at) })
                  : t.ovSyncSoon}
          </small>
        </span>
      </label>
      <fieldset disabled={busy}>
        <legend>{t.ovSyncAlso}</legend>
        <label className="ov-switch">
          <input type="checkbox" checked={link.look} onChange={(e) => pick({ ...link, look: e.target.checked })} aria-describedby={id + "look"} />
          <span>
            {t.ovSyncLook}
            <small id={id + "look"}>{t.ovSyncLookWhat}</small>
          </span>
        </label>
        <label className="ov-switch">
          <input type="checkbox" checked={link.devices} onChange={(e) => pick({ ...link, devices: e.target.checked })} aria-describedby={id + "devices"} />
          <span>
            {t.ovDevicesTitle}
            <small id={id + "devices"}>{t.ovSyncDevicesWhat}</small>
          </span>
        </label>
      </fieldset>
      {question ? (
        <div className="ov-question" role="group" aria-labelledby={id + "question"}>
          <p id={id + "question"}>{fmt(t.ovSyncDiffers, { name })}</p>
          <div className="buttons">
            <button type="button" ref={first} onClick={() => void connect(question.link, "mine")}>
              {fmt(t.ovSyncMine, { time: time(question.mineAt) })}
            </button>
            <button type="button" onClick={() => void connect(question.link, "theirs")}>
              {fmt(t.ovSyncTheirs, { name, time: time(question.theirsAt) })}
            </button>
            <button
              type="button"
              onClick={() => {
                setQuestion(null);
                auto.current?.focus();
              }}
            >
              {t.cancel}
            </button>
          </div>
        </div>
      ) : (
        !node.auto && (
          <div className="ov-once">
            <span id={id + "once"}>{t.ovSyncOnce}</span>
            <div className="buttons" role="group" aria-labelledby={id + "once"}>
              <button type="button" disabled={busy} onClick={() => void run(() => askSync("POST", path, link), t.ovSyncCopiedFrom)}>
                {fmt(t.ovSyncFrom, { name })}
              </button>
              <button type="button" disabled={busy} onClick={() => void run(() => askSync("POST", path, { ...link, to: true }), t.ovSyncCopiedTo)}>
                {fmt(t.ovSyncTo, { name })}
              </button>
            </div>
          </div>
        )
      )}
      <p role="alert" className="warn">
        {problem}
      </p>
    </li>
  );
}

interface Props {
  page: Saved;
  /** The page is being arranged and not saved. */
  unsaved: boolean;
  lost: Lost[];
  onPage: (page: Saved) => void;
  onClose: () => void;
}
/** The words for undoing, by what was replaced. */
const undoing = (previous: NonNullable<Saved["previous"]>) =>
  !previous.devices
    ? { was: t.ovSyncPrevious, undo: t.ovSyncUndo, done: t.ovSyncUndone }
    : previous.layout
      ? { was: t.ovSyncPreviousBoth, undo: t.ovSyncUndoBoth, done: t.ovSyncUndoneBoth }
      : { was: t.ovSyncPreviousDevices, undo: t.ovSyncUndoDevices, done: t.ovSyncUndoneDevices };

export function SyncDialog({ page, unsaved, lost, onPage, onClose }: Props) {
  const words = page.previous && undoing(page.previous);
  async function undo() {
    const { page: next } = await askSync("POST", "undo");
    if (next) onPage(next);
    notify((next && words?.done) || t.ovSaveFailed, !next);
  }
  return (
    <Modal title={t.ovSyncTitle} onClose={onClose}>
      <p>{t.ovSyncIntro}</p>
      {unsaved && <p className="notice">{t.ovSyncUnsaved}</p>}
      {lost.length > 0 && (
        <div className="notice">
          <LostList lost={lost} />
        </div>
      )}
      <ul className="ov-nodes">
        {page.nodes?.map((node) => (
          <Node key={node.id} node={node} onPage={onPage} />
        ))}
      </ul>
      {page.previous && words && (
        <div className="ov-once">
          <span>{fmt(words.was, { name: page.previous.from, time: time(page.previous.at) })}</span>
          <button type="button" onClick={() => void undo()}>
            {words.undo}
          </button>
        </div>
      )}
    </Modal>
  );
}
