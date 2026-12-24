# Change recipes

Where each kind of change has to touch. Paths are relative to the repo root. Go module name: `owohost`.

## Contents

1. New web page
2. New HTTP API route
3. New `owohostctl` command or `config set` key
4. New `owohost` flag
5. New privileged (root/admin) operation
6. New alert rule
7. New data file in the data directory
8. Rename or move of user-visible names

---

## 1. New web page

1. `web/src/<Page>.tsx` and, if it needs styles, `web/src/<page>.css`. Every rule in a page stylesheet must start with a class owned by that page; `web/tests/css-scope.mjs` fails otherwise (all CSS ends up in one bundle).
2. Register it in the `pages` array in `web/src/main.tsx`: `group` (`common` / `host` / `virtual` / `network` / `accounts` / `system`), `icon`, `path`, `title`, `skip` (skip-link text), `target` (skip-link anchor id), `Page`, and `feature` when it needs one (`"password"`, `"terminal"`, or an admin feature such as `"accounts"`, `"firewall"`). Pages without their feature are hidden, not disabled. Add the path to the page list in `cmd/owohost/main.go` too, or opening it directly or reloading answers 404.
   If the page needs a program that may be missing, give it `needs: "<id>"`: the id comes from `GET /api/v1/components` (VMware is checked in `cmd/owohost`, the others in `components` in `internal/hostadmin/agent/components.go`, which also holds the apt packages). `main.tsx` then shows only the install prompt (`NeedViews.tsx`) and hides the page from the navigation when it cannot be installed.
3. All text goes in `web/src/locales/zh-CN.json`; read with `t.key`, fill placeholders with `fmt()` from `web/src/i18n.ts`. No string concatenation for sentences.
4. Use tokens from `web/src/style.css` (`--surface`, `--primary`, `--danger`, `--fs-*`, `--s1…--s12`); they use `light-dark()`, so both themes work without extra rules.
5. Fetch with `usePoll` from `web/src/poll.ts` (rejects anything whose `schemaVersion` is not 1) or the helpers in `adminApi.ts` / `manageApi.ts`. SSE only exists for host and devices.
   Give the page a `tier` in `pages` (FR-078). Above `basic` it also needs a note (use, risk, fix) in `notes` in `web/src/Guide.tsx`, and every page needs a row in the level list there. If it can be active without anyone looking at it, add it to `useInUse` in `tiers.ts`.
6. Browser test `web/tests/<page>.mjs` (Playwright, run with `node`); add it to the test table in `README.md` ("开发与验证") and the wiki page 开发环境与测试.
7. Docs: see `doc-map.md` (README feature table, CHANGELOG 未发布, DESIGN.md requirement, wiki page).

## 2. New HTTP API route

1. Handler in `internal/httpapi/<area>.go`, registered with a `"METHOD /api/v1/..."` pattern. Everything under `/api/` already passes the `Secure` middleware (Host allow-list, login, cross-origin protection); only `GET /session`, `POST /login`, `GET /title` are open.
2. Register password-only routes only when a password exists (look at how neighbouring routes check the gate in `cmd/owohost/main.go` / the `httpapi` constructors).
3. Responses: JSON with `"schemaVersion": 1`; errors `{"error":"camelCaseCode"}` (+ optional `detail`). Long changes run with `context.WithoutCancel` and return 202 + a progress route.
4. Host-changing or credential-touching writes require elevation (`POST /api/v1/elevate`, 5 minutes) — follow an existing handler such as `forwards.go`. Protected-VM actions check the `confirm` name instead.
5. Write an entry to the operations journal (`internal/journal`, fields `kind`, `action`, `detail`, `result`); never log secrets.
6. Test in the package (`internal/httpapi/*_test.go`; `access_test.go` covers auth/cross-site expectations) — CLAUDE.md requires tests for login, confirmation and cross-site protection changes.
7. Add the route to the wiki page HTTP-API.

## 3. New `owohostctl` command or `config set` key

1. Command: a `case` in `app.run` in `cmd/owohostctl/main.go`. Config key: a `case` in `setKey` in `cmd/owohostctl/config.go`, plus the field in `ctl.Config` (`internal/ctl/config.go`), its `Args`/`ApplyArgs` mapping, and load/save in both `internal/ctl/systemd.go` (`/etc/owohost/env`) and `internal/ctl/winservice.go` (`config.json`, secrets in `config.secret` via DPAPI).
2. Document it in `internal/manual/manual.go` (`Sections` for commands, `Settings` for keys). `cmd/owohostctl/manual_test.go` parses the switch statements and fails if the manual and the accepted commands/keys differ. The same table feeds `owohostctl help` and the panel's 命令行手册 page — one edit updates both.
3. Platform-specific behaviour goes behind an optional interface on the service (pattern: `vmrestService` in `cmd/owohostctl/vmrest.go`, `VMDirs()` on systemd), not a `runtime.GOOS` switch in the command.
4. Interactive input: use `a.ask` / `a.confirm` / `a.readSecret` so tests can feed answers (`newApp`, `secrets(...)` helpers in `main_test.go`). Non-interactive runs must not prompt.
5. Root-only on Linux: `needRoot()`; error text tells the user to use sudo.
6. Docs: README (per-OS 日常管理 lists if user-facing), wiki owohostctl-命令参考, CHANGELOG.

