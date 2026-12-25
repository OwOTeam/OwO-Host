import { useId, useState, type FormEvent, type ReactNode } from "react";
import { adminChange, useAdmin } from "./adminApi";
import { HelperMissing, Modal } from "./adminUi";
import { Confirm } from "./Confirm";
import { change, json, useElevation, type Message, type Send } from "./Elevate";
import { endpoint, forwardFailure, forwardMessages, forwardName, type Forward } from "./Forwards";
import { fmt, t } from "./i18n";
import { stateLabels, stateTone, type Machine, type useInventory } from "./Inventory";
import { lightErrors, type LightDevice, type LightSetting } from "./Lighting";
import type { WakeDevice } from "./overviewLayout";
import { usePoll } from "./poll";
import { serviceStates, type Service } from "./Processes";
import { store, stored } from "./storage";
import { notify } from "./toast";
import { Dot, Notice } from "./ui";
import { PowerDialog, QuickAction, usePower, useTransition } from "./VMPower";

/* The cards of the overview that do something: the everyday action of another page, asked for and
   confirmed as there. */

const tell = ({ text, failed }: Message) => text && notify(text, failed);

export function Quick({ title, more, children }: { title: string; more?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <section className="card ov-quick" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{title}</h2>
        {more}
      </div>
      {children}
    </section>
  );
}

export function Line({ name, children, actions }: { name: ReactNode; children?: ReactNode; actions?: ReactNode }) {
  return (
    <li>
      <div>
        <strong>{name}</strong>
        {children}
      </div>
      {actions && <div className="ov-do">{actions}</div>}
    </li>
  );
}

export function State({ tone, text }: { tone: string; text: string }) {
  return (
    <span className={"pill " + tone}>
      <Dot />
      {text}
    </span>
  );
}

function MachineLine({ vm, operable, stale }: { vm: Machine; operable: boolean; stale: boolean }) {
  const { moving, start } = useTransition(vm.power);
  const power = usePower(vm, start);
  const page = "/vms/" + encodeURIComponent(vm.id);
  return (
    <Line
      name={<a href={page}>{vm.name}</a>}
      actions={
        operable && (
          <>
            {vm.power === "poweredOn" && (
              <a className="button" href={page + "/console"} aria-label={fmt(t.ovConsoleOf, { name: vm.name })}>
                {t.console}
              </a>
            )}
            <QuickAction power={power} stale={stale} />
            <PowerDialog power={power} />
          </>
        )
      }
    >
      <State tone={moving ? "hold" : (stateTone[vm.power] ?? "")} text={moving ? moving.label : (stateLabels[vm.power] ?? vm.power)} />
    </Line>
  );
}

export function PowerCard({ inventory }: { inventory: ReturnType<typeof useInventory> }) {
  const { snapshot, status } = inventory;
  const vms = snapshot?.updatedAt ? [...snapshot.vms].sort((a, b) => a.name.localeCompare(b.name)) : null;
  return (
    <Quick title={t.title} more={<a href="/vms">{t.ovAllVMs}</a>}>
      {!vms || !vms.length ? (
        <p className="empty">{vms ? t.ovNoVMs : t[status]}</p>
      ) : (
        <ul className="ov-list">
          {vms.map((vm) => (
            <MachineLine key={vm.id} vm={vm} operable={!!snapshot?.canOperate} stale={status !== "connected" && status !== "partial"} />
          ))}
        </ul>
      )}
    </Quick>
  );
}

