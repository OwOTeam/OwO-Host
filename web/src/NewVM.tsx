import { useEffect, useRef, useState, type FormEvent } from "react";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { PlaceSelect, usePlaces } from "./places";
import { call, manageError, useImages, useManage, type Capabilities, type Guest } from "./manageApi";
import { go } from "./nav";
import { Notice, PageHeader } from "./ui";
import { Windows11Install, Windows11Limits, windows11Min, type WindowsSetup } from "./Windows11";
import { notify } from "./toast";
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
  /** Windows 11 only: the user accepts what is missing without a TPM. */
  acknowledged?: boolean;
  /** Windows 11 only: install it unattended. */
  windows?: WindowsSetup;
}
const steps = [t.wizBasics, t.wizHardware, t.wizInstall, t.wizReview];
const badName = /[\\/:*?"<>|\u0000-\u001f]/;

/** The names Windows refuses; the server checks again, reserved names included. */
const validUser = (name: string) =>
  !!name && name === name.trim() && name.length <= 20 && !name.endsWith(".") && !/["/\\[\]:;|=,+*?<>@%\u0000-\u001f]/.test(name);

/** Returns what is wrong with a step, keyed by field. */
function check(step: number, plan: Plan, caps: Capabilities, windows11: boolean) {
  const errors: Record<string, string> = {};
  const min = windows11 ? windows11Min : { cpu: 1, memoryMiB: caps.minMemoryMiB, diskGiB: 1 };
  if (step === 0) {
    if (!plan.name || plan.name !== plan.name.trim() || plan.name.length > 60 || badName.test(plan.name) || plan.name.endsWith("."))
      errors.name = t.wizNameInvalid;
    if (!plan.guest) errors.guest = t.wizRequired;
    if (windows11 && !plan.acknowledged) errors.accept = t.w11MustAccept;
  }
  if (step === 1) {
    if (!Number.isInteger(plan.cpu) || plan.cpu < min.cpu || plan.cpu > caps.maxCpu)
      errors.cpu = fmt(t.wizRange, { min: min.cpu, max: caps.maxCpu });
    if (!Number.isInteger(plan.memoryMiB) || plan.memoryMiB < min.memoryMiB || plan.memoryMiB > caps.maxMemoryMiB || plan.memoryMiB % 4)
      errors.memory = fmt(t.wizMemoryRange, { min: min.memoryMiB, max: caps.maxMemoryMiB });
    if (!Number.isInteger(plan.diskGiB) || plan.diskGiB < min.diskGiB || plan.diskGiB > caps.maxDiskGiB)
      errors.disk = fmt(t.wizRange, { min: min.diskGiB, max: caps.maxDiskGiB });
  }
  if (step === 2 && plan.windows && !validUser(plan.windows.user)) errors.user = t.w11UserInvalid;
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
  const [edition, setEdition] = useState("");
  const { images } = useImages();
  const { places } = usePlaces();
  const place = places?.find((p) => (plan.location ? p.volume === plan.location : p.default));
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
  const chooseGuest = (id: string) => {
    const next = guestOf(id);
    setPlan((p) => ({
      ...p,
      guest: id,
      firmware: next?.firmware ?? p.firmware,
      diskGiB: next?.tpm ? Math.max(p.diskGiB || 0, windows11Min.diskGiB) : p.diskGiB,
      acknowledged: undefined,
      windows: undefined,
    }));
  };
  const chooseImage = (name: string) => setPlan((p) => ({ ...p, image: name, windows: undefined }));
  const num = (key: "cpu" | "memoryMiB" | "diskGiB") => ({
    type: "number" as const,
    inputMode: "numeric" as const,
    value: Number.isNaN(plan[key]) ? "" : plan[key],
    onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(key, e.target.valueAsNumber),
  });

  function next(event: FormEvent) {
    event.preventDefault();
    const found = check(step, plan, caps, !!guest?.tpm);
    setErrors(found);
    if (Object.keys(found).length) return;
    if (step < steps.length - 1) return setStep(step + 1);
    void create();
  }
  async function create() {
    setBusy(true);
    setFailure("");
    const result = await call<{ id: string; startError?: string }>("POST", "/api/v1/vms", plan);
    if (result.ok) {
      notify(fmt(t.createdVM, { name: plan.name }));
      const page = "/vms/" + encodeURIComponent(result.data.id);
      if (result.data.startError) notify(fmt(t.w11NotStarted, { reason: manageError(result.data.startError) }), true);
      go(plan.windows && !result.data.startError ? page + "/console" : page);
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
              <input id="name" value={plan.name} maxLength={60} autoComplete="off" onChange={(e) => set("name", e.target.value)} {...describe("name")} />,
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
            {guest?.tpm && <Windows11Limits accepted={!!plan.acknowledged} error={errors.accept} onChange={(v) => set("acknowledged", v)} />}
            {field(
              "firmware",
              t.wizFirmware,
              <select id="firmware" value={plan.firmware} onChange={(e) => set("firmware", e.target.value)}>
                {!guest?.tpm && <option value="bios">{t.fwBios}</option>}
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
              <input type="radio" name="image" checked={plan.image === ""} onChange={() => chooseImage("")} />
              <span>{t.wizNoImage}</span>
            </label>
            {images?.map((image) => (
              <label className="choice" key={image.name}>
                <input type="radio" name="image" checked={plan.image === image.name} onChange={() => chooseImage(image.name)} />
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
        {step === 2 && guest?.tpm && plan.image && (
          <Windows11Install
            image={plan.image}
            value={plan.windows ?? null}
            errors={errors}
            onChange={(windows, name) => {
              set("windows", windows ?? undefined);
              setEdition(name);
            }}
          />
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
              ...(guest?.tpm ? [[t.w11How, plan.windows ? fmt(t.w11ReviewAuto, { edition, user: plan.windows.user }) : t.w11ByHand]] : []),
            ].map(([label, value]) => (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        )}
        {step === 3 && plan.windows && <p className="hint">{t.w11Licence}</p>}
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
            {step === steps.length - 1 ? (busy ? t.wizCreating : plan.windows ? t.w11Create : t.wizCreate) : t.wizNext}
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
          <code>owohostctl config set vm-dir &lt;{t.wizDirExample}&gt;</code>
        </div>
      ) : (
        <Wizard caps={caps} />
      )}
    </main>
  );
}
