// Loads axe-core into a page. A script element would be refused: the panel's
// Content-Security-Policy allows only its own scripts.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";

const source = readFileSync(createRequire(import.meta.url).resolve("axe-core/axe.min.js"), "utf8");
export const loadAxe = (page) => page.evaluate(source + ";0");
