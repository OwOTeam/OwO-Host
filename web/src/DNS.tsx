import { useState, type FormEvent } from "react";
import { adminChange, adminError, useAdmin, type Load } from "./adminApi";
import { AdminState, Modal, ResultLine } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation, type Send } from "./Elevate";
import { fmt, t, withNote } from "./i18n";
import { Clip, CopyButton, Dot, Notice, PageHeader } from "./ui";
import { Diagnose, Feedback, list, none, type Reload } from "./wgParts";
import { fullName, parseHosts, type NewRecord } from "./hostsFile";
import "./admin.css";
import "./dns.css";

interface Rec {
  name: string;
  address?: string;
  address6?: string;
  below: boolean;
  comment: string;
  enabled: boolean;
  /** Replaces a public name. */
  public: boolean;
  /** Connected devices have no route to one of its addresses. */
  unreachable: boolean;
  thisHost: boolean;
}
interface View {
  enabled: boolean;
  active: boolean;
  interfaces: { name: string; address: string; clientDns: boolean }[];
  suffix: string;
  upstreams: string[];
  records: Rec[];
  health: { answers: boolean; upstream: boolean } | null;
}
interface Wire {
  interfaces: { name: string; managed: boolean; address?: string; peers: { id?: string; name?: string; publicKey: string; disabled: boolean; hasKey?: boolean }[] }[];
}

/** Codes that mean something else here than on the other host pages. */
const messages: Record<string, string> = {
  notInstalled: t.dnErrNotInstalled,
  name: t.dnErrName,
  address: t.dnErrAddress,
  comment: t.dnErrComment,
  notFound: t.dnErrNotFound,
};
const checkLabels: Record<string, string> = {
  running: t.dnCheckRunning,
  interface: t.dnCheckInterface,
  answers: t.dnCheckAnswers,
  upstream: t.dnCheckUpstream,
  clientDns: t.dnCheckClientDns,
  clientRoute: t.dnCheckClientRoute,
  firewall: t.dnCheckFirewall,
};

function dnsError(body: { error?: string; detail?: string }) {
  const own = messages[body.error ?? ""];
  if (!own) return adminError(body);
  return body.detail ? withNote(own, body.detail) : own;
}

async function change(send: Send, path: string, method: string, body: unknown, done = "") {
  const result = await adminChange(send, "/dns" + path, method, body, done);
  if (result.message.failed && result.body.error) result.message.text = dnsError(result.body);
  return result;
}

const recordPath = (name: string) => "/records/" + encodeURIComponent(name);
const addresses = (r: { address?: string; address6?: string }) => [r.address, r.address6].filter(Boolean).join(", ");
const draft = (r: Rec): NewRecord => ({ name: r.name, address: r.address ?? "", address6: r.address6 ?? "", below: r.below, comment: r.comment, enabled: r.enabled });

export function DNS() {
  const load = useAdmin<View>("/dns", 15000);
  const wire = useAdmin<Wire>("/wireguard");
  const { send, dialog } = useElevation();
  return (
    <main id="dns" tabIndex={-1}>
      <PageHeader title={t.internalDns}>
        <small>{t.dnHint}</small>
      </PageHeader>
      <AdminState load={load}>
        {(view) => (
          <>
            <Server view={view} wire={wire} send={send} reload={load.reload} />
            <Records view={view} send={send} reload={load.reload} />
          </>
        )}
      </AdminState>
      {dialog}
    </main>
  );
}

function stateOf(view: View): { ok: boolean; text: string; help?: string } {
  if (!view.enabled) return { ok: false, text: t.dnOff };
  if (!view.active) return { ok: false, text: t.dnNotRunning, help: t.dnNoAnswerHelp };
  if (!view.health?.answers) return { ok: false, text: t.dnNoAnswer, help: t.dnNoAnswerHelp };
  if (!view.health.upstream) return { ok: false, text: t.dnNoUpstream, help: t.dnNoUpstreamHelp };
  return { ok: true, text: t.dnOk };
}

type ServerDialog = "settings" | "check" | "off" | "devices" | null;

