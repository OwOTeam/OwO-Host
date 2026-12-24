// Applies the saved theme and interface before the first paint, so neither flashes. A file of its
// own: the panel's Content-Security-Policy allows no scripts inside the page. src/appearance.ts uses
// the same keys and takes over afterwards.
try {
  const root = document.documentElement;
  const theme = localStorage.getItem("owo-theme");
  if (theme === "light" || theme === "dark") root.dataset.theme = theme;
  if (localStorage.getItem("owo-interface") === "glass") root.dataset.interface = "glass";
} catch {
  // Storage is blocked: the system's theme and the classic interface apply.
}
