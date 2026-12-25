import { useId, useState } from "react";
import { change, json, useElevation } from "./Elevate";
import { fmt, t } from "./i18n";
import { usePoll } from "./poll";
import { notify } from "./toast";
import { Notice, PageHeader } from "./ui";
import "./lighting.css";

export interface LightSetting {
  action: "off" | "color" | "mode";
  color?: string;
  mode?: string;
}
interface Zone {
  name: string;
  leds: number;
  width?: number;
  height?: number;
  matrix?: number[];
}
export interface LightDevice {
  id: number;
  name: string;
  vendor: string;
  type: string;
  location: string;
  modes: string[];
  mode: string;
  zones: Zone[];
  colors: string[];
  tested: boolean;
  saved: LightSetting | null;
}
interface AlertLight {
  enabled: boolean;
  color: string;
  level: "critical" | "warning";
  showing: boolean;
}
interface Answer {
  available: boolean;
  devices: LightDevice[] | null;
  tested: string[];
  alert: AlertLight;
}

const types: Record<string, string> = {
  motherboard: t.rgbTypeMotherboard,
  dram: t.rgbTypeDram,
  gpu: t.rgbTypeGpu,
  cooler: t.rgbTypeCooler,
  ledstrip: t.rgbTypeStrip,
  case: t.rgbTypeCase,
};
export const lightErrors = {
  rgbUnavailable: t.rgbErrUnavailable,
  rgbUnsupported: t.rgbErrUnsupported,
  rgbFailed: t.rgbErrFailed,
  notFound: t.rgbErrGone,
  invalid: t.rgbErrInvalid,
  saveFailed: t.rgbErrSave,
};

/** What the lights show now, zone by zone, as OpenRGB last set them. */
function Preview({ device }: { device: LightDevice }) {
  let start = 0;
  return (
    <div className="rgb-preview" role="img" aria-label={fmt(t.rgbPreviewLabel, { name: device.name })}>
      {device.zones.map((zone, z) => {
        const colors = device.colors.slice(start, start + zone.leds);
        start += zone.leds;
        const grid = zone.width && zone.matrix ? zone.matrix.map((i) => (i < 0 ? null : colors[i])) : colors;
        return (
          <div key={z} className="rgb-zone">
            <span className="rgb-zone-name">{zone.name}</span>
            <div className={zone.width ? "rgb-leds matrix" : "rgb-leds"} style={zone.width ? { gridTemplateColumns: `repeat(${zone.width}, 14px)` } : undefined}>
              {grid.map((color, i) => (
                <span key={i} className={color ? "rgb-led" : "rgb-led gap"} style={color ? { background: color } : undefined} />
              ))}
            </div>
          </div>
        );
      })}
    </div>
  );
}

function savedText(s: LightSetting | null) {
  if (!s) return t.rgbSavedNone;
  if (s.action === "off") return t.rgbSavedOff;
  if (s.action === "color") return fmt(t.rgbSavedColor, { color: s.color ?? "" });
  return fmt(t.rgbSavedMode, { mode: s.mode ?? "" });
}

function DeviceCard({ device, apply }: { device: LightDevice; apply: (id: number, s: LightSetting) => Promise<void> }) {
  const id = useId();
  const [color, setColor] = useState(device.saved?.color ?? "#ffffff");
  const [mode, setMode] = useState(device.mode);
  const [busy, setBusy] = useState(false);
  const run = async (s: LightSetting) => {
    setBusy(true);
    await apply(device.id, s);
    setBusy(false);
  };
  return (
    <section className="card rgb-device" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{device.name}</h2>
        {device.tested ? <span className="badge">{t.rgbTested}</span> : <span className="badge rgb-untested">{t.rgbUntested}</span>}
      </div>
      <div className="card-body">
        <p className="rgb-meta">
          {[types[device.type] ?? t.rgbTypeOther, device.vendor, device.location].filter(Boolean).join(" · ")}
        </p>
        <Preview device={device} />
        <p className="rgb-meta">
          {fmt(t.rgbNow, { mode: device.mode || "—" })} · {savedText(device.saved)}
        </p>
        <div className="rgb-controls">
          <label className="rgb-color">
            {t.rgbColor}
            <input type="color" value={color} onChange={(e) => setColor(e.target.value)} />
          </label>
          <button disabled={busy} onClick={() => run({ action: "color", color })}>
            {t.rgbApplyColor}
          </button>
          <button disabled={busy} onClick={() => run({ action: "off" })}>
            {t.rgbOff}
          </button>
          <label className="rgb-mode">
            {t.rgbMode}
            <select value={mode} onChange={(e) => setMode(e.target.value)}>
              {device.modes.map((m) => (
                <option key={m}>{m}</option>
              ))}
            </select>
          </label>
          <button disabled={busy || !mode} onClick={() => run({ action: "mode", mode })}>
            {t.rgbApplyMode}
          </button>
        </div>
      </div>
    </section>
  );
}

