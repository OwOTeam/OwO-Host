import { useEffect, useRef, useSyncExternalStore, type RefObject } from "react";

// Page changes stay in the loaded app: the history changes and the shell redraws, without a reload.
const CHANGED = "owo-navigate";

/** Opens a panel page, such as "/vms" or "/vms/<id>#snapshots". With replace, "back" does not return to the one before. */
export function go(url: string, replace = false) {
  if (url !== location.pathname + location.search + location.hash) history[replace ? "replaceState" : "pushState"](null, "", url);
  dispatchEvent(new Event(CHANGED));
}

function subscribe(changed: () => void) {
  addEventListener(CHANGED, changed);
  addEventListener("popstate", changed);
  return () => {
    removeEventListener(CHANGED, changed);
    removeEventListener("popstate", changed);
  };
}

/** The current path; the component redraws when it changes. */
export function usePath() {
  return useSyncExternalStore(subscribe, () => location.pathname);
}

/** One value of the address's query, such as the part of the settings page; the component redraws when it changes. */
export function useQuery(name: string) {
  return useSyncExternalStore(subscribe, () => new URLSearchParams(location.search).get(name));
}

/** Plain clicks on links to other panel pages open them in place; new tabs, downloads and in-page anchors work as usual. */
export function followLinks() {
  document.addEventListener("click", (e) => {
    if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const link = (e.target as Element).closest?.("a[href]");
    if (!(link instanceof HTMLAnchorElement) || link.target || link.hasAttribute("download")) return;
    if (link.origin !== location.origin || link.pathname.startsWith("/api/")) return;
    if (link.pathname === location.pathname && link.hash) return;
    e.preventDefault();
    go(link.pathname + link.search + link.hash);
  });
}

/** A newly opened page starts at its top, or at the part the link names (such as #snapshots) once that part has loaded. */
export function useStartOfPage(path: string) {
  const opened = useRef(path);
  useEffect(() => {
    if (opened.current === path) return;
    opened.current = path;
    scrollTo(0, 0);
    const id = decodeURIComponent(location.hash.slice(1));
    if (!id) return;
    const show = () => {
      const part = document.getElementById(id);
      part?.scrollIntoView();
      return !!part;
    };
    if (show()) return;
    const watch = new MutationObserver(() => show() && watch.disconnect());
    watch.observe(document.body, { childList: true, subtree: true });
    const stop = setTimeout(() => watch.disconnect(), 5000);
    return () => {
      watch.disconnect();
      clearTimeout(stop);
    };
  }, [path]);
}

/**
 * In a navigation row that scrolls sideways, as on phones, puts the current page's link first.
 * Runs when `changed` changes (page or list of links) and when the row is resized; a row that fits does not move.
 */
export function useCurrentFirst(nav: RefObject<HTMLElement | null>, changed: string) {
  useEffect(() => {
    const row = nav.current;
    if (!row) return;
    const align = () => {
      const link = row.querySelector('[aria-current="page"]');
      if (!link || row.scrollWidth <= row.clientWidth) return;
      const inset = parseFloat(getComputedStyle(row).paddingInlineStart);
      row.scrollLeft += link.getBoundingClientRect().left - row.getBoundingClientRect().left - inset;
    };
    const watch = new ResizeObserver(align);
    watch.observe(row);
    return () => watch.disconnect();
  }, [nav, changed]);
}

/**
 * Shows the navigation's scrollbar while it is used (moved over, scrolled or walked through by keyboard)
 * and lets it fade a second later. Runs when `shown` changes, as the navigation comes and goes.
 */
export function useQuietScrollbar(nav: RefObject<HTMLElement | null>, shown: boolean) {
  useEffect(() => {
    const side = nav.current;
    if (!side) return;
    let rest = 0;
    const wake = () => {
      side.dataset.active = "";
      clearTimeout(rest);
      rest = window.setTimeout(() => delete side.dataset.active, 1000);
    };
    const events = ["scroll", "pointermove", "focusin"];
    events.forEach((name) => side.addEventListener(name, wake, { passive: true }));
    return () => {
      clearTimeout(rest);
      events.forEach((name) => side.removeEventListener(name, wake));
    };
  }, [nav, shown]);
}

/**
 * Keeps the names beside the icon rail level with their icons. The rail scrolls when the window is low,
 * which would clip anything inside it, so the names are fixed to the window and need to be told where to go.
 * Runs when `shown` changes, as the navigation comes and goes with the session.
 */
export function useRailLabels(nav: RefObject<HTMLElement | null>, shown: boolean) {
  useEffect(() => {
    const rail = nav.current;
    if (!rail) return;
    const place = () => {
      for (const item of rail.querySelectorAll<HTMLElement>("a, button")) {
        const box = item.getBoundingClientRect();
        item.style.setProperty("--label-y", `${box.top + box.height / 2}px`);
      }
    };
    const events = ["scroll", "pointerover", "focusin"];
    events.forEach((name) => rail.addEventListener(name, place, { passive: true }));
    const watch = new ResizeObserver(place);
    watch.observe(rail);
    return () => {
      events.forEach((name) => rail.removeEventListener(name, place));
      watch.disconnect();
    };
  }, [nav, shown]);
}
