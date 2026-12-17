import { useState } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { AdminState } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { notify } from "./toast";
import { Clip, Notice, PageHeader } from "./ui";
import "./cleanup.css";

interface Item {
  id: string;
  bytes: number;
  count: number;
  names?: string[];
}
const kinds: Record<string, { title: string; about: string }> = {
  aptCache: { title: t.clAptTitle, about: t.clAptAbout },
  autoremove: { title: t.clAutoTitle, about: t.clAutoAbout },
  journal: { title: t.clJournalTitle, about: t.clJournalAbout },
  crash: { title: t.clCrashTitle, about: t.clCrashAbout },
};

/** Disposable files on the host: measured by the privileged helper, removed one kind at a time. */
export function Cleanup() {
  const load = useAdmin<{ items: Item[] }>("/cleanup");
  const { send, dialog } = useElevation();
  const [asking, setAsking] = useState<Item | null>(null);
  const [busy, setBusy] = useState("");

  async function clean(item: Item) {
    setBusy(item.id);
    const result = await adminChange(send, "/cleanup/" + item.id, "POST");
    setBusy("");
    if (result.ok) notify(fmt(t.clDone, { what: kinds[item.id].title, size: bytes(Math.max(0, item.bytes - (result.body.bytes ?? 0))) }));
    else if (result.message.text) notify(result.message.text, true);
    await load.reload();
  }

  return (
    <main id="cleanup" tabIndex={-1}>
      <PageHeader title={t.cleanup} />
      <Notice>{t.clIntro}</Notice>
      <AdminState load={load}>
        {(data) => (
          <section className="card row-cards cl-list" aria-labelledby="cl-title">
            <div className="listHead">
              <h2 id="cl-title">{fmt(t.clTotal, { size: bytes(data.items.reduce((n, i) => n + i.bytes, 0)) })}</h2>
            </div>
            <table className="ops cl-table">
              <thead>
                <tr>
                  <th>{t.clKind}</th>
                  <th>{t.clAbout}</th>
                  <th>{t.clSize}</th>
                  <th>
                    <span className="sr-only">{t.clAction}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {data.items.map((item) => (
                  <tr key={item.id}>
                    <td>
                      <Clip text={kinds[item.id]?.title ?? item.id} />
                    </td>
                    <td>
                      <Clip text={kinds[item.id]?.about ?? ""} />
                    </td>
                    <td>{item.count ? fmt(t.clSizeCount, { size: bytes(item.bytes), count: item.count }) : t.clNothing}</td>
                    <td>
                      <button disabled={!item.count || busy !== ""} onClick={() => setAsking(item)}>
                        {busy === item.id ? t.clBusy : t.clClean}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        )}
      </AdminState>
      <Notice>{t.clMemory}</Notice>
      {asking && (
        <Confirm
          title={fmt(t.clConfirmTitle, { what: kinds[asking.id].title })}
          label={t.clClean}
          onYes={() => {
            const item = asking;
            setAsking(null);
            void clean(item);
          }}
          onNo={() => setAsking(null)}
        >
          <p>{fmt(t.clConfirmBody, { size: bytes(asking.bytes), count: asking.count })}</p>
          {asking.names && asking.names.length > 0 && (
            <ul className="cl-names">
              {asking.names.map((n) => (
                <li key={n}>
                  <code>{n}</code>
                </li>
              ))}
              {asking.count > asking.names.length && <li>{fmt(t.clMore, { count: asking.count - asking.names.length })}</li>}
            </ul>
          )}
        </Confirm>
      )}
      {dialog}
    </main>
  );
}
