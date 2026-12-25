import { useEffect, useRef, useState, type KeyboardEvent } from "react";

/**
 * A menu that opens in the top layer beside its button, so nothing cuts it off. Give the button
 * `ref={button}` and `popoverTarget`, the menu `ref={menu}`, `popover="auto"` and `onKeyDown={onKey}`.
 */
export function useMenu() {
  const button = useRef<HTMLButtonElement>(null);
  const menu = useRef<HTMLDivElement>(null);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const el = menu.current;
    if (!el) return;
    const place = () => {
      const anchor = button.current!.getBoundingClientRect();
      const gap = 4;
      const { offsetWidth: width, offsetHeight: height } = el;
      const below = anchor.bottom + gap + height <= innerHeight || anchor.top < height;
      el.style.left = Math.max(8, Math.min(anchor.right - width, document.documentElement.clientWidth - width - 8)) + "px";
      el.style.top = Math.max(8, Math.min(below ? anchor.bottom + gap : anchor.top - gap - height, innerHeight - height - 8)) + "px";
    };
    const close = () => el.matches(":popover-open") && el.hidePopover();
    const toggled = (event: Event) => {
      const shown = (event as ToggleEvent).newState === "open";
      setOpen(shown);
      if (!shown) return;
      place();
      el.querySelector<HTMLElement>("[role=menuitem]")?.focus();
    };
    el.addEventListener("toggle", toggled);
    // Stay with the button while the page moves; without it in sight the menu has no place.
    const follow = () => {
      if (!el.matches(":popover-open")) return;
      const { bottom, top } = button.current!.getBoundingClientRect();
      if (bottom < 0 || top > innerHeight) close();
      else place();
    };
    addEventListener("resize", follow);
    addEventListener("scroll", follow, { passive: true });
    return () => {
      el.removeEventListener("toggle", toggled);
      removeEventListener("resize", follow);
      removeEventListener("scroll", follow);
    };
  }, []);

  const close = () => menu.current?.hidePopover();
  function onKey(event: KeyboardEvent) {
    const items = [...menu.current!.querySelectorAll<HTMLElement>("[role=menuitem]:not(:disabled)")];
    const at = items.indexOf(document.activeElement as HTMLElement);
    const next = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: items.length - 1 }[event.key];
    if (event.key === "Tab") return close();
    if (next === undefined) return;
    event.preventDefault();
    items[(next + items.length) % items.length].focus();
  }
  return { button, menu, open, close, onKey };
}