/** Where DNS answers, what it asks for other names, and how it does. */
function Server({ view, wire, send, reload }: { view: View; wire: Load<Wire>; send: Send; reload: Reload }) {
  const [dialog, setDialog] = useState<ServerDialog>(null);
  const [message, setMessage] = useState(none);
  const usable = (wire.data?.interfaces ?? []).filter((i) => i.managed);
  const status = stateOf(view);
  const close = () => setDialog(null);

  async function turnOff() {
    close();
    const result = await change(send, "", "PUT", { enabled: false }, t.dnTurnedOff);
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="card" aria-labelledby="dn-server">
      <div className="listHead">
        <h2 id="dn-server" className="dn-title">
          {t.dnServer}
          <span role="status" className={"pill " + (status.ok ? "on" : view.enabled ? "hold" : "")}>
            <Dot />
            {status.text}
          </span>
        </h2>
        <div className="dn-buttons">
          {view.enabled ? (
            <>
              <button type="button" onClick={() => setDialog("settings")}>
                {t.dnSettings}
              </button>
              <button type="button" onClick={() => setDialog("devices")}>
                {t.dnDevices}
              </button>
              <button type="button" onClick={() => setDialog("check")}>
                {t.wgDiagnose}
              </button>
              <button type="button" className="caution" onClick={() => setDialog("off")}>
                {t.dnTurnOff}
              </button>
            </>
          ) : (
            usable.length > 0 && (
              <button type="button" className="primary" onClick={() => setDialog("settings")}>
                {t.dnTurnOn}
              </button>
            )
          )}
        </div>
      </div>
      <div className="card-body adm-stack">
        {!view.enabled && <p>{t.dnOffBody}</p>}
        {!view.enabled && wire.state === "ready" && usable.length === 0 && (
          <p>
            {t.dnNeedsInterface} <a href="/wireguard">{t.wireguard}</a>
          </p>
        )}
        {status.help && <Notice>{status.help}</Notice>}
        {view.enabled && (
          <>
            <dl className="adm-facts">
              {view.interfaces.map((i) => (
                <div key={i.name}>
                  <dt>{fmt(t.dnAnswersOn, { name: i.name })}</dt>
                  <dd>
                    <code>{i.address}</code>
                    <small className="adm-sub">{i.clientDns ? t.dnClientsUse : t.dnClientsNot}</small>
                  </dd>
                </div>
              ))}
              <div>
                <dt>{t.dnSuffix}</dt>
                <dd>
                  <code>{view.suffix}</code>
                </dd>
              </div>
              <div>
                <dt>{t.dnUpstreams}</dt>
                <dd>
                  <code>{view.upstreams.join(", ")}</code>
                </dd>
              </div>
            </dl>
            <Lookup />
          </>
        )}
      </div>
      <Feedback message={message} />
      {dialog === "settings" && (
        <Settings
          view={view}
          usable={usable}
          send={send}
          onClose={close}
          onSaved={async (tell) => {
            setMessage({ text: view.enabled ? t.dnSaved : t.dnTurnedOn, failed: false });
            setDialog(tell ? "devices" : null);
            await Promise.all([reload(), wire.reload()]);
          }}
        />
      )}
      {dialog === "devices" && <Devices view={view} wire={wire.data} onClose={close} />}
      {dialog === "check" && <Diagnose path="/dns" name={t.internalDns} labels={checkLabels} onClose={close} />}
      {dialog === "off" && (
        <Confirm title={t.dnOffTitle} label={t.dnTurnOff} onYes={() => void turnOff()} onNo={close}>
          <p>{t.dnOffWarn}</p>
        </Confirm>
      )}
    </section>
  );
}

interface Found {
  name: string;
  addresses: string[];
  source: "record" | "suffix" | "upstream" | "";
  record?: string;
}

function found(l: Found) {
  const values = { name: l.name, address: l.addresses.join(", "), record: l.record ?? "" };
  if (l.source === "") return t.dnFoundNothing;
  if (l.source === "suffix") return fmt(t.dnFoundSuffix, values);
  if (l.source === "record") return fmt(t.dnFoundRecord, values);
  return fmt(l.addresses.length ? t.dnFoundUpstream : t.dnFoundUnknown, values);
}