**Validation.** `owohostctl` checks values in `ctl.Config.Validate()` before saving (it rejects saving at all if anything is invalid, so keep rules there coherent with each other); the panel re-checks its own flags at start-up in `run()` in `cmd/owohost/main.go` and refuses to start on bad values. Creating or checking directories as root belongs in the install path (`deploy/linux/install.sh`, run by `owohostctl install`), not in the unprivileged panel.

**Showing a config value in the panel.** The panel never reads `/etc/owohost/env` or `config.json`; it only knows its own flags. So a key the 设置 page must display needs: an `owohost` flag (recipe 4) fed by `Config.Args`, then a field in the JSON of an existing read route, then the page. Existing examples to copy:

| Value shown in the panel | Route | Page |
|---|---|---|
| password set, terminal on/off, minimum password length | `GET /api/v1/settings` in `internal/httpapi/settings.go` | `web/src/Settings.tsx` (also read by `main.tsx` for feature gating) |
| VM folder, images folder, can-create | `GET /api/v1/manage` (read through `manageApi.ts`) | `NewVM.tsx`, `Inventory.tsx` |
| per-volume VM folders | `GET/PUT /api/v1/places` | `places.tsx` (`PlacesCard` in `Settings.tsx`) |
| listen address and trial | `GET /api/v1/settings/listen` | `Listen.tsx` |
| vmrest account | `GET /api/v1/settings/vmrest` | `VMRestAccount.tsx` |

Values that can only be changed on the host (like the services allow-list) are shown read-only with the command to change them — follow the 终端 card in `Settings.tsx`, which shows `owohostctl config set terminal on` when it is off. The browser test for the settings page is `web/tests/settings.mjs`.

## 4. New `owohost` flag

Flag in `cmd/owohost/main.go` `run()`; if it should be configurable through `owohostctl`, also add a config key (recipe 3) and the `Args` mapping. Update the 面板程序参数 tables (README "面板程序的参数", wiki 面板程序参数) and the `owohost` section of `internal/manual/manual.go` if it is a subcommand (`TestManualCoversThePanelCommands` checks `owohost` subcommands too).

## 5. New privileged operation

The panel runs unprivileged. Root/admin work goes through `owohost admin-agent`:

1. Implement the operation in `internal/hostadmin/agent` (fixed arguments, no shell, JSON body ≤ 64 KiB, unknown fields rejected; one change at a time). Linux-only operations must not be offered on Windows.
2. Expose it in the agent's operation table and add the proxied route to `adminRoutes` in `internal/httpapi/admin.go`. A non-empty action name makes the route require elevation and be journaled.
3. Frontend calls go through `web/src/adminApi.ts`; pages declare the admin `feature` so they hide when the helper does not offer it.
4. Tests use the in-page stand-in for the helper (`web/tests/admin.mjs`, `firewall.mjs`) — they never touch the real system.
5. On Windows the helper is a separate copy (`%ProgramFiles%\OwOHost\owohost-admin.exe`): users must rerun `owohostctl admin on` after upgrades. On Linux `deploy/linux/install.sh` restarts a running `owohost-admin`.

## 6. New alert rule

`internal/alert/engine.go`: add a rule function using `fire(key, severity, title, detail)` / `resolve(key, detail)`; keys must be stable per subject (`vm:<id>`, `disk:<path>`, `smart-hot:<dev>`) so firing and resolving pair up. Notifications only go out on state change. Update the alert tables in README (使用面板 → 告警) and the wiki 告警与通知.

## 7. New data file in the data directory

Write atomically (temp file + rename), mode 0600 for anything sensitive; Windows secrets through `internal/secret`. Unreadable files get set aside as `*.damaged` at start-up — follow the existing stores. Add the file to the backup table in the wiki 备份与恢复 and the data-directory table in README.

## 8. Renames of user-visible names

The project was renamed OwO! VM → OwO! Host (`owovm` → `owohost`, `OWOVM_*` → `OWOHOST_*`, units `owovm*` → `owohost*`). `internal/ctl/migrate.go` moves old installs; compatibility (`owovm` symlinks, `OWOVM_*` env) is promised "until the next version". Search docs and the wiki for both names when touching install/upgrade text; `docs/CHANGELOG.md` 未发布 may still contain old names.
