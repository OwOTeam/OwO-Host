// Shared check: data tables keep every cell one line high. Runs in the page through page.evaluate.
// Inside a cell, each block (a name, the path under it, a status with its button) must be a single
// line, and nothing may stick out of the cell; long text belongs in a Clip, which ends in an
// ellipsis. Tables of sentences, in rendered documents (.markdown) or marked table.prose like the
// CLI manual's settings, are meant to wrap and are left out.
export function wrappedCells() {
  const problems = [];
  const shown = (el) => {
    const r = el.getBoundingClientRect();
    return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden";
  };
  const inline = new Set(["inline", "inline-block", "inline-flex", "inline-grid", "contents"]);
  for (const cell of document.querySelectorAll("main table :is(td, th), dialog[open] :is(td, th, li)")) {
    if (cell.closest(".markdown, table.prose, .sr-only") || !shown(cell)) continue;
    // The block a box belongs to: its nearest non-inline ancestor inside the cell.
    const blockOf = (el) => {
      while (el !== cell && inline.has(getComputedStyle(el).display)) el = el.parentElement;
      return el;
    };
    const groups = new Map();
    const add = (el, rect) => {
      const block = blockOf(el);
      if (!groups.has(block)) groups.set(block, []);
      groups.get(block).push(rect);
    };
    const walker = document.createTreeWalker(cell, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const parent = n.parentElement;
      if (!n.textContent.trim() || parent.closest(".sr-only, .clip-tip") || !shown(parent)) continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      for (const r of range.getClientRects()) if (r.width > 0) add(parent, r);
    }
    for (const el of cell.querySelectorAll("button, select, input, .badge, .pill")) if (shown(el)) add(el.parentElement, el.getBoundingClientRect());
    const text = cell.textContent.trim().replace(/\s+/g, " ").slice(0, 60);
    for (const boxes of groups.values()) {
      const mid = (r) => (r.top + r.bottom) / 2;
      const first = mid(boxes[0]);
      if (boxes.some((r) => Math.abs(mid(r) - first) > Math.max(8, r.height / 2))) {
        problems.push(`wraps: ${text}`);
        break;
      }
    }
    if (cell.scrollWidth > cell.clientWidth + 1) problems.push(`spills ${cell.scrollWidth - cell.clientWidth}px: ${text}`);
  }
  return [...new Set(problems)];
}
