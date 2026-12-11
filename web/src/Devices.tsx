import { useEffect, useState, type KeyboardEvent } from "react";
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
type Bus = "usb" | "pci";
const buses: { key: Bus; title: string }[] = [
  { key: "usb", title: t.usbDevices },
  { key: "pci", title: t.pciDevices },
];
function DeviceGroup({
  id,
  title,
  group,
  active,
}: {
  id: Bus;
  title: string;
  group?: Group;
  active: boolean;
}) {
  const status = group?.status ?? "loading";
  const rows = group?.rows ?? [];
  const stale =
    !!group?.updatedAt && status !== "ready" && status !== "partial";
  return (
    <section
      className="panel device-group"
      role="tabpanel"
      id={"panel-" + id}
      aria-label={title}
      hidden={!active}
    >
      <div className="heading">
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
  const [active, setActive] = useState<Bus>("usb");
  function move(event: KeyboardEvent, index: number) {
    const step =
      event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0;
    if (!step) return;
    event.preventDefault();
    const next = buses[(index + step + buses.length) % buses.length].key;
    setActive(next);
    document.getElementById("tab-" + next)?.focus();
  }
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
      <div className="tabs" role="tablist" aria-label={t.devices}>
        {buses.map(({ key, title }, index) => {
          const group = snapshot?.[key];
          const trouble =
            group && group.status !== "ready" && group.status !== "loading";
          return (
            <button
              key={key}
              type="button"
              role="tab"
              id={"tab-" + key}
              aria-selected={active === key}
              aria-controls={"panel-" + key}
              tabIndex={active === key ? 0 : -1}
              onClick={() => setActive(key)}
              onKeyDown={(event) => move(event, index)}
            >
              {title}
              <span className={"count" + (trouble ? " warn" : "")}>
                {group?.rows.length ?? "…"}
                {trouble ? " !" : ""}
              </span>
            </button>
          );
        })}
      </div>
      {buses.map(({ key, title }) => (
        <DeviceGroup
          key={key}
          id={key}
          title={title}
          group={snapshot?.[key]}
          active={active === key}
        />
      ))}
    </main>
  );
}
