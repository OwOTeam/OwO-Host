const clockFormat = new Intl.DateTimeFormat("zh-CN", {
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
  return n.toLocaleString("zh-CN", { maximumFractionDigits: 1 }) + " " + units[i];
}

export function percent(n: number | null | undefined) {
  return n == null ? "—" : n.toFixed(1) + "%";
}
