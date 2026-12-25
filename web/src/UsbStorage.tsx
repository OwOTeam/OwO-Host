import { useState } from "react";
import { adminChange, useAdmin, useAdminFeatures } from "./adminApi";
import { AdminState, Modal } from "./adminUi";
import { Confirm } from "./Confirm";
import { useElevation } from "./Elevate";
import { bytes } from "./format";
import { fmt, t, withNote } from "./i18n";
import { notify } from "./toast";
import { Clip } from "./ui";

interface UsbPart {
  name: string;
  size: number;
  fsType?: string;
  label?: string;
  mounts: string[];
  mountable: boolean;
}
interface UsbDisk {
  name: string;
  port: string;
  vendor?: string;
  model?: string;
  size: number;
  system: boolean;
  partitions: UsbPart[];
}

const title = (d: UsbDisk) => [d.vendor, d.model].filter(Boolean).join(" ") || d.name;
const partTitle = (p: UsbPart) => (p.label ? withNote(p.label, p.name) : p.name);

/** USB drives on the devices page: shown when the privileged helper offers them (Linux). */
export function UsbStorage() {
  const features = useAdminFeatures(true) ?? [];
  return features.includes("usb") ? <UsbStorageCard /> : null;
}

function UsbStorageCard() {
  const load = useAdmin<{ disks: UsbDisk[] }>("/usb", 5000);
  const { send, dialog } = useElevation();
  const [mounting, setMounting] = useState<UsbPart | null>(null);
  const [readOnly, setReadOnly] = useState(false);
  const [ejecting, setEjecting] = useState<UsbDisk | null>(null);
  const [busy, setBusy] = useState("");

  async function act(key: string, path: string, body: unknown, done: (answer: Record<string, unknown>) => string) {
    setBusy(key);
    const result = await adminChange(send, path, "POST", body);
    setBusy("");
    if (result.ok) notify(done(result.body));
    else if (result.message.text) notify(result.message.text, true);
    await load.reload();
  }
  const mount = (p: UsbPart) => act(p.name, "/usb/mount", { partition: p.name, readOnly }, (a) => fmt(t.usbMounted, { path: String(a.mount) }));
  const unmount = (p: UsbPart) => act(p.name, "/usb/unmount", { partition: p.name }, () => fmt(t.usbUnmounted, { name: partTitle(p) }));
  const eject = (d: UsbDisk) => act(d.name, "/usb/eject", { disk: d.name }, () => fmt(t.usbEjected, { name: title(d) }));

  return (
    <section className="card row-cards usb-storage" aria-labelledby="usb-storage-title">
      <div className="listHead">
        <h2 id="usb-storage-title">{t.usbStorage}</h2>
      </div>
      <p className="card-body usb-hint">{t.usbStorageHint}</p>
      <AdminState load={load}>
        {(data) =>
          data.disks.length === 0 ? (
            <p className="card-body usb-empty">{t.usbNoStorage}</p>
          ) : (
            data.disks.map((d) => (
              <div className="usb-disk" key={d.name}>
                <div className="usb-disk-head">
                  <div className="usb-disk-name">
                    <Clip text={title(d)} />
                    <small>
                      {bytes(d.size)} · {fmt(t.usbPort, { port: d.port })} · /dev/{d.name}
                    </small>
                  </div>
                  {d.system ? (
                    <span className="usb-system" title={t.usbSystemHint}>
                      {t.usbSystem}
                      <span className="sr-only">{t.usbSystemHint}</span>
                    </span>
                  ) : (
                    <button type="button" disabled={!!busy} aria-label={fmt(t.usbEjectFor, { name: title(d) })} onClick={() => setEjecting(d)}>
                      {busy === d.name ? t.working : t.usbEject}
                    </button>
                  )}
                </div>
                {d.partitions.length === 0 ? (
                  <p className="usb-empty">{t.usbNoPartitions}</p>
                ) : (
                  <table className="ops usb-table">
                    <thead>
                      <tr>
                        <th scope="col">{t.usbPartition}</th>
                        <th scope="col">{t.usbFs}</th>
                        <th scope="col">{t.usbSize}</th>
                        <th scope="col">{t.usbMountedAt}</th>
                        <th scope="col">
                          <span className="sr-only">{t.actions}</span>
                        </th>
                      </tr>
                    </thead>
                    <tbody>
                      {d.partitions.map((p) => (
                        <tr key={p.name}>
                          <td className="row-title">
                            <Clip text={partTitle(p)} />
                          </td>
                          <td data-label={t.usbFs}>{p.fsType || t.usbUnknownFs}</td>
                          <td data-label={t.usbSize}>{bytes(p.size)}</td>
                          <td data-label={t.usbMountedAt}>
                            <Clip text={p.mounts.join(t.listSeparator) || t.usbNotMounted} className={p.mounts.length ? "code" : undefined} />
                          </td>
                          <td className="usb-actions row-actions">
                            {!d.system && p.mounts.length > 0 && (
                              <button type="button" disabled={!!busy} aria-label={fmt(t.usbUnmountFor, { name: partTitle(p) })} onClick={() => void unmount(p)}>
                                {busy === p.name ? t.working : t.usbUnmount}
                              </button>
                            )}
                            {!d.system && p.mounts.length === 0 && p.mountable && (
                              <button
                                type="button"
                                disabled={!!busy}
                                aria-label={fmt(t.usbMountFor, { name: partTitle(p) })}
                                onClick={() => {
                                  setReadOnly(false);
                                  setMounting(p);
                                }}
                              >
                                {busy === p.name ? t.working : t.usbMount}
                              </button>
                            )}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            ))
          )
        }
      </AdminState>
      {mounting && (
        <Modal title={fmt(t.usbMountTitle, { name: partTitle(mounting) })} onClose={() => setMounting(null)}>
          <form
            className="usb-mount-form"
            onSubmit={(e) => {
              e.preventDefault();
              const p = mounting;
              setMounting(null);
              void mount(p);
            }}
          >
            <p>{t.usbMountBody}</p>
            <label className="check">
              <input type="checkbox" checked={readOnly} onChange={(e) => setReadOnly(e.target.checked)} />
              {t.usbReadOnly}
            </label>
            <div className="buttons">
              <button type="button" onClick={() => setMounting(null)}>
                {t.cancel}
              </button>
              <button className="primary">{t.usbMount}</button>
            </div>
          </form>
        </Modal>
      )}
      {ejecting && (
        <Confirm
          title={fmt(t.usbEjectTitle, { name: title(ejecting) })}
          label={t.usbEject}
          onYes={() => {
            const d = ejecting;
            setEjecting(null);
            void eject(d);
          }}
          onNo={() => setEjecting(null)}
        >
          <p>{t.usbEjectBody}</p>
        </Confirm>
      )}
      {dialog}
    </section>
  );
}