/** Asks the running service for a name, as a connected device would. */
function Lookup() {
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);
  const [text, setText] = useState("");
  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    try {
      const response = await fetch("/api/v1/admin/dns/diagnose?name=" + encodeURIComponent(name.trim()));
      const body = await response.json();
      setText(response.ok ? found(body.lookup) : dnsError(body));
    } catch {
      setText(t.apiError);
    }
    setBusy(false);
  }
  return (
    <form className="dn-lookup" onSubmit={submit}>
      <label htmlFor="dn-lookup">{t.dnLookup}</label>
      <div>
        <input id="dn-lookup" required maxLength={253} spellCheck={false} autoCapitalize="off" autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} placeholder={t.dnLookupExample} />
        <button disabled={busy}>{t.dnLookupGo}</button>
      </div>
      <p role="status">{text}</p>
    </form>
  );
}

function Settings({ view, usable, send, onClose, onSaved }: { view: View; usable: Wire["interfaces"]; send: Send; onClose: () => void; onSaved: (tellDevices: boolean) => Promise<void> }) {
  const before = (name: string) => view.interfaces.find((i) => i.name === name);
  // The first time every interface is chosen; later, those that were chosen last time.
  const [picked, setPicked] = useState(() =>
    Object.fromEntries(usable.map((i) => [i.name, { on: view.interfaces.length === 0 || !!before(i.name), clients: view.enabled && before(i.name) ? before(i.name)!.clientDns : true }])),
  );
  const [suffix, setSuffix] = useState(view.suffix);
  const [upstreams, setUpstreams] = useState(view.upstreams.join(", "));
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const pick = (name: string, part: Partial<{ on: boolean; clients: boolean }>) => setPicked((p) => ({ ...p, [name]: { ...p[name], ...part } }));
  const interfaces = usable.filter((i) => picked[i.name]?.on).map((i) => ({ name: i.name, clientDns: picked[i.name].clients }));
  const moves = view.records.filter((r) => !r.public).length;

  const removed = view.enabled ? view.interfaces.filter((i) => i.clientDns && !interfaces.some((n) => n.name === i.name)).map((i) => i.name) : [];

  function submit(event: FormEvent) {
    event.preventDefault();
    if (interfaces.length === 0) return setMessage({ text: t.dnErrInterface, failed: true });
    if (removed.length > 0) return setAsking(true);
    void save();
  }
  async function save() {
    setBusy(true);
    const result = await change(send, "", "PUT", { enabled: true, interfaces, suffix: suffix.trim(), upstreams: list(upstreams) });
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onSaved(interfaces.some((i) => i.clientDns && !(view.enabled && before(i.name)?.clientDns)));
  }
  return (
    <Modal title={view.enabled ? t.dnSettingsTitle : t.dnTurnOn} onClose={onClose}>
      <form className="form-grid" onSubmit={submit}>
        <fieldset className="adm-choices wide dn-interfaces">
          <legend>{t.dnInterfaces}</legend>
          {usable.map((i) => (
            <div key={i.name}>
              <div className="adm-check">
                <input id={"dn-if-" + i.name} type="checkbox" checked={picked[i.name].on} onChange={(e) => pick(i.name, { on: e.target.checked })} />
                <label htmlFor={"dn-if-" + i.name}>
                  {i.name} <code>{i.address}</code>
                </label>
              </div>
              <div className="adm-check">
                <input id={"dn-cl-" + i.name} type="checkbox" disabled={!picked[i.name].on} checked={picked[i.name].on && picked[i.name].clients} onChange={(e) => pick(i.name, { clients: e.target.checked })} aria-describedby="dn-clients-hint" />
                <label htmlFor={"dn-cl-" + i.name}>{fmt(t.dnUseForClients, { name: i.name })}</label>
              </div>
            </div>
          ))}
          <small id="dn-clients-hint">{t.dnUseForClientsHint}</small>
        </fieldset>
        <div className="field">
          <label htmlFor="dn-suffix">{t.dnSuffix}</label>
          <input id="dn-suffix" required maxLength={253} spellCheck={false} autoCapitalize="off" value={suffix} onChange={(e) => setSuffix(e.target.value)} aria-describedby="dn-suffix-hint" />
          <small id="dn-suffix-hint">{suffix.trim() !== view.suffix && moves > 0 ? fmt(t.dnSuffixMoves, { n: moves }) : t.dnSuffixHint}</small>
        </div>
        <div className="field">
          <label htmlFor="dn-upstreams">{t.dnUpstreams}</label>
          <input id="dn-upstreams" required spellCheck={false} value={upstreams} onChange={(e) => setUpstreams(e.target.value)} aria-describedby="dn-upstreams-hint" />
          <small id="dn-upstreams-hint">{t.dnUpstreamsHint}</small>
        </div>
        <div className="buttons wide dn-end">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {view.enabled ? t.wgSave : t.dnTurnOn}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
      {asking && (
        <Confirm
          title={fmt(t.dnRemoveTitle, { name: removed.join(t.listSeparator) })}
          label={t.dnTurnOff}
          onYes={() => {
            setAsking(false);
            void save();
          }}
          onNo={() => setAsking(false)}
        >
          <p>{t.dnOffWarn}</p>
        </Confirm>
      )}
    </Modal>
  );
}

