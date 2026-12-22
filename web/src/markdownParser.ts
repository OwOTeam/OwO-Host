// A small, safe Markdown parser for release notes. It produces a tree, never HTML, so the page
// renders it as React elements and nothing in the notes can run as markup or script.
//
// Supported: headings, paragraphs (a newline is a line break, as on GitHub), bold, italic,
// strikethrough, inline code, fenced code, links and bare URLs (http, https, mailto only),
// images (shown as a link), quotes, bulleted, numbered, nested and task lists, tables, rules.
// Raw HTML is not supported: it is shown as the text it is.

export type Inline =
  | { type: "text"; text: string }
  | { type: "strong" | "em" | "del"; children: Inline[] }
  | { type: "code"; text: string }
  | { type: "link"; href: string; children: Inline[] }
  | { type: "image"; alt: string }
  | { type: "br" };

export type Align = "left" | "center" | "right" | null;

export type Block =
  | { type: "heading"; level: number; children: Inline[] }
  | { type: "paragraph"; children: Inline[] }
  | { type: "code"; lang: string; text: string }
  | { type: "quote"; children: Block[] }
  | { type: "rule" }
  | { type: "list"; ordered: boolean; start: number; items: ListItem[] }
  | { type: "table"; head: Inline[][]; align: Align[]; rows: Inline[][][] };

export interface ListItem {
  checked: boolean | null;
  children: Block[];
}

const MAX_DEPTH = 6;
const MAX_INLINE = 20000; // longer runs are shown as plain text instead of being scanned
const ESCAPABLE = "\\`*_{}[]()#+-.!|~<>";

/** Only web and mail links are followed. Anything else (javascript:, data:, relative) is not. */
export function safeHref(href: string): string | null {
  const value = href.trim();
  try {
    const url = new URL(value);
    return ["http:", "https:", "mailto:"].includes(url.protocol) ? value : null;
  } catch {
    return null;
  }
}

const isAlnum = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);
const isSpace = (c: string | undefined) => c === undefined || /\s/.test(c);

/** Finds the ] that closes the [ at start, skipping nested brackets and escapes. */
function closingBracket(s: string, start: number): number {
  let depth = 0;
  for (let i = start; i < s.length; i++) {
    if (s[i] === "\\") i++;
    else if (s[i] === "[") depth++;
    else if (s[i] === "]" && --depth === 0) return i;
  }
  return -1;
}

/** Reads (destination "title") starting at the "(" and returns the destination and the end. */
function linkTarget(s: string, open: number): { href: string; end: number } | null {
  let i = open + 1;
  while (s[i] === " ") i++;
  let href = "";
  if (s[i] === "<") {
    const close = s.indexOf(">", i);
    if (close < 0 || s.slice(i, close).includes("\n")) return null;
    href = s.slice(i + 1, close);
    i = close + 1;
  } else {
    let depth = 0;
    const from = i;
    while (i < s.length && !/\s/.test(s[i])) {
      if (s[i] === "(" && ++depth > 32) return null; // no real address nests this deep
      if (s[i] === ")") {
        if (depth === 0) break;
        depth--;
      }
      i++;
    }
    href = s.slice(from, i);
  }
  while (s[i] === " ") i++;
  if (s[i] === '"' || s[i] === "'") {
    const quote = s[i];
    const close = s.indexOf(quote, i + 1);
    if (close < 0) return null;
    i = close + 1;
    while (s[i] === " ") i++;
  }
  return s[i] === ")" ? { href, end: i + 1 } : null;
}

const TRAILING = ".,;:!?'\"";

/** Reads a bare URL at i and returns its end, leaving off trailing punctuation. */
function bareUrlEnd(s: string, i: number): number {
  let end = i;
  while (end < s.length && !/[\s<]/.test(s[end])) end++;
  let unopened = 0; // closing brackets without an opening one
  for (let k = i; k < end; k++) unopened += s[k] === ")" ? 1 : s[k] === "(" ? -1 : 0;
  while (end > i) {
    const c = s[end - 1];
    if (TRAILING.includes(c)) end--;
    else if (c === ")" && unopened > 0) {
      end--;
      unopened--;
    } else if ("]}".includes(c)) end--;
    else break;
  }
  return end;
}

