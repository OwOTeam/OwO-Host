import { createContext, useContext, useEffect, useState } from "react";
import { t } from "./i18n";

/** How much of the panel an account wants to see. It only hides things; permissions are the server's. */
export const tiers = ["basic", "standard", "full"] as const;
export type Tier = (typeof tiers)[number];
export const tierNames: Record<Tier, string> = { basic: t.tierName_basic, standard: t.tierName_standard, full: t.tierName_full };
export const reaches = (tier: Tier, needed: Tier) => tiers.indexOf(tier) >= tiers.indexOf(needed);

export const TierContext = createContext<Tier>("full");
/** Whether the account's level includes what starts at `needed`. */
export const useTier = (needed: Tier) => reaches(useContext(TierContext), needed);

export interface GuideState {
  tier: Tier;
  /** The first-use guide was finished or skipped. */
  done: boolean;
  /** The account does not want to hear that VMware is not installed. */
  ignoreVmware?: boolean;
  /** The account knows the interface styles, from the guide or the notice after the update. */
  lookSeen?: boolean;
}

/** The account's level and guide progress, or null when the panel does not answer. */
export async function readGuide(): Promise<GuideState | null> {
  try {
    const response = await fetch("/api/v1/guide", { signal: AbortSignal.timeout(5000) });
    return response.ok ? await response.json() : null;
  } catch {
    return null;
  }
}

/** Saves what changed; the server keeps the rest. */
export async function saveGuide(state: Partial<GuideState>) {
  try {
    return (await fetch("/api/v1/guide", { method: "PUT", body: JSON.stringify(state) })).ok;
  } catch {
    return false;
  }
}

// How to tell that a feature above the account's level is already at work, so it is not hidden.
const inUse: Record<string, { url: string; test: (data: any) => boolean }> = {
  "/schedules": { url: "/api/v1/schedules", test: (d) => d.tasks?.length > 0 },
  "/wireguard": { url: "/api/v1/admin/wireguard", test: (d) => d.interfaces?.length > 0 || d.clients?.length > 0 },
  "/dns": { url: "/api/v1/admin/dns", test: (d) => d.enabled },
  "/firewall": { url: "/api/v1/admin/firewall", test: (d) => d.policy?.rules?.length > 0 || d.policy?.defaultInbound === "drop" },
  "/forwards": { url: "/api/v1/forwards", test: (d) => d.forwards?.length > 0 },
  "/ddns": { url: "/api/v1/ddns", test: (d) => d.records?.length > 0 },
};

/** Which of the pages above the account's level are in use. Read when the list of them changes. */
export function useInUse(paths: string[]) {
  const [used, setUsed] = useState<string[]>([]);
  const asked = paths.filter((path) => path in inUse).join(" ");
  useEffect(() => {
    let active = true;
    const check = async (path: string) => {
      try {
        const response = await fetch(inUse[path].url, { signal: AbortSignal.timeout(5000) });
        return response.ok && inUse[path].test(await response.json());
      } catch {
        return false;
      }
    };
    void (async () => {
      const list = asked ? asked.split(" ") : [];
      const found = await Promise.all(list.map(check));
      if (active) setUsed(list.filter((_, i) => found[i]));
    })();
    return () => {
      active = false;
    };
  }, [asked]);
  return used;
}