/** All lights turn one colour while an alert is active, and back when it ends. */
function AlertCard({ alert, save }: { alert: AlertLight; save: (a: Omit<AlertLight, "showing">) => Promise<void> }) {
  const id = useId();
  const [enabled, setEnabled] = useState(alert.enabled);
  const [color, setColor] = useState(alert.color || "#ff0000");
  const [level, setLevel] = useState(alert.level || "critical");
  const [busy, setBusy] = useState(false);
  return (
    <section className="card rgb-alert" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.rgbAlertTitle}</h2>
        {alert.showing && <span className="badge">{t.rgbAlertShowing}</span>}
      </div>
      <form
        className="card-body rgb-alert-form"
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          await save({ enabled, color, level });
          setBusy(false);
        }}
      >
        <p>{t.rgbAlertIntro}</p>
        <label className="check">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
          {t.rgbAlertEnable}
        </label>
        <label>
          {t.rgbColor}
          <input type="color" value={color} onChange={(e) => setColor(e.target.value)} />
        </label>
        <label>
          {t.rgbAlertLevel}
          <select value={level} onChange={(e) => setLevel(e.target.value as AlertLight["level"])}>
            <option value="critical">{t.rgbAlertCritical}</option>
            <option value="warning">{t.rgbAlertWarning}</option>
          </select>
        </label>
        <button className="primary" disabled={busy}>
          {t.rgbAlertSave}
        </button>
      </form>
    </section>
  );
}

function Support({ tested }: { tested: string[] }) {
  return (
    <details className="card rgb-support">
      <summary>{t.rgbSupportTitle}</summary>
      <div className="card-body">
        <p>{t.rgbSupportIntro}</p>
        <table className="prose">
          <thead>
            <tr>
              <th>{t.rgbSupportKind}</th>
              <th>{t.rgbSupportWhat}</th>
            </tr>
          </thead>
          <tbody>
            <tr>
              <td>{t.rgbSupportTested}</td>
              <td>{tested.join(t.listSeparator)}</td>
            </tr>
            <tr>
              <td>{t.rgbTypeDram}</td>
              <td>{t.rgbVendorsDram}</td>
            </tr>
            <tr>
              <td>{t.rgbTypeCooler}</td>
              <td>{t.rgbVendorsCooler}</td>
            </tr>
            <tr>
              <td>{t.rgbTypeMotherboard}</td>
              <td>{t.rgbVendorsBoard}</td>
            </tr>
          </tbody>
        </table>
        <p>
          <a href="https://openrgb.org/devices.html" target="_blank" rel="noreferrer">
            {t.rgbSupportList}
          </a>
        </p>
      </div>
    </details>
  );
}

/** Experimental: the host's RGB lights, through an OpenRGB server on this host. */
export function Lighting() {
  const { data, failed, reload } = usePoll<Answer>("/api/v1/rgb", 5000);
  const { send, dialog } = useElevation();
  const apply = async (id: number, s: LightSetting) => {
    const result = await change(send, `/api/v1/rgb/${id}`, json("PUT", s), lightErrors, t.rgbDone);
    if (result.message.text) notify(result.message.text, result.message.failed);
    await reload();
  };
  const saveAlert = async (a: Omit<AlertLight, "showing">) => {
    const result = await change(send, "/api/v1/rgb/alert", json("PUT", a), lightErrors, t.rgbAlertSaved);
    if (result.message.text) notify(result.message.text, result.message.failed);
    await reload();
  };
  return (
    <main id="lighting" tabIndex={-1}>
      <PageHeader title={t.lighting} status={<span className="badge">{t.experimental}</span>} />
      <Notice>{t.rgbIntro}</Notice>
      {!data && <Notice role="status">{failed ? t.apiError : t.rgbLoading}</Notice>}
      {data && !data.available && (
        <section className="card rgb-setup">
          <div className="card-body">
            <p>{t.rgbSetup}</p>
            <pre>
              <code>{"sudo QT_QPA_PLATFORM=offscreen openrgb --server --server-host 127.0.0.1"}</code>
            </pre>
            <p>{t.rgbSetupMore}</p>
          </div>
        </section>
      )}
      {data?.available && !data.devices?.length && <Notice>{t.rgbNone}</Notice>}
      {data?.devices?.map((d) => <DeviceCard key={d.id + d.name} device={d} apply={apply} />)}
      {data?.available && !!data.devices?.length && <AlertCard alert={data.alert} save={saveAlert} />}
      {data && <Support tested={data.tested} />}
      {dialog}
    </main>
  );
}
