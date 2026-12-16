import { useEffect, useState, type KeyboardEvent } from "react";
import { clock } from "./format";
import { t } from "./i18n";
import { HardwareSummary } from "./Hardware";
import { Connection, Notice, PageHeader } from "./ui";
import { UsbStorage } from "./UsbStorage";
import "./devices.css";

export interface Device {
  id: string;
  bus: string;
  name?: string;
  manufacturer?: string;
  vendorId?: string;
  productId?: string;
  kind?: "display";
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
function matches(device: Device, query: string) {
  const text = [device.name, device.manufacturer, device.id, device.vendorId, device.productId]
    .join(" ")
    .toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .every((word) => text.includes(word));
}
function DeviceGroup({
  id,
  title,
  group,
  active,
  query,
}: {
  id: Bus;
  title: string;
  group?: Group;
  active: boolean;
  query: string;
}) {
  const status = group?.status ?? "loading";
  const all = group?.rows ?? [];
  const rows = query.trim() ? all.filter((d) => matches(d, query.trim())) : all;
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
        <Connection tone={status === "ready" ? "ok" : status === "loading" ? "idle" : "warn"}>
          {messages[status] ||
            (all.length ? all.length + " " + t.deviceCount : t.noDevices)}
          {stale && " · " + t.lastList}
        </Connection>
        {group?.updatedAt && (
          <small>
            {t.updated}{" "}
            <time dateTime={group.updatedAt}>{clock(group.updatedAt)}</time>
          </small>
        )}
      </div>
      {all.length > 0 && rows.length === 0 && <p className="empty">{t.noMatch}</p>}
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
  const [query, setQuery] = useState("");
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
      <PageHeader title={t.devices}>
        <small>{t.deviceInterval}</small>
      </PageHeader>
      {offline && (
        <Notice role="status">
          {t.reconnecting}
          {snapshot && " · " + t.lastList}
        </Notice>
      )}
      <HardwareSummary
        gpus={
          snapshot && snapshot.pci.status !== "loading"
            ? snapshot.pci.rows.filter((d) => d.kind === "display")
            : undefined
        }
      />
      <UsbStorage />
      <label className="search">
        <span className="label-text">{t.searchDevices}</span>
        <input
          type="search"
          value={query}
          placeholder={t.searchPlaceholder}
          onChange={(e) => setQuery(e.target.value)}
        />
      </label>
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
                <span aria-hidden={!group || !!trouble}>
                  {group?.rows.length ?? "…"}
                  {trouble ? " !" : ""}
                </span>
                {!group && <span className="sr-only">{t.reading}</span>}
                {trouble && <span className="sr-only">{t.trouble}</span>}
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
          query={query}
        />
      ))}
    </main>
  );
}
