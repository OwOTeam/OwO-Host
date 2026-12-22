# Documentation map

Every user-visible change has to land in several places. Keep them consistent; say each thing once per document. User-facing docs are maintained in English at the primary paths (`README.md`, `docs/*.md`) and Simplified Chinese at `*.zh-CN.md`, cross-linked at the top; keep both short and natural (CLAUDE.md "开发注意事项").

## Where each document lives and what it is for

| Document | Audience | Holds | Update when |
|---|---|---|---|
| `README.md`, `README.zh-CN.md` | GitHub visitors, deployers | Intro, demo screenshots, feature table, **Linux deployment guide / Linux 部署指南**, **Windows deployment guide / Windows 部署指南**, try without installing, **Using the panel / 使用面板（两个系统通用）**, dev & verification, for publishers, license | Any user-visible behaviour, command, page, install step |
| `docs/PACKAGE-linux*.md`, `docs/PACKAGE-windows*.md` | People who unpacked a release | Short per-OS quick start shipped as `README.md` and `README.zh-CN.md` inside each archive (`scripts/package_release.py` picks by target) | Install/try commands change |
| `docs/CHANGELOG.md`, `docs/CHANGELOG.zh-CN.md` | Users | `## Unreleased` / `## 未发布` section with Added/Changed/Fixed/Known limitations; released versions as `## vX.Y.Z — YYYY-MM-DD` (the packager reads the newest version heading in `docs/CHANGELOG.md`) | Every user-visible change |
| `docs/DESIGN.md`, `docs/DESIGN.zh-CN.md` | Maintainers | Authoritative scope: FR-### / NFR-## requirement IDs, API and UI rules | New feature or changed behaviour (add/adjust the requirement) |
| `docs/PLAN.md`, `docs/PLAN.zh-CN.md` | Maintainers | Milestones and acceptance records | Acceptance done or planned |
| `docs/WORKSTATION-VALIDATION.md`, `docs/WORKSTATION-VALIDATION.zh-CN.md` | Maintainers | Real Workstation validation results | After testing on a real host |
| `internal/manual/manual.go`, `internal/i18n/locales/*.json` | CLI and the CLI reference page | Every `owohostctl`/`owohost` command and `config set` key (English source in Go; translations in `internal/i18n/locales/`) | Commands or keys change (tests enforce it) |
| `web/src/locales/{en,zh-CN}/`, `web/src/locales/index.ts` | UI | Modular UI strings per feature; `en` defines keys enforced by `types.ts` | UI text changes or new language added |
| GitHub Wiki (`OwOTeam/OwO-Host.wiki.git`) | Users, operators, developers | 28 detailed pages, see below | Anything that changes what a wiki page says |
| `.claude/skills/owo-host-release/SKILL.md`, `scripts/release.py` | Maintainers and agents | The release steps | The release process changes; README "For publishers" follows |
| `docs/images/` | README and wiki | Screenshots (mock data only) | UI changes visibly |
| `promo/README.md` | Whoever makes the promo video | Steps of the video pipeline in `promo/source` (mock-panel capture, Edge or CosyVoice narration, timeline, music, render); generated media is git-ignored | The pipeline changes. Work on the `promo-video` branch, then merge into `main` |

### README structure rule

The user explicitly asked that deployment be written **per operating system, never mixed**: a Linux section and a Windows section, each self-contained (prepare → install → vmrest account → list VMs → open & doctor → daily management → host access → update/rollback → migrate → file locations → FAQ), then one shared "使用面板（两个系统通用）" chapter. In shared text write the command once and say "Linux 上加 `sudo`" once at the top, instead of pairing Linux/Windows commands everywhere.

## The wiki

