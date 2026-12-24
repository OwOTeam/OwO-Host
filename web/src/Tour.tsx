import { useEffect, useRef, useState } from "react";
import type { Reach } from "./Guide";
import { fmt, t } from "./i18n";
import { go } from "./nav";
import { reaches, tierNames, type Tier } from "./tiers";
import "./guide.css";

interface Step {
  /** The page it is about; its link in the navigation is pointed at first. */
  page: string;
  /** Where to go, when that is not the page itself. */
  path?: string;
  /** The first of these found on the page is lit up. */
  targets: string[];
  title: string;
  body: string;
}
type Offer = Step & { tier: Tier; when?: (reach: Reach) => boolean };

const main: Offer[] = [
  { tier: "basic", page: "/", targets: ["#overview .meters"], title: t.tourOverview, body: t.tourOverviewBody },
  { tier: "basic", page: "/alerts", targets: ["#alerts section.card"], title: t.tourAlerts, body: t.tourAlertsBody },
  { tier: "basic", page: "/vms", targets: ["#inventory"], title: t.tourVMs, body: t.tourVMsBody },
  { tier: "basic", page: "/vms", targets: [".vm-list .vm-actions", "#inventory"], title: t.tourPower, body: t.tourPowerBody, when: (r) => r.can("vms", "operate") },
  { tier: "standard", page: "/vms", targets: ['main a[href="/vms/new"]', "#inventory"], title: t.tourNewVM, body: t.tourNewVMBody, when: (r) => r.can("vms", "manage") && !!r.title("/images") },
  { tier: "standard", page: "/schedules", targets: ["#schedules section.card:has(form)"], title: t.tourSchedules, body: t.tourSchedulesBody, when: (r) => r.can("vms", "manage") && !!r.title("/vms") },
  { tier: "standard", page: "/schedules", targets: ["#schedules section.card:has(form)"], title: t.tourSchedulesHost, body: t.tourSchedulesHostBody, when: (r) => r.can("vms", "manage") && !r.title("/vms") },
  { tier: "basic", page: "/operations", targets: ["#operations section.card"], title: t.tourOperations, body: t.tourOperationsBody },
  { tier: "basic", page: "/settings", path: "/settings?part=notices", targets: ["#settings section.mail"], title: t.tourMail, body: t.tourMailBody, when: (r) => r.can("system", "manage") },
];
const advanced: Offer[] = [
  { tier: "standard", page: "/processes", targets: ["#processes section.card"], title: t.tourServices, body: t.tourServicesBody },
  { tier: "full", page: "/firewall", targets: ["#firewall section[aria-labelledby=fw-rules]"], title: t.tourFirewall, body: t.tourFirewallBody },
  { tier: "full", page: "/wireguard", targets: ["#wireguard section.card"], title: t.tourWireguard, body: t.tourWireguardBody },
  { tier: "full", page: "/forwards", targets: ["#forwards section[aria-labelledby=fwd-add]"], title: t.tourForwards, body: t.tourForwardsBody },
  { tier: "full", page: "/terminal", targets: ["#terminal .term-bar"], title: t.tourTerminal, body: t.tourTerminalBody },
  { tier: "full", page: "/access", targets: ["#access section.card"], title: t.tourAccess, body: t.tourAccessBody },
];
const offered = (list: Offer[], reach: Reach) => list.filter((s) => reach.title(s.page) && (s.when?.(reach) ?? true));

/** The main functions of the account's level. */
export function mainSteps(reach: Reach, tier: Tier): Step[] {
  const steps = offered(main, reach).filter((s) => reaches(tier, s.tier));
  const home = steps[0]?.page ?? "/";
  return [...steps, { page: home, targets: [".user-menu"], title: t.tourMenu, body: t.tourMenuBody }];
}

/** What the main tour left out, up to the highest level; vm is a machine to show snapshots on. */
export function advancedSteps(reach: Reach, tier: Tier, vm?: string): Step[] {
  const snapshots: Offer[] =
    vm && reach.can("vms", "manage") && reach.title("/images")
      ? [{ tier: "standard", page: "/vms", path: "/vms/" + encodeURIComponent(vm), targets: ["#snapshots"], title: t.tourSnapshots, body: t.tourSnapshotsBody }]
      : [];
  const later = offered(main, reach).filter((s) => !reaches(tier, s.tier));
  const steps = [...later, ...snapshots, ...offered(advanced, reach)];
  if (!steps.length) return [];
  const raised = steps.some((s) => !reaches(tier, s.tier));
  const end = raised ? { title: t.tourEnd, body: fmt(t.tourEndBody, { name: tierNames[tier] }) } : { title: t.tourEndFull, body: t.tourEndFullBody };
  return [...steps, { page: reach.title("/") ? "/" : steps[0].page, targets: [".user-menu"], ...end }];
}

