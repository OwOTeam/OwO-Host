import { useSyncExternalStore } from "react";
import { applyInterface, applyTheme, interfaces, savedInterface, savedTheme, themes, type Interface, type Theme } from "./appearance";
import { json } from "./Elevate";
import { language, languages, savedLanguage, setLanguage, type Language } from "./i18n";
import type { Saved, SyncedLook } from "./overviewLayout";
import { store, stored } from "./storage";

/**
 * How the panel looks belongs to the browser. An administrator with paired panels can sync it: the
 * browser then tells the panel what it shows, and takes over what was chosen elsewhere.
 */
export const adapterKey = "owo-overview-interface";
const syncedAdapterKey = "owo-overview-interface-synced";
/** The panel's time of the look this browser has. */
const atKey = "owo-look-at";

let active = false; // there is a paired panel to sync with
let following = false; // and the look is synced with one
let known: SyncedLook | undefined; // what the panel has
let show = (_theme: Theme, _style: Interface): void => {};
const listeners = new Set<() => void>();

/** Called with the look taken over from another panel. */
export function onFollowed(apply: typeof show) {
  show = apply;
}
export function forgetLook() {
  active = following = false;
  known = undefined;
}

function remember(page: Saved) {
  known = page.look;
  store(atKey, page.lookAt ?? "");
}

/** Compares this browser with an answer of the overview and brings the older of the two up to date. */
export function followLook(page: Saved) {
  active = !!page.nodes;
  following = !!page.nodes?.some((node) => node.auto && node.look);
  const news = following && page.look && page.lookAt !== stored(atKey) ? page.look : undefined;
  remember(page);
  if (!news) return void reportLook();
  const theme = themes.find((name) => name === news.theme) ?? savedTheme();
  const style = interfaces.find((name) => name === news.style) ?? savedInterface();
  applyTheme(theme);
  applyInterface(style);
  show(theme, style);
  store(syncedAdapterKey, news.adapter);
  listeners.forEach((listener) => listener());
  // Loads the page anew, so only where the choice is sure to be found again.
  if (Object.hasOwn(languages, news.lang) && news.lang !== language && stored(atKey) === page.lookAt) setLanguage(news.lang as Language);
}

let last: Promise<void> = Promise.resolve();
/** Tells the panel how this browser looks now, if that is news; adapter is a network card just chosen. */
export function reportLook(adapter?: string) {
  last = last.then(async () => {
    if (!active) return;
    // Hosts name their network cards differently: a synced one is only replaced by a choice.
    const card = adapter ?? (following && known ? known.adapter : (stored(adapterKey) ?? ""));
    // What is saved counts, not what this tab still shows: another tab may have taken over a look
    // already. A newer panel may offer a language this one lacks: it is left alone.
    const lang = following && known && !Object.hasOwn(languages, known.lang) ? known.lang : savedLanguage();
    const now: SyncedLook = { theme: savedTheme(), style: savedInterface(), lang, adapter: card };
    if (known && (Object.keys(now) as (keyof SyncedLook)[]).every((key) => now[key] === known![key])) return;
    try {
      const response = await fetch("/api/v1/overview/look", json("PUT", now));
      if (response.ok) remember(await response.json());
    } catch {
      /* The next visit tells it. */
    }
  });
  return last;
}

export function chooseAdapter(name: string) {
  store(syncedAdapterKey, "");
  listeners.forEach((listener) => listener());
  void reportLook(name);
}

/** The network card chosen on another panel; this host may not have it. */
export const useSyncedAdapter = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => stored(syncedAdapterKey) ?? "",
  );
