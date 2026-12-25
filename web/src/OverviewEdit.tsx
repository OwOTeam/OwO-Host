import { useCallback, useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type KeyboardEvent, type MouseEvent, type PointerEvent, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { Confirm } from "./Confirm";
import { Icon } from "./Icon";
import { fmt, t } from "./i18n";
import { kindOf, kinds, put, sizes, spansOf, type Kind, type Placed, type Target } from "./overviewLayout";
import "./overviewEdit.css";

/* Arranging the overview: a card is picked up, follows the pointer and is put down on another one.
   Mouse, touch and keyboard do the same through useHand. */

const calm = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
const cardOf = (id: string) => document.querySelector<HTMLElement>(`[data-card="${id}"]`);
const rim = 16;
const steps: Record<string, number> = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 };

interface Point {
  x: number;
  y: number;
}
export interface Held {
  id: string;
  isNew: boolean;
}

/** Cards that changed their place glide there. remember() notes where they are before a change. */
function useGlide() {
  const places = useRef<Map<string, DOMRect> | null>(null);
  const remember = useCallback((id?: string, from?: DOMRect) => {
    places.current = new Map([...document.querySelectorAll<HTMLElement>("[data-card]")].map((el) => [el.dataset.card!, el.getBoundingClientRect()]));
    if (id && from) places.current.set(id, from);
  }, []);
  useLayoutEffect(() => {
    const old = places.current;
    places.current = null;
    if (!old || calm()) return;
    document.querySelectorAll<HTMLElement>("[data-card]").forEach((el) => {
      const a = old.get(el.dataset.card!);
      const b = el.getBoundingClientRect();
      if (a && (Math.abs(a.left - b.left) > 1 || Math.abs(a.top - b.top) > 1))
        el.animate([{ transform: `translate(${a.left - b.left}px, ${a.top - b.top}px)` }, { transform: "none" }], { duration: 320, easing: "cubic-bezier(.2,.9,.3,1)" });
    });
  });
  return remember;
}

/** The place in the space around the cards at x and y: between two of a row, between two rows, or the end. */
function gapAt(grid: HTMLElement, x: number, y: number): Target {
  const box = grid.getBoundingClientRect();
  // Offsets, as cards that shake or glide are not where they belong.
  const cells = [...grid.querySelectorAll<HTMLElement>("[data-card]")].map((el) => ({
    id: el.dataset.card!,
    left: box.left + el.offsetLeft - grid.offsetLeft,
    top: box.top + el.offsetTop - grid.offsetTop,
    bottom: box.top + el.offsetTop - grid.offsetTop + el.offsetHeight,
  }));
  const row = cells.filter((c) => y >= c.top && y <= c.bottom);
  if (row.length) {
    const right = row.find((c) => c.left > x);
    return right ? { id: right.id, how: "before" } : { id: row[row.length - 1].id, how: "after" };
  }
  const below = cells.find((c) => c.top > y);
  return below ? { id: below.id, how: "before", row: true } : { id: "", how: "end" };
}

