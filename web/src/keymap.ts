/**
 * Keys by their place on a US keyboard. VMware's VNC passes on which key was pressed, not which
 * character was meant, so a character that needs Shift has to be typed with Shift held.
 */
export interface Stroke {
  keysym: number;
  code: string;
  shift?: boolean;
}

const key = (keysym: number, code: string): Stroke => ({ keysym, code });
const letter = (c: string) => key(c.charCodeAt(0), "Key" + c.toUpperCase());

export const shift = key(0xffe1, "ShiftLeft");
const ctrl = key(0xffe3, "ControlLeft");
const alt = key(0xffe9, "AltLeft");
const win = key(0xffeb, "MetaLeft");
const tab = key(0xff09, "Tab");

/** Keys a browser or the viewer's own system keeps for itself, pressed together from a menu. */
export const combos: { name: string; keys: Stroke[] }[] = [
  { name: "Win", keys: [win] },
  { name: "Win + R", keys: [win, letter("r")] },
  { name: "Win + E", keys: [win, letter("e")] },
  { name: "Alt + Tab", keys: [alt, tab] },
  { name: "Alt + F4", keys: [alt, key(0xffc1, "F4")] },
  { name: "Ctrl + Shift + Esc", keys: [ctrl, shift, key(0xff1b, "Escape")] },
  { name: "Ctrl + W", keys: [ctrl, letter("w")] },
  { name: "Ctrl + Alt + F3", keys: [ctrl, alt, key(0xffc0, "F3")] },
  { name: "PrintScreen", keys: [key(0xff61, "PrintScreen")] },
];

// What each key types without and with Shift.
const marks: [string, string, string][] = [
  ["`", "~", "Backquote"], ["1", "!", "Digit1"], ["2", "@", "Digit2"], ["3", "#", "Digit3"],
  ["4", "$", "Digit4"], ["5", "%", "Digit5"], ["6", "^", "Digit6"], ["7", "&", "Digit7"],
  ["8", "*", "Digit8"], ["9", "(", "Digit9"], ["0", ")", "Digit0"], ["-", "_", "Minus"],
  ["=", "+", "Equal"], ["[", "{", "BracketLeft"], ["]", "}", "BracketRight"], ["\\", "|", "Backslash"],
  [";", ":", "Semicolon"], ["'", '"', "Quote"], [",", "<", "Comma"], [".", ">", "Period"], ["/", "?", "Slash"],
];

const typed = new Map<string, Stroke>([
  [" ", key(0x20, "Space")],
  ["\n", key(0xff0d, "Enter")],
  ["\t", tab],
]);
for (const [plain, shifted, code] of marks) {
  typed.set(plain, key(plain.charCodeAt(0), code));
  typed.set(shifted, { ...key(shifted.charCodeAt(0), code), shift: true });
}
for (const c of "abcdefghijklmnopqrstuvwxyz") {
  typed.set(c, letter(c));
  typed.set(c.toUpperCase(), { ...letter(c), keysym: c.toUpperCase().charCodeAt(0), shift: true });
}

/** The key presses that type text, and the characters no key types. */
export function strokes(text: string) {
  const keys: Stroke[] = [];
  const unknown = new Set<string>();
  for (const c of text.replace(/\r\n?/g, "\n")) {
    const stroke = typed.get(c);
    if (stroke) keys.push(stroke);
    else unknown.add(c);
  }
  return { keys, unknown: [...unknown] };
}
