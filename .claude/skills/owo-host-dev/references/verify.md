# Verification and release gates

## Pre-commit gate (CLAUDE.md)

Run from the repo root; all must pass for the files you changed:

```sh
gofmt -l cmd internal deploy          # no output
go vet ./...
GOOS=windows go vet ./...             # Windows code paths compile
go test ./...                         # httpapi takes ~15 s
npm --prefix web ci                   # only if node_modules is missing or the lockfile changed
npm --prefix web run build            # tsc --noEmit + vite build
node web/tests/css-scope.mjs          # page CSS scoping, no browser needed
node web/tests/<area>.mjs             # the browser tests for what you touched
```

Before a release also: `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...` (works from the module cache offline) and `npm --prefix web audit`.

## Browser tests

- Playwright scripts run with plain `node`; each file states what it needs. Some need a panel + `cycle` mock on a port, others start their own `bin/owohost` and `bin/mock-vmrest` (build them first: `go build -o bin/owohost ./cmd/owohost && go build -o bin/mock-vmrest ./cmd/mock-vmrest`). The table is in README "开发与验证".
- Point at a different panel with `OWOHOST_TEST_URL=http://127.0.0.1:<port>`.
- The panel's Content-Security-Policy refuses script elements a test adds. Load axe with `loadAxe(page)` from `web/tests/axe.mjs`, not `page.addScriptTag`.
- Which test covers which page:

  | Page | Test |
  |---|---|
  | `/` overview | `arrange.mjs` (own layout, quick cards), `sync.mjs` (two paired panels), `overview.mjs`, `layout.mjs`, `usage.mjs` |
  | `/vms`, `/vms/<id>` | `browser.mjs`, `power.mjs`, `ops.mjs`, `usage.mjs`, `vm-network.mjs`, `manage.mjs` |
  | `/vms/new`, edit, `/images`, `/networks`, VM folders in `/settings` | `manage.mjs` |
  | `/settings`, login, title | `settings.mjs` |
  | `/vms/<id>/console` | `console.mjs` |
  | `/access` | `access.mjs` |
  | Levels, new-user guide, user menu | `guide.mjs` |
  | login entry | `entry.mjs` |
  | `/devices` | `devices.mjs`, `usb.mjs` |
  | `/health`, `/processes` | `health.mjs` |
  | `/alerts` | `alerts.mjs` |
  | `/operations` | `ops.mjs`, `usage.mjs` |
  | `/accounts`, `/ssh-certs` | `admin.mjs` |
  | `/wireguard` | `wireguard.mjs` |
  | `/dns` | `dns.mjs` |
  | `/firewall` | `firewall.mjs` |
  | `/forwards`, `/ddns` | `reach.mjs` |
  | `/terminal`, `/connections` | `terminal.mjs`, `shell.mjs` |
  | `/cli` | `cli.mjs` |
  | `/update` | `update.mjs` |
  | `/lighting` | `lighting.mjs` (mock OpenRGB from `devpanel.mjs`) |
  | `/cleanup` | `cleanup.mjs` |
  | `/logs` | `logs.mjs` |
  | `/schedules` | `schedules.mjs` |
  | `/peers` | `peers.mjs` (pairing itself: `internal/httpapi/peers_test.go`, two TLS panels, and `sync.mjs`) |
  | buzzer card on `/settings` | `buzzer.mjs` |
  | Cockpit card on `/settings` | `cockpit.mjs` |
  | missing programs (hidden VM pages, install prompts, 组件 card on `/settings`) | `needs.mjs` |
  | `/backups` | `backups.mjs` (password-every-time: `internal/httpapi/backups_test.go`, Linux only) |
  | overview GPU meters, Cockpit link | `gpu.mjs` |
  | overview VM ranking | `ranking.mjs` |
  | every table (one-line cells) | `oneline.mjs` helper, used by `layout.mjs`, `admin.mjs`, `wireguard.mjs`, `dns.mjs` |
  | every stylesheet | `css-scope.mjs` (no browser) |