/** The card in the hand and where it would go. place() is called once it is put down. */
export function useHand(shown: Placed[], place: (id: string, target: Target) => void) {
  const remember = useGlide();
  const [state, setState] = useState<{ held: Held | null; target: Target | null }>({ held: null, target: null });
  // Listeners on the window outlive a render, so they read the latest of everything here.
  const latest = useRef({ state, shown, place });
  latest.current.shown = shown;
  latest.current.place = place;
  const ghost = useRef<HTMLDivElement>(null);
  const bar = useRef<HTMLDivElement>(null);
  const stop = useRef<(() => void) | null>(null);
  const droppedAt = useRef(0);
  const focusOn = useRef("");

  const set = useCallback((next: { held: Held | null; target: Target | null }) => {
    latest.current.state = next;
    setState(next);
  }, []);
  const aim = useCallback(
    (target: Target | null) => {
      const old = latest.current.state.target;
      if (old?.id !== target?.id || old?.how !== target?.how || old?.row !== target?.row) set({ ...latest.current.state, target });
    },
    [set],
  );

  /** Puts the card down there, or back where it came from. */
  const drop = useCallback(
    (target: Target | null) => {
      const { held } = latest.current.state;
      if (!held) return;
      stop.current?.();
      if (target || !held.isNew) remember(held.id, ghost.current?.getBoundingClientRect());
      droppedAt.current = Date.now();
      focusOn.current = target || !held.isNew ? held.id : "";
      set({ held: null, target: null });
      if (target) latest.current.place(held.id, target);
    },
    [remember, set],
  );

  /** from is where the copy appears; without a pointer it waits above the bar. pressed: the button is still down. */
  const hold = useCallback(
    (id: string, from: Point, pointer: Point | null, pressed: boolean) => {
      stop.current?.();
      const isNew = !latest.current.shown.some((p) => p.id === id);
      let at = pointer;
      let pos = from;
      let down = false;
      let live = true;
      let frame = 0;
      const aimAt = (x: number, y: number) => {
        const el = document.elementFromPoint(x, y);
        if (!el || el.closest("[data-hand-bar]")) return;
        if (el.closest("[data-end]")) return aim({ id: "", how: "end" });
        const grid = el.closest<HTMLElement>("[data-grid]");
        if (!grid) return aim(null);
        grid.style.setProperty("--row", grid.clientWidth + "px"); // how long the bar between two rows is
        /** Next to where the card is already means back to its place. */
        const insert = (to: Target) => {
          const list = latest.current.shown;
          aim(!isNew && put(list, id, to).every((p, i) => p.id === list[i].id) ? { id, how: "swap" } : to);
        };
        const card = el.closest<HTMLElement>("[data-card]");
        if (!card) return insert(gapAt(grid, x, y));
        const over = card.dataset.card!;
        const r = card.getBoundingClientRect();
        // In one column "before" is above; beside each other it is to the left.
        const whole = r.width > grid.clientWidth - 2;
        const column = whole && innerWidth < 720;
        const [start, size, p] = column ? [r.top, r.height, y] : [r.left, r.width, x];
        const edge = Math.min(48, size * 0.16);
        if (over === id) return aim({ id, how: "swap" });
        if (p < start + edge) return insert({ id: over, how: "before", row: whole });
        if (p > start + size - edge) return insert({ id: over, how: "after", row: whole });
        // The space between two rows is narrow, so the rim of the cards belongs to it.
        const top = grid.getBoundingClientRect().top + card.offsetTop - grid.offsetTop;
        const bottom = top + card.offsetHeight;
        if (y < top + rim) return insert(gapAt(grid, x, top - 2));
        if (y > bottom - rim) return insert(gapAt(grid, x, bottom + 2));
        aim({ id: over, how: "swap" });
      };
      const move = (e: globalThis.PointerEvent) => {
        if (e.pointerType === "touch") return; // a finger scrolls the page and taps the place
        at = { x: e.clientX, y: e.clientY };
        aimAt(e.clientX, e.clientY);
      };
      const press = (e: globalThis.PointerEvent) => void (down = !e.button);
      const up = (e: globalThis.PointerEvent) => {
        if ((e.target as Element).closest?.("[data-hand-bar], [data-hand-tools]")) return void (down = false);
        if (pressed) {
          // Released where it was pressed: a click, so the card stays in the hand.
          pressed = false;
          if (!pointer || Math.hypot(e.clientX - pointer.x, e.clientY - pointer.y) <= 6) return;
          aimAt(e.clientX, e.clientY);
          return drop(latest.current.state.target);
        }
        if (!down) return;
        down = false;
        aimAt(e.clientX, e.clientY);
        // After the click that belongs to it, which must not reach what appears here.
        window.setTimeout(() => live && latest.current.state.target && drop(latest.current.state.target), 0);
      };
      const lost = () => {
        down = false;
        if (pressed) drop(null);
      };
      const menu = (e: globalThis.MouseEvent) => {
        if ((e as globalThis.PointerEvent).pointerType === "touch") return; // a finger that rests on its place
        e.preventDefault();
        drop(null);
      };
      const key = (e: globalThis.KeyboardEvent) => {
        if (document.querySelector("dialog[open]")) return;
        const step = steps[e.key];
        if (e.key === "Escape") {
          e.preventDefault();
          drop(null);
        } else if (step) {
          e.preventDefault();
          const ids = [...latest.current.shown.map((p) => p.id), ""];
          const old = latest.current.state.target;
          const next = ids[Math.max(0, Math.min(ids.length - 1, ids.indexOf(old ? old.id : id) + step))];
          aim(next ? { id: next, how: "swap" } : { id: "", how: "end" });
          (next ? cardOf(next) : document.querySelector("[data-end]"))?.scrollIntoView({ block: "center" });
        }
      };
      const draw = () => {
        const g = ghost.current;
        if (g) {
          const { offsetWidth: w, offsetHeight: h } = g;
          const low = bar.current?.getBoundingClientRect().top ?? innerHeight;
          const to = at
            ? { x: at.x + 16 + w > innerWidth ? at.x - w - 16 : at.x + 16, y: Math.min(at.y + 16, innerHeight - h - 8) }
            : { x: (innerWidth - w) / 2, y: low - h - 12 };
          const share = calm() ? 1 : 0.28;
          pos = { x: pos.x + (to.x - pos.x) * share, y: pos.y + (to.y - pos.y) * share };
          g.style.transform = `translate(${pos.x}px, ${pos.y}px)`;
          // Near the window's edge the page scrolls on, unless the pointer is on the bar or in a dialog.
          if (at && !document.querySelector("dialog[open]") && !document.elementFromPoint(at.x, at.y)?.closest("[data-hand-bar]")) {
            const by = at.y < 72 ? -9 : at.y > innerHeight - 44 ? 9 : 0;
            if (by) {
              scrollBy(0, by);
              aimAt(at.x, at.y);
            }
          }
        }
        frame = requestAnimationFrame(draw);
      };
      stop.current = () => {
        live = false;
        stop.current = null;
        cancelAnimationFrame(frame);
        removeEventListener("pointermove", move);
        removeEventListener("pointerdown", press);
        removeEventListener("pointerup", up);
        removeEventListener("pointercancel", lost);
        removeEventListener("contextmenu", menu);
        removeEventListener("keydown", key);
      };
      addEventListener("pointermove", move);
      addEventListener("pointerdown", press);
      addEventListener("pointerup", up);
      addEventListener("pointercancel", lost);
      addEventListener("contextmenu", menu);
      addEventListener("keydown", key);
      set({ held: { id, isNew }, target: isNew ? { id: "", how: "end" } : null });
      frame = requestAnimationFrame(draw);
    },
    [aim, drop, set],
  );
  useEffect(() => () => stop.current?.(), []);

  // The keyboard goes on where the card landed.
  useEffect(() => {
    const id = focusOn.current;
    if (state.held || !id) return;
    focusOn.current = "";
    const active = document.activeElement;
    if (!active || active === document.body) cardOf(id)?.querySelector<HTMLElement>("[data-grip]")?.focus({ preventScroll: true });
  }, [state.held]);

  return { ...state, hold, drop, remember, ghost, bar, justDropped: () => Date.now() - droppedAt.current < 350 };
}
type Hand = ReturnType<typeof useHand>;

