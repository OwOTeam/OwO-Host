import { locale } from "./i18n";
const clockFormat = new Intl.DateTimeFormat(locale, {
  hour: "2-digit",
  minute: "2-digit",
  second: "2-digit",
  hour12: false,
});

export const clock = (at: string) => clockFormat.format(new Date(at));

export function bytes(n: number) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return n.toLocaleString(locale, { maximumFractionDigits: 1 }) + " " + units[i];
}

/** Memory sizes come in MiB; show them in the largest whole unit (8192 → 8 GiB). */
export const mebibytes = (n: number | null | undefined) => (n == null ? "—" : bytes(n * 1024 * 1024));

export function percent(n: number | null | undefined) {
  return n == null ? "—" : n.toFixed(1) + "%";
}