/** The inline pass: code, links, emphasis and line breaks. depth stops runaway nesting. */
export function parseInline(s: string, depth = 0): Inline[] {
  if (depth > MAX_DEPTH || s.length > MAX_INLINE) return s ? [{ type: "text", text: s }] : [];
  const out: Inline[] = [];
  let text = "";
  const flush = () => {
    if (text) out.push({ type: "text", text });
    text = "";
  };
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === "\\" && i + 1 < s.length && ESCAPABLE.includes(s[i + 1])) {
      text += s[i + 1];
      i += 2;
      continue;
    }
    if (c === "\n") {
      text = text.replace(/ +$/, "");
      flush();
      out.push({ type: "br" });
      i++;
      continue;
    }
    if (c === "`") {
      let n = 0;
      while (s[i + n] === "`") n++;
      const ticks = "`".repeat(n);
      const close = s.indexOf(ticks, i + n);
      if (close > 0 && s[close + n] !== "`") {
        flush();
        out.push({ type: "code", text: s.slice(i + n, close).replace(/^ (.*) $/, "$1") });
        i = close + n;
        continue;
      }
      text += ticks;
      i += n;
      continue;
    }
    if (c === "[" || (c === "!" && s[i + 1] === "[")) {
      const image = c === "!";
      const open = image ? i + 1 : i;
      const close = closingBracket(s, open);
      if (close > 0 && s[close + 1] === "(") {
        const target = linkTarget(s, close + 1);
        if (target) {
          const label = s.slice(open + 1, close);
          const href = safeHref(target.href);
          flush();
          const children: Inline[] = image ? [{ type: "image", alt: label || target.href }] : parseInline(label, depth + 1);
          if (href) out.push({ type: "link", href, children });
          else out.push(...children);
          i = target.end;
          continue;
        }
      }
    }
    if (c === "<") {
      const m = /^<((?:https?:\/\/|mailto:)[^\s<>]+)>/.exec(s.slice(i, i + 2000));
      if (m) {
        const href = safeHref(m[1]);
        if (href) {
          flush();
          out.push({ type: "link", href, children: [{ type: "text", text: m[1] }] });
          i += m[0].length;
          continue;
        }
      }
    }
    const scheme = c === "h" || c === "H" ? /^https?:\/\//i.exec(s.slice(i, i + 8)) : null;
    if (scheme && !isAlnum(s[i - 1])) {
      const end = bareUrlEnd(s, i);
      const href = safeHref(s.slice(i, end));
      if (href && end > i + scheme[0].length) {
        flush();
        out.push({ type: "link", href, children: [{ type: "text", text: s.slice(i, end) }] });
        i = end;
        continue;
      }
    }
    if (c === "~" && s[i + 1] === "~" && !isSpace(s[i + 2])) {
      const close = s.indexOf("~~", i + 2);
      if (close > i + 2 && !isSpace(s[close - 1])) {
        flush();
        out.push({ type: "del", children: parseInline(s.slice(i + 2, close), depth + 1) });
        i = close + 2;
        continue;
      }
    }
    if (c === "*" && s.startsWith("***", i) && !isSpace(s[i + 3])) {
      const close = s.indexOf("***", i + 3);
      if (close > i + 3 && !isSpace(s[close - 1])) {
        flush();
        out.push({ type: "strong", children: [{ type: "em", children: parseInline(s.slice(i + 3, close), depth + 1) }] });
        i = close + 3;
        continue;
      }
    }
    if ((c === "*" || c === "_") && s[i + 1] === c && isSpace(s[i + 2])) {
      text += c + c; // "** " cannot open emphasis
      i += 2;
      continue;
    }
    if ((c === "*" || c === "_") && !isSpace(s[i + 1] ?? " ")) {
      const strong = s[i + 1] === c && !isSpace(s[i + 2]);
      const mark = strong ? c + c : c;
      const open = i + mark.length;
      // "_" inside a word is not emphasis (snake_case); "*" is.
      if (c === "_" && (isAlnum(s[i - 1]) || s[i - 1] === "_")) {
        text += c;
        i++;
        continue;
      }
      let close = s.indexOf(mark, open);
      while (close > 0 && (isSpace(s[close - 1]) || (c === "_" && (isAlnum(s[close + mark.length]) || s[close + mark.length] === "_")))) {
        close = s.indexOf(mark, close + 1);
      }
      if (close > open) {
        flush();
        out.push({ type: strong ? "strong" : "em", children: parseInline(s.slice(open, close), depth + 1) });
        i = close + mark.length;
        continue;
      }
    }
    text += c;
    i++;
  }
  flush();
  return out;
}

// ---- blocks ----