function describe({ held, target }: Hand) {
  if (!held) return "";
  if (!target) return t.ovToNone;
  if (target.id === held.id) return t.ovToBack;
  if (target.how === "end") return t.ovToEnd;
  const text = { before: target.row ? t.ovToAbove : t.ovToBefore, after: t.ovToAfter, swap: held.isNew ? t.ovToTake : t.ovToSwap }[target.how];
  return fmt(text, { name: kindOf(target.id).name });
}

/** The page's cards. While editing, each has its tools and its own controls rest. */
export function Grid({ list, editing, hand, render, preview, waiting, onChange, onRemoved }: {
  list: Placed[];
  editing: boolean;
  hand: Hand;
  render: (id: string) => ReactNode;
  preview: (id: string) => ReactNode;
  /** The picker is still open above the page. */
  waiting: boolean;
  onChange: (change: (all: Placed[]) => Placed[]) => void;
  onRemoved: () => void;
}) {
  const { held, target } = hand;
  const spans = spansOf(list);
  const [removing, setRemoving] = useState<Kind | null>(null);
  const [moved, setMoved] = useState("");
  const refocus = useRef<{ id: string; key: string } | null>(null);
  const placeButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!held || waiting) return;
    const button = placeButton.current;
    (button?.disabled ? (button.nextElementSibling as HTMLElement) : button)?.focus({ preventScroll: true });
  }, [held, waiting]);
  // A card that changes its place in the page loses the focus on its way.
  useLayoutEffect(() => {
    const to = refocus.current;
    refocus.current = null;
    if (!to) return;
    const card = cardOf(to.id);
    const button = card?.querySelector<HTMLButtonElement>(`[data-key="${to.key}"]`);
    (button?.disabled ? card?.querySelector<HTMLElement>("[data-grip]") : button)?.focus();
  });

  function shift(i: number, by: number) {
    const { id } = list[i];
    const other = list[i + by].id;
    hand.remember();
    refocus.current = { id, key: by < 0 ? "earlier" : "later" };
    // Next to its neighbour on the page; cards that are not shown keep their place.
    onChange((all) => {
      const next = all.filter((p) => p.id !== id);
      next.splice(next.findIndex((p) => p.id === other) + (by < 0 ? 0 : 1), 0, all.find((p) => p.id === id)!);
      return next;
    });
    setMoved(fmt(t.ovMoved, { name: kindOf(id).name, n: i + by + 1, total: list.length }));
  }
  function press(id: string, e: PointerEvent<HTMLElement>) {
    if (held || e.pointerType === "touch" || e.button) return;
    const button = (e.target as Element).closest("button");
    if (button && !button.hasAttribute("data-grip")) return;
    e.preventDefault();
    const r = e.currentTarget.getBoundingClientRect();
    hand.hold(id, { x: r.left, y: r.top }, { x: e.clientX, y: e.clientY }, true);
  }
  /** Touch and keyboard; the mouse has already picked it up when it was pressed. */
  function tap(id: string, e: MouseEvent<HTMLElement>) {
    const button = (e.target as Element).closest("button");
    const mouse = e.detail > 0 && (e.nativeEvent as globalThis.PointerEvent).pointerType === "mouse";
    if (held || mouse || (e.detail > 0 && hand.justDropped()) || (button && !button.hasAttribute("data-grip"))) return;
    const r = e.currentTarget.getBoundingClientRect();
    hand.hold(id, { x: r.left, y: r.top }, null, false);
  }

  return (
    <>
      <div className={"ov-grid" + (held ? " holding" : "")} data-grid>
        {list.map(({ id, size }, i) => {
          const kind = kindOf(id);
          const span = spans.wide[i];
          const mark = held?.id === id ? " home" : target?.id === id ? (target.how === "swap" ? " swap ov-shake" : " " + target.how + (target.row ? " ov-row" : "")) : "";
          return (
            <div
              key={id}
              className={"ov-cell" + (span < 6 ? " part" : "") + (editing ? " ov-edit" + mark : "")}
              style={{ "--wide": span, "--middle": spans.middle[i], "--tilt": span === 6 ? ".25deg" : span === 4 ? ".45deg" : span === 3 ? ".6deg" : ".9deg" } as CSSProperties}
              data-card={id}
              {...(editing && { onPointerDown: (e: PointerEvent<HTMLElement>) => press(id, e), onClick: (e: MouseEvent<HTMLElement>) => tap(id, e) })}
            >
              {editing && (
                <div className="ov-tools" role="group" aria-label={kind.name}>
                  <strong>{kind.name}</strong>
                  <button type="button" data-grip aria-label={fmt(t.ovPickUpOf, { name: kind.name })}>
                    <Icon name="grip" />
                    {t.ovPickUp}
                  </button>
                  <span className="ov-steps">
                    <button type="button" className="ov-step" data-key="earlier" disabled={i === 0} aria-label={fmt(t.ovEarlierOf, { name: kind.name })} onClick={() => shift(i, -1)}>
                      <Icon name="up" />
                    </button>
                    <button type="button" className="ov-step" data-key="later" disabled={i === list.length - 1} aria-label={fmt(t.ovLaterOf, { name: kind.name })} onClick={() => shift(i, 1)}>
                      <Icon name="down" />
                    </button>
                  </span>
                  <div className="segments" role="group" aria-label={fmt(t.ovSizeOf, { name: kind.name })}>
                    {sizes.map((s) => (
                      <button
                        key={s}
                        type="button"
                        aria-pressed={size === s}
                        onClick={() => {
                          hand.remember();
                          onChange((all) => all.map((p) => (p.id === id ? { id, size: s } : p)));
                        }}
                      >
                        {t[`ovSize_${s}`]}
                      </button>
                    ))}
                  </div>
                  <button type="button" className="caution" aria-label={fmt(t.ovRemoveOf, { name: kind.name })} onClick={() => setRemoving(kind)}>
                    {t.ovRemove}
                  </button>
                </div>
              )}
              <div className="ov-body" inert={editing}>
                {render(id)}
              </div>
            </div>
          );
        })}
        {held && (
          <div className={"ov-end" + (target?.how === "end" ? " ov-shake chosen" : "")} data-end>
            {t.ovToEnd}
          </div>
        )}
      </div>
      {editing && (
        <p className="sr-only" role="status">
          {moved}
        </p>
      )}
      {held && (
        <>
          <Ghost hand={hand}>
            <Mini kind={kindOf(held.id)}>{preview(held.id)}</Mini>
          </Ghost>
          <div className="ov-bar" ref={hand.bar} role="group" aria-label={t.ovPlacing} data-hand-bar>
            <span role="status">{describe(hand)}</span>
            <button type="button" className="primary" ref={placeButton} disabled={!target} onClick={() => hand.drop(target)}>
              {t.ovPlace}
            </button>
            <button type="button" onClick={() => hand.drop(null)}>
              {t.cancel}
            </button>
          </div>
        </>
      )}
      {removing && (
        <Confirm
          title={fmt(t.ovRemoveTitle, { name: removing.name })}
          label={t.ovRemove}
          onYes={() => {
            hand.remember();
            // The page takes the focus only once the dialog is gone.
            flushSync(() => {
              onChange((all) => all.filter((p) => p.id !== removing.id));
              setRemoving(null);
            });
            onRemoved();
          }}
          onNo={() => setRemoving(null)}
        >
          <p>{t.ovRemoveBody}</p>
        </Confirm>
      )}
    </>
  );
}

