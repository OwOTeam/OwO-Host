import { useCallback, useEffect, useId, useRef, useState, type FormEvent, type RefObject } from "react";
import { fmt, t } from "./i18n";
import { call } from "./manageApi";

/** What the guest's resolution should be: left alone, the size of the window, or fixed ("1280x720"). */
type Choice = "keep" | "window" | `${number}x${number}`;

const presets: Choice[] = ["1024x768", "1280x720", "1366x768", "1600x900", "1920x1080", "2560x1440"];
/** The panel refuses sizes outside these. */
const limits = { minWidth: 320, maxWidth: 7680, minHeight: 200, maxHeight: 4320 };
/** Following a small window stops here: a desktop smaller than this is no use, so it is scaled instead. */
const smallest = { width: 640, height: 480 };
const settle = 400; // ms without another change before the guest is asked
/** A guest that is still starting cannot change its screen yet, so ask again for five minutes. */
const retry = { every: 15_000, times: 20 };

const messages: Record<string, string> = {
  noTools: t.consoleSizeNoTools,
  unsupported: t.consoleSizeUnsupported,
};

const key = (id: string) => "owo-console-size:" + id;
function remembered(id: string): Choice {
  try {
    const value = localStorage.getItem(key(id)) ?? "";
    return value === "window" || /^\d+x\d+$/.test(value) ? (value as Choice) : "keep";
  } catch {
    return "keep";
  }
}
function remember(id: string, choice: Choice) {
  try {
    if (choice === "keep") localStorage.removeItem(key(id));
    else localStorage.setItem(key(id), choice);
  } catch {
    /* Without storage the choice lasts as long as the page. */
  }
}

/** The size of the picture's area, as a resolution. Even numbers: some guests refuse odd ones. */
function sizeOf(box: HTMLElement) {
  const even = (n: number, min: number, max: number) => Math.min(max, Math.max(min, Math.floor(n / 2) * 2));
  return even(box.clientWidth, smallest.width, limits.maxWidth) + "x" + even(box.clientHeight, smallest.height, limits.maxHeight);
}

/** Keeps the guest's resolution at what the user chose while the console is connected. */
export function useGuestSize(id: string, live: boolean, stage: RefObject<HTMLElement | null>) {
  const [choice, setChoice] = useState<Choice>(() => remembered(id));
  const [error, setError] = useState("");
  const next = useRef("");
  const sending = useRef(false);

  // One request at a time; while it runs only the latest size is kept.
  const ask = useCallback(
    async (size: string) => {
      next.current = size;
      if (sending.current) return;
      sending.current = true;
      while (next.current) {
        const [width, height] = next.current.split("x").map(Number);
        next.current = "";
        const result = await call("PUT", `/api/v1/vms/${encodeURIComponent(id)}/console/size`, { width, height });
        setError(result.ok ? "" : result.error);
      }
      sending.current = false;
    },
    [id],
  );

  useEffect(() => {
    if (!live || choice === "keep") {
      next.current = "";
      setError("");
      return;
    }
    if (choice !== "window") {
      void ask(choice);
      return;
    }
    let timer = 0;
    let last = "";
    const observer = new ResizeObserver(() => {
      clearTimeout(timer);
      timer = window.setTimeout(() => {
        if (!stage.current) return;
        const size = sizeOf(stage.current);
        if (size !== last) void ask((last = size));
      }, settle);
    });
    observer.observe(stage.current!);
    return () => {
      clearTimeout(timer);
      observer.disconnect();
    };
  }, [live, choice, stage, ask]);

  const waiting = live && error === "noTools";
  useEffect(() => {
    if (!waiting) return;
    let left = retry.times;
    const timer = window.setInterval(() => {
      if (left-- <= 0) return clearInterval(timer);
      if (choice !== "window") void ask(choice);
      else if (stage.current) void ask(sizeOf(stage.current));
    }, retry.every);
    return () => clearInterval(timer);
  }, [waiting, choice, stage, ask]);

  return {
    choice,
    message: error && (messages[error] ?? t.consoleSizeFailed),
    choose: (value: Choice) => {
      remember(id, value);
      setChoice(value);
    },
  };
}

export function GuestSize({ choice, disabled, onChoose }: { choice: Choice; disabled: boolean; onChoose: (v: Choice) => void }) {
  const id = useId();
  const [custom, setCustom] = useState(false);
  const [width, setWidth] = useState("");
  const [height, setHeight] = useState("");
  const own = choice !== "keep" && choice !== "window" && !presets.includes(choice);
  const text = (size: string) => size.replace("x", " × ");

  function apply(event: FormEvent) {
    event.preventDefault();
    onChoose(`${Number(width)}x${Number(height)}`);
    setCustom(false);
  }
  return (
    <div className="console-size">
      <label htmlFor={id}>{t.consoleSize}</label>
      <select
        id={id}
        disabled={disabled}
        value={custom ? "custom" : choice}
        onChange={(e) => {
          const value = e.target.value;
          setCustom(value === "custom");
          if (value === "custom") {
            const [w, h] = /x/.test(choice) ? choice.split("x") : ["1280", "800"];
            setWidth(w);
            setHeight(h);
          } else onChoose(value as Choice);
        }}
      >
        <option value="keep">{t.consoleSizeKeep}</option>
        <option value="window">{t.consoleSizeWindow}</option>
        {presets.map((p) => (
          <option key={p} value={p}>
            {text(p)}
          </option>
        ))}
        {own && <option value={choice}>{text(choice)}</option>}
        <option value="custom">{t.consoleSizeCustom}</option>
      </select>
      {custom && (
        <form onSubmit={apply}>
          <input type="number" required step={1} min={limits.minWidth} max={limits.maxWidth} value={width} aria-label={fmt(t.consoleSizeWidth, { min: limits.minWidth, max: limits.maxWidth })} onChange={(e) => setWidth(e.target.value)} />
          <span aria-hidden="true">×</span>
          <input type="number" required step={1} min={limits.minHeight} max={limits.maxHeight} value={height} aria-label={fmt(t.consoleSizeHeight, { min: limits.minHeight, max: limits.maxHeight })} onChange={(e) => setHeight(e.target.value)} />
          <button type="submit" disabled={disabled}>
            {t.consoleSizeApply}
          </button>
        </form>
      )}
    </div>
  );
}
