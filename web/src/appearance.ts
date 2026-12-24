import { store, stored } from "./storage";

// theme.js applies both choices before the first paint and uses the same keys.
const themeKey = "owo-theme";
const styleKey = "owo-interface";

export const themes = ["system", "light", "dark"] as const;
export type Theme = (typeof themes)[number];

/** Two looks for the same pages: style.css alone is the classic one, glass.css is put on top. */
export const interfaces = ["classic", "glass"] as const;
export type Interface = (typeof interfaces)[number];

const saved = <T extends string>(key: string, allowed: readonly T[]) => allowed.find((name) => name === stored(key)) ?? allowed[0];
export const savedTheme = () => saved(themeKey, themes);
export const savedInterface = () => saved(styleKey, interfaces);

export function applyTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme;
  store(themeKey, theme);
}

export function applyInterface(name: Interface) {
  document.documentElement.dataset.interface = name;
  store(styleKey, name);
}

/**
 * Blurring what scrolls past is the most expensive thing on the page. Where scrolling twice drops
 * below 25 frames a second, as in a remote desktop, the glass turns solid until the next visit.
 */
export function watchGlass() {
  const root = document.documentElement;
  let running = false;
  let slow = 0;
  const measure = () => {
    if (running || root.dataset.interface !== "glass" || root.dataset.glass === "off") return;
    running = true;
    let frames = -1;
    let start = 0;
    const count = (now: number) => {
      if (++frames === 0) start = now;
      if (now - start < 400) return void requestAnimationFrame(count);
      running = false;
      if (frames / (now - start) < 0.025 && ++slow > 1) root.dataset.glass = "off";
    };
    requestAnimationFrame(count);
  };
  addEventListener("scroll", measure, { passive: true });
  return () => removeEventListener("scroll", measure);
}
