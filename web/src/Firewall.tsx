import { useEffect, useState, type FormEvent } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Message, type Send } from "./Elevate";
import { fmt, t } from "./i18n";
import { notify } from "./toast";
import { Dot, Notice, PageHeader } from "./ui";
import "./admin.css";
import "./firewall.css";

interface Rule {
  id: string;
  action: "allow" | "deny";
  protocol: "tcp" | "udp" | "any";
  ports: string;
  source: string;
  comment: string;
  enabled: boolean;
}
interface Policy {
  defaultInbound: "accept" | "drop";
  rules: Rule[];
}
interface Protected {
  label: string;
  protocol: string;
  port?: number;
  /** Open on this network interface only. */
  interface?: string;
}
interface View {
  /** names this content of the policy; missing from an older helper */
  revision?: string;
  backend: "nftables" | "windows";
  /** off and missing are absent from an older helper. */
  status: { available: boolean; others: string[]; systemDefault: string; off?: string[]; missing?: boolean };
  policy: Policy;
  protected: Protected[];
  trial: { policy: Policy; seconds: number } | null;
  trialSeconds: number;
}
type Reload = () => Promise<void>;

const none: Message = { text: "", failed: false };
const blank: Rule = { id: "", action: "allow", protocol: "tcp", ports: "", source: "", comment: "", enabled: true };
const presets: { label: string; rule: Partial<Rule> }[] = [
  { label: "SSH", rule: { protocol: "tcp", ports: "22", comment: "SSH" } },
  { label: "HTTP/HTTPS", rule: { protocol: "tcp", ports: "80,443", comment: t.webPorts } },
  { label: t.fwPresetRdp, rule: { protocol: "tcp", ports: "3389", comment: t.fwPresetRdp } },
  { label: "WireGuard", rule: { protocol: "udp", ports: "51820", comment: "WireGuard" } },
];
/** The entries the panel reserves arrive with fixed English names. */
const protectedNames: Record<string, string> = {
  "OwO! Host panel": t.fwPanelEntry,
  "OwO! Host node discovery": t.fwDiscoveryEntry,
  "Remote Desktop": t.fwPresetRdp,
  "Internal DNS": t.fwDnsEntry,
};

/** Rules made on this page get a temporary id; the helper gives them a real one. */
let draftId = 0;
const newId = () => `new${++draftId}`;
const same = (a: Policy, b: Policy) => JSON.stringify(a) === JSON.stringify(b);

export function Firewall() {
  const load = useAdmin<View>("/firewall");
  const { send, dialog } = useElevation();
  return (
    <main id="firewall" tabIndex={-1}>
      <PageHeader title={t.firewall}>
        <small>{t.fwHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) => (
          <>
            <Status view={view} />
            {view.trial && <Trial view={view} send={send} reload={load.reload} />}
            {view.status.available && <Editor key={JSON.stringify(view.policy)} view={view} send={send} reload={load.reload} />}
          </>
        )}
      </AdminState>
      {dialog}
    </main>
  );
}

function Status({ view }: { view: View }) {
  return (
    <section className="card" aria-labelledby="fw-status">
      <div className="listHead">
        <h2 id="fw-status">{view.backend === "windows" ? t.fwWindows : t.fwNftables}</h2>
        <span className={"pill " + (view.policy.defaultInbound === "drop" ? "on" : "")}>
          <Dot />
          {view.policy.defaultInbound === "drop" ? t.fwDefaultDrop : t.fwDefaultAccept}
        </span>
      </div>
      <div className="card-body adm-stack">
        <p>{view.backend === "windows" ? t.fwWindowsBody : t.fwNftablesBody}</p>
        {!view.status.available && <Notice>{view.backend === "windows" ? t.fwWindowsUnavailable : t.fwNftMissing}</Notice>}
        {!!view.status.off?.length && <Notice>{fmt(t.fwProfilesOff, { names: view.status.off.join(t.listSeparator) })}</Notice>}
        {view.status.missing && <Notice>{t.fwMissing}</Notice>}
        {view.status.others.length > 0 && <Notice>{fmt(t.fwOthers, { names: view.status.others.join(t.listSeparator) })}</Notice>}
      </div>
    </section>
  );
}