- Many tests cover several widths (390/768/1024/1280/1440), light and dark, and axe accessibility. When changing layout, also check the widths yourself — generic table styles have clipped action buttons at 1280 before.
- The Playwright-bundled browser version is often not downloaded. Set `CHROMIUM_PATH` to an installed one (look in `~/.cache/ms-playwright/chromium_headless_shell-*/chrome-headless-shell-linux64/chrome-headless-shell`, or `/usr/bin/google-chrome`) instead of downloading.
- `web/tests/browser.mjs` (the `test:ui` script) used to fail at the "power state changes" wait; it passes since 2026-12-17 (see PLAN.md). If it fails again, compare against `HEAD` before blaming your diff.
- `markdown.mjs` may not run on Node versions without TypeScript stripping; that is environmental. It also has time limits a slow processor can miss (2.7 s against 1.5 s on a 1.8 GHz Xeon).
- Over SSH the system language is usually not Chinese, and `alerts.mjs`, `cli.mjs`, `health.mjs`, `needs.mjs` and `terminal.mjs` fail. Set `LANG=zh_CN.UTF-8 LANGUAGE=zh_CN:en`.
- Go tests of v0.15.0 and earlier end the vmrest of a panel installed on the same host, and systemd restarts both services. Do not run old versions' tests on such a host to compare; use a machine without the panel.

## Ports and shared machines

Other sessions often leave a mock panel on `127.0.0.1:8780` and `mock-vmrest` on `8698`, and the installed panel may listen on the LAN address at 8780. Check `ss -ltnp` first and run your own instances on spare ports (`-port 8921` for mock-vmrest, `-port 8922 -endpoint http://127.0.0.1:8921` for the panel). Do not kill processes another session started unless the user agrees.

A throwaway panel with login (no root needed; `web/tests/signin.mjs` stands in for the sign-in helper, user `admin` / `owohost-dev`, login entry off, `settle()` marks both accounts as Full level with the guide done, or the guide would cover every page; the mock vmrest takes the next port):

```sh
node web/tests/devpanel.mjs 8922        # add `none` for no VMware source
```

## Testing only your change

When another session has uncommitted work in the same checkout, test your diff in isolation:

```sh
git worktree add --detach /tmp/<scratch>/check HEAD
git diff -- <your files> | git -C /tmp/<scratch>/check apply
cp <your new files> /tmp/<scratch>/check/<same paths>
# run the gate there, then: git worktree remove --force /tmp/<scratch>/check
```

If a check fails there, run it on plain `HEAD` too to see whether the failure is pre-existing.

## Release packaging

To release, use the `owo-host-release` skill: `scripts/release.py` runs the gate, packages, signs, tags and publishes. The parts it uses:

- `python scripts/package_release.py` builds both archives into `bin/releases/<version>/`. It has no `--help`; running it always runs `npm ci` and builds. The version comes from the newest `## vX.Y.Z — 日期` heading in `docs/CHANGELOG.md` (not from 未发布), so an unreleased build carries the previous version number.
- Without `OWOHOST_SIGN_KEY_FILE` the release is unsigned and installed panels will not install it. The signing key is not in the repo.
- `python scripts/check_release.py <archive>` verifies an archive on its target OS.

## Deploying to a real host

- Local machine: `scripts/deploy-linux.sh` (build from the checkout, `owohostctl install`, `doctor`). Run it as the normal user; it calls sudo itself. It refuses to run as root. In this user's shell `npm` may be missing from `PATH` (an `NPM_CONFIG_PREFIX` that blocks nvm); prefix the call with the nvm Node bin directory if so.
- The deployed version string is `<last tag>+<short sha>[.dirty]`. A dirty build includes whatever uncommitted work other sessions have in the tree — prefer deploying from a clean commit.
- Remote production hosts: non-secret connection notes live in `~/.owo/deploy/owo-vm.local.md` when present — read it instead of re-probing. Established pattern: build from a clean `git archive HEAD`, upload, verify SHA-256, rehearse on a loopback port with a copied data dir, then a switch script that backs up, swaps binaries (keeping `.previous`), restarts only the panel (`KillMode=process` keeps VMs running) and rolls back automatically if the health check fails within 60 s. Verify from outside afterwards (401 unauthenticated, 403 cross-site, pages 200, VMs still running).
- Anything needing sudo: start it in a terminal tab (`run_in_terminal`) and let the user type the password; never put passwords in commands. Ask before every production deploy, even right after a related one.
