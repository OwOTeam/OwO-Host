// The release-notes Markdown parser: formatting that matters, and the safety of what it emits.
// Runs on Node directly (type stripping), no browser needed.
import assert from "node:assert/strict";
import { parseInline, parseMarkdown, safeHref } from "../src/markdownParser.ts";

const text = (inlines) =>
  inlines
    .map((n) => (n.type === "text" ? n.text : n.type === "br" ? "\n" : n.type === "code" ? n.text : n.type === "image" ? n.alt : text(n.children)))
    .join("");
const find = (inlines, type) => inlines.find((n) => n.type === type);
const links = (inlines) =>
  inlines.flatMap((n) => (n.type === "link" ? [n.href] : n.children ? links(n.children) : []));
const walk = (blocks, visit) => {
  for (const b of blocks) {
    visit(b);
    for (const key of ["children", "items", "rows"]) {
      const v = b[key];
      if (Array.isArray(v)) walk(v.flatMap((x) => (x.children && !x.type ? x.children : x.type ? [x] : [])), visit);
    }
  }
};
const allInlines = (blocks) => {
  const out = [];
  const grab = (b) => {
    if (b.type === "heading" || b.type === "paragraph") out.push(...b.children);
    if (b.type === "list") b.items.forEach((i) => out.push(...allInlines(i.children)));
    if (b.type === "quote") out.push(...allInlines(b.children));
    if (b.type === "table") [b.head, ...b.rows].flat().forEach((c) => out.push(...c));
  };
  blocks.forEach(grab);
  return out;
};

// A real changelog section, the kind this project publishes.
{
  const blocks = parseMarkdown(
    "### 新增\n\n- 管理员密码登录，可经 HTTPS 在局域网访问。\n- 告警：虚拟机意外停止、读不到清单，`owohostctl config alert` 管理渠道。\n- **重要**：先运行 `sudo owohostctl autoapply on`\n\n### 变更\n\n- 安装更新时拒绝回退。\n",
  );
  assert.equal(blocks.length, 4);
  assert.deepEqual([blocks[0].type, blocks[0].level, text(blocks[0].children)], ["heading", 3, "新增"]);
  assert.equal(blocks[1].items.length, 3);
  assert.equal(text(blocks[1].items[0].children[0].children), "管理员密码登录，可经 HTTPS 在局域网访问。");
  const second = blocks[1].items[1].children[0].children;
  assert.equal(find(second, "code").text, "owohostctl config alert");
  const third = blocks[1].items[2].children[0].children;
  assert.equal(text(find(third, "strong").children), "重要");
  assert.equal(find(third, "code").text, "sudo owohostctl autoapply on");
}

// What GitHub generates for a release.
{
  const blocks = parseMarkdown(
    "## What's Changed\n* feat: add alerts by @tommy in https://github.com/OwOTeam/OwO-Host/pull/12\n* fix: reload (#13)\n\n**Full Changelog**: https://github.com/OwOTeam/OwO-Host/compare/v0.2.0...v0.2.1",
  );
  assert.equal(blocks[0].level, 2);
  assert.equal(text(blocks[0].children), "What's Changed");
  assert.deepEqual(links(blocks[1].items[0].children[0].children), ["https://github.com/OwOTeam/OwO-Host/pull/12"]);
  assert.deepEqual(links(blocks[2].children), ["https://github.com/OwOTeam/OwO-Host/compare/v0.2.0...v0.2.1"]);
  assert.equal(text(find(blocks[2].children, "strong").children), "Full Changelog");
}

// Emphasis, and where it must not apply.
{
  const i = (s) => parseInline(s);
  assert.equal(text(find(i("a **b** c"), "strong").children), "b");
  assert.equal(text(find(i("a *b* c"), "em").children), "b");
  assert.equal(text(find(i("a ~~b~~ c"), "del").children), "b");
  const both = find(i("***both***"), "strong");
  assert.equal(both.children[0].type, "em");
  assert.equal(text(i("snake_case_name and 2 * 3 * 4")), "snake_case_name and 2 * 3 * 4");
  assert.equal(find(i("snake_case_name"), "em"), undefined);
  assert.equal(text(i("** not bold")), "** not bold");
  const dunder = i("window.__xss = 1 and window.__xss = 2, file_a_b and x__y__z");
  assert(dunder.every((n) => n.type === "text"), "double underscores in names must not turn into emphasis");
  assert.equal(text(dunder), "window.__xss = 1 and window.__xss = 2, file_a_b and x__y__z");
  assert.equal(find(i("an _emphasis_ here"), "em").children[0].text, "emphasis");
  assert.equal(find(i("a __strong__ one"), "strong").children[0].text, "strong");
  assert.equal(text(i("\\*literal\\* and \\`tick\\`")), "*literal* and `tick`");
  assert.equal(text(i("`a **b** c`")), "a **b** c", "code is not parsed");
  assert.equal(find(i("`a **b** c`"), "code").text, "a **b** c");
  assert.equal(text(i("unclosed `code and **bold")), "unclosed `code and **bold");
  assert.equal(find(i("**中文加粗**后面"), "strong").children[0].text, "中文加粗");
}