/** The first machine of the list, if there is one. */
export async function someMachine(): Promise<string | undefined> {
  try {
    const response = await fetch("/api/v1/inventory", { signal: AbortSignal.timeout(5000) });
    return response.ok ? (await response.json()).vms?.[0]?.id : undefined;
  } catch {
    return undefined;
  }
}

interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}
const GAP = 16;
const PAD = 6;

/** The visible part of an element, with a little room around it. */
function around(el: Element): Box {
  const r = el.getBoundingClientRect();
  const view = { w: document.documentElement.clientWidth, h: innerHeight };
  // Page content disappears under the sticky header.
  const ceiling = el.closest("main") ? Math.max(0, document.querySelector(".top")?.getBoundingClientRect().bottom ?? 0) : 0;
  const left = Math.max(2, r.left - PAD);
  const top = Math.min(view.h - PAD, Math.max(ceiling + 2, r.top - PAD));
  return { left, top, width: Math.max(0, Math.min(view.w - 2, r.right + PAD) - left), height: Math.max(0, Math.min(view.h - 2, r.bottom + PAD) - top) };
}

/** Beside the lit part where there is room, else in the bottom corner. */
function beside(box: Box, w: number, h: number) {
  const vw = document.documentElement.clientWidth;
  const vh = innerHeight;
  const x = Math.max(GAP, Math.min(vw - w - GAP, box.left + box.width / 2 - w / 2));
  const y = Math.max(GAP, Math.min(vh - h - GAP, box.top + box.height / 2 - h / 2));
  if (box.top + box.height + GAP + h <= vh - GAP) return { x, y: box.top + box.height + GAP };
  if (box.top - GAP - h >= GAP) return { x, y: box.top - GAP - h };
  if (box.left + box.width + GAP + w <= vw - GAP) return { x: box.left + box.width + GAP, y };
  if (box.left - GAP - w >= GAP) return { x: box.left - GAP - w, y };
  return { x: vw - w - GAP, y: vh - h - GAP };
}

/** Whether an element that fits between the header and the window's foot is there in full. */
function inView(el: Element) {
  const r = el.getBoundingClientRect();
  const header = document.querySelector(".top")?.getBoundingClientRect().bottom ?? 0;
  return r.top >= header - 1 && (r.bottom <= innerHeight || r.top < header + innerHeight / 3);
}

/** Scrolls the page so the element is below the header, with room for the text under it. */
function reveal(el: Element, still: boolean) {
  if (!el.closest("main")) return;
  const r = el.getBoundingClientRect();
  const header = document.querySelector(".top")?.getBoundingClientRect().bottom ?? 0;
  const free = innerHeight - header;
  const lead = r.height < free / 3 ? free / 4 : GAP;
  scrollTo({ top: scrollY + r.top - header - lead, behavior: still ? "auto" : "smooth" });
}

/**
 * Leads through real pages: a pointer goes to the page's link, the page opens, and one part of it is
 * lit up with a short text beside it. It is a modal window over everything, so nothing underneath
 * can be clicked and no step changes the host.
 */
