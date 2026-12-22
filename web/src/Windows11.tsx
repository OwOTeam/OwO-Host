import { useEffect, useState } from "react";
import { fmt, t } from "./i18n";
import { call, manageError } from "./manageApi";
import { Notice } from "./ui";

/** What Setup asks for besides the TPM. */
export const windows11Min = { cpu: 2, memoryMiB: 4096, diskGiB: 64 };

export interface WindowsSetup {
  edition: number;
  user: string;
}
interface Media {
  editions: { index: number; name: string; id: string }[];
  language: string;
}

const limits = [
  [t.w11Daily, t.w11DailyEffect],
  [t.w11Updates, t.w11UpdatesEffect],
  [t.w11Upgrades, t.w11UpgradesEffect],
  [t.w11BitLocker, t.w11BitLockerEffect],
  [t.w11Hello, t.w11HelloEffect],
  [t.w11Policies, t.w11PoliciesEffect],
];

/** What works differently without a TPM, and the user's decision to go on. */
export function Windows11Limits({ accepted, error, onChange }: { accepted: boolean; error?: string; onChange: (v: boolean) => void }) {
  return (
    <section className="w11" aria-labelledby="w11-title">
      <h3 id="w11-title">{t.w11Title}</h3>
      <p>{t.w11Intro}</p>
      <dl className="review">
        {limits.map(([what, effect]) => (
          <div key={what}>
            <dt>{what}</dt>
            <dd>{effect}</dd>
          </div>
        ))}
      </dl>
      <p>{t.w11WithTpm}</p>
      <label className="choice">
        <input type="checkbox" checked={accepted} aria-invalid={error ? true : undefined} onChange={(e) => onChange(e.target.checked)} />
        <span>{t.w11Accept}</span>
      </label>
      {error && (
        <p className="field-error" role="alert">
          {error}
        </p>
      )}
    </section>
  );
}

/** Lets the panel install Windows from the chosen image, or leaves it to the user (value null). */
export function Windows11Install({
  image,
  value,
  errors,
  onChange,
}: {
  image: string;
  value: WindowsSetup | null;
  errors: Record<string, string>;
  onChange: (v: WindowsSetup | null, editionName: string) => void;
}) {
  const [media, setMedia] = useState<Media | null>(null);
  const [failure, setFailure] = useState("");
  useEffect(() => {
    let active = true;
    setMedia(null);
    setFailure("");
    void (async () => {
      const result = await call<Media>("GET", "/api/v1/images/" + encodeURIComponent(image) + "/windows");
      if (!active) return;
      if (result.ok) setMedia(result.data);
      else setFailure(result.error);
    })();
    return () => {
      active = false;
    };
  }, [image]);

  if (failure) return <Notice role="status">{failure === "notWindows11" ? t.w11NotMedia : manageError(failure)}</Notice>;
  if (!media)
    return (
      <p className="hint" role="status">
        {t.w11Reading}
      </p>
    );
  const pick = (next: WindowsSetup | null) => onChange(next, media.editions.find((e) => e.index === next?.edition)?.name ?? "");
  // Pro can be reached by remote desktop, so it is suggested when there.
  const suggested = media.editions.find((e) => e.id === "Professional") ?? media.editions[0];
  return (
    <fieldset className="choices">
      <legend>{t.w11How}</legend>
      <label className="choice">
        <input type="radio" name="w11-how" checked={!value} onChange={() => pick(null)} />
        <span>{t.w11ByHand}</span>
      </label>
      <label className="choice">
        <input type="radio" name="w11-how" checked={!!value} onChange={() => pick({ edition: suggested.index, user: "" })} />
        <span>{t.w11Auto}</span>
      </label>
      {value && (
        <>
          <p className="hint">{fmt(t.w11AutoHint, { language: media.language })}</p>
          <div className="field">
            <label htmlFor="w11-edition">{t.w11Edition}</label>
            <select id="w11-edition" value={value.edition} onChange={(e) => pick({ ...value, edition: Number(e.target.value) })}>
              {media.editions.map((e) => (
                <option key={e.index} value={e.index}>
                  {e.name}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label htmlFor="w11-user">{t.w11User}</label>
            <input
              id="w11-user"
              value={value.user}
              maxLength={20}
              autoComplete="off"
              aria-invalid={errors.user ? true : undefined}
              aria-describedby="w11-user-hint"
              onChange={(e) => pick({ ...value, user: e.target.value })}
            />
            <small id="w11-user-hint">{t.w11UserHint}</small>
            {errors.user && (
              <p className="field-error" role="alert">
                {errors.user}
              </p>
            )}
          </div>
        </>
      )}
    </fieldset>
  );
}