// The lookaheads take the whole run of marks at once, so a long one is not tried again and again.
const FENCE = /^ {0,3}(`{3,}(?!`)|~{3,}(?!~))([^`]*)$/;
const HEADING = /^ {0,3}(#{1,6})(?:\s+(.*?))?(?:\s+#+)?\s*$/;
const RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^ {0,3}>/;
const LIST = /^( *)([-*+]|\d{1,9}[.)])( +|$)(.*)$/;
const DELIMITER = /^\s*\|?\s*:?-{1,}:?\s*(\|\s*:?-{1,}:?\s*)*\|?\s*$/;

const isBlank = (line: string) => /^\s*$/.test(line);
const indentOf = (line: string) => /^ */.exec(line)![0].length;

function splitRow(line: string): string[] {
  let row = line.trim();
  if (row.startsWith("|")) row = row.slice(1);
  if (row.endsWith("|") && !row.endsWith("\\|")) row = row.slice(0, -1);
  const cells: string[] = [];
  let cell = "";
  for (let i = 0; i < row.length; i++) {
    if (row[i] === "\\" && row[i + 1] === "|") {
      cell += "|";
      i++;
    } else if (row[i] === "|") {
      cells.push(cell.trim());
      cell = "";
    } else cell += row[i];
  }
  cells.push(cell.trim());
  return cells;
}

function startsTable(lines: string[], i: number): boolean {
  return i + 1 < lines.length && lines[i].includes("|") && DELIMITER.test(lines[i + 1]) && lines[i + 1].includes("-") &&
    splitRow(lines[i]).length === splitRow(lines[i + 1]).length;
}

/** True when this line begins something other than a paragraph. */
function interrupts(lines: string[], i: number): boolean {
  const line = lines[i];
  if (FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line)) return true;
  const m = LIST.exec(line);
  if (m && m[4] !== "" && (!/^\d/.test(m[2]) || /^1[.)]$/.test(m[2]))) return true;
  return startsTable(lines, i);
}

function parseList(lines: string[], from: number, depth: number): { block: Block; next: number } {
  const first = LIST.exec(lines[from])!;
  const base = first[1].length;
  const ordered = /^\d/.test(first[2]);
  const start = ordered ? parseInt(first[2], 10) : 1;
  const items: ListItem[] = [];
  let i = from;
  while (i < lines.length) {
    const m = LIST.exec(lines[i]);
    if (!m || m[1].length < base || m[1].length > base + 3 || /^\d/.test(m[2]) !== ordered) break;
    const content = m[1].length + m[2].length + Math.min(Math.max(m[3].length, 1), 4);
    const body: string[] = [m[4]];
    i++;
    while (i < lines.length) {
      const line = lines[i];
      if (isBlank(line)) {
        let j = i;
        while (j < lines.length && isBlank(lines[j])) j++;
        if (j < lines.length && indentOf(lines[j]) >= content) {
          for (; i < j; i++) body.push("");
          continue;
        }
        break;
      }
      if (indentOf(line) >= content) {
        body.push(line.slice(content));
        i++;
      } else if (!interrupts(lines, i) && !LIST.test(line)) {
        body.push(line.trim()); // a lazy continuation of the item's paragraph
        i++;
      } else break;
    }
    let checked: boolean | null = null;
    const task = /^\[([ xX])\]\s+/.exec(body[0]);
    if (task) {
      checked = task[1] !== " ";
      body[0] = body[0].slice(task[0].length);
    }
    items.push({ checked, children: blocks(body, depth + 1) });
    while (i < lines.length && isBlank(lines[i]) && i + 1 < lines.length && LIST.test(lines[i + 1])) i++; // a loose list
  }
  return { block: { type: "list", ordered, start, items }, next: i };
}

function blocks(lines: string[], depth: number): Block[] {
  const out: Block[] = [];
  if (depth > MAX_DEPTH) {
    const text = lines.join("\n").trim();
    return text ? [{ type: "paragraph", children: [{ type: "text", text }] }] : [];
  }
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (isBlank(line)) {
      i++;
      continue;
    }
    const fence = FENCE.exec(line);
    if (fence) {
      const mark = fence[1];
      const body: string[] = [];
      i++;
      const closing = new RegExp("^ {0,3}" + (mark[0] === "`" ? "`" : "~") + "{" + mark.length + ",}\\s*$");
      while (i < lines.length && !closing.test(lines[i])) body.push(lines[i++]);
      i++; // the closing fence; a missing one runs to the end
      out.push({ type: "code", lang: fence[2].trim().split(/\s/)[0], text: body.join("\n") });
      continue;
    }
    const heading = HEADING.exec(line);
    if (heading) {
      out.push({ type: "heading", level: heading[1].length, children: parseInline(heading[2] ?? "") });
      i++;
      continue;
    }
    if (RULE.test(line)) {
      out.push({ type: "rule" });
      i++;
      continue;
    }
    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && QUOTE.test(lines[i])) body.push(lines[i++].replace(/^ {0,3}> ?/, ""));
      out.push({ type: "quote", children: blocks(body, depth + 1) });
      continue;
    }
    if (LIST.test(line)) {
      const { block, next } = parseList(lines, i, depth);
      out.push(block);
      i = next;
      continue;
    }
    if (startsTable(lines, i)) {
      const head = splitRow(line);
      const align = splitRow(lines[i + 1]).map((cell): Align =>
        cell.startsWith(":") && cell.endsWith(":") ? "center" : cell.endsWith(":") ? "right" : cell.startsWith(":") ? "left" : null,
      );
      const rows: Inline[][][] = [];
      i += 2;
      while (i < lines.length && !isBlank(lines[i]) && lines[i].includes("|")) {
        const cells = splitRow(lines[i++]);
        rows.push(head.map((_, n) => parseInline(cells[n] ?? "", 1)));
      }
      out.push({ type: "table", head: head.map((cell) => parseInline(cell, 1)), align, rows });
      continue;
    }
    const body = [line];
    i++;
    while (i < lines.length && !isBlank(lines[i]) && !interrupts(lines, i)) body.push(lines[i++]);
    out.push({ type: "paragraph", children: parseInline(body.map((l) => l.trim()).join("\n")) });
  }
  return out;
}

export function parseMarkdown(source: string): Block[] {
  return blocks(source.replace(/\r\n?/g, "\n").split("\n"), 0);
}
