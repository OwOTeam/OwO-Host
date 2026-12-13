import { useEffect, useRef, useState, type FormEvent } from "react";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { PlaceSelect, usePlaces } from "./places";
import { call, manageError, useImages, useManage, type Capabilities, type Guest } from "./manageApi";
import { Notice, PageHeader } from "./ui";
import "./manage.css";

const families = [
  ["windows", t.famWindows],
  ["linux", t.famLinux],
  ["bsd", t.famBsd],
  ["other", t.famOther],
] as const;
export const networkLabels: Record<string, string> = {
  nat: t.netNat,
  bridged: t.netBridged,
  hostonly: t.netHostOnly,
};

interface Plan {
  name: string;
  guest: string;
  firmware: string;
  cpu: number;
  memoryMiB: number;
  diskGiB: number;
  location: string;
  network: string;
  image: string;
}
const steps = [t.wizBasics, t.wizHardware, t.wizInstall, t.wizReview];
const badName = /[\\/:*?"<>|\u0000-\u001f]/;

/** Returns what is wrong with a step, keyed by field. */
function check(step: number, plan: Plan, caps: Capabilities) {
  const errors: Record<string, string> = {};
  if (step === 0) {
    if (!plan.name || plan.name !== plan.name.trim() || plan.name.length > 60 || badName.test(plan.name) || plan.name.endsWith("."))
      errors.name = t.wizNameInvalid;
    if (!plan.guest) errors.guest = t.wizRequired;
  }
  if (step === 1) {
    if (!Number.isInteger(plan.cpu) || plan.cpu < 1 || plan.cpu > caps.maxCpu)
      errors.cpu = fmt(t.wizRange, { min: 1, max: caps.maxCpu });
    if (!Number.isInteger(plan.memoryMiB) || plan.memoryMiB < caps.minMemoryMiB || plan.memoryMiB > caps.maxMemoryMiB || plan.memoryMiB % 4)
      errors.memory = fmt(t.wizMemoryRange, { min: caps.minMemoryMiB, max: caps.maxMemoryMiB });
    if (!Number.isInteger(plan.diskGiB) || plan.diskGiB < 1 || plan.diskGiB > caps.maxDiskGiB)
      errors.disk = fmt(t.wizRange, { min: 1, max: caps.maxDiskGiB });
  }
  return errors;
}

function Wizard({ caps }: { caps: Capabilities }) {
  const [step, setStep] = useState(0);
  const [plan, setPlan] = useState<Plan>({
    name: "",
    guest: "ubuntu-64",
    firmware: "efi",
    cpu: 2,
    memoryMiB: 4096,
    diskGiB: 40,
    network: "nat",
    image: "",
    location: "",
  });
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState("");
  const { images } = useImages();
  const { places } = usePlaces();
  const place = places?.find((p) => (plan.location ? p.volume === plan.location : p.default));
  const folder = place?.dir ?? caps.vmDir;
  const heading = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);
  useEffect(() => {
    // Move focus to the new step's heading, but not on first load.
    if (moved.current) heading.current?.focus();
    moved.current = true;
  }, [step]);
  const set = <K extends keyof Plan>(key: K, value: Plan[K]) => setPlan((p) => ({ ...p, [key]: value }));
  const guestOf = (id: string): Guest | undefined => caps.guestTable.find((g) => g.id === id);
  const guest = guestOf(plan.guest);
  // Each system starts with the firmware it installs best with; it can still be changed.
  const chooseGuest = (id: string) => setPlan((p) => ({ ...p, guest: id, firmware: guestOf(id)?.firmware ?? p.firmware }));
  const num = (key: "cpu" | "memoryMiB" | "diskGiB") => ({
    type: "number" as const,
    inputMode: "numeric" as const,
    value: Number.isNaN(plan[key]) ? "" : plan[key],
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(key, e.target.valueAsNumber),
  });

  function next(event: FormEvent) {
    event.preventDefault();
    const found = check(step, plan, caps);
    setErrors(found);
    if (Object.keys(found).length) return;
    if (step < steps.length - 1) return setStep(step + 1);
    void create();
  }
  async function create() {
    setBusy(true);
    setFailure("");
    const result = await call<{ id: string }>("POST", "/api/v1/vms", plan);
    if (result.ok) {
      location.assign("/vms/" + encodeURIComponent(result.data.id));
      return;
    }
    setBusy(false);
    setFailure(manageError(result.error));
  }
  const field = (id: string, label: string, control: React.ReactNode, hint?: string) => (
    <div className="field">
      <label htmlFor={id}>{label}</label>
      {control}
      {hint && <small id={id + "-hint"}>{hint}</small>}
      {errors[id] && (
        <p className="field-error" role="alert">
          {errors[id]}
        </p>
      )}
    </div>
  );
  const describe = (id: string, hint?: boolean) =>
    ({ "aria-invalid": errors[id] ? true : undefined, "aria-describedby": hint ? id + "-hint" : undefined }) as const;
  const chosenImage = images?.find((i) => i.name === plan.image);

  return (
    <form className="card wizard" onSubmit={next} noValidate>
      <ol className="steps" aria-label={t.wizSteps}>
        {steps.map((label, i) => (
          <li key={label} aria-current={i === step ? "step" : undefined} className={i < step ? "done" : ""}>
            <span className="step-no" aria-hidden="true">
              {i + 1}
            </span>
            <span>{label}</span>
          </li>
        ))}
      </ol>
      <div className="form-body">
        <h2 ref={heading} tabIndex={-1}>
          {fmt(t.wizStep, { n: step + 1, total: steps.length })} · {steps[step]}
        </h2>
        {step === 0 && (
          <>
            {field(
              "name",
              t.wizName,
              <input id="name" value={plan.name} maxLength={60} autoComplete="off" onChange={(e) => set("name", e.target.value)} {...describe("name", true)} />,
              fmt(t.wizLocation, { path: folder + (folder.includes("\\") ? "\\" : "/") + (plan.name || "…") }),
            )}
            {field(
              "guest",
              t.wizGuest,
              <select id="guest" value={plan.guest} onChange={(e) => chooseGuest(e.target.value)}>
                {families.map(([family, label]) => (
                  <optgroup key={family} label={label}>
                    {caps.guestTable
                      .filter((g) => g.family === family)
                      .map((g) => (
                        <option key={g.id} value={g.id}>
                          {g.name}
                        </option>
                      ))}
                  </optgroup>
                ))}
              </select>,
            )}
            {guest?.tpm && <Notice>{t.wizTpmNote}</Notice>}
            {field(
              "firmware",
              t.wizFirmware,
              <select id="firmware" value={plan.firmware} onChange={(e) => set("firmware", e.target.value)}>
                <option value="bios">{t.fwBios}</option>
                <option value="efi">{t.fwEfi}</option>
              </select>,
            )}
          </>
        )}
        {step === 1 && (
          <>
            {field("cpu", t.wizCpu, <input id="cpu" {...num("cpu")} min={1} max={caps.maxCpu} {...describe("cpu")} />, fmt(t.wizRange, { min: 1, max: caps.maxCpu }))}
            {field(
              "memory",
              t.wizMemory,
              <input id="memory" {...num("memoryMiB")} min={caps.minMemoryMiB} max={caps.maxMemoryMiB} step={4} {...describe("memory")} />,
              t.wizMemoryHint,
            )}
            {field("disk", t.wizDisk, <input id="disk" {...num("diskGiB")} min={1} max={caps.maxDiskGiB} {...describe("disk")} />, t.wizDiskHint)}
            {places && <PlaceSelect places={places} value={plan.location} onChange={(v) => set("location", v)} />}
            {place && plan.diskGiB * 2 ** 30 > place.free && <Notice>{fmt(t.placeTooSmall, { free: bytes(place.free) })}</Notice>}
            {field(
              "network",
              t.wizNetwork,
              <select id="network" value={plan.network} onChange={(e) => set("network", e.target.value)}>
                {Object.entries(networkLabels).map(([key, label]) => (
                  <option key={key} value={key}>
                    {label}
                  </option>
                ))}
              </select>,
            )}
          </>
        )}
        {step === 2 && (
          <fieldset className="choices">
            <legend>{t.wizImage}</legend>
            <label className="choice">
              <input type="radio" name="image" checked={plan.image === ""} onChange={() => set("image", "")} />
              <span>{t.wizNoImage}</span>
            </label>
            {images?.map((image) => (
              <label className="choice" key={image.name}>
                <input type="radio" name="image" checked={plan.image === image.name} onChange={() => set("image", image.name)} />
                <span>
                  {image.name} <small>{bytes(image.sizeBytes)}</small>
                </span>
              </label>
            ))}
            {chosenImage?.guest && chosenImage.guest !== plan.guest && (
              <p className="notice wizard-guess" role="status">
                {fmt(t.wizImageGuess, { name: guestOf(chosenImage.guest)?.name ?? chosenImage.guest })}
                <button type="button" onClick={() => chooseGuest(chosenImage.guest)}>
                  {fmt(t.wizUseGuess, { name: guestOf(chosenImage.guest)?.name ?? chosenImage.guest })}
                </button>
              </p>
            )}
            {chosenImage && !chosenImage.guest && chosenImage.family === "windows" && guest?.family !== "windows" && (
              <p className="notice" role="status">
                {t.wizImageWindows}
              </p>
            )}
            {images?.length === 0 && (
              <p className="hint">
                {t.wizNoImages} <a href="/images">{t.images}</a>
              </p>
            )}
          </fieldset>
        )}
        {step === 3 && (
          <dl className="review">
            {[
              [t.wizName, plan.name],
              [t.wizGuest, guest?.name ?? plan.guest],
              [t.wizFirmware, plan.firmware === "efi" ? t.fwEfi : t.fwBios],
              [t.cpu, String(plan.cpu)],
              [t.memory, plan.memoryMiB + " MiB"],
              [t.wizDisk, plan.diskGiB + " GiB"],
              [t.placeDisk, place ? place.volume + " · " + place.dir : "—"],
              [t.wizNetwork, networkLabels[plan.network]],
              [t.wizImage, chosenImage ? chosenImage.name : t.wizNoImage],
            ].map(([label, value]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        )}
        {failure && (
          <p className="notice" role="alert">
            {failure}
          </p>
        )}
        <div className="buttons wizard-buttons">
          <a className="button" href="/vms">
            {t.cancel}
          </a>
          <button type="button" disabled={step === 0 || busy} onClick={() => setStep(step - 1)}>
            {t.wizBack}
          </button>
          <button type="submit" className="primary" disabled={busy}>
            {step === steps.length - 1 ? (busy ? t.wizCreating : t.wizCreate) : t.wizNext}
          </button>
        </div>
      </div>
    </form>
  );
}

export function NewVM() {
  const caps = useManage();
  return (
    <main id="new-vm" tabIndex={-1}>
      <a className="back" href="/vms">
        ‹ {t.backToList}
      </a>
      <PageHeader title={t.newVM} />
      {caps === undefined ? (
        <p className="empty">{t.loading}</p>
      ) : caps === null ? (
        <Notice>{t.mgUnavailablePanel}</Notice>
      ) : !caps.canCreate ? (
        <div className="card form-body">
          <Notice>{t.wizNoDir}</Notice>
          <code>owovmctl config set vm-dir &lt;{t.wizDirExample}&gt;</code>
        </div>
      ) : (
        <Wizard caps={caps} />
      )}
    </main>
  );
}