function ForwardLine({ forward: f, send, reload }: { forward: Forward; send: Send; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const name = forwardName(f);
  async function toggle() {
    setBusy(true);
    const { body, message } = await change(send, "/api/v1/forwards/" + f.id, json("PUT", { enabled: !f.enabled }), forwardMessages, fmt(f.enabled ? t.fwdDisabled : t.fwdEnabled, { name }));
    tell(message.failed && body.error ? { ...message, text: forwardFailure(body.error, body.process) } : message);
    await reload();
    setBusy(false);
  }
  const label = f.enabled ? t.fwdDisable : t.fwdEnable;
  return (
    <Line
      name={name}
      actions={
        <button type="button" disabled={busy} aria-label={label + " " + name} onClick={() => void toggle()}>
          {label}
        </button>
      }
    >
      <State tone={!f.enabled ? "" : f.listenCode ? "hold" : "on"} text={!f.enabled ? t.fwdOff : f.listenCode ? t.fwdListenFailed : t.fwdListening} />
      <small>
        {f.protocol.toUpperCase()} {f.listenPort} → {endpoint(f.targetIp, f.targetPort)}
      </small>
    </Line>
  );
}

export function ForwardsCard() {
  const { data, failed, reload } = usePoll<{ forwards: Forward[] }>("/api/v1/forwards", 5000);
  const { send, dialog } = useElevation();
  return (
    <Quick title={t.forwards} more={<a href="/forwards">{t.ovAllForwards}</a>}>
      {data && failed && <Notice role="status">{t.fwdStale}</Notice>}
      {!data?.forwards.length ? (
        <p className="empty">{data ? t.ovNoForwards : failed ? t.apiError : t.collecting}</p>
      ) : (
        <ul className="ov-list">
          {data.forwards.map((f) => (
            <ForwardLine key={f.id} forward={f} send={send} reload={reload} />
          ))}
        </ul>
      )}
      {dialog}
    </Quick>
  );
}

function ServiceLine({ service: s, send, reload }: { service: Service; send: Send; reload: () => Promise<void> }) {
  const [busy, setBusy] = useState(false);
  const [asking, setAsking] = useState(false);
  const [tone, state] = serviceStates[s.state];
  const active = s.state === "running" || s.state === "done" || s.state === "changing";
  const label = active ? t.svDoRestart : t.svDoStart;
  async function act() {
    setBusy(true);
    const { message } = await adminChange(send, "/services/" + encodeURIComponent(s.name), "POST", { action: active ? "restart" : "start" }, fmt(t.svDoneAction, { name: s.name, action: label }));
    tell(message);
    await reload();
    setBusy(false);
  }
  return (
    <Line
      name={s.name}
      actions={
        <button type="button" disabled={busy} aria-label={label + " " + s.name} onClick={() => (active ? setAsking(true) : void act())}>
          {label}
        </button>
      }
    >
      <State tone={tone} text={state} />
      {asking && (
        <Confirm
          title={fmt(t.svRestartTitle, { name: s.name })}
          label={label}
          onYes={() => {
            setAsking(false);
            void act();
          }}
          onNo={() => setAsking(false)}
        >
          <p>{t.svRestartBody}</p>
        </Confirm>
      )}
    </Line>
  );
}

export function ServicesCard() {
  const { data, state, reload } = useAdmin<{ services: Service[] }>("/services", 10000);
  const { send, dialog } = useElevation();
  const allowed = data?.services.filter((s) => s.allowed) ?? [];
  return (
    <Quick title={t.svTab} more={<a href="/processes#services">{t.ovAllServices}</a>}>
      {state === "off" || state === "error" ? (
        <HelperMissing code={state === "off" ? "agentOff" : "apiError"} />
      ) : !allowed.length ? (
        <p className="empty">{data ? t.ovNoServices : t.collecting}</p>
      ) : (
        <ul className="ov-list">
          {allowed.map((s) => (
            <ServiceLine key={s.name} service={s} send={send} reload={reload} />
          ))}
        </ul>
      )}
      {dialog}
    </Quick>
  );
}

const isOff = (d: LightDevice) => d.saved?.action === "off" || d.mode.toLowerCase() === "off";
/** What a light showed before it was turned off here, so that turning it on brings it back. */
const beforeKey = (d: LightDevice) => "owo-light-before:" + d.id + ":" + d.name;
function before(d: LightDevice): LightSetting {
  try {
    const last = JSON.parse(stored(beforeKey(d)) ?? "");
    if (last.action === "color" || last.action === "mode") return last;
  } catch {
    /* Nothing remembered. */
  }
  return { action: "color", color: "#ffffff" };
}
/** The saved setting, the effect of its own, or the colour it shows. */
function now(d: LightDevice): LightSetting {
  if (d.saved) return d.saved;
  if (d.mode && !["direct", "static"].includes(d.mode.toLowerCase())) return { action: "mode", mode: d.mode };
  return { action: "color", color: d.colors.find((c) => c !== "#000000") ?? "#ffffff" };
}

export function LightsCard() {
  const { data, failed, reload } = usePoll<{ available: boolean; devices: LightDevice[] | null }>("/api/v1/rgb", 5000);
  const { send, dialog } = useElevation();
  const [busy, setBusy] = useState(false);
  const devices = data?.devices ?? [];
  async function apply(list: LightDevice[], on: boolean) {
    setBusy(true);
    for (const d of list) {
      const setting: LightSetting = on ? before(d) : { action: "off" };
      const last = now(d);
      const { ok, message } = await change(send, `/api/v1/rgb/${d.id}`, json("PUT", setting), lightErrors, t.rgbDone);
      if (ok && !on) store(beforeKey(d), JSON.stringify(last));
      tell(message);
      if (!ok) break;
    }
    await reload();
    setBusy(false);
  }
  const line = (name: string, list: LightDevice[]) => {
    const dark = list.every(isOff);
    const label = dark ? t.ovLightOn : t.rgbOff;
    return (
      <Line
        key={name + list[0].id}
        name={name}
        actions={
          <button type="button" disabled={busy} aria-label={label + " " + name} onClick={() => void apply(dark ? list : list.filter((d) => !isOff(d)), dark)}>
            {label}
          </button>
        }
      >
        {(dark || list.length === 1) && <small>{dark ? t.ovLightOff : list[0].saved?.color && list[0].saved.action === "color" ? list[0].saved.color : fmt(t.ovLightMode, { mode: list[0].mode || "—" })}</small>}
      </Line>
    );
  };
  return (
    <Quick title={t.lighting} more={<a href="/lighting">{t.ovAllLights}</a>}>
      {!devices.length ? (
        <p className="empty">{!data ? (failed ? t.apiError : t.collecting) : data.available ? t.ovNoLights : t.rgbErrUnavailable}</p>
      ) : (
        <ul className="ov-list">
          {devices.length > 1 && line(t.ovEveryLight, devices)}
          {devices.map((d) => line(d.name, [d]))}
        </ul>
      )}
      {dialog}
    </Quick>
  );
}

const macForm = /^[0-9a-f]{2}([:-][0-9a-f]{2}){5}$/i;
const plain = (mac: string) => mac.toLowerCase().replaceAll("-", ":");

/** The account's own list of devices. save answers whether it was kept. */
function DevicesDialog({ devices, save, onClose }: { devices: WakeDevice[]; save: (list: WakeDevice[]) => Promise<boolean>; onClose: () => void }) {
  const id = useId();
  const [name, setName] = useState("");
  const [mac, setMac] = useState("");
  const [problem, setProblem] = useState("");
  const [removing, setRemoving] = useState<WakeDevice | null>(null);
  async function add(event: FormEvent) {
    event.preventDefault();
    const address = plain(mac.trim());
    if (!macForm.test(address)) return setProblem(t.ovDeviceMac);
    if (devices.some((d) => d.mac === address)) return setProblem(t.ovDeviceTwice);
    setProblem("");
    if (!(await save([...devices, { name: name.trim(), mac: address }]))) return setProblem(t.ovSaveFailed);
    notify(fmt(t.ovDeviceAdded, { name: name.trim() }));
    setName("");
    setMac("");
    document.getElementById(id + "name")?.focus();
  }
  async function remove(device: WakeDevice) {
    setRemoving(null);
    const ok = await save(devices.filter((d) => d !== device));
    notify(ok ? fmt(t.ovDeviceRemoved, { name: device.name }) : t.ovSaveFailed, !ok);
  }
  return (
    <Modal title={t.ovDevicesTitle} onClose={onClose}>
      <p>{t.ovDevicesHint}</p>
      {devices.length > 0 && (
        <ul className="ov-list">
          {devices.map((d) => (
            <Line
              key={d.mac}
              name={d.name}
              actions={
                <button type="button" className="caution" aria-label={t.netRemove + " " + d.name} onClick={() => setRemoving(d)}>
                  {t.netRemove}
                </button>
              }
            >
              <small>{d.mac}</small>
            </Line>
          ))}
        </ul>
      )}
      <form className="form-grid" onSubmit={add} aria-label={t.ovDeviceAdd}>
        <div className="field">
          <label htmlFor={id + "name"}>{t.ovDeviceName}</label>
          <input id={id + "name"} required maxLength={64} pattern=".*\S.*" autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="field">
          <label htmlFor={id + "mac"}>{t.scMac}</label>
          <input id={id + "mac"} required spellCheck={false} autoComplete="off" placeholder="aa:bb:cc:dd:ee:ff" aria-describedby={id + "problem"} value={mac} onChange={(e) => setMac(e.target.value)} />
        </div>
        <p id={id + "problem"} role="alert" className="warn wide">
          {problem}
        </p>
        <div className="buttons wide">
          <button className="primary">{t.ovDeviceAdd}</button>
        </div>
      </form>
      {removing && (
        <Confirm title={fmt(t.ovDeviceRemoveTitle, { name: removing.name })} label={t.netRemove} onYes={() => void remove(removing)} onNo={() => setRemoving(null)}>
          <p>{t.ovDeviceRemoveBody}</p>
        </Confirm>
      )}
    </Modal>
  );
}

export function WakeCard({ devices, save }: { devices: WakeDevice[]; save: (list: WakeDevice[]) => Promise<boolean> }) {
  const { send, dialog } = useElevation();
  const [busy, setBusy] = useState("");
  const [open, setOpen] = useState(false);
  async function wake({ name, mac }: WakeDevice) {
    setBusy(mac);
    tell((await change(send, "/api/v1/schedules/wake", json("POST", { mac }), { invalid: t.scErrInvalid, wakeFailed: t.scErrWake }, fmt(t.ovWoken, { name }))).message);
    setBusy("");
  }
  return (
    <Quick
      title={t.ovWake}
      more={
        <button type="button" onClick={() => setOpen(true)}>
          {t.ovDevices}
        </button>
      }
    >
      {!devices.length ? (
        <p className="empty">{t.ovNoDevices}</p>
      ) : (
        <ul className="ov-list">
          {devices.map((d) => (
            <Line
              key={d.mac}
              name={d.name}
              actions={
                <button type="button" disabled={busy === d.mac} aria-label={t.ovWakeNow + " " + d.name} onClick={() => void wake(d)}>
                  {t.ovWakeNow}
                </button>
              }
            />
          ))}
        </ul>
      )}
      {open && <DevicesDialog devices={devices} save={save} onClose={() => setOpen(false)} />}
      {dialog}
    </Quick>
  );
}