// Links: only web and mail addresses are ever followed.
{
  const hrefs = (s) => links(parseInline(s));
  assert.deepEqual(hrefs("[x](https://example.com/a?b=c \"title\")"), ["https://example.com/a?b=c"]);
  assert.deepEqual(hrefs("[x](<https://example.com/a b>)"), ["https://example.com/a b"], "angle brackets allow a space, as in CommonMark");
  assert.equal(text(parseInline("[x](https://example.com/a b)")), "[x](https://example.com/a b)", "without them a space ends the address: no link target, the text stays as typed");
  assert.deepEqual(hrefs("see <https://example.com/x> now"), ["https://example.com/x"]);
  assert.deepEqual(hrefs("mail [me](mailto:a@b.example)"), ["mailto:a@b.example"]);
  assert.deepEqual(hrefs("end of sentence https://example.com/page."), ["https://example.com/page"]);
  assert.deepEqual(hrefs("(see https://example.com/page)"), ["https://example.com/page"]);
  assert.deepEqual(hrefs("https://en.wikipedia.org/wiki/Foo_(bar) is"), ["https://en.wikipedia.org/wiki/Foo_(bar)"]);
  assert.deepEqual(hrefs("https://a.example, then https://b.example!"), ["https://a.example", "https://b.example"]);
  for (const bad of [
    "[x](javascript:alert(1))",
    "[x](JaVaScRiPt:alert(1))",
    "[x](data:text/html;base64,PHNjcmlwdD4=)",
    "[x](vbscript:msgbox)",
    "[x](/relative/path)",
    "[x](//evil.example/x)",
    "[x]( javascript:alert(1))",
    "<javascript:alert(1)>",
    "[x](file:///etc/passwd)",
  ]) {
    assert.deepEqual(hrefs(bad), [], bad);
  }
  assert.equal(text(parseInline("[click me](javascript:alert(1))")), "click me", "the label stays, the link goes");
  assert.equal(safeHref("https://ok.example"), "https://ok.example");
  assert.equal(safeHref("javascript:1"), null);
  assert.equal(safeHref("  https://ok.example  "), "https://ok.example");
  // Images are not loaded from anywhere; they show as a link.
  const image = parseInline("![screenshot](https://example.com/shot.png)");
  assert.equal(image[0].type, "link");
  assert.deepEqual(image[0].children, [{ type: "image", alt: "screenshot" }]);
  assert.deepEqual(links(parseInline("![x](javascript:alert(1))")), []);
}

// Raw HTML is only ever text.
{
  const blocks = parseMarkdown('<script>alert(1)</script>\n\n<img src=x onerror="alert(1)">\n\n<b>bold?</b> <a href="https://x.example">a</a>');
  assert.equal(blocks.length, 3);
  assert.equal(text(blocks[0].children), "<script>alert(1)</script>");
  assert.equal(text(blocks[1].children), '<img src=x onerror="alert(1)">');
  assert.equal(find(blocks[2].children, "strong"), undefined);
  assert.deepEqual(links(blocks[2].children), []);
  for (const n of allInlines(blocks)) assert(["text", "br"].includes(n.type), "only text came out: " + n.type);
}

// Lists.
{
  const nested = parseMarkdown("- one\n  - one.a\n  - one.b\n    - deep\n- two\n\n1. first\n2. second\n\n3. third\n");
  assert.equal(nested[0].type, "list");
  assert.equal(nested[0].items.length, 2);
  const inner = nested[0].items[0].children;
  assert.equal(inner[1].type, "list");
  assert.equal(inner[1].items.length, 2);
  assert.equal(inner[1].items[1].children[1].items[0].children[0].children[0].text, "deep");
  assert.equal(nested[1].ordered, true);
  assert.equal(nested[1].items.length, 3, "a blank line does not end a numbered list");
  const start = parseMarkdown("3. c\n4. d");
  assert.equal(start[0].start, 3);

  const tasks = parseMarkdown("- [x] done\n- [ ] todo\n- plain");
  assert.deepEqual(tasks[0].items.map((i) => i.checked), [true, false, null]);
  assert.equal(text(tasks[0].items[0].children[0].children), "done");

  const mixed = parseMarkdown("- bullet\n1. number");
  assert.deepEqual(mixed.map((b) => b.type + (b.ordered ? "#" : "")), ["list", "list#"]);

  const lazy = parseMarkdown("- first line\ncontinues here\n- next");
  assert.equal(lazy[0].items.length, 2);
  assert.equal(text(lazy[0].items[0].children[0].children), "first line\ncontinues here");

  const withBlocks = parseMarkdown("- item\n\n  second paragraph\n\n  ```\n  code\n  ```\n- next");
  assert.equal(withBlocks[0].items[0].children.map((b) => b.type).join(), "paragraph,paragraph,code");
  assert.equal(withBlocks[0].items[0].children[2].text, "code");
  assert.equal(parseMarkdown("-")[0].items.length, 1, "a lone marker is an empty item, not a crash");
}