/** The copy that follows the pointer, above everything else on the page. */
function Ghost({ hand, children }: { hand: Hand; children: ReactNode }) {
  useLayoutEffect(() => hand.ghost.current?.showPopover?.(), [hand.ghost]);
  return (
    <div ref={hand.ghost} className="ov-ghost" popover="manual" aria-hidden="true">
      <div className="ov-shake">{children}</div>
    </div>
  );
}

/** A small likeness of a card, for the picker and the hand. */
function Mini({ kind, placed = false, children }: { kind: Kind; placed?: boolean; children: ReactNode }) {
  return (
    <span className="ov-mini">
      <small>{placed ? fmt(t.ovOnPage, { group: kind.group }) : kind.group}</small>
      <strong>{kind.name}</strong>
      {children ?? <span>{kind.purpose}</span>}
    </span>
  );
}

const groups = [...new Set(kinds.map((k) => k.group))];

/** All cards side by side on a dimmed page, the chosen one in the light of a lamp. Those the page has
 * already are only shown: there is one of each. */
export function Picker({ offered, placed, preview, onPick, onClose }: {
  offered: Kind[];
  placed: string[];
  preview: (id: string) => ReactNode;
  /** from is the card in the picker; pointer is missing for touch and keyboard. */
  onPick: (id: string, from: Point, pointer: Point | null) => void;
  onClose: (picked: boolean) => void;
}) {
  const id = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const stage = useRef<HTMLDivElement>(null);
  const beam = useRef<HTMLDivElement>(null);
  const track = useRef<HTMLDivElement>(null);
  const find = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const has = (k: Kind) => placed.includes(k.id);
  /** The first that can still be added, or just the first. */
  const best = (list: Kind[]): Kind | undefined => list.find((k) => !has(k)) ?? list[0];
  const [lit, setLit] = useState(() => best(offered)!.id);
  const [closing, setClosing] = useState(false);
  const panned = useRef(false);
  const coming = useRef(false); // the lit card is on its way to the middle
  const matching = (text: string) => {
    const words = text.toLowerCase().split(/\s+/).filter(Boolean);
    return offered.filter((k) => words.every((w) => (k.name + " " + k.purpose + " " + k.group).toLowerCase().includes(w)));
  };
  const found = matching(query);
  const chosen = found.find((k) => k.id === lit);
  const cards = () => [...(track.current?.querySelectorAll<HTMLElement>("[data-pick]") ?? [])];
  const cardAt = (name: string) => cards().find((el) => el.dataset.pick === name);
  const middleOf = (el: Element) => {
    const r = el.getBoundingClientRect();
    return r.left + r.width / 2;
  };

  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    // On a touch screen the keyboard would cover what there is to choose from.
    if (matchMedia("(pointer: coarse)").matches) el.focus();
    else find.current?.focus({ preventScroll: true });
    // Nothing has a place before the dialog shows.
    cardAt(lit)?.scrollIntoView({ inline: "center", block: "nearest" });
    follow();
    // The wheel turns the row; React's own listener could not keep the page from scrolling too.
    const wheel = (e: WheelEvent) => {
      if (!track.current?.contains(e.target as Node) || Math.abs(e.deltaY) <= Math.abs(e.deltaX)) return;
      e.preventDefault();
      coming.current = false;
      track.current.scrollLeft += e.deltaY;
    };
    el.addEventListener("wheel", wheel, { passive: false });
    return () => {
      el.removeEventListener("wheel", wheel);
      el.close();
    };
  }, []);
  const follow = () => {
    const card = cardAt(lit);
    if (card && beam.current && stage.current) beam.current.style.transform = `translateX(${middleOf(card) - stage.current.getBoundingClientRect().left - beam.current.offsetWidth / 2}px)`;
  };
  useLayoutEffect(follow, [lit, query]);
  useEffect(() => {
    const again = () => follow();
    addEventListener("resize", again);
    return () => removeEventListener("resize", again);
  });

  /** Lights a card and brings it to the middle. */
  function show(name: string) {
    setLit(name);
    coming.current = true;
    cardAt(name)?.scrollIntoView({ inline: "center", block: "nearest", behavior: calm() ? "auto" : "smooth" });
  }
  function step(by: number) {
    const i = found.findIndex((k) => k.id === lit);
    if (found.length) show(found[Math.max(0, Math.min(found.length - 1, i + by))].id);
  }
  /** The light stays on its card until that leaves the row; then the one in the middle gets it. */
  function scrolled() {
    const box = track.current!.getBoundingClientRect();
    const card = cardAt(lit);
    const out = !card || middleOf(card) < box.left + 60 || middleOf(card) > box.right - 60;
    if (!out) coming.current = false;
    else if (!coming.current) {
      const middle = box.left + box.width / 2;
      const nearest = cards().sort((a, b) => Math.abs(middleOf(a) - middle) - Math.abs(middleOf(b) - middle))[0];
      if (nearest) setLit(nearest.dataset.pick!);
    }
    follow();
  }
  /** Drags the row with the mouse; touch scrolls it by itself. */
  function pan(e: PointerEvent<HTMLElement>) {
    if (e.pointerType !== "mouse" || e.button) return;
    const row = track.current!;
    const { clientX: x } = e;
    const from = row.scrollLeft;
    panned.current = coming.current = false;
    const move = (ev: globalThis.PointerEvent) => {
      if (Math.abs(ev.clientX - x) > 6) panned.current = true;
      if (panned.current) row.scrollLeft = from - (ev.clientX - x);
    };
    const end = () => {
      removeEventListener("pointermove", move);
      removeEventListener("pointerup", end);
      removeEventListener("pointercancel", end);
      window.setTimeout(() => (panned.current = false), 0); // after the click that ends the drag
    };
    addEventListener("pointermove", move);
    addEventListener("pointerup", end);
    addEventListener("pointercancel", end);
  }
  function shut(picked = false) {
    if (closing) return;
    setClosing(true);
    window.setTimeout(() => onClose(picked), calm() ? 0 : 210);
  }
  function pick(name: string, e?: MouseEvent) {
    if (panned.current || closing || placed.includes(name)) return;
    const r = cardAt(name)!.getBoundingClientRect();
    const byMouse = e && e.detail > 0 && (e.nativeEvent as globalThis.PointerEvent).pointerType !== "touch";
    onPick(name, { x: r.left, y: r.top }, byMouse ? { x: e.clientX, y: e.clientY } : null);
    shut(true);
  }
  function key(e: KeyboardEvent) {
    const by = steps[e.key];
    if (e.key === "Escape") {
      e.preventDefault();
      shut();
    } else if (e.key === "Enter" && e.target === find.current) {
      e.preventDefault();
      if (chosen) pick(chosen.id);
    } else if (by && (e.target !== find.current || !query)) {
      e.preventDefault();
      step(by);
    }
  }

  return (
    <dialog
      ref={dialog}
      tabIndex={-1}
      className={"ov-picker" + (closing ? " closing" : "")}
      aria-label={t.ovAdd}
      onKeyDown={key}
      onCancel={(e) => {
        e.preventDefault();
        shut();
      }}
    >
      <div className="ov-find">
        <div>
          <label htmlFor={id}>{t.ovAdd}</label>
          <input
            id={id}
            ref={find}
            type="search"
            autoComplete="off"
            placeholder={t.ovFind}
            value={query}
            onChange={(e) => {
              const next = matching(e.target.value);
              setQuery(e.target.value);
              const old = next.find((k) => k.id === lit);
              if (next.length && (!old || has(old))) setLit(best(next)!.id);
              track.current!.scrollLeft = 0;
            }}
          />
          <button type="button" onClick={() => shut()}>
            {t.close}
          </button>
        </div>
        <div role="group" aria-label={t.ovGroups}>
          {groups.map((group) => {
            const first = best(found.filter((k) => k.group === group));
            return (
              <button key={group} type="button" aria-pressed={chosen?.group === group} disabled={!first} onClick={() => first && show(first.id)}>
                {group}
              </button>
            );
          })}
        </div>
      </div>
      <div className="ov-stage" ref={stage}>
        {found.length > 0 && (
          <div className="ov-beam" ref={beam} aria-hidden="true">
            <i />
            <b />
          </div>
        )}
        <div className="ov-track" ref={track} onPointerDown={pan} onScroll={scrolled}>
          {found.map((k) => (
            <button
              key={k.id}
              type="button"
              className={k.id === lit ? "lit" : undefined}
              aria-disabled={has(k) || undefined}
              data-pick={k.id}
              aria-label={fmt(has(k) ? t.ovPlacedOf : t.ovAddOf, { name: k.name, purpose: k.purpose })}
              // Moving, not entering: a card that scrolls under a resting pointer keeps out of the light.
              onPointerMove={(e) => e.pointerType === "mouse" && !panned.current && setLit(k.id)}
              onFocus={() => setLit(k.id)}
              onClick={(e) => pick(k.id, e)}
            >
              <Mini kind={k} placed={has(k)}>
                {preview(k.id)}
              </Mini>
            </button>
          ))}
          {!found.length && <p role="status">{t.ovNoMatch}</p>}
        </div>
      </div>
      {chosen && (
        <div className="ov-choose">
          <button type="button" className="ov-step" aria-label={t.ovPrevious} onClick={() => step(-1)}>
            <Icon name="chevron" />
          </button>
          <button type="button" className="primary" aria-disabled={has(chosen) || undefined} onClick={(e) => pick(chosen.id, e)}>
            {fmt(has(chosen) ? t.ovPlaced : t.ovChoose, { name: chosen.name })}
          </button>
          <button type="button" className="ov-step" aria-label={t.ovNext} onClick={() => step(1)}>
            <Icon name="chevron" />
          </button>
        </div>
      )}
    </dialog>
  );
}
