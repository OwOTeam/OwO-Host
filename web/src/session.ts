import { createContext, useContext } from "react";
import { levelRank, type Level, type Section } from "./Access";

/** What the signed-in account may use, for pages that show parts of other sections. */
export const SessionContext = createContext<{ super: boolean; permissions: Partial<Record<Section, Level>> }>({ super: false, permissions: {} });

/** Whether the account has at least level in section. */
export function useCan(section: Section, level: Level = "view") {
  const session = useContext(SessionContext);
  return session.super || levelRank[session.permissions[section] ?? "none"] >= levelRank[level];
}
