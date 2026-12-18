import { Fragment, type ReactNode } from "react";
import { parseMarkdown, type Block, type Inline } from "./markdownParser";
import { t } from "./i18n";

function inline(items: Inline[]): ReactNode[] {
  return items.map((item, i) => {
    switch (item.type) {
      case "text":
        return item.text;
      case "image":
        return <Fragment key={i}>{t.imageAlt + item.alt}</Fragment>;
      case "br":
        return <br key={i} />;
      case "code":
        return <code key={i}>{item.text}</code>;
      case "strong":
        return <strong key={i}>{inline(item.children)}</strong>;
      case "em":
        return <em key={i}>{inline(item.children)}</em>;
      case "del":
        return <del key={i}>{inline(item.children)}</del>;
      case "link":
        return (
          <a key={i} href={item.href} target="_blank" rel="noopener noreferrer">
            {inline(item.children)}
          </a>
        );
    }
  });
}

// The page's own headings use h1 and h2 and the notes sit under an h3, so notes headings start at h4.
const levels = ["h4", "h4", "h5", "h6", "h6", "h6"] as const;

function render(items: Block[]): ReactNode[] {
  return items.map((block, i) => {
    switch (block.type) {
      case "heading": {
        const Tag = levels[block.level - 1];
        return <Tag key={i}>{inline(block.children)}</Tag>;
      }
      case "paragraph":
        return <p key={i}>{inline(block.children)}</p>;
      case "rule":
        return <hr key={i} />;
      case "quote":
        return <blockquote key={i}>{render(block.children)}</blockquote>;
      case "code":
        return (
          <pre key={i} tabIndex={0}>
            <code>{block.text}</code>
          </pre>
        );
      case "list": {
        const Tag = block.ordered ? "ol" : "ul";
        return (
          <Tag key={i} start={block.ordered && block.start !== 1 ? block.start : undefined}>
            {block.items.map((item, n) => (
              <li key={n} className={item.checked === null ? undefined : "task"}>
                {item.checked !== null && (
                  <input type="checkbox" checked={item.checked} disabled aria-label={item.checked ? t.done : t.notDone} />
                )}
                {render(item.children)}
              </li>
            ))}
          </Tag>
        );
      }
      case "table":
        return (
          <div key={i} className="md-table" tabIndex={0} role="region" aria-label={t.table}>
            <table>
              <thead>
                <tr>
                  {block.head.map((cell, n) => (
                    <th key={n} scope="col" style={{ textAlign: block.align[n] ?? undefined }}>
                      {inline(cell)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {block.rows.map((row, r) => (
                  <tr key={r}>
                    {row.map((cell, n) => (
                      <td key={n} style={{ textAlign: block.align[n] ?? undefined }}>
                        {inline(cell)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        );
    }
  });
}

/** Release notes and other text written by someone else, shown as formatted text and nothing more. */
export function Markdown({ text }: { text: string }) {
  return <div className="markdown">{render(parseMarkdown(text))}</div>;
}