- Separate git repo: `https://github.com/OwOTeam/OwO-Host.wiki.git`, branch `master`, public. Pushing publishes immediately — confirm with the user first.
- Page = file name without `.md`; Chinese file names are fine; spaces become `-` (e.g. `Linux-部署.md`, `owohostctl-命令参考.md`). Links: `[文字](Linux-部署)` or `[文字](页面#锚点)`. Anchors follow GitHub slugs: lowercase, punctuation (including full-width `（）、`) dropped, spaces → `-`; duplicate headings get `-1`.
- `_Sidebar.md` (grouped: 开始 / 使用 / 运维与安全 / 开发者) and `_Footer.md` must list new pages.
- Images: link the main repo's raw files, `https://raw.githubusercontent.com/OwOTeam/OwO-Host/main/docs/images/<file>.png` (they must be pushed to `main` first).
- Mermaid code blocks render.
- Page list: Home, 功能总览, 不安装试用, Linux-部署, Windows-部署, 首次配置, 界面导览, 虚拟机管理, 宿主机监控, 主机访问, 告警与通知, 节点, 灯光, 网页终端, owohostctl-命令参考, 面板程序参数, 常见问题, 安全模型, 加固清单, 备份与恢复, 升级回退与迁移, 日志与审计, 架构, 目录结构, HTTP-API, 开发环境与测试, 打包与发布, 贡献指南.
- Workflow: `git clone` into a scratch directory, edit, run a link/anchor check (script below), commit, push, then open one or two pages in a browser to confirm rendering.

```python
# Link and anchor check for a wiki checkout (run from its directory)
import re, unicodedata; from pathlib import Path
pages = {p.stem: p.read_text() for p in Path(".").glob("*.md")}
slug = lambda h: "".join("-" if c == " " else c for c in h.strip().lower() if c in " -_" or unicodedata.category(c)[0] in "LNM")
anchors = {}
for n, s in pages.items():
    seen, hs = {}, set()
    for m in re.finditer(r"^#+ (.+)$", re.sub(r"```.*?```", "", s, flags=re.S), re.M):
        b = slug(m.group(1)); k = seen.get(b, 0); seen[b] = k + 1; hs.add(b if k == 0 else f"{b}-{k}")
    anchors[n] = hs
for n, s in pages.items():
    for t in re.findall(r"\]\(([^)]+)\)", re.sub(r"```.*?```", "", s, flags=re.S)):
        if t.startswith("http"): continue
        p, _, a = t.partition("#"); p = p or n
        if p not in pages or (a and a not in anchors[p]): print(n, "->", t)
```

The same slug rule works for `README.md` anchors.

## Screenshots

Take them from a throwaway mock panel, never from a real host: the overview, devices, port-forwarding and health pages show the real hostname, LAN IP, NIC names and hardware. Safe pages with mock data: `/vms`, `/vms/vm-01`, `/cli`, dark-theme variants. Recipe: build a clean worktree at `HEAD` and `bin/`, run `node web/tests/devpanel.mjs <port>` (cycle mock on the next port, stand-in sign-in, user `admin` / `owohost-dev`, no login entry), then Playwright at 1440×900 (`colorScheme` light/dark).

## Facts that are easy to get wrong in docs

- `owohost-guests` stops all running VMs **at the same time** (parallel `vmrun stop … soft`, up to 10 minutes), not one by one.
- `-listen` default is `auto` (not `127.0.0.1`): the LAN IPv4 address. It may list up to four loopback/LAN addresses separated by commas (FR-076). **The panel never listens on a public address** — the user requires it to stay LAN-only; v0.11.0 broke this and v0.11.1 took it back. Public addresses belong to WireGuard's endpoint picker only.
- VMware Workstation is optional: without it `owohost-vmrest` is skipped (`ConditionFileIsExecutable`), the panel runs and hides its VM pages. The panel never installs Workstation (Broadcom licence); WireGuard, nftables and smartmontools it can install with apt (FR-075). Unit files change only on `owohostctl install`, not on updates.
- Session cookie gets `Secure` only over HTTPS.
- Elevation (再次输入自己的密码) lasts 5 minutes and is required for host-access writes, forwards, DDNS, terminal/keys, listen address, vmrest account and VM folders — not for power operations or update install.
- Protected VMs: name required for shutdown, restart, suspend, force off, snapshot revert/delete and config edits; they cannot be deleted or renamed from the panel.
- The vmrest account and password must be set together (`owohostctl vmrest-setup`, or `config set vmrest-user` which then prompts).
- Windows: the panel runs as a **logon** scheduled task; the admin helper must be re-installed (`admin on`) after upgrades.
- Since v0.8 there is no admin password: people sign in with host accounts (root, sudo/wheel, Administrators are super users; others via permission groups), the panel hides behind a login entry, and on Linux `owohost-admin` always runs (`-access auth`; `admin on` switches to `full`). Docs that mention `owohost passwd`, “设了密码” or a read-only mode are stale.
