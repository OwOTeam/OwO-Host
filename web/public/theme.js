// Applies a saved theme before the first paint, so dark mode never flashes white. A file of its own:
// the panel's Content-Security-Policy allows no scripts inside the page.
try {
  const saved = localStorage.getItem("owo-theme");
  if (saved === "light" || saved === "dark") document.documentElement.dataset.theme = saved;
} catch {
  // Storage is blocked: the system's theme applies.
}