/** A change on probation: keep it or take it back before the time runs out. */
function Trial({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [left, setLeft] = useState(view.trial?.seconds ?? 0);
  const [message, setMessage] = useState(none);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    const timer = window.setInterval(() => setLeft((s) => Math.max(0, s - 1)), 1000);
    return () => clearInterval(timer);
  }, []);
  // The helper takes the change back up to a second after this count ends, or later if the firewall
  // refuses at first, so ask until the trial is gone.
  useEffect(() => {
    if (left > 0) return;
    void reload();
    const timer = window.setInterval(() => void reload(), 1000);
    return () => clearInterval(timer);
  }, [left, reload]);
  async function finish(action: "confirm" | "revert") {
    setBusy(true);
    const result = await adminChange(send, "/firewall/" + action, "POST", {}, action === "confirm" ? t.fwKept : t.fwReverted);
    setBusy(false);
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="fw-trial" aria-labelledby="fw-trial" role="region">
      <h2 id="fw-trial">{t.fwTrialTitle}</h2>
      <p role="status">{left > 0 ? fmt(t.fwTrialBody, { n: left }) : t.fwTrialOver}</p>
      <div className="buttons">
        <button className="primary" disabled={busy || left === 0} onClick={() => void finish("confirm")}>
          {t.fwKeep}
        </button>
        <button type="button" disabled={busy} onClick={() => void finish("revert")}>
          {t.fwRevert}
        </button>
      </div>
      <ResultLine message={message} />
    </section>
  );
}

