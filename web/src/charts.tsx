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
}: {
  title: string;
  points: { at: string }[];
  values: (number | null | undefined)[];
  max?: number;
  /** How a value reads, with its unit. */
  format?: (value: number) => string;
  /** Replaces the title when the caller shows the current value itself; title stays the accessible name. */
  heading?: ReactNode;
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
    <div className="trend">
      <div>
        {heading ?? <strong>{title}</strong>}
        <small className="readout">
          {hover != null && hover < points.length
            ? clock(points[hover].at) + " · " + show(values[hover])
            : (heading ? "" : t.current + " " + show(values.at(-1)) + " · ") + t.peak + " " + show(peak)}
        </small>
      </div>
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
        {cursor != null && <path className="cursor" d={"M" + cursor + " 0V66"} />}
      </svg>
      <div>
        <small>−5 min</small>
        <small>
          {t.scaleMax} {format === percent ? "100%" : format(max)}
        </small>
        <small>{t.now}</small>
      </div>
    </div>
  );
}
const circle = 2 * Math.PI * 34;
export function levelOf(value: number) {
  return value >= 90 ? "full" : value >= 75 ? "high" : "";
}
/** plain keeps the one colour for shares that are no warning however high they are. */
export function Donut({ percent, plain = false }: { percent: number; plain?: boolean }) {
  const value = Math.min(100, Math.max(0, percent));
  return (
    <svg className={"donut " + (plain ? "" : levelOf(value))} viewBox="0 0 88 88" aria-hidden="true">
      <circle className="donut-track" cx="44" cy="44" r="34" />
      <circle
        className="donut-value"
        cx="44"
        cy="44"
        r="34"
        strokeDasharray={(circle * value) / 100 + " " + circle}
        transform="rotate(-90 44 44)"
      />
      <text x="44" y="49" textAnchor="middle">
        {Math.round(value)}%
      </text>
    </svg>
  );
}
