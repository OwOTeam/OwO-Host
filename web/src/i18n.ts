import zh from "./locales/zh-CN.json";

export const t = zh;

/** Fills {name} placeholders so word order can differ between languages. */
export function fmt(template: string, values: Record<string, string | number>) {
  return template.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ""));
}