function Editor({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [draft, setDraft] = useState<Policy>(view.policy);
  const [form, setForm] = useState<Rule>(blank);
  const [message, setMessage] = useState(none);
  const [risky, setRisky] = useState("");
  const [busy, setBusy] = useState(false);
  const changed = !same(draft, view.policy);
  const locked = !!view.trial;
  const set = <K extends keyof Rule>(key: K, value: Rule[K]) => setForm((f) => ({ ...f, [key]: value }));
  const editing = form.id !== "";

  function saveRule(event: FormEvent) {
    event.preventDefault();
    const rule = { ...form, ports: form.ports.trim(), source: form.source.trim(), comment: form.comment.trim(), id: form.id || newId() };
    setDraft((d) => ({ ...d, rules: editing ? d.rules.map((r) => (r.id === rule.id ? rule : r)) : [...d.rules, rule] }));
    setForm(blank);
  }
  function update(id: string, change: Partial<Rule>) {
    setDraft((d) => ({ ...d, rules: d.rules.map((r) => (r.id === id ? { ...r, ...change } : r)) }));
  }
  async function apply(acceptRisk = false) {
    setBusy(true);
    // Rules made on this page are sent without an id; the helper gives them one.
    const rules = draft.rules.map((r) => (r.id.startsWith("new") ? { ...r, id: "" } : r));
    const result = await adminChange(send, "/firewall", "PUT", { defaultInbound: draft.defaultInbound, rules, acceptRisk, revision: view.revision });
    setBusy(false);
    if (result.body.error === "risky") return setRisky(result.body.detail ?? "");
    setMessage(result.ok ? none : result.message);
    if (result.ok) await reload();
    else if (result.body.error === "changed") {
      notify(result.message.text, true); // the reload replaces this editor with the rules as they are now
      await reload();
    }
  }

  return (
    <section className="card" aria-labelledby="fw-rules">
      <div className="listHead">
        <h2 id="fw-rules">{t.fwRules}</h2>
      </div>
      <div className="card-body adm-stack">
        {locked && <Notice>{t.fwLocked}</Notice>}
        <fieldset className="fw-default" disabled={locked}>
          <legend>{t.fwDefault}</legend>
          <label className="check">
            <input type="radio" name="fw-default" checked={draft.defaultInbound === "accept"} onChange={() => setDraft({ ...draft, defaultInbound: "accept" })} />
            {t.fwDefaultAcceptOption}
          </label>
          <label className="check">
            <input type="radio" name="fw-default" checked={draft.defaultInbound === "drop"} onChange={() => setDraft({ ...draft, defaultInbound: "drop" })} />
            {t.fwDefaultDropOption}
          </label>
        </fieldset>
        <p className="result">{t.fwOrder}</p>
      </div>
      {draft.rules.length === 0 ? (
        <p className="card-body adm-empty">{t.fwNoRules}</p>
      ) : (
        <table className="ops adm-table fw-table">
          <thead>
            <tr>
              <th scope="col">{t.fwAction}</th>
              <th scope="col">{t.fwProtocol}</th>
              <th scope="col">{t.fwPorts}</th>
              <th scope="col">{t.fwSource}</th>
              <th scope="col">{t.fwComment}</th>
              <th scope="col">{t.fwEnabled}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {draft.rules.map((r) => (
              <tr key={r.id}>
                <td data-label={t.fwAction}>
                  <span className={"pill " + (r.action === "allow" ? "on" : "hold")}>
                    <Dot />
                    {r.action === "allow" ? t.fwAllow : t.fwDeny}
                  </span>
                </td>
                <td data-label={t.fwProtocol}>{r.protocol === "any" ? t.fwAny : r.protocol.toUpperCase()}</td>
                <td data-label={t.fwPorts}>
                  <code>{r.ports || t.fwAllPorts}</code>
                </td>
                <td data-label={t.fwSource}>
                  <code>{r.source || t.fwAnySource}</code>
                </td>
                <td data-label={t.fwComment}>{r.comment || "—"}</td>
                <td data-label={t.fwEnabled}>
                  <input
                    type="checkbox"
                    aria-label={fmt(t.fwEnableRule, { name: r.comment || r.ports || r.id })}
                    checked={r.enabled}
                    disabled={locked}
                    onChange={(e) => update(r.id, { enabled: e.target.checked })}
                  />
                </td>
                <td className="adm-actions">
                  <button type="button" disabled={locked} onClick={() => setForm(r)}>
                    {t.fwEdit}
                  </button>
                  <button type="button" className="caution" disabled={locked} onClick={() => setDraft((d) => ({ ...d, rules: d.rules.filter((x) => x.id !== r.id) }))}>
                    {t.admDelete}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body adm-form" onSubmit={saveRule}>
        <h3 className="form-intro">{editing ? t.fwEditRule : t.fwAddRule}</h3>
        <div className="buttons wide fw-presets" role="group" aria-label={t.fwPresets}>
          {presets.map((p) => (
            <button type="button" key={p.label} disabled={locked} onClick={() => setForm((f) => ({ ...f, ...p.rule }))}>
              {p.label}
            </button>
          ))}
        </div>
        <div className="field">
          <label htmlFor="fw-action">{t.fwAction}</label>
          <select id="fw-action" value={form.action} disabled={locked} onChange={(e) => set("action", e.target.value as Rule["action"])}>
            <option value="allow">{t.fwAllow}</option>
            <option value="deny">{t.fwDeny}</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="fw-protocol">{t.fwProtocol}</label>
          <select id="fw-protocol" value={form.protocol} disabled={locked} onChange={(e) => set("protocol", e.target.value as Rule["protocol"])}>
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
            <option value="any">{t.fwAny}</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor="fw-ports">{t.fwPorts}</label>
          <input id="fw-ports" spellCheck={false} disabled={locked} value={form.ports} onChange={(e) => set("ports", e.target.value)} aria-describedby="fw-ports-hint" />
          <small id="fw-ports-hint">{t.fwPortsHint}</small>
        </div>
        <div className="field">
          <label htmlFor="fw-source">{t.fwSource}</label>
          <input id="fw-source" spellCheck={false} disabled={locked} value={form.source} onChange={(e) => set("source", e.target.value)} aria-describedby="fw-source-hint" />
          <small id="fw-source-hint">{t.fwSourceHint}</small>
        </div>
        <div className="field wide">
          <label htmlFor="fw-comment">{t.fwComment}</label>
          <input id="fw-comment" maxLength={60} disabled={locked} value={form.comment} onChange={(e) => set("comment", e.target.value)} />
        </div>
        <div className="buttons wide">
          <button disabled={locked}>{editing ? t.fwSaveRule : t.fwAddRule}</button>
          {editing && (
            <button type="button" onClick={() => setForm(blank)}>
              {t.cancel}
            </button>
          )}
        </div>
      </form>
      {(draft.defaultInbound === "drop" || view.policy.defaultInbound === "drop") && (
        <div className="card-body adm-stack fw-kept">
          <h3>{t.fwProtected}</h3>
          <p className="result">{t.fwProtectedHint}</p>
          <ul>
            {view.protected.map((k) => (
              <li key={k.label + k.protocol + k.port + (k.interface ?? "")}>
                {protectedNames[k.label] ?? k.label}
                {k.port ? <code>{`${k.protocol.toUpperCase()} ${k.port}${k.interface ? " · " + k.interface : ""}`}</code> : null}
              </li>
            ))}
          </ul>
        </div>
      )}
      <div className="fw-apply" role="region" aria-label={t.fwApplyBar}>
        <p>{changed ? t.fwPending : t.fwNoChanges}</p>
        <div className="buttons">
          <button type="button" disabled={!changed || busy || locked} onClick={() => setDraft(view.policy)}>
            {t.fwDiscard}
          </button>
          <button className="primary" disabled={!changed || busy || locked} onClick={() => void apply()}>
            {fmt(t.fwApply, { n: view.trialSeconds })}
          </button>
        </div>
        <ResultLine message={message} />
      </div>
      {risky && (
        <Confirm
          title={t.fwRiskyTitle}
          label={t.fwApplyAnyway}
          onYes={() => {
            setRisky("");
            void apply(true);
          }}
          onNo={() => setRisky("")}
        >
          <p>{fmt(t.fwRiskyBody, { names: risky.split(", ").map((name) => protectedNames[name] ?? name).join(", ") })}</p>
        </Confirm>
      )}
    </section>
  );
}
