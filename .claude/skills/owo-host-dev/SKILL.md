---
name: owo-host-dev
description: Working notes for the OwO! Host repository (formerly OwO! VM; Go + React panel for a host and its VMware Workstation VMs, programs owohost and owohostctl). Load it before changing anything in this repo — adding or changing a page, API route, owohostctl command or config key, privileged (root/admin) operation, alert rule or install/deploy step — and before updating README.md, docs/*, internal/manual, the CHANGELOG or the GitHub Wiki, deploying to a host, taking screenshots, running the test gates, or committing. It says where each change must be registered, which documents must move together, how to verify, and the pitfalls past sessions already paid for, so you do not have to rediscover them. Use it even for "small" doc or UI tweaks in this repo.
---

# OwO! Host: working notes

Distilled from earlier sessions in this repo. Read the part you need; the references hold the detail. `CLAUDE.md` is the rule book and still applies — this skill tells you how those rules play out in practice.

## Orient in one minute

- Programs: `cmd/owohost` (panel; web UI embedded from `web/dist` via `web/embed.go`), `cmd/owohostctl` (install/manage; embeds `deploy/linux`), `cmd/mock-vmrest`, `cmd/release-sign`. Go module `owohost`.
- Layers: domain packages in `internal/` stay free of third-party deps; VMware protocol only in `internal/vmware`; HTTP in `internal/httpapi` (one `Secure` middleware: Host allow-list, login, cross-origin); root/admin work only through `owohost admin-agent` (`internal/hostadmin/agent`, proxied by `adminRoutes` in `internal/httpapi/admin.go`); service management in `internal/ctl` (systemd + Windows logon task).
- Authoritative docs: `docs/DESIGN.md` (FR-###/NFR-## requirements; new features get a requirement there), `docs/PLAN.md` (milestones `Mnn`, acceptance), `docs/CHANGELOG.md` (`## 未发布`). Find the next free FR/M number with `grep -o 'FR-[0-9]*' docs/DESIGN.md | sort -V | tail -1` instead of reading the whole file.
- Wiki: 28 Chinese pages in `OwOTeam/OwO-Host.wiki.git` covering use, ops, security, architecture, API, testing. Often the fastest way to learn a subsystem is the matching wiki page (架构, 目录结构, HTTP-API, 安全模型).

## Before you edit: the checkout is shared

Several sessions routinely work in this same folder at once (it has happened mid-task: a project-wide rename landed under another session's feet).

1. `git status --short` and `git log --oneline -3` first. If files you need are modified by someone else, stop and tell the user instead of editing on top.
2. Stage only your own files by path. Never `git add -A`/`git commit -a` here.
3. Test your diff in isolation when the tree has foreign changes (recipe in `references/verify.md`).
4. Before pushing, list the commits that will go up and confirm with the user — a past push carried another session's commit along.
5. Don't stop processes or ports another session started (mock panels on 8780/8698 are common); use spare ports.

## What to touch for each kind of change

Read `references/change-recipes.md` for the step lists. The short version:

| Change | Must also touch |
|---|---|
| New page | `web/src/main.tsx` `pages` entry (group, icon, path, title, skip, target, feature), `web/src/locales/{en,zh-CN}/`, page-scoped CSS (css-scope test), a `web/tests/*.mjs` |
| New API route | handler in `internal/httpapi`, `schemaVersion: 1`, `{"error":"code"}`, elevation for host-changing writes, journal entry, tests (auth/cross-site changes require tests) |
| owohostctl command / config key | `cmd/owohostctl` switch, `internal/manual/manual.go` (test fails otherwise), `ctl.Config` + systemd and Windows load/save |
| Root/admin operation | agent operation + `adminRoutes` entry with an action name; fixed args, no shell |
| Anything user-visible | README (per-OS sections), CHANGELOG 未发布, DESIGN.md requirement, matching wiki page(s); see `references/doc-map.md` |

## Documentation rules

- User-facing docs live in English (`README.md`, `docs/*.md`) and Simplified Chinese (`*.zh-CN.md`), short and natural; say a thing once. Go source strings and CLI output are English with translations in `internal/i18n/locales/*.json`; error messages say what to do next.
- README is split **by operating system**: Linux deployment guide / Linux 部署指南, Windows deployment guide / Windows 部署指南, then Using the panel / 使用面板（两个系统通用）. The user rejected mixed Linux/Windows instructions; keep each OS section self-contained.
- Release archives ship `docs/PACKAGE-linux*.md` / `docs/PACKAGE-windows*.md` as `README.md` and `README.zh-CN.md` — update both languages.
- `internal/manual/manual.go` is the single source for `owohostctl help` and the 命令行手册 page.
- Screenshots: mock data only, from a throwaway panel; real-host pages leak hostname, LAN IP, NIC and hardware. `references/doc-map.md` has the recipe and the wiki push/link-check workflow.
- Facts that drifted before (guest shutdown is parallel, `-listen` defaults to `auto`, elevation lasts 5 minutes, etc.) are listed in `references/doc-map.md` — check them when writing docs.

## UI conventions the user has asked for

- Two interface styles share every page: Classic (default, `style.css`) and Glass (`glass.css`, values and shell only; the user asked for both). Page CSS uses variables only; check both, in light and dark (`appearance.mjs`, `layout.mjs glass`). The rest of this line is Classic. Enterprise and flat: no glassmorphism, glow or floating sidebar; separation by thin lines and background layers. Sidebar follows the theme (light theme → light sidebar, otherwise dark), compact 32 px rows.
- One solid primary button per page; row actions are outlined. Status as dot + text; colour is for anomalies, not decoration: selected and normal are neutral, alerts orange. Thresholds amber 75 %, red 90 %.
- Tables: one fact per column on wide screens, every cell one line with the full text on hover/focus (`Clip` in `web/src/ui.tsx`; `web/tests/oneline.mjs` enforces it; mark prose tables `table.prose`). Narrow widths switch to cards via container queries.
- Details, configs, QR codes and diagnostics open in modals (`Modal`, `OnceResult` in `web/src/adminUi.tsx`); destructive actions confirm first (`Confirm.tsx`). Results appear as toasts (`toast.tsx`; success 5 s, failure 10 s).
- Shared pieces: `ui.tsx` (`PageHeader`, `Notice`, `Dot`, `Clip`, `CopyButton`), `adminUi.tsx` (`AdminState`, `HelperMissing`, `Modal`, `OnceResult`), `Elevate.tsx` (`useElevation`; `PasswordDialog` for actions that ask for the password every time), tokens in `style.css`. VM-scoped visuals use the purple accent, host ones blue.
- Check layouts at 390/768/1024/1280/1440 in light and dark; generic table styles have clipped buttons at 1280 before.
- For a redesign, the user wants a clickable mockup (an artifact) before any code change, and `docs/DESIGN.md` updated when a visual rule changes.

## Verify before you claim

Gate commands, browser-test setup (`CHROMIUM_PATH`, ports), isolated testing and release packaging are in `references/verify.md`. Known non-regression: `markdown.mjs` needs a Node with TypeScript stripping. Compare against `HEAD` before calling a failure yours. Report what you verified separately from what you could not.

## Safety habits this user expects

- Power operations and anything that changes a host are tried on a test VM first. Production deploys, pushes and wiki publishing need an explicit yes each time, even right after a related one.
- sudo steps run in a terminal tab where the user types the password; never put passwords in commands or files. A read-only survey and an itemised plan come before deleting system files.
- Root-level changes follow the established pattern: validate (`sshd -t`), apply, verify, auto-revert on failure or timeout (firewall: 90-second trial); load the new before deleting the old.
- Commits: English Conventional Commits (`feat(scope): …`, `fix(web): …`, `docs: …`, `feat!:` for breaking changes), and **no AI attribution or Co-Authored-By trailers** — the history was rewritten once to remove them.
- Remote host notes (non-secret) live in `~/.owo/deploy/owo-vm.local.md` when present; read it instead of re-probing.

## Reporting

The user writes in Chinese and wants answers in Chinese: lead with the outcome, then what was verified, what was not, and what needs their action. Keep it short.
