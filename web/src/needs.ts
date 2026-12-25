import { createContext, useEffect, useSyncExternalStore } from "react";

/** A program some pages need, as GET /api/v1/components reports it. */
export interface Need {
  id: string;
  installed: boolean;
  canInstall: boolean;
  packages: string[];
}

/** Before the panel has answered; its own answer may be empty too. */
export const unknownNeeds: Need[] = [];
let needs = unknownNeeds;
const listeners = new Set<() => void>();

/** Reads what is installed again; every page that uses it follows. */
export async function loadNeeds() {
  try {
    const response = await fetch("/api/v1/components");
    const body = response.ok ? await response.json() : null;
    if (body?.schemaVersion !== 1) return;
    needs = body.components;
    listeners.forEach((listener) => listener());
  } catch {
    /* Pages that cannot work report it themselves. */
  }
}

/** The programs the panel knows about, read once the user is signed in. */
export function useNeeds(enabled = true) {
  useEffect(() => {
    if (enabled) void loadNeeds();
  }, [enabled]);
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => needs,
  );
}

/** The need when it is reported missing; unknown ones count as present. */
export const missing = (list: Need[], id: string | undefined) => list.find((n) => n.id === id && !n.installed);

/** Whether the account ignores that VMware is missing, and how it changes that. */
export const VMwareReminder = createContext({ ignored: false, ignore: (_on: boolean): void => {} });
