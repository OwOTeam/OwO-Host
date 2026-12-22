import { useCallback, useEffect, useId, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { failure } from "./failure";
import { fmt, t } from "./i18n";
import { Outcome, type Report } from "./toast";

interface Account {
  available: boolean;
  user?: string;
  local?: boolean;
  hasAccount?: boolean;
  status?: string;
}

/** vmrest's own rules: 8 to 12 characters with upper case, lower case, a digit and a symbol. */
const rules = (p: string) => p.length >= 8 && p.length <= 12 && /[A-Z]/.test(p) && /[a-z]/.test(p) && /[0-9]/.test(p) && /[!#$%&'()*+,\-./:;<=>?@[\]^_`{|}~]/.test(p) && /^[\x21-\x7e]+$/.test(p);

const errors: Record<string, string> = {
  username: t.vmrestBadUser,
  complexity: t.vmrestRules,
  createFailed: t.vmrestCreateFailed,
  saveFailed: t.vmrestSaveFailed,
  invalid: t.vmrestInvalid,
};

/** Why vmrest did not answer after saving. */
const problems: Record<string, string> = {
  unauthorized: t.vmrestUnauthorized,
  offline: t.vmrestOffline,
};

/** The account the panel signs in to vmrest with: create one, or enter the one that exists. */
export function VMRestAccountCard() {
  const [info, setInfo] = useState<Account | null>(null);
  const [action, setAction] = useState<"create" | "use">("create");
  const [user, setUser] = useState("");
  const [password, setPassword] = useState("");
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const { send, dialog } = useElevation();
  const id = useId();
  const load = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/settings/vmrest", { signal: AbortSignal.timeout(8000) });
      if (!response.ok) return;
      const data: Account = await response.json();
      setInfo(data);
      setUser((old) => old || data.user || "");
      if (data.hasAccount) setAction("use");
    } catch {
      /* The card stays hidden; the rest of the page works. */
    }
  }, []);
  useEffect(() => void load(), [load]);
  if (!info?.available || !info.local) return null;

  const weak = action === "create" && password !== "" && !rules(password);
  const ready = user.trim() !== "" && password !== "" && !weak;

  async function save(overwrite: boolean) {
    setAsking(false);
    setBusy(true);
    setMessage({ text: t.vmrestSaving, failed: false, busy: true });
    try {
      const response = await send(() =>
        fetch("/api/v1/settings/vmrest", { method: "POST", body: JSON.stringify({ action, username: user.trim(), password, overwrite }) }),
      );
      const body = await response.json().catch(() => ({}));
      if (response.ok) {
        setPassword("");
        if (!body.status) setMessage({ text: t.vmrestConnected, failed: false });
        else if (body.created && !body.restarted) setMessage({ text: t.vmrestRestartNeeded, failed: true });
        else setMessage({ text: problems[body.status] ?? t.vmrestNotYet, failed: true });
        await load();
      } else if (body.error === "exists") {
        setAsking(true);
        setMessage({ text: "", failed: false });
      } else if (body.error !== "elevationRequired") {
        setMessage({ text: failure(body.error, errors), failed: true });
      } else setMessage({ text: "", failed: false });
    } catch {
      setMessage({ text: t.apiError, failed: true });
    } finally {
      setBusy(false);
    }
  }
  function submit(event: FormEvent) {
    event.preventDefault();
    if (!ready || busy) return;
    if (action === "create" && info?.hasAccount) return setAsking(true);
    void save(false);
  }

  return (
    <section className="card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.vmrestTitle}</h2>
        <small className={info.status ? "warn" : undefined}>{info.status ? (problems[info.status] ?? t.vmrestNotYet) : t.vmrestConnected}</small>
      </div>
      <form className="form-grid card-body" onSubmit={submit}>
        <p className="form-intro">{t.vmrestHint}</p>
        <fieldset className="choices wide">
          <legend>{t.vmrestHow}</legend>
          <label className="choice">
            <input type="radio" name={id + "-how"} checked={action === "create"} onChange={() => setAction("create")} />
            <span>{t.vmrestCreate}</span>
          </label>
          <label className="choice">
            <input type="radio" name={id + "-how"} checked={action === "use"} onChange={() => setAction("use")} />
            <span>{t.vmrestUse}</span>
          </label>
        </fieldset>
        <div className="field">
          <label htmlFor={id + "-user"}>{t.vmrestUser}</label>
          <input id={id + "-user"} value={user} maxLength={32} spellCheck={false} autoCapitalize="off" autoComplete="off" onChange={(e) => setUser(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor={id + "-password"}>{t.vmrestPassword}</label>
          <input
            id={id + "-password"}
            type="password"
            autoComplete="new-password"
            value={password}
            aria-invalid={weak || undefined}
            aria-describedby={id + "-rules"}
            onChange={(e) => setPassword(e.target.value)}
          />
          <small id={id + "-rules"} className={weak ? "warn" : undefined}>
            {action === "create" ? t.vmrestRules : t.vmrestUseHint}
          </small>
        </div>
        <div className="buttons wide">
          <button className="primary" disabled={!ready || busy}>
            {busy && <span className="spinner" aria-hidden="true" />}
            {action === "create" ? t.vmrestCreateButton : t.vmrestUseButton}
          </button>
        </div>
        <Outcome report={message} className="result wide" />
      </form>
      {asking && (
        <Confirm title={t.vmrestReplaceTitle} label={t.vmrestCreateButton} onYes={() => void save(true)} onNo={() => setAsking(false)}>
          <p>{fmt(t.vmrestReplaceBody, { user: user.trim() })}</p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
