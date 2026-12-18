import type en from "./en";

/** A language must translate every English key; a missing one fails the type check. */
export type Messages = Record<keyof typeof en, string>;