export function Tour({ label, steps: given, onDone, onSkip }: { label: string; steps: Step[]; onDone: () => void; onSkip: () => void }) {
  const [steps] = useState(given); // stays the same when the panel draws itself again
  const [at, setAt] = useState(0);
  const dialog = useRef<HTMLDialogElement>(null);
  const light = useRef<HTMLDivElement>(null);
  const pointer = useRef<HTMLDivElement>(null);
  const card = useRef<HTMLDivElement>(null);
  const nextButton = useRef<HTMLButtonElement>(null);
  // Where the light and the pointer are now; they glide on from there to the next step.
  const now = useRef<{ box: Box; x: number; y: number } | null>(null);
  const step = steps[at];
  const last = at === steps.length - 1;

  useEffect(() => {
    dialog.current?.showModal();
    nextButton.current?.focus();
    return () => {
      dialog.current?.close();
      document.querySelector<HTMLElement>("main[tabindex]")?.focus({ preventScroll: true });
    };
  }, []);

  useEffect(() => {
    const still = matchMedia("(prefers-reduced-motion: reduce)").matches;
    const path = step.path ?? step.page;
    const link = location.pathname === path.split("?")[0] ? null : document.querySelector(`#side-nav a[href="${step.page}"]`);
    let opened = false;
    let openedAt = 0;
    let shown: Element | null = null;
    let checkAt = Infinity;
    let placed = "";
    let frame = 0;
    let before = performance.now();
    const timers: number[] = [];
    const press = () => {
      pointer.current?.classList.remove("press");
      void pointer.current?.offsetWidth; // restarts the ripple
      pointer.current?.classList.add("press");
    };
    const open = () => {
      opened = true;
      openedAt = performance.now();
      if (location.pathname + location.search !== path) go(path, true);
    };
    if (link && !still) {
      link.scrollIntoView({ block: "nearest", inline: "center" });
      timers.push(window.setTimeout(press, 650), window.setTimeout(open, 900));
    } else open();

    const draw = (time: number) => {
      frame = requestAnimationFrame(draw);
      const near = still ? 1 : 1 - Math.exp(-(time - before) / 110);
      before = time;
      let aim: Element | null = link;
      if (opened) {
        aim = null;
        for (const selector of step.targets) if (!aim) aim = document.querySelector(selector);
        // A list that is still loading comes first; a page without the part is shown as a whole.
        const waited = time - openedAt;
        if (aim && aim !== document.querySelector(step.targets[0]) && waited < 1500) aim = null;
        if (!aim && waited > 3000) aim = document.querySelector("main section, main .card, main");
        if (aim && aim !== shown) {
          shown = aim;
          reveal(aim, still);
          checkAt = time + 900;
          if (!still) timers.push(window.setTimeout(press, 700));
        }
      }
      // Parts above it may have loaded meanwhile and pushed it away.
      if (aim && time > checkAt) {
        checkAt = Infinity;
        if (aim.closest("main") && !inView(aim)) reveal(aim, still);
      }
      if (!aim || !light.current || !pointer.current || !card.current) return;
      const goal = around(aim);
      const x = goal.left + Math.min(goal.width / 2, 240);
      const y = goal.top + Math.min(goal.height / 2, 90);
      const was = now.current ?? { box: { left: innerWidth / 2, top: innerHeight / 2, width: 0, height: 0 }, x: innerWidth / 2, y: innerHeight };
      const glide = (from: number, to: number) => (Math.abs(to - from) < 0.5 ? to : from + (to - from) * near);
      const box = { left: glide(was.box.left, goal.left), top: glide(was.box.top, goal.top), width: glide(was.box.width, goal.width), height: glide(was.box.height, goal.height) };
      now.current = { box, x: glide(was.x, x), y: glide(was.y, y) };
      Object.assign(light.current.style, { left: box.left + "px", top: box.top + "px", width: box.width + "px", height: box.height + "px" });
      pointer.current.style.translate = `${now.current.x}px ${now.current.y}px`;
      // Says which step is lit up and at rest, for the browser tests.
      if (opened && checkAt === Infinity && now.current.box.top === goal.top && now.current.box.height === goal.height) dialog.current?.setAttribute("data-lit", String(at + 1));
      // The text waits where it is while the pointer is on its way to the page.
      if (!opened && placed === "" && card.current.dataset.placed) return;
      const spot = beside(goal, card.current.offsetWidth, card.current.offsetHeight);
      const key = `${Math.round(spot.x)}px ${Math.round(spot.y)}px`;
      if (key !== placed) {
        placed = key;
        card.current.style.translate = key;
        card.current.dataset.placed = "yes";
      }
    };
    frame = requestAnimationFrame(draw);
    return () => {
      cancelAnimationFrame(frame);
      timers.forEach(clearTimeout);
    };
  }, [step]);

  const next = () => (last ? onDone() : setAt(at + 1));
  const back = () => at > 0 && setAt(at - 1);
  return (
    <dialog
      ref={dialog}
      className="tour"
      aria-label={label}
      onCancel={(e) => {
        e.preventDefault();
        onSkip();
      }}
      onKeyDown={(e) => {
        if (e.key === "ArrowRight" && !last) next();
        if (e.key === "ArrowLeft") back();
      }}
    >
      <div ref={light} className="tour-light" />
      <div ref={pointer} className="tour-pointer" aria-hidden="true">
        <svg viewBox="0 0 24 24">
          <path d="M5 3l14 8-6 1.6L9.6 19z" />
        </svg>
      </div>
      <div ref={card} className="tour-card">
        <div className="tour-progress" aria-hidden="true">
          <span style={{ width: ((at + 1) / steps.length) * 100 + "%" }} />
        </div>
        <div aria-live="polite" aria-atomic="true">
          <small>{fmt(t.tourCount, { n: at + 1, total: steps.length })}</small>
          <h2>{step.title}</h2>
          <p>{step.body}</p>
        </div>
        <div className="buttons">
          {!last && (
            <button type="button" className="tour-skip" onClick={onSkip}>
              {t.tourSkip}
            </button>
          )}
          {at > 0 && (
            <button type="button" onClick={back}>
              {t.tourBack}
            </button>
          )}
          <button ref={nextButton} type="button" className="primary" onClick={next}>
            {last ? t.tourDone : t.tourNext}
          </button>
        </div>
      </div>
    </dialog>
  );
}
