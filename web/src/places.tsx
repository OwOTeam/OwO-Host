import { useCallback, useContext, useEffect, useId, useState, type FormEvent } from "react";
import { useElevation } from "./Elevate";
import { failure } from "./failure";
import { bytes } from "./format";
import { fmt, t } from "./i18n";
import { SessionContext } from "./session";
import { Outcome, type Report } from "./toast";

export interface Place {
  volume: string;
  dir: string;
  total: number;
  free: number;
  writable: boolean;
  default: boolean;
  source: "custom" | "configured" | "existing" | "suggested";
}

/** The folder for new machines on each mounted disk; null until loaded. */
export function usePlaces() {
  const [places, setPlaces] = useState<Place[] | null>(null);
  const reload = useCallback(async () => {
    try {
      const response = await fetch("/api/v1/places", { signal: AbortSignal.timeout(8000) });
      if (response.ok) setPlaces((await response.json()).places);
    } catch {
      /* Without the list, creating goes to the default folder. */
    }
  }, []);
  useEffect(() => void reload(), [reload]);
  return { places, reload };
}

/** Chooses the disk of a new machine; value "" means the default one. */
export function PlaceSelect({ places, value, onChange }: { places: Place[]; value: string; onChange: (volume: string) => void }) {
  const id = useId();
  const chosen = places.find((p) => (value ? p.volume === value : p.default));
  return (
    <div className="field">
      <label htmlFor={id}>{t.placeDisk}</label>
      <select id={id} value={chosen?.volume ?? ""} onChange={(e) => onChange(e.target.value)} aria-describedby={id + "-dir"}>
        {places.map((p) => (
          <option key={p.volume} value={p.volume} disabled={!p.writable}>
            {fmt(p.writable ? t.placeOption : t.placeReadOnly, { volume: p.volume, free: bytes(p.free) })}
          </option>
        ))}
      </select>
      <small id={id + "-dir"}>{chosen ? fmt(t.placeFolder, { dir: chosen.dir }) : t.placeNone}</small>
    </div>
  );
}

const sources: Record<Place["source"], string> = {
  custom: t.placeCustom,
  configured: t.placeConfigured,
  existing: t.placeExisting,
  suggested: t.placeSuggested,
};
const errors: Record<string, string> = {
  offDisk: t.placeOffDisk,
  readOnlyDisk: t.placeNotWritable,
  noSuchDisk: t.placeNone,
  saveFailed: t.listenSaveFailed,
};

/** On the settings page: the folder of each disk. A super user may change it, others see it. */
export function PlacesCard() {
  const { places, reload } = usePlaces();
  const [edit, setEdit] = useState<Record<string, string>>({});
  const [message, setMessage] = useState<Report>({ text: "", failed: false });
  const { send, dialog } = useElevation();
  const id = useId();
  const { super: mayChange } = useContext(SessionContext);
  if (!places) return null;

  async function save(volume: string, dir: string) {
    setMessage({ text: "", failed: false });
    try {
      const response = await send(() => fetch("/api/v1/places", { method: "PUT", body: JSON.stringify({ volume, dir }) }));
      const body = await response.json().catch(() => ({}));
      if (response.ok) {
        setMessage({ text: fmt(t.placeSaved, { volume }), failed: false });
        setEdit((all) => {
          const rest = { ...all };
          delete rest[volume];
          return rest;
        });
        await reload();
      } else if (body.error !== "elevationRequired") {
        setMessage({ text: failure(body.error, errors), failed: true });
      }
    } catch {
      setMessage({ text: t.apiError, failed: true });
    }
  }

  return (
    <section className="card" aria-labelledby={id}>
      <div className="listHead">
        <h2 id={id}>{t.placeTitle}</h2>
      </div>
      <div className="card-body">
        <p>{mayChange ? t.placeHint : t.placeHintView}</p>
      </div>
      <ul className="place-list">
        {places.map((p) => {
          const value = edit[p.volume] ?? p.dir;
          return (
            <li key={p.volume}>
              <form
                onSubmit={(e: FormEvent) => {
                  e.preventDefault();
                  void save(p.volume, value.trim());
                }}
              >
                <label htmlFor={id + p.volume}>
                  <strong>{p.volume}</strong> <small>{fmt(t.placeSpace, { free: bytes(p.free), total: bytes(p.total) })}</small>
                </label>
                <input id={id + p.volume} spellCheck={false} value={value} readOnly={!mayChange} onChange={(e) => setEdit((all) => ({ ...all, [p.volume]: e.target.value }))} />
                {mayChange && (
                  <button disabled={value.trim() === p.dir || value.trim() === ""} aria-label={fmt(t.placeSaveFor, { volume: p.volume })}>
                    {t.placeSave}
                  </button>
                )}
                {mayChange && p.source === "custom" && (
                  <button type="button" aria-label={fmt(t.placeResetFor, { volume: p.volume })} onClick={() => void save(p.volume, "")}>
                    {t.placeReset}
                  </button>
                )}
              </form>
              <small className={p.writable ? undefined : "warn"}>{p.writable ? sources[p.source] : t.placeNotWritable}</small>
            </li>
          );
        })}
      </ul>
      <Outcome report={message} className="result card-body" />
      {dialog}
    </section>
  );
}
