import { useCallback, useEffect, useState } from "react";
import { Confirm } from "./Confirm";
import { stateLabels, useInventory, type Machine } from "./Inventory";
import { fmt, t } from "./i18n";
import { call, diskTaskEnd, manageError, useImages, useManage, type Capabilities, type ImageInfo } from "./manageApi";
import { networkLabels } from "./NewVM";
import { Notice, PageHeader } from "./ui";
import { Outcome, type Report } from "./toast";
import { setPageTitle } from "./panelTitle";
import "./manage.css";

export interface Config {
  cpu: number;
  memoryMiB: number;
  firmware: string;
  disks: { slot: string; file: string; sizeBytes: number }[];
  cds: { slot: string; image: string }[];
  nics: { slot: string; type: string; model: string; vmnet: string; mac: string }[];
  options: Record<string, string>;
  optionTable: { id: string; values: string[]; default: string; needEfi?: boolean }[];
  buses: string[];
  nicModels: string[];
}
interface Change {
  op: string;
  name?: string;
  slot?: string;
  type?: string;
  image?: string;
  value?: number;
  sizeGiB?: number;
}

/** Loads the hardware of one VM; reload() reads it again after a change. */
export function useConfig(id: string) {
  const [config, setConfig] = useState<Config | null>(null);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let active = true;
    void (async () => {
      const result = await call<Config>("GET", "/api/v1/vms/" + encodeURIComponent(id) + "/config");
      if (!active) return;
      setError(result.error);
      if (result.ok) setConfig(result.data);
    })();
    return () => {
      active = false;
    };
  }, [id, revision]);
  return { config, error, reload: useCallback(() => setRevision((n) => n + 1), []) };
}

const gib = (bytes: number) => Math.round((bytes / 2 ** 30) * 10) / 10;
const baseName = (path: string) => path.split(/[\\/]/).pop() ?? path;