/** What is left to do on each device: the panel cannot change a configuration it already gave out. */
function Devices({ view, wire, onClose }: { view: View; wire: Wire | null; onClose: () => void }) {
  const rows = view.interfaces
    .filter((i) => i.clientDns)
    .flatMap((i) => (wire?.interfaces.find((w) => w.name === i.name)?.peers ?? []).filter((p) => !p.disabled).map((p) => ({ ...p, iface: i.name, server: i.address })));
  return (
    <Modal title={t.dnDevicesTitle} onClose={onClose}>
      <p>{t.dnDevicesBody}</p>
      {rows.length === 0 ? (
        <p className="adm-empty">{t.dnDevicesNone}</p>
      ) : (
        <ul className="dn-devices">
          {rows.map((p) => (
            <li key={p.iface + p.publicKey}>
              <strong>{p.name ?? p.publicKey}</strong>
              <small>{p.iface}</small>
              {p.hasKey ? (
                <span>{t.dnDeviceImport}</span>
              ) : (
                <span className="adm-key">
                  {t.dnDeviceByHand} <code>{"DNS = " + p.server}</code>
                  <CopyButton text={"DNS = " + p.server} label={`${t.copy} DNS = ${p.server}`} />
                </span>
              )}
            </li>
          ))}
        </ul>
      )}
      <p>
        <a href="/wireguard">{t.dnDevicesLink}</a>
      </p>
      <p className="result">{t.dnSecureDns}</p>
    </Modal>
  );
}

type RecordDialog = { kind: "add" | "import" } | { kind: "edit" | "delete"; record: Rec } | null;

