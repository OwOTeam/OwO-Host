import { useCallback, useEffect, useId, useState, type FormEvent } from "react";
import { Confirm } from "./Confirm";
import { fmt, t } from "./i18n";
import { call, manageError } from "./manageApi";
import { Clip, Notice, PageHeader } from "./ui";
import { Outcome, type Report } from "./toast";
import "./manage.css";

interface Forward {
  port: number;
  protocol: string;
  desc: string;
  guest: { ip: string; port: number };
}
interface VMnet {
  name: string;
  type: string;
  dhcp: boolean;
  subnet: string;
  mask: string;
  forwards?: Forward[];
  forwardError?: string;
}

const types: Record<string, string> = { bridged: t.netTypeBridged, nat: t.netTypeNat, hostOnly: t.netTypeHostOnly };
const errors: Record<string, string> = { invalidSpec: t.netInvalid, forbidden: t.netForbidden };
const message = (code: string) => errors[code] ?? manageError(code);

/** Workstation's virtual networks, and the port forwards of NAT networks. */
export function Networks() {
  const [nets, setNets] = useState<VMnet[] | null>(null);
  const [error, setError] = useState("");
  const load = useCallback(async () => {
    const result = await call<{ networks: VMnet[] }>("GET", "/api/v1/networks");
    if (result.ok) setNets(result.data.networks);
    setError(result.ok ? "" : result.error);
  }, []);
  useEffect(() => void load(), [load]);

  return (
    <main id="networks" tabIndex={-1}>
      <PageHeader title={t.networks} />
      <p className="net-hint">{t.netHint}</p>
      {error && <Notice role="status">{message(error)}</Notice>}
      {nets && (
        <section className="card" aria-labelledby="net-list">
          <div className="listHead">
            <h2 id="net-list">{t.networks}</h2>
          </div>
          {nets.length === 0 ? (
            <p className="empty">{t.netNone}</p>
          ) : (
            <table className="ops">
              <thead>
                <tr>
                  <th scope="col">{t.netName}</th>
                  <th scope="col">{t.netType}</th>
                  <th scope="col">{t.netSubnet}</th>
                  <th scope="col">{t.netDHCP}</th>
                </tr>
              </thead>
              <tbody>
                {nets.map((n) => (
                  <tr key={n.name}>
                    <th scope="row" data-label={t.netName}>
                      {n.name}
                    </th>
                    <td data-label={t.netType}>{types[n.type] ?? n.type}</td>
                    <td data-label={t.netSubnet}>{n.subnet ? <Clip text={n.subnet + " / " + n.mask} className="code" /> : "—"}</td>
                    <td data-label={t.netDHCP}>{n.dhcp ? t.optOn : t.optOff}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </section>
      )}
      {nets
        ?.filter((n) => n.type === "nat")
        .map((n) => (
          <Forwards key={n.name} net={n} reload={load} />
        ))}
    </main>
  );
}

function Forwards({ net, reload }: { net: VMnet; reload: () => Promise<void> }) {
  const id = useId();
  const [protocol, setProtocol] = useState("tcp");
  const [port, setPort] = useState("");
  const [ip, setIP] = useState("");
  const [guestPort, setGuestPort] = useState("");
  const [desc, setDesc] = useState("");
  const [busy, setBusy] = useState(false);
  const [note, setNote] = useState<Report>({ text: "", failed: false });
  const [removing, setRemoving] = useState<Forward | null>(null);
  const [replacing, setReplacing] = useState(false);
  const route = (p: string, n: number | string) => `/api/v1/networks/${net.name}/forwards/${p}/${n}`;

  async function add(replace: boolean) {
    setReplacing(false);
    setBusy(true);
    const result = await call("PUT", route(protocol, port), { guestIp: ip.trim(), guestPort: Number(guestPort), desc: desc.trim(), replace });
    setBusy(false);
    if (result.error === "exists") {
      setNote({ text: "", failed: false });
      await reload(); // it may have been made elsewhere since this page was opened
      return setReplacing(true);
    }
    if (!result.ok) return setNote({ text: message(result.error), failed: true });
    setNote({ text: fmt(t.netAdded, { protocol, port }), failed: false });
    setPort("");
    setGuestPort("");
    setDesc("");
    await reload();
  }
  async function remove(f: Forward) {
    const result = await call("DELETE", route(f.protocol, f.port));
    setNote(result.ok ? { text: t.netRemoved, failed: false } : { text: message(result.error), failed: true });
    await reload();
  }

  const forwards = net.forwards ?? [];
  const taken = forwards.find((f) => f.protocol === protocol && f.port === Number(port));
  return (
    <section className="card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>
          {t.netForwards} · {net.name}
        </h2>
        <small>{t.netForwardsHint}</small>
      </div>
      {net.forwardError ? (
        <Notice>{fmt(t.netForwardError, { reason: manageError(net.forwardError) })}</Notice>
      ) : forwards.length === 0 ? (
        <p className="empty">{t.netForwardsEmpty}</p>
      ) : (
        <table className="ops">
          <thead>
            <tr>
              <th scope="col">{t.netHostPort}</th>
              <th scope="col">{t.netGuestIP}</th>
              <th scope="col">{t.netDesc}</th>
              <th scope="col">
                <span className="sr-only">{t.actions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {forwards.map((f) => (
              <tr key={f.protocol + f.port}>
                <td data-label={t.netHostPort}>
                  <code>{f.protocol + "/" + f.port}</code>
                </td>
                <td data-label={t.netGuestIP}>
                  <code>{f.guest.ip + ":" + f.guest.port}</code>
                </td>
                <td data-label={t.netDesc}>{f.desc || "—"}</td>
                <td className="actions">
                  <button
                    type="button"
                    className="caution"
                    aria-label={t.netRemove + " " + f.protocol + "/" + f.port}
                    onClick={() => setRemoving(f)}
                  >
                    {t.netRemove}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <form className="form-grid card-body" onSubmit={(e: FormEvent) => (e.preventDefault(), void add(false))}>
        <div className="field">
          <label htmlFor={id + "-proto"}>{t.netProtocol}</label>
          <select id={id + "-proto"} value={protocol} onChange={(e) => setProtocol(e.target.value)}>
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
          </select>
        </div>
        <div className="field">
          <label htmlFor={id + "-port"}>{t.netHostPort}</label>
          <input id={id + "-port"} type="number" required min={1} max={65535} value={port} onChange={(e) => setPort(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor={id + "-ip"}>{t.netGuestIP}</label>
          <input id={id + "-ip"} required spellCheck={false} placeholder={net.subnet.replace(/0$/, "10")} value={ip} onChange={(e) => setIP(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor={id + "-gport"}>{t.netGuestPort}</label>
          <input id={id + "-gport"} type="number" required min={1} max={65535} value={guestPort} onChange={(e) => setGuestPort(e.target.value)} />
        </div>
        <div className="field wide">
          <label htmlFor={id + "-desc"}>{t.netDesc}</label>
          <input id={id + "-desc"} maxLength={60} value={desc} onChange={(e) => setDesc(e.target.value)} />
        </div>
        <div className="buttons wide">
          <button className="primary" disabled={busy}>
            {t.netAdd}
          </button>
        </div>
        <Outcome report={note} className="result wide" />
      </form>
      {replacing && (
        <Confirm title={fmt(t.netReplaceTitle, { protocol, port })} label={t.netReplace} onYes={() => void add(true)} onNo={() => setReplacing(false)}>
          <p>{fmt(t.netReplaceBody, { target: taken ? taken.guest.ip + ":" + taken.guest.port : "—" })}</p>
        </Confirm>
      )}
      {removing && (
        <Confirm
          title={fmt(t.netRemoveTitle, { protocol: removing.protocol, port: removing.port })}
          label={t.netRemove}
          onYes={() => {
            const f = removing;
            setRemoving(null);
            void remove(f);
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.netRemoveBody}</p>
        </Confirm>
      )}
    </section>
  );
}