interface Draft {
  cpu: number;
  memoryMiB: number;
  removed: string[];
  grow: Record<string, number>;
  cd: Record<string, string>; // slot -> "keep", "" or an image name
  nic: Record<string, string>; // slot -> network type
  addDisks: number[];
  addCDs: string[];
  addNICs: string[];
  name: string;
  options: Record<string, string>; // option id -> value
  nicModel: Record<string, string>;
  nicVMnet: Record<string, string>;
  nicMAC: Record<string, string>;
  addDiskBus: string[];
}
const macPattern = /^00:50:56:[0-3][0-9a-f]:[0-9a-f]{2}:[0-9a-f]{2}$/i;
const vmnetPattern = /^vmnet\d{1,3}$/i;
/** Text for an option's value; numbers carry their unit. */
function optionValue(id: string, value: string) {
  if (value === "on") return t.optOn;
  if (value === "off") return t.optOff;
  if (value === "default") return t.optDefault;
  if (id === "firmware") return value === "efi" ? t.fwEfi : t.fwBios;
  if (id === "graphicsMemory") return value + " MiB";
  if (id === "bootDelay") return fmt(t.optSeconds, { n: value });
  if (id === "usb") return "USB " + value;
  return value;
}
const optionLabel = (id: string) => (t as Record<string, string>)["opt_" + id] ?? id;
const badName = /[\\/:*?"<>|\u0000-\u001f]/;
const fresh = (c: Config, name: string): Draft => ({
  name,
  options: {},
  nicModel: {},
  nicVMnet: {},
  nicMAC: {},
  addDiskBus: [],
  cpu: c.cpu,
  memoryMiB: c.memoryMiB,
  removed: [],
  grow: {},
  cd: {},
  nic: {},
  addDisks: [],
  addCDs: [],
  addNICs: [],
});

function changesOf(c: Config, d: Draft, name: string): Change[] {
  const out: Change[] = d.name.trim() !== name ? [{ op: "rename", name: d.name.trim() }] : [];
  // Firmware comes first in the table, so secure boot is set after it.
  for (const o of c.optionTable) {
    const value = d.options[o.id];
    if (value !== undefined && value !== c.options[o.id]) out.push({ op: "option", slot: o.id, type: value });
  }
  out.push(...d.removed.map((slot) => ({ op: "remove", slot })));
  if (d.cpu !== c.cpu) out.push({ op: "cpu", value: d.cpu });
  if (d.memoryMiB !== c.memoryMiB) out.push({ op: "memory", value: d.memoryMiB });
  for (const [slot, size] of Object.entries(d.grow))
    if (!d.removed.includes(slot) && size > 0) out.push({ op: "growDisk", slot, sizeGiB: size });
  for (const [slot, image] of Object.entries(d.cd))
    if (!d.removed.includes(slot) && image !== "keep") out.push({ op: "setCD", slot, image });
  for (const [slot, type] of Object.entries(d.nic))
    if (!d.removed.includes(slot) && type !== "custom" && type !== c.nics.find((n) => n.slot === slot)?.type) out.push({ op: "setNIC", slot, type });
  for (const n of c.nics) {
    if (d.removed.includes(n.slot)) continue;
    const type = d.nic[n.slot] ?? n.type;
    const vmnet = d.nicVMnet[n.slot] ?? n.vmnet;
    if (type === "custom" && (vmnet !== n.vmnet || n.type !== "custom")) out.push({ op: "nicVMnet", slot: n.slot, name: vmnet });
    if (d.nicModel[n.slot] !== undefined && d.nicModel[n.slot] !== n.model) out.push({ op: "nicModel", slot: n.slot, type: d.nicModel[n.slot] });
    if (d.nicMAC[n.slot] !== undefined && d.nicMAC[n.slot].trim() !== n.mac) out.push({ op: "nicMAC", slot: n.slot, name: d.nicMAC[n.slot].trim() });
  }
  d.addDisks.forEach((sizeGiB, i) => out.push({ op: "addDisk", sizeGiB, type: d.addDiskBus[i] ?? "scsi" }));
  d.addCDs.forEach((image) => out.push({ op: "addCD", image }));
  d.addNICs.forEach((type) => out.push({ op: "addNIC", type }));
  return out;
}

function describe(c: Change, config: Config, name: string) {
  switch (c.op) {
    case "rename":
      return fmt(t.editDoRename, { from: name, to: c.name ?? "" });
    case "option":
      return fmt(t.editDoOption, { name: optionLabel(c.slot ?? ""), value: optionValue(c.slot ?? "", c.type ?? "") });
    case "nicModel":
      return fmt(t.editDoNICModel, { slot: c.slot ?? "", model: c.type ?? "" });
    case "nicVMnet":
      return fmt(t.editDoNICVMnet, { slot: c.slot ?? "", vmnet: c.name ?? "" });
    case "nicMAC":
      return fmt(t.editDoNICMAC, { slot: c.slot ?? "", mac: c.name || t.editMACAuto });
    case "cpu":
      return fmt(t.editDoCpu, { from: config.cpu, to: c.value ?? 0 });
    case "memory":
      return fmt(t.editDoMemory, { from: config.memoryMiB, to: c.value ?? 0 });
    case "addDisk":
      return fmt(t.editDoAddDisk, { size: c.sizeGiB ?? 0 }) + " · " + (c.type ?? "scsi").toUpperCase();
    case "growDisk":
      return fmt(t.editDoGrow, { slot: c.slot ?? "", size: c.sizeGiB ?? 0 });
    case "remove":
      return fmt(t.editDoRemove, { slot: c.slot ?? "" });
    case "addCD":
      return fmt(t.editDoAddCD, { image: c.image || t.cdEmpty });
    case "setCD":
      return fmt(t.editDoSetCD, { slot: c.slot ?? "", image: c.image || t.cdEmpty });
    case "addNIC":
      return fmt(t.editDoAddNIC, { type: networkLabels[c.type ?? ""] ?? "" });
    default:
      return fmt(t.editDoSetNIC, { slot: c.slot ?? "", type: networkLabels[c.type ?? ""] ?? "" });
  }
}

function ImageSelect({ id, label, value, current, images, onChange }: { id: string; label: string; value: string; current: string; images: ImageInfo[]; onChange: (v: string) => void }) {
  const now = current ? baseName(current) : "";
  return (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      <select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="keep">{now ? fmt(t.cdCurrent, { name: now }) : t.cdEmpty}</option>
        {now && <option value="">{t.cdEmpty}</option>}
        {images
          .filter((i) => i.name !== now)
          .map((i) => (
            <option key={i.name} value={i.name}>
              {i.name}
            </option>
          ))}
      </select>
    </div>
  );
}

function Editor({ vm, config, caps, reload }: { vm: Machine; config: Config; caps: Capabilities; reload: () => void }) {
  const [draft, setDraft] = useState(() => fresh(config, vm.name));
  // A fresh read of the hardware replaces whatever was staged.
  useEffect(() => setDraft(fresh(config, vm.name)), [config, vm.name]);
  const [asking, setAsking] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const { images } = useImages();
  const library = images ?? [];
  const locked = vm.power !== "poweredOff";
  const changes = changesOf(config, draft, vm.name);
  const name = draft.name.trim();
  const nameBad = !name || name.length > 60 || badName.test(name) || name.endsWith(".");
  const patch = (p: Partial<Draft>) => setDraft((d) => ({ ...d, ...p }));
  const toggle = (slot: string) =>
    patch({ removed: draft.removed.includes(slot) ? draft.removed.filter((s) => s !== slot) : [...draft.removed, slot] });
  const cpuBad = !Number.isInteger(draft.cpu) || draft.cpu < 1 || draft.cpu > caps.maxCpu;
  const memBad = !Number.isInteger(draft.memoryMiB) || draft.memoryMiB < caps.minMemoryMiB || draft.memoryMiB > caps.maxMemoryMiB || draft.memoryMiB % 4 !== 0;
  const growBad = config.disks.some((d) => {
    const size = draft.grow[d.slot];
    return size !== undefined && !draft.removed.includes(d.slot) && (!(size > gib(d.sizeBytes)) || size > caps.maxDiskGiB);
  });
  const addBad = draft.addDisks.some((s) => !Number.isInteger(s) || s < 1 || s > caps.maxDiskGiB);
  const nicBad = config.nics.some(
    (n) =>
      !draft.removed.includes(n.slot) &&
      (((draft.nic[n.slot] ?? n.type) === "custom" && !vmnetPattern.test(draft.nicVMnet[n.slot] ?? n.vmnet)) ||
        (draft.nicMAC[n.slot] !== undefined && draft.nicMAC[n.slot].trim() !== "" && !macPattern.test(draft.nicMAC[n.slot].trim()))),
  );
  const firmware = draft.options.firmware ?? config.options.firmware;
  const invalid = cpuBad || memBad || growBad || addBad || nameBad || nicBad;

  async function apply() {
    setAsking(false);
    setBusy(true);
    setMessage({ text: t.editApplying, failed: false, busy: true });
    const result = await call<{ result?: string }>("POST", "/api/v1/vms/" + encodeURIComponent(vm.id) + "/config", { confirm: vm.protected ? vm.name : "", changes });
    let error = result.error;
    if (result.data.result === "started") {
      setMessage({ text: fmt(t.maintWorking, { action: t.maintGrow }), failed: false, busy: true });
      error = await diskTaskEnd(vm.id);
    }
    setBusy(false);
    if (!error) {
      setMessage({ text: t.editApplied, failed: false });
      reload();
    } else setMessage({ text: manageError(error), failed: true });
  }

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        setAsking(true);
      }}
    >
      {locked && <Notice role="status">{fmt(t.editLocked, { state: stateLabels[vm.power] ?? vm.power })}</Notice>}
      <fieldset className="edit-set" disabled={locked || busy}>
        <section className="card" aria-labelledby="ed-name">
          <div className="listHead">
            <h2 id="ed-name">{t.editName}</h2>
          </div>
          <div className="form-body">
            <div className="field">
              <label htmlFor="ed-name-v">{t.editNameLabel}</label>
              <input
                id="ed-name-v"
                maxLength={60}
                value={draft.name}
                disabled={vm.protected}
                aria-invalid={nameBad || undefined}
                aria-describedby="ed-name-hint"
                onChange={(e) => patch({ name: e.target.value })}
              />
              <small id="ed-name-hint">{vm.protected ? t.editNameProtected : t.editNameHint}</small>
              {nameBad && <p className="field-error" role="alert">{t.wizNameInvalid}</p>}
            </div>
          </div>
        </section>

        <section className="card" aria-labelledby="ed-cpu">
          <div className="listHead">
            <h2 id="ed-cpu">{t.editProcessor}</h2>
          </div>
          <div className="form-body two">
            <div className="field">
              <label htmlFor="ed-cpu-n">{t.wizCpu}</label>
              <input id="ed-cpu-n" type="number" min={1} max={caps.maxCpu} value={Number.isNaN(draft.cpu) ? "" : draft.cpu} aria-invalid={cpuBad || undefined} onChange={(e) => patch({ cpu: e.target.valueAsNumber })} />
              {cpuBad && <p className="field-error" role="alert">{fmt(t.wizRange, { min: 1, max: caps.maxCpu })}</p>}
            </div>
            <div className="field">
              <label htmlFor="ed-mem-n">{t.wizMemory}</label>
              <input id="ed-mem-n" type="number" step={4} min={caps.minMemoryMiB} max={caps.maxMemoryMiB} value={Number.isNaN(draft.memoryMiB) ? "" : draft.memoryMiB} aria-invalid={memBad || undefined} onChange={(e) => patch({ memoryMiB: e.target.valueAsNumber })} />
              {memBad && <p className="field-error" role="alert">{fmt(t.wizMemoryRange, { min: caps.minMemoryMiB, max: caps.maxMemoryMiB })}</p>}
            </div>
          </div>
        </section>

        <section className="card" aria-labelledby="ed-disks">
          <div className="listHead">
            <h2 id="ed-disks">{t.editDisks}</h2>
            <button type="button" onClick={() => patch({ addDisks: [...draft.addDisks, 20] })}>{t.editAddDisk}</button>
          </div>
          <ul className="hw-devices">
            {config.disks.map((d) => {
              const gone = draft.removed.includes(d.slot);
              const size = draft.grow[d.slot];
              return (
                <li key={d.slot} className={gone ? "gone" : ""}>
                  <div className="dev-name">
                    <strong>{d.slot}</strong> <code>{d.file}</code>
                    <small>{d.sizeBytes ? gib(d.sizeBytes) + " GiB" : t.editSizeUnknown}</small>
                  </div>
                  {!gone && (
                    <div className="field inline">
                      <label htmlFor={"grow-" + d.slot}>{t.editGrowTo}</label>
                      <input id={"grow-" + d.slot} type="number" min={1} max={caps.maxDiskGiB} placeholder={d.sizeBytes ? String(gib(d.sizeBytes)) : ""} value={size === undefined || Number.isNaN(size) ? "" : size} onChange={(e) => {
                        const next = { ...draft.grow };
                        if (e.target.value === "") delete next[d.slot];
                        else next[d.slot] = e.target.valueAsNumber;
                        patch({ grow: next });
                      }} aria-invalid={(size !== undefined && !(size > gib(d.sizeBytes))) || undefined} />
                      <small>GiB</small>
                    </div>
                  )}
                  <button type="button" className={gone ? "" : "caution"} onClick={() => toggle(d.slot)}>{gone ? t.editUndo : t.editRemove}</button>
                  {gone && <small className="dev-note">{t.editDiskKept}</small>}
                </li>
              );
            })}
            {draft.addDisks.map((size, i) => (
              <li key={"new" + i} className="added">
                <div className="dev-name">
                  <span className="badge">{t.editNew}</span> {t.editNewDisk}
                </div>
                <div className="field inline">
                  <label htmlFor={"new-disk-" + i}>{t.wizDisk}</label>
                  <input id={"new-disk-" + i} type="number" min={1} max={caps.maxDiskGiB} value={Number.isNaN(size) ? "" : size} aria-invalid={!Number.isInteger(size) || size < 1 || size > caps.maxDiskGiB || undefined} onChange={(e) => patch({ addDisks: draft.addDisks.map((s, j) => (j === i ? e.target.valueAsNumber : s)) })} />
                  <small>GiB</small>
                </div>
                <div className="field inline">
                  <label htmlFor={"new-disk-bus-" + i}>{t.editBus}</label>
                  <select id={"new-disk-bus-" + i} value={draft.addDiskBus[i] ?? "scsi"} onChange={(e) => { const bus = [...draft.addDiskBus]; bus[i] = e.target.value; patch({ addDiskBus: bus }); }}>
                    {config.buses.map((b) => (<option key={b} value={b}>{b.toUpperCase()}</option>))}
                  </select>
                </div>
                <button type="button" onClick={() => patch({ addDisks: draft.addDisks.filter((_, j) => j !== i), addDiskBus: draft.addDiskBus.filter((_, j) => j !== i) })}>{t.editDrop}</button>
              </li>
            ))}
            {config.disks.length + draft.addDisks.length === 0 && <li className="empty">{t.editNoDisks}</li>}
          </ul>
          {growBad && <p className="field-error pad" role="alert">{t.editGrowInvalid}</p>}
          <small className="pad">{t.editGrowHint}</small>
        </section>

        <section className="card" aria-labelledby="ed-cds">
          <div className="listHead">
            <h2 id="ed-cds">{t.editCDs}</h2>
            <button type="button" onClick={() => patch({ addCDs: [...draft.addCDs, ""] })}>{t.editAddCD}</button>
          </div>
          <ul className="hw-devices">
            {config.cds.map((d) => {
              const gone = draft.removed.includes(d.slot);
              return (
                <li key={d.slot} className={gone ? "gone" : ""}>
                  <div className="dev-name"><strong>{d.slot}</strong></div>
                  {!gone && <ImageSelect id={"cd-" + d.slot} label={t.cdImage} value={draft.cd[d.slot] ?? "keep"} current={d.image} images={library} onChange={(v) => patch({ cd: { ...draft.cd, [d.slot]: v } })} />}
                  <button type="button" className={gone ? "" : "caution"} onClick={() => toggle(d.slot)}>{gone ? t.editUndo : t.editRemove}</button>
                </li>
              );
            })}
            {draft.addCDs.map((image, i) => (
              <li key={"cd" + i} className="added">
                <div className="dev-name"><span className="badge">{t.editNew}</span> {t.editNewCD}</div>
                <ImageSelect id={"new-cd-" + i} label={t.cdImage} value={image === "" ? "keep" : image} current="" images={library} onChange={(v) => patch({ addCDs: draft.addCDs.map((s, j) => (j === i ? (v === "keep" ? "" : v) : s)) })} />
                <button type="button" onClick={() => patch({ addCDs: draft.addCDs.filter((_, j) => j !== i) })}>{t.editDrop}</button>
              </li>
            ))}
            {config.cds.length + draft.addCDs.length === 0 && <li className="empty">{t.editNoCDs}</li>}
          </ul>
          <small className="pad">{fmt(t.editImagesHint, { dir: caps.imagesDir })} <a href="/images">{t.images}</a></small>
        </section>

        <section className="card" aria-labelledby="ed-nics">
          <div className="listHead">
            <h2 id="ed-nics">{t.editNICs}</h2>
            <button type="button" onClick={() => patch({ addNICs: [...draft.addNICs, "nat"] })}>{t.editAddNIC}</button>
          </div>
          <ul className="hw-devices">
            {config.nics.map((n) => {
              const gone = draft.removed.includes(n.slot);
              return (
                <li key={n.slot} className={gone ? "gone" : ""}>
                  <div className="dev-name"><strong>{n.slot}</strong></div>
                  {!gone && (
                    <div className="field inline">
                      <label htmlFor={"nic-" + n.slot}>{t.wizNetwork}</label>
                      <select id={"nic-" + n.slot} value={draft.nic[n.slot] ?? n.type} onChange={(e) => patch({ nic: { ...draft.nic, [n.slot]: e.target.value } })}>
                        {Object.entries(networkLabels).map(([key, label]) => (<option key={key} value={key}>{label}</option>))}
                        <option value="custom">{t.netCustom}</option>
                        {!networkLabels[n.type] && n.type !== "custom" && <option value={n.type}>{n.type}</option>}
                      </select>
                    </div>
                  )}
                  {!gone && (draft.nic[n.slot] ?? n.type) === "custom" && (
                    <div className="field inline">
                      <label htmlFor={"vmnet-" + n.slot}>{t.editVMnet}</label>
                      <input id={"vmnet-" + n.slot} className="short" spellCheck={false} placeholder="VMnet2" value={draft.nicVMnet[n.slot] ?? n.vmnet} aria-invalid={!vmnetPattern.test(draft.nicVMnet[n.slot] ?? n.vmnet) || undefined} onChange={(e) => patch({ nicVMnet: { ...draft.nicVMnet, [n.slot]: e.target.value } })} />
                    </div>
                  )}
                  {!gone && (
                    <div className="field inline">
                      <label htmlFor={"model-" + n.slot}>{t.editNICModel}</label>
                      <select id={"model-" + n.slot} value={draft.nicModel[n.slot] ?? n.model} onChange={(e) => patch({ nicModel: { ...draft.nicModel, [n.slot]: e.target.value } })}>
                        {!config.nicModels.includes(n.model) && <option value={n.model}>{n.model || t.optDefault}</option>}
                        {config.nicModels.map((m) => (<option key={m} value={m}>{m}</option>))}
                      </select>
                    </div>
                  )}
                  {!gone && (
                    <div className="field inline">
                      <label htmlFor={"mac-" + n.slot}>{t.editMAC}</label>
                      <input id={"mac-" + n.slot} className="mac-input" spellCheck={false} placeholder={t.editMACAuto} value={draft.nicMAC[n.slot] ?? n.mac} aria-invalid={((v) => v !== "" && !macPattern.test(v))((draft.nicMAC[n.slot] ?? n.mac).trim()) || undefined} aria-describedby="mac-hint" onChange={(e) => patch({ nicMAC: { ...draft.nicMAC, [n.slot]: e.target.value } })} />
                    </div>
                  )}
                  <button type="button" className={gone ? "" : "caution"} onClick={() => toggle(n.slot)}>{gone ? t.editUndo : t.editRemove}</button>
                </li>
              );
            })}
            {draft.addNICs.map((type, i) => (
              <li key={"nic" + i} className="added">
                <div className="dev-name"><span className="badge">{t.editNew}</span> {t.editNewNIC}</div>
                <div className="field inline">
                  <label htmlFor={"new-nic-" + i}>{t.wizNetwork}</label>
                  <select id={"new-nic-" + i} value={type} onChange={(e) => patch({ addNICs: draft.addNICs.map((s, j) => (j === i ? e.target.value : s)) })}>
                    {Object.entries(networkLabels).map(([key, label]) => (<option key={key} value={key}>{label}</option>))}
                  </select>
                </div>
                <button type="button" onClick={() => patch({ addNICs: draft.addNICs.filter((_, j) => j !== i) })}>{t.editDrop}</button>
              </li>
            ))}
            {config.nics.length + draft.addNICs.length === 0 && <li className="empty">{t.editNoNICs}</li>}
          </ul>
          {config.nics.length > 0 && <small id="mac-hint" className="hw-hint">{t.editMACHint}</small>}
        </section>

        <section className="card" aria-labelledby="ed-advanced">
          <div className="listHead">
            <h2 id="ed-advanced">{t.editAdvanced}</h2>
          </div>
          <div className="form-body two">
            {config.optionTable.map((o) => {
              const off = !!o.needEfi && firmware !== "efi";
              return (
                <div className="field" key={o.id}>
                  <label htmlFor={"opt-" + o.id}>{optionLabel(o.id)}</label>
                  <select id={"opt-" + o.id} value={off ? o.default : (draft.options[o.id] ?? config.options[o.id])} disabled={off} aria-describedby={"opt-" + o.id + "-hint"} onChange={(e) => patch({ options: { ...draft.options, [o.id]: e.target.value } })}>
                    {!o.values.includes(config.options[o.id]) && <option value={config.options[o.id]}>{config.options[o.id]}</option>}
                    {o.values.map((v) => (<option key={v} value={v}>{optionValue(o.id, v)}</option>))}
                  </select>
                  <small id={"opt-" + o.id + "-hint"}>{off ? t.optNeedEfi : ((t as Record<string, string>)["optHint_" + o.id] ?? "")}</small>
                </div>
              );
            })}
          </div>
        </section>
      </fieldset>

      <div className="apply-bar">
        <span>{changes.length ? fmt(t.editPending, { n: changes.length }) : t.editNoChanges}</span>
        <div className="buttons">
          <button type="button" disabled={!changes.length || busy} onClick={() => setDraft(fresh(config, vm.name))}>{t.editDiscard}</button>
          <button type="submit" className="primary" disabled={locked || busy || !changes.length || invalid}>{t.editApply}</button>
        </div>
        <Outcome report={message} className="result" />
      </div>
      {asking && (
        <Confirm title={t.editApply + " · " + vm.name} name={vm.protected ? vm.name : undefined} label={t.editApply} onYes={() => void apply()} onNo={() => setAsking(false)}>
          {vm.protected && <p className="notice">{t.protectedWarn}</p>}
          <ul className="change-list">
            {changes.map((c, i) => (<li key={i}>{describe(c, config, vm.name)}</li>))}
          </ul>
          {changes.some((c) => c.op === "remove") && <p>{t.editRemoveWarn}</p>}
        </Confirm>
      )}
    </form>
  );
}

export function VMEdit({ id }: { id: string }) {
  const { snapshot, status } = useInventory();
  const caps = useManage();
  const vm = snapshot?.vms.find((v) => v.id === id);
  const { config, error, reload } = useConfig(id);
  useEffect(() => {
    if (vm) setPageTitle(t.editTitle, vm.name);
  }, [vm]);
  return (
    <main id="vm-edit" tabIndex={-1}>
      <a className="back" href={"/vms/" + encodeURIComponent(id)}>
        ‹ {t.editBack}
      </a>
      <PageHeader title={vm ? fmt(t.editHeading, { name: vm.name }) : t.editTitle} />
      {!snapshot ? (
        <p className="empty">{status === "loading" ? t.loading : t[status]}</p>
      ) : !vm ? (
        <Notice>{t.vmMissing}</Notice>
      ) : caps === null ? (
        <Notice>{t.mgUnavailablePanel}</Notice>
      ) : error && !config ? (
        <Notice role="status">{manageError(error)}</Notice>
      ) : !config || !caps ? (
        <p className="empty">{t.loading}</p>
      ) : (
        <Editor vm={vm} config={config} caps={caps} reload={reload} />
      )}
    </main>
  );
}
