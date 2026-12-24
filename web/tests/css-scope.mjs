// All stylesheets end up in one bundle. A page stylesheet must not start a rule with a class that another
// stylesheet also starts rules with, or it silently restyles other pages. Runs on Node, no browser.
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";

const dir = new URL("../src/", import.meta.url);
const sheets = readdirSync(dir).filter((name) => name.endsWith(".css"));

/** Parts of a selector between any of the marks, leaving what stands in parentheses, as in :is(.a, .b), whole. */
function split(text, marks) {
  const parts = [""];
  let depth = 0;
  for (const c of text) {
    if (c === "(") depth++;
    if (c === ")") depth--;
    if (!depth && marks.includes(c)) parts.push("");
    else parts[parts.length - 1] += c;
  }
  return parts;
}

/** Classes in the first compound of every selector, per stylesheet. */
function leadingClasses(css) {
  const found = new Set();
  css = css.replace(/\/\*[\s\S]*?\*\//g, "");
  for (const [, selectors] of css.matchAll(/([^{}@;]+)\{/g)) {
    for (const selector of split(selectors, ",")) {
      const first = split(selector.trim(), " >+~\n")[0];
      for (const [, name] of first.matchAll(/\.([\w-]+)/g)) found.add(name);
    }
  }
  return found;
}

const leading = Object.fromEntries(sheets.map((name) => [name, leadingClasses(readFileSync(new URL(name, dir), "utf8"))]));
const clashes = [];
for (const page of sheets.filter((name) => name !== "style.css")) {
  for (const name of leading[page]) {
    const others = sheets.filter((other) => other !== page && leading[other].has(name));
    if (others.length) clashes.push(`.${name} starts rules in ${page} and ${others.join(", ")}`);
  }
}
assert.deepEqual(clashes, [], "move shared classes to style.css or scope them under the page:\n" + clashes.join("\n"));
console.log(`No leading-class clashes across ${sheets.length} stylesheets`);
