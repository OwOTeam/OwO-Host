import i18next from "i18next";
import { fallbackLanguage, languages, type Language } from "./locales";

export { languages, type Language };

/** Kept in a cookie as well, so the panel's server can answer in the same language. */
const storageKey = "owo-lang";

function isLanguage(value: string | null): value is Language {
  return !!value && Object.hasOwn(languages, value);
}

/** The offered language for a browser tag: an exact match, else one with the same base (zh-TW → zh-CN). */
function match(tag: string): Language | undefined {
  const offered = Object.keys(languages) as Language[];
  const base = (value: string) => value.split("-")[0].toLowerCase();
  return offered.find((name) => name.toLowerCase() === tag.toLowerCase()) ?? offered.find((name) => base(name) === base(tag));
}

/** The user's own choice, else the first browser language on offer, else English. */
export function savedLanguage(): Language {
  try {
    const saved = localStorage.getItem(storageKey);
    if (isLanguage(saved)) return saved;
  } catch {
    /* Storage is optional. */
  }
  for (const tag of navigator.languages) {
    const found = match(tag);
    if (found) return found;
  }
  return fallbackLanguage;
}

export const language: Language = savedLanguage();
/** For Intl formatting: the browser's regional variant of the language when it has one (en-GB, de-AT). */
export const locale = navigator.languages.find((tag) => match(tag) === language) ?? language;

void i18next.init({
  lng: language,
  fallbackLng: fallbackLanguage,
  resources: Object.fromEntries(Object.entries(languages).map(([name, { messages }]) => [name, { translation: messages }])),
  keySeparator: false,
  nsSeparator: false,
  initAsync: false,
});
document.documentElement.lang = language;
document.cookie = `${storageKey}=${language}; path=/; max-age=31536000; SameSite=Strict`;

/** Every message in the current language, by key; a key no language has reads as undefined. */
export const t = new Proxy(languages[fallbackLanguage].messages, {
  get: (_, key) => (typeof key === "string" && i18next.exists(key) ? i18next.t(key) : undefined),
});

/** Saves the choice and reloads: pages keep their strings in module-level tables. */
export function setLanguage(next: Language) {
  try {
    localStorage.setItem(storageKey, next);
  } catch {
    /* Without storage the cookie below still carries it to the next load. */
  }
  location.reload();
}

/** Fills {name} placeholders so word order can differ between languages. */
export function fmt(template: string, values: Record<string, string | number>) {
  return template.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ""));
}

/** A text with a note after it in brackets, in the language's own brackets. */
export const withNote = (text: string, note: string) => fmt(t.withNote, { text, note });
