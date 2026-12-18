import { useSyncExternalStore } from "react";
import { t } from "./i18n";

// The name the administrator gave this panel, so that several open panels can be told apart.
// It leads the browser tab's title: tabs are cut from the right.
/** The longest title; the server (paneltitle.MaxLength) checks the same. */
export const titleMax = 40;

let title = "";
let page: string[] = [];
const listeners = new Set<() => void>();

function apply() {
  document.title = [title, ...page, t.brand].filter(Boolean).join(" · ");
}

/** Names the open page in the browser tab, most specific first, such as ("Edit settings", "web01"). */
export function setPageTitle(...parts: string[]) {
  page = parts;
  apply();
}

export function setPanelTitle(next: string) {
  if (next === title) return;
  title = next;
  apply();
  listeners.forEach((f) => f());
}

/** Reads the saved title; the server answers before login too. */
export async function loadPanelTitle() {
  try {
    const response = await fetch("/api/v1/title");
    if (response.ok) setPanelTitle((await response.json()).title ?? "");
  } catch {
    /* The pages report an unreachable server themselves. */
  }
}

export function usePanelTitle() {
  return useSyncExternalStore(
    (f) => {
      listeners.add(f);
      return () => listeners.delete(f);
    },
    () => title,
  );
}
