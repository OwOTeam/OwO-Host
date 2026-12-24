import { useState, type PointerEvent, type ReactNode } from "react";
import { clock, percent } from "./format";
import { t } from "./i18n";
import "./charts.css";

const WIDTH = 300;
export function Trend({
  title,
  points,
  values,
  max = 100,
  format = percent,
  heading,
  className = "",
}: {
  title: string;
  points: { at: string }[];
  values: (number | null | undefined)[];
  max?: number;
  /** How a value reads, with its unit. */
  format?: (value: number) => string;
  /** Replaces the title when the caller shows the current value itself; title stays the accessible name. */
  heading?: ReactNode;
  className?: string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const last = points.at(-1);
  const end = last ? Date.parse(last.at) : 0;
  const show = (v: number | null | undefined) =>
    v == null ? "—" : format(v);
  let move = true;
  const segments: string[] = [];
  const areas: string[] = [];
  let first = 0;
  let lastX = 0;
  points.forEach((p, i) => {
    const v = values[i];
    if (v == null) {
      if (!move) areas.push("L" + lastX.toFixed(2) + " 63 L" + first.toFixed(2) + " 63Z");
      move = true;
      return;
    }
    const x = WIDTH + (Date.parse(p.at) - end) / 1000;
    const y = 63 - (60 * v) / max;
    segments.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    areas.push((move ? "M" : "L") + x.toFixed(2) + " " + y.toFixed(2));
    if (move) first = x;
    lastX = x;
    move = false;
  });
  if (!move) areas.push("L" + lastX.toFixed(2) + " 63 L" + first.toFixed(2) + " 63Z");
  const known = values.filter((v): v is number => v != null);
  const peak = known.length ? Math.max(...known) : null;
  function nearest(event: PointerEvent<SVGSVGElement>) {
    const box = event.currentTarget.getBoundingClientRect();
    const at = end + ((event.clientX - box.left) / box.width - 1) * WIDTH * 1000;
    let best: number | null = null;
    points.forEach((p, i) => {
      if (values[i] == null) return;
      if (best == null || Math.abs(Date.parse(p.at) - at) < Math.abs(Date.parse(points[best].at) - at))
        best = i;
    });
    setHover(best);
  }
  const cursor =
    hover != null && hover < points.length
      ? WIDTH + (Date.parse(points[hover].at) - end) / 1000
      : null;
  return (
    <div className={"trend " + className}>
      <div className="trend-head">
        {heading ?? <h3>{title}</h3>}
        <small className="readout">
          {hover != null && hover < points.length
            ? clock(points[hover].at) + " · " + show(values[hover])
            : (heading ? "" : t.current + " " + show(values.at(-1)) + " · ") + t.peak + " " + show(peak)}
        </small>
      </div>
      <div className="plot">
        <span className="axis" aria-hidden="true">
          <small>{format === percent ? "100%" : format(max)}</small>
          <small>{format === percent ? "50%" : format(max / 2)}</small>
          <small>0</small>
        </span>
        <svg
          viewBox="0 0 300 66"
          preserveAspectRatio="none"
          role="img"
          aria-label={title + " · " + t.fiveMinutes}
          onPointerMove={nearest}
          onPointerLeave={() => setHover(null)}
        >
          <path className="gridline" d="M0 3H300 M0 33H300 M0 63H300" />
          <path className="area" d={areas.join(" ")} />
          <path className="series" d={segments.join(" ")} />
          {cursor != null && <path className="cursor" d={"M" + cursor + " 3V63"} />}
        </svg>
      </div>
      <div className="trend-foot">
        <small>−5 min</small>
        <small>{t.now}</small>
      </div>
    </div>
  );
}
export function levelOf(value: number) {
  return value >= 90 ? "full" : value >= 75 ? "high" : "";
}
/** A share as a thin bar. Only figures that can run out turn orange and red; name it unless the text beside it says the same. */
export function Bar({ percent: value, level = "", label }: { percent: number; level?: string; label?: string }) {
  return (
    <span className={"bar " + level} {...(label ? { role: "img", "aria-label": label + " " + percent(value) } : { "aria-hidden": true })}>
      <span style={{ width: Math.min(100, Math.max(0, value)) + "%" }} />
    </span>
  );
}
/** One figure of the strip: name, value, how full it is and what that means. */
export function Meter({
  label,
  value,
  detail,
  ratio,
  level = "",
  heading: Heading = "h2",
}: {
  label: string;
  value: ReactNode;
  detail: string;
  ratio?: number | null;
  level?: string;
  heading?: "h2" | "h3";
}) {
  return (
    <div className={level}>
      <Heading>
        {label}
        {level && <span className="level">{level === "full" ? t.levelFull : t.levelHigh}</span>}
      </Heading>
      <strong>{value}</strong>
      {ratio != null && <Bar percent={ratio} level={level} />}
      <small>{detail}</small>
    </div>
  );
}