// Code blocks keep their content exactly.
{
  const fenced = parseMarkdown("```sh\nsudo owohostctl update\n# **not bold** <b>\n```\nafter");
  assert.equal(fenced[0].type, "code");
  assert.equal(fenced[0].lang, "sh");
  assert.equal(fenced[0].text, "sudo owohostctl update\n# **not bold** <b>");
  assert.equal(fenced[1].type, "paragraph");
  assert.equal(parseMarkdown("~~~\ntilde\n~~~")[0].text, "tilde");
  assert.equal(parseMarkdown("```\nnever closed\n- not a list")[0].text, "never closed\n- not a list");
  assert.equal(parseMarkdown("````\n```\ninner\n```\n````")[0].text, "```\ninner\n```");
}

// Quotes, rules, headings.
{
  const blocks = parseMarkdown("> note\n> - item\n\n---\n\n#### four ####\n####### seven");
  assert.equal(blocks[0].type, "quote");
  assert.deepEqual(blocks[0].children.map((b) => b.type), ["paragraph", "list"]);
  assert.equal(blocks[1].type, "rule");
  assert.equal(text(blocks[2].children), "four");
  assert.equal(blocks[3].type, "paragraph", "seven hashes is not a heading");
  assert.equal(parseMarkdown("***")[0].type, "rule");
  assert.equal(parseMarkdown("- - -")[0].type, "rule");
  assert.equal(parseMarkdown("#hashtag")[0].type, "paragraph");
  assert.equal(parseMarkdown("#")[0].type, "heading");
}

// Tables.
{
  const [table] = parseMarkdown("| 项目 | 状态 | 数量 |\n|:--|:-:|--:|\n| 告警 | `ok` | 5 |\n| a \\| b | **x** |\n");
  assert.equal(table.type, "table");
  assert.deepEqual(table.align, ["left", "center", "right"]);
  assert.equal(text(table.head[0]), "项目");
  assert.equal(table.rows.length, 2);
  assert.equal(find(table.rows[0][1], "code").text, "ok");
  assert.equal(text(table.rows[1][0]), "a | b");
  assert.equal(table.rows[1].length, 3, "a short row is padded");
  assert.equal(text(table.rows[1][2]), "");
  assert.equal(parseMarkdown("a | b\nnot a table")[0].type, "paragraph");
  assert.equal(parseMarkdown("| a |\n| - |\n| 1 |")[0].type, "table");
}

// Paragraphs and line breaks.
{
  const [p] = parseMarkdown("line one\nline two  \nline three");
  assert.equal(text(p.children), "line one\nline two\nline three");
  assert.equal(p.children.filter((n) => n.type === "br").length, 2);
  assert.equal(parseMarkdown("a\r\nb\r\n\r\nc").length, 2);
  assert.deepEqual(parseMarkdown(""), []);
  assert.deepEqual(parseMarkdown("  \n\n  "), []);
}

// Hostile and pathological input must neither hang nor throw.
{
  const timed = (name, input, limit = 1500) => {
    const began = performance.now();
    const blocks = parseMarkdown(input);
    const took = performance.now() - began;
    assert(took < limit, `${name} took ${Math.round(took)} ms`);
    return blocks;
  };
  timed("many stars", "*".repeat(100000));
  timed("many underscores", "_a".repeat(20000));
  timed("many open brackets", "[".repeat(8000));
  timed("many open links", "[a](".repeat(5000));
  timed("many backticks", "`a".repeat(8000));
  timed("many tildes", "~~a".repeat(8000));
  timed("long fence with a backtick", "~".repeat(8000) + "`");
  timed("url with many brackets", "http://x" + ")".repeat(8000));
  timed("long line", "word ".repeat(200000));
  timed("many lines", "- item\n".repeat(20000));
  timed("many headings", "# h\n".repeat(20000));
  timed("many paragraphs", "para\n\n".repeat(20000));
  timed("table rows", "| a | b |\n|---|---|\n" + "| 1 | 2 |\n".repeat(20000));
  let nest = "- a\n";
  for (let i = 1; i < 80; i++) nest += " ".repeat(i * 2) + "- a\n";
  const deepList = timed("deep list", nest);
  let depth = 0;
  for (let node = deepList[0]; node && node.type === "list"; node = node.items[0].children.find((c) => c.type === "list")) depth++;
  assert(depth <= 8, "nesting is cut off, got " + depth);
  timed("deep quotes", "> ".repeat(500) + "x");
  timed("deep emphasis", "*a ".repeat(3000) + "*b".repeat(3000));
  timed("unclosed fence", "```\n" + "line\n".repeat(50000));
  timed("emphasis scan", "**a *".repeat(4000));
  timed("long url", "https://example.com/" + "a".repeat(100000));
  assert.doesNotThrow(() => parseMarkdown("\u0000\ud800 \u{1F600} [x]( ) ![]() `` ** __ ~~ <> <<>> \\"));
}

console.log("Markdown formatting, links, HTML, lists, code, tables and hostile input passed");
