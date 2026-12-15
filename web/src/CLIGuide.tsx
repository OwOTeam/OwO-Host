import { useEffect, useId, useState } from "react";
import { fmt, t } from "./i18n";
import { CopyButton, Notice, PageHeader } from "./ui";
import "./cli.css";

interface Command {
  name: string;
  usage: string;
  summary: string;
  details?: string;
  examples?: string[];
  platforms?: string[];
  admin?: boolean;
}
interface Section {
  title: string;
  program: string;
  commands: Command[];
}
interface Setting {
  key: string;
  summary: string;
  example: string;
}
interface Manual {
  sections: Section[];
  settings: Setting[];
}

const systems: Record<string, string> = { linux: "Linux", windows: "Windows" };

/** Every word typed must appear in the command, its explanation or an example. */
function matches(c: Command, words: string[]) {
  const text = [c.usage, c.summary, c.details ?? "", ...(c.examples ?? [])].join(" ").toLowerCase();
  return words.every((w) => text.includes(w));
}

/** The same table `owohostctl help` prints, with explanations and examples to copy. */
export function CLIGuide() {
  const [manual, setManual] = useState<Manual | null>(null);
  const [failed, setFailed] = useState(false);
  const [query, setQuery] = useState("");
  const searchId = useId();
  useEffect(() => {
    fetch("/api/v1/cli", { signal: AbortSignal.timeout(5000) })
      .then((r) => (r.ok ? r.json() : Promise.reject()))
      .then(setManual, () => setFailed(true));
  }, []);

  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const sections = (manual?.sections ?? [])
    .map((s, index) => ({ ...s, index, commands: s.commands.filter((c) => matches(c, words)) }))
    .filter((s) => s.commands.length > 0);
  const settings = (manual?.settings ?? []).filter((s) =>
    words.every((w) => (s.key + " " + s.summary).toLowerCase().includes(w)),
  );
  const count = sections.reduce((n, s) => n + s.commands.length, 0);

  return (
    <main id="cli" tabIndex={-1}>
      <PageHeader title={t.cli} />
      <p className="cli-hint">{t.cliHint}</p>
      {failed && !manual && <Notice role="status">{t.apiError}</Notice>}
      {manual && (
        <>
          <div className="card cli-tools">
            <label htmlFor={searchId}>{t.cliSearch}</label>
            <input
              id={searchId}
              type="search"
              value={query}
              placeholder={t.cliSearchPlaceholder}
              spellCheck={false}
              autoCapitalize="off"
              onChange={(e) => setQuery(e.target.value)}
            />
            <span role="status">{fmt(t.cliCount, { n: count })}</span>
          </div>
          {!words.length && (
            <nav className="cli-contents" aria-label={t.cliContents}>
              {manual.sections.map((s, i) => (
                <a key={s.title} href={"#cli-" + i}>
                  {s.title}
                </a>
              ))}
              <a href="#cli-settings">{t.cliSettings}</a>
            </nav>
          )}
          {count === 0 && settings.length === 0 && <p className="empty">{t.cliNone}</p>}
          {sections.map((s) => (
            <section key={s.title} className="card" id={"cli-" + s.index} aria-labelledby={"cli-title-" + s.index}>
              <div className="listHead">
                <h2 id={"cli-title-" + s.index}>{s.title}</h2>
              </div>
              <ul className="cli-list">
                {s.commands.map((c) => (
                  <CommandItem key={c.usage} command={c} />
                ))}
              </ul>
            </section>
          ))}
          {settings.length > 0 && (
            <section className="card" id="cli-settings" aria-labelledby="cli-settings-title">
              <div className="listHead">
                <h2 id="cli-settings-title">{t.cliSettings}</h2>
                <small>{t.cliSettingsHint}</small>
              </div>
              <table className="ops cli-settings prose">
                <thead>
                  <tr>
                    <th scope="col">{t.cliKey}</th>
                    <th scope="col">{t.cliMeaning}</th>
                    <th scope="col">{t.cliExample}</th>
                  </tr>
                </thead>
                <tbody>
                  {settings.map((s) => (
                    <tr key={s.key}>
                      <td data-label={t.cliKey}>
                        <code>{s.key}</code>
                      </td>
                      <td data-label={t.cliMeaning}>{s.summary}</td>
                      <td data-label={t.cliExample}>{s.example ? <code>{s.example}</code> : "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </section>
          )}
        </>
      )}
    </main>
  );
}

function CommandItem({ command: c }: { command: Command }) {
  return (
    <li className="cli-command">
      <div className="cli-usage">
        <code>{c.usage}</code>
        <CopyButton text={c.usage} label={fmt(t.cliCopyCommand, { cmd: c.usage })} />
      </div>
      <p>
        {c.summary}
        {c.admin && <span className="pill idle cli-badge">{t.cliAdmin}</span>}
        {c.platforms?.map((p) => (
          <span key={p} className="pill idle cli-badge">
            {fmt(t.cliOnly, { os: systems[p] ?? p })}
          </span>
        ))}
      </p>
      {c.details && <p className="cli-details">{c.details}</p>}
      {c.examples && c.examples.length > 0 && (
        <div className="cli-examples">
          <h3>{t.cliExamples}</h3>
          <ul>
            {c.examples.map((e) => (
              <li key={e}>
                <code>{e}</code>
                <CopyButton text={e} label={fmt(t.cliCopyCommand, { cmd: e })} />
              </li>
            ))}
          </ul>
        </div>
      )}
    </li>
  );
}