function Records({ view, send, reload }: { view: View; send: Send; reload: Reload }) {
  const [query, setQuery] = useState("");
  const [dialog, setDialog] = useState<RecordDialog>(null);
  const [message, setMessage] = useState(none);
  const close = () => setDialog(null);
  const needle = query.trim().toLowerCase();
  const shown = view.records.filter((r) => [r.name, addresses(r), r.comment].some((s) => s.toLowerCase().includes(needle)));
  const here = view.records.find((r) => r.enabled && r.thisHost);

  async function saved(text: string) {
    close();
    setMessage({ text, failed: false });
    await reload();
  }
  async function act(name: string, method: string, body: unknown, done: string) {
    const result = await change(send, recordPath(name), method, body, fmt(done, { name }));
    setMessage(result.message);
    await reload();
  }
  return (
    <section className="card row-cards" aria-labelledby="dn-records">
      <div className="listHead">
        <h2 id="dn-records">
          {t.dnRecords} <small>{view.records.length}</small>
        </h2>
        <div className="dn-buttons">
          <button type="button" onClick={() => setDialog({ kind: "import" })}>
            {t.dnImport}
          </button>
          <button type="button" className={view.enabled ? "primary" : undefined} onClick={() => setDialog({ kind: "add" })}>
            {t.dnAdd}
          </button>
        </div>
      </div>
      {view.records.length > 0 && (
        <div className="toolbar">
          <label className="search">
            <span>{t.dnSearch}</span>
            <input type="search" value={query} placeholder={t.dnSearchExample} onChange={(e) => setQuery(e.target.value)} />
          </label>
        </div>
      )}
      {shown.length === 0 ? (
        <p className="card-body adm-empty">{view.records.length ? t.dnNoMatch : t.dnNoRecords}</p>
      ) : (
        <table className="ops adm-table dn-table">
          <caption className="sr-only">{t.dnRecords}</caption>
          <thead>
            <tr>
              <th scope="col">{t.dnName}</th>
              <th scope="col">{t.dnAddress}</th>
              <th scope="col">{t.dnScope}</th>
              <th scope="col">{t.dnState}</th>
              <th scope="col">{t.dnNotes}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {shown.map((r) => (
              <tr key={r.name}>
                <td data-label={t.dnName} className="row-title">
                  <Clip text={r.name} className="dn-name" />
                </td>
                <td data-label={t.dnAddress}>
                  <Clip text={addresses(r)} className="code" />
                </td>
                <td data-label={t.dnScope}>{r.below ? t.dnScopeBelow : t.dnScopeOne}</td>
                <td data-label={t.dnState}>
                  <span className={"pill " + (!r.enabled ? "" : r.unreachable ? "hold" : "on")}>
                    <Dot />
                    {!r.enabled ? t.dnRecordOff : r.unreachable ? t.dnUnreachable : t.dnRecordOn}
                  </span>
                </td>
                <td data-label={t.dnNotes}>
                  <Clip text={[r.public && t.dnNotePublic, r.thisHost && t.dnNoteHost, r.comment].filter(Boolean).join(" · ") || "—"} />
                </td>
                <td className="dn-actions row-actions">
                  <div>
                    <button type="button" aria-label={fmt(t.dnEditName, { name: r.name })} onClick={() => setDialog({ kind: "edit", record: r })}>
                      {t.dnEdit}
                    </button>
                    <button
                      type="button"
                      aria-label={fmt(r.enabled ? t.dnDisableName : t.dnEnableName, { name: r.name })}
                      onClick={() => void act(r.name, "PUT", { ...draft(r), enabled: !r.enabled }, r.enabled ? t.dnDisabledName : t.dnEnabledName)}
                    >
                      {r.enabled ? t.dnDisable : t.dnEnable}
                    </button>
                    <button type="button" className="caution" aria-label={fmt(t.dnDeleteName, { name: r.name })} onClick={() => setDialog({ kind: "delete", record: r })}>
                      {t.admDelete}
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {(here || view.records.some((r) => r.enabled && r.unreachable)) && (
        <div className="card-body adm-stack dn-foot">
          {view.records.some((r) => r.enabled && r.unreachable) && <p>{t.dnUnreachableHelp}</p>}
          {here && (
            <>
              <p>{t.dnThisHostHelp}</p>
              <code className="command">{"sudo owohostctl config host add " + here.name}</code>
            </>
          )}
        </div>
      )}
      <Feedback message={message} />
      {(dialog?.kind === "add" || dialog?.kind === "edit") && (
        <RecordForm record={dialog.kind === "edit" ? dialog.record : null} suffix={view.suffix} send={send} onClose={close} onSaved={saved} />
      )}
      {dialog?.kind === "import" && <Import view={view} send={send} onClose={close} onSaved={saved} />}
      {dialog?.kind === "delete" && (
        <Confirm
          title={fmt(t.dnDeleteTitle, { name: dialog.record.name })}
          label={t.admDelete}
          onYes={() => {
            const { name } = dialog.record;
            close();
            void act(name, "DELETE", {}, t.dnDeletedName);
          }}
          onNo={close}
        >
          <p>{t.dnDeleteBody}</p>
        </Confirm>
      )}
    </section>
  );
}

function RecordForm({ record, suffix, send, onClose, onSaved }: { record: Rec | null; suffix: string; send: Send; onClose: () => void; onSaved: (text: string) => Promise<void> }) {
  const [form, setForm] = useState<NewRecord>(record ? draft(record) : { name: "", address: "", address6: "", below: false, comment: "", enabled: true });
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const set = <K extends keyof NewRecord>(key: K, value: NewRecord[K]) => setForm((f) => ({ ...f, [key]: value }));
  const full = fullName(form.name, suffix);
  const outside = full.includes(".") && full !== suffix && !full.endsWith("." + suffix);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!form.address.trim() && !form.address6.trim()) return setMessage({ text: t.dnErrNoAddress, failed: true });
    setBusy(true);
    const result = record ? await change(send, recordPath(record.name), "PUT", form) : await change(send, "/records", "POST", { records: [form] });
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onSaved(fmt(record ? t.dnChangedName : t.dnAddedName, { name: full }));
  }
  return (
    <Modal title={record ? fmt(t.dnEditName, { name: record.name }) : t.dnAdd} onClose={onClose}>
      <form className="form-grid" onSubmit={submit}>
        <div className="field wide">
          <label htmlFor="dn-name">{t.dnName}</label>
          <input id="dn-name" required maxLength={253} spellCheck={false} autoCapitalize="off" autoComplete="off" value={form.name} onChange={(e) => set("name", e.target.value)} placeholder="git" aria-describedby="dn-name-hint" />
          <small id="dn-name-hint">{!full ? fmt(t.dnNameHint, { suffix }) : outside ? fmt(t.dnNamePublic, { name: full }) : fmt(t.dnNameFull, { name: full })}</small>
        </div>
        <div className="field">
          <label htmlFor="dn-address">{t.dnIPv4}</label>
          <input id="dn-address" spellCheck={false} autoComplete="off" value={form.address} onChange={(e) => set("address", e.target.value)} placeholder="192.168.0.20" aria-describedby="dn-address-hint" />
          <small id="dn-address-hint">{t.dnAddressHint}</small>
        </div>
        <div className="field">
          <label htmlFor="dn-address6">{t.dnIPv6}</label>
          <input id="dn-address6" spellCheck={false} autoCapitalize="off" autoComplete="off" value={form.address6} onChange={(e) => set("address6", e.target.value)} />
        </div>
        <div className="field wide">
          <label htmlFor="dn-comment">{t.dnComment}</label>
          <input id="dn-comment" maxLength={60} value={form.comment} onChange={(e) => set("comment", e.target.value)} />
        </div>
        <div className="adm-check wide">
          <input id="dn-below" type="checkbox" checked={form.below} onChange={(e) => set("below", e.target.checked)} />
          <label htmlFor="dn-below">{fmt(t.dnBelow, { name: full || "nas." + suffix })}</label>
        </div>
        <div className="buttons wide dn-end">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy}>
            {record ? t.wgSave : t.dnAdd}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}

/** Takes the lines of a hosts file; nothing is added before the list was looked at. */
function Import({ view, send, onClose, onSaved }: { view: View; send: Send; onClose: () => void; onSaved: (text: string) => Promise<void> }) {
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState(none);
  const { records, skipped } = parseHosts(text, view.suffix, view.records.map((r) => r.name));

  async function submit(event: FormEvent) {
    event.preventDefault();
    setBusy(true);
    const result = await change(send, "/records", "POST", { records });
    setBusy(false);
    if (!result.ok) return setMessage(result.message);
    await onSaved(fmt(t.dnImported, { n: records.length }));
  }
  return (
    <Modal title={t.dnImportTitle} onClose={onClose}>
      <form className="form-grid" onSubmit={submit}>
        <div className="field wide">
          <label htmlFor="dn-hosts">{t.dnImportText}</label>
          <textarea id="dn-hosts" rows={8} spellCheck={false} autoCapitalize="off" value={text} onChange={(e) => setText(e.target.value)} placeholder={"192.168.0.20 nas\n192.168.0.21 git.home.arpa"} aria-describedby="dn-hosts-hint" />
          <small id="dn-hosts-hint">{t.dnImportHint}</small>
        </div>
        <div className="wide dn-preview" role="status">
          {text.trim() !== "" && <p>{fmt(t.dnImportCount, { n: records.length, skipped: skipped.length })}</p>}
        </div>
        {(records.length > 0 || skipped.length > 0) && (
          <ul className="wide dn-import" tabIndex={0} aria-label={t.dnImportList}>
            {records.map((r) => (
              <li key={r.name}>
                <code>{r.name}</code> {addresses(r)}
              </li>
            ))}
            {skipped.map((s, n) => (
              <li key={"skipped" + n} className="dn-skipped">
                <code>{s.text}</code> {s.why === "exists" ? t.dnSkipExists : s.why === "local" ? t.dnSkipLocal : t.dnSkipInvalid}
              </li>
            ))}
          </ul>
        )}
        <div className="buttons wide dn-end">
          <button type="button" onClick={onClose}>
            {t.cancel}
          </button>
          <button className="primary" disabled={busy || records.length === 0}>
            {fmt(t.dnImportGo, { n: records.length })}
          </button>
        </div>
        <ResultLine message={message} />
      </form>
    </Modal>
  );
}
