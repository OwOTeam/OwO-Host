import { useEffect, useState } from "react";
import t from "./locales/zh-CN.json";
import "./devices.css";

interface Device {
  id: string;
  bus: string;
  name?: string;
  manufacturer?: string;
  vendorId?: string;
  productId?: string;
  permission?: boolean;
}
type Status =
  | "loading"
  | "ready"
  | "partial"
  | "denied"
  | "unavailable"
  | "timeout"
  | "error";
interface Group {
  rows: Device[];
  status: Status;
  updatedAt: string | null;
}
interface Snapshot {
  usb: Group;
  pci: Group;
}
const messages: Record<Status, string> = {
  loading: t.collecting,
  ready: "",
  partial: t.devicePartial,
  denied: t.deviceDenied,
  unavailable: t.busUnavailable,
  timeout: t.deviceTimeout,
  error: t.deviceError,
};
function DeviceGroup({ title, group }: { title: string; group?: Group }) {
  const status = group?.status ?? "loading";
  const rows = group?.rows ?? [];
  const stale =
    !!group?.updatedAt && status !== "ready" && status !== "partial";
  return (
    <section className="panel device-group" aria-label={title}>
      <div className="heading">
        <h2>{title}</h2>
        {group?.updatedAt && (
          <small>
            {t.updated}{" "}
            <time dateTime={group.updatedAt}>
              {new Date(group.updatedAt).toLocaleTimeString("zh-CN", {
                hour12: false,
              })}
            </time>
          </small>
        )}
      </div>
      <p
        role="status"
        className={
          status === "ready" || status === "loading"
            ? "device-status"
            : "device-status warn"
        }
      >
        {messages[status] ||
          (rows.length ? rows.length + " " + t.deviceCount : t.noDevices)}
        {stale && " · " + t.lastList}
      </p>
      {rows.length > 0 && (
        <ul>
          {rows.map((d) => (
            <li key={d.id}>
              <div>
                <strong>{d.name || t.unnamedDevice}</strong>{" "}
                <span className="bus">{d.bus}</span>
                <code>{d.id}</code>
              </div>
              <div>
                <small>{d.manufacturer}</small>
                {(d.vendorId || d.productId) && (
                  <code>
                    {d.vendorId || "—"} : {d.productId || "—"}
                  </code>
                )}
                {d.permission && (
                  <small className="warn">{t.propertyDenied}</small>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}
export function Devices() {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [offline, setOffline] = useState(false);
  useEffect(() => {
    const stream = new EventSource("/api/v1/devices/events");
    stream.onmessage = (e) => {
      setSnapshot(JSON.parse(e.data));
      setOffline(false);
    };
    stream.onerror = () => setOffline(true);
    return () => stream.close();
  }, []);
  return (
    <main className="devices" id="devices" tabIndex={-1}>
      <div className="heading">
        <h1>{t.devices}</h1>
        <small>{t.deviceInterval}</small>
      </div>
      {offline && (
        <p role="status" className="warn">
          {t.reconnecting}
          {snapshot && " · " + t.lastList}
        </p>
      )}
      <DeviceGroup title={t.usbDevices} group={snapshot?.usb} />
      <DeviceGroup title={t.pciDevices} group={snapshot?.pci} />
    </main>
  );
}
