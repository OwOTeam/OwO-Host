import { json } from "./Elevate";
import { t } from "./i18n";

/** The cards of the overview: which there are, and how an account has arranged them. */
export const sizes = ["narrow", "half", "full"] as const;
export type Size = (typeof sizes)[number];
export interface Placed {
  id: string;
  size: Size;
}
/** A machine the account wakes from the overview. */
export interface WakeDevice {
  name: string;
  mac: string;
}
export interface Saved {
  /** null: the account never arranged its page and gets the default one. */
  widgets: Placed[] | null;
  devices: WakeDevice[];
  /** The panel this layout came from, until it is arranged here again. */
  from?: string;
  look?: SyncedLook;
  lookAt?: string;
  /** The paired panels an administrator may sync with; absent for everyone else. */
  nodes?: SyncNode[];
  /** What another panel's replaced last. */
  previous?: { from: string; at: string; layout: boolean; devices: boolean };
}
/** How the account's browsers look; adapter is the network card on show. */
export interface SyncedLook {
  theme: string;
  style: string;
  lang: string;
  adapter: string;
}
/** What is synced besides the layout. */
export interface SyncLink {
  look: boolean;
  devices: boolean;
}
export interface SyncNode extends SyncLink {
  id: string;
  name: string;
  online: boolean;
  auto: boolean;
  problem?: string;
  at?: string;
}
export interface Kind {
  id: string;
  name: string;
  /** What it is good for, in a few words; the search looks here too. */
  purpose: string;
  group: string;
  size: Size;
}

/** In the order of the navigation; the picker shows them like this. */
export const kinds: Kind[] = [
  { id: "figures", name: t.ovFigures, purpose: t.ovForFigures, group: t.ovCommon, size: "full" },
  { id: "trend", name: t.fiveMinutes, purpose: t.ovForTrend, group: t.ovCommon, size: "half" },
  { id: "alerts", name: t.alerts, purpose: t.ovForAlerts, group: t.ovCommon, size: "narrow" },
  { id: "storage", name: t.storage, purpose: t.ovForStorage, group: t.navHost, size: "full" },
  { id: "services", name: t.svTab, purpose: t.ovForServices, group: t.navHost, size: "narrow" },
  { id: "lights", name: t.lighting, purpose: t.ovForLights, group: t.navHost, size: "narrow" },
  { id: "vm-power", name: t.title, purpose: t.ovForPower, group: t.navVirtual, size: "half" },
  { id: "vm-summary", name: t.ovVmSummary, purpose: t.ovForSummary, group: t.navVirtual, size: "full" },
  { id: "vm-usage", name: t.vuCompare, purpose: t.ovForUsage, group: t.navVirtual, size: "full" },
  { id: "wake", name: t.ovWake, purpose: t.ovForWake, group: t.navVirtual, size: "narrow" },
  { id: "schedules", name: t.ovPlan, purpose: t.ovForPlan, group: t.navVirtual, size: "narrow" },
  { id: "operations", name: t.ovOperations, purpose: t.ovForOperations, group: t.navVirtual, size: "half" },
  { id: "network", name: t.network, purpose: t.ovForNetwork, group: t.navNetwork, size: "half" },
  { id: "forwards", name: t.forwards, purpose: t.ovForForwards, group: t.navNetwork, size: "half" },
  { id: "wireguard", name: t.wireguard, purpose: t.ovForTunnels, group: t.navNetwork, size: "narrow" },
  { id: "peers", name: t.peers, purpose: t.ovForPeers, group: t.navSystem, size: "half" },
];
export const kindOf = (id: string) => kinds.find((k) => k.id === id)!;

export const standard: Placed[] = [
  { id: "figures", size: "full" },
  { id: "trend", size: "half" },
  { id: "network", size: "half" },
  { id: "storage", size: "full" },
  { id: "vm-summary", size: "full" },
  { id: "vm-usage", size: "full" },
];
export const isStandard = (list: Placed[]) => JSON.stringify(list) === JSON.stringify(standard);

const wide: Record<Size, number> = { narrow: 2, half: 3, full: 6 };
/** Curves are too flat to read in half of a page of middling width. */
const middle = ({ id, size }: Placed) => (size === "full" || id === "trend" || id === "network" ? 6 : 3);

/** How many of the six columns each card takes; the last card of a short row takes what is left of it. */
function fill(list: Placed[], width: (p: Placed) => number) {
  const spans: number[] = [];
  let room = 6;
  list.forEach((p, i) => {
    const w = width(p);
    if (w > room) {
      spans[i - 1] += room;
      room = 6;
    }
    spans.push(w);
    room = room === w ? 6 : room - w;
  });
  if (list.length && room < 6) spans[list.length - 1] += room;
  return spans;
}
/** The spans on a wide page and on one of middling width. A phone has one column. */
export const spansOf = (list: Placed[]) => ({ wide: fill(list, (p) => wide[p.size]), middle: fill(list, middle) });

/** Where a card in the hand goes: in place of another, right before or after one, or to the end. */
export interface Target {
  id: string;
  how: "swap" | "before" | "after" | "end";
  /** Between two rows rather than beside a card; only the mark and the words differ. */
  row?: boolean;
}
/** The list after putting `id` there. A card already on the page swaps places; a new one moves the other back. */
export function put(list: Placed[], id: string, target: Target): Placed[] {
  if (target.id === id) return list;
  const next = list.slice();
  const from = next.findIndex((p) => p.id === id);
  const mine: Placed = from < 0 ? { id, size: kindOf(id).size } : next[from];
  if (target.how === "swap" && from >= 0) {
    const to = next.findIndex((p) => p.id === target.id);
    next[from] = next[to];
    next[to] = mine;
    return next;
  }
  if (from >= 0) next.splice(from, 1);
  const to = target.how === "end" ? next.length : next.findIndex((p) => p.id === target.id) + (target.how === "after" ? 1 : 0);
  next.splice(to, 0, mine);
  return next;
}

export async function readOverview(): Promise<Saved | null> {
  try {
    const response = await fetch("/api/v1/overview", { signal: AbortSignal.timeout(5000) });
    return response.ok ? await response.json() : null;
  } catch {
    return null;
  }
}
/** What a request about syncing came to: the page as it is now, or why not. */
export interface SyncAnswer {
  page?: Saved;
  error?: string;
  /** With "differs": when each side was last arranged, if it ever was. */
  mineAt?: string;
  theirsAt?: string;
}
export async function askSync(method: string, path: string, body: unknown = {}): Promise<SyncAnswer> {
  try {
    // The other panel is asked up to three times and has ten seconds each time.
    const response = await fetch("/api/v1/overview/" + path, { ...json(method, body), signal: AbortSignal.timeout(35_000) });
    const answer = await response.json();
    return response.ok ? { page: answer } : answer;
  } catch {
    return { error: "saveFailed" };
  }
}
/** Saves one of the two lists; the answer is the page as it is now, or null when it was not saved. */
export async function saveOverview(part: { widgets: Placed[] | null } | { devices: WakeDevice[] }): Promise<Saved | null> {
  try {
    const response = await fetch("/api/v1/overview/" + ("widgets" in part ? "layout" : "devices"), json("PUT", part));
    return response.ok ? await response.json() : null;
  } catch {
    return null;
  }
}
