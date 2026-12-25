# v0.1 Development Plan

English · [简体中文](PLAN.zh-CN.md)

| Milestone | Scope | Sequence and exit criteria |
|---|---|---|
| M1 Done | FR-001–004 | Initialize repo → fix API contract and mock → wire shared polling → embed inventory page → pass empty, auth-failure, partial-failure, disconnect and recovery checks. Deliver a read-only local preview page. |
| M2 Done | FR-005–007 | Define sampling baseline first, then wire OS metrics, ring trend cache, SSE and overview. Remains usable when VMware is closed; first sampling interval shows waiting. |
| M3 Implementation and automated acceptance done | FR-008 | Implement per-platform device enumeration; bound blocking time; verify hot-plug, missing permissions and missing names on the standalone Devices page. |
| M4 Release archives and mock acceptance done | FR-009 | Build and run Windows/Linux x64 binaries separately, verify visible VMs, states and permissions against a real Workstation; record covered OS and product versions. |

M1 uses clearly marked test data; installer, LAN authentication, power write operations and persistent history database are deferred to later milestones. Development baseline is Go 1.25; the first release candidate was built with Go 1.27.5.

## M1 Acceptance Record

Completed FR-001 through FR-004 on 2026-12-11. Chromium on Windows x64 read live changing power states from the running simulator. The Linux x64 binary ran in WSL and passed embedded web UI, three-VM, disconnect retention and reconnect update checks.

Go tests cover normal, empty inventory, authentication failure, timeout, single-VM disappearance, failure recovery and request format. Go vet, frontend type check and production build passed. Browser checks covered five widths, long paths, light/dark themes, keyboard navigation and empty, loading, partial-failure and stale states. Desktop pages passed axe checks in both themes. Real screen readers and a real Workstation remain to be verified.

## M2 Acceptance Record

Completed FR-005 through FR-007 on 2026-12-11. Both Windows x64 and WSL Linux x64 ran in default unconfigured VMware mode. Both sides verified OS-reported memory and disk capacity and observed CPU, network speed and disk sample times updating. Two subscribers received identical samples and read missed history after reconnecting.

Chromium visited both backends to verify automatic overview updates, NIC switching, VM navigation, five viewport widths and light/dark theme axe checks. Go tests cover network speed baseline, counter reset and the 5-minute window; M1 simulated VM page regressions passed.

## M3 Acceptance Record

Completed FR-008 on 2026-12-11. Windows measured 7 USB and 24 PCI devices, with instance IDs matching `Get-PnpDevice -PresentOnly`. WSL measured 3 PCI devices matching sysfs. That WSL environment did not expose a USB bus, and the page showed "This environment does not provide this bus."

Browsers on both sides received subsequent samples and passed Devices page checks for light/dark themes, five widths and axe. Controlled events verified additions, removals, missing names and permission notices. WSL also ran the production binary inside a private mount namespace: adding/removing temporary USB entries, blocking attribute or directory reads and restoring permissions produced matching SSE updates from the real collector. Windows permission errors were verified with controlled data. Physical USB plug/unplug and USB passthrough to WSL remain to be verified.

## M4 Acceptance Record

2026-12-11, source commit `756c248`, release candidate `v0.1.0-rc.1`. Windows: Windows 11 Pro for Workstations x64 (Build 26300); Linux: WSL2 Ubuntu 24.04.5 LTS x64 (kernel 6.18.58.1-microsoft-standard-WSL2).

Both sides verified SHA-256, unpacked the release archive into an isolated temp directory and ran from an empty working directory with an empty `PATH`. Default mode read CPU, memory, volume and device endpoints, while the VM endpoint reported unconfigured; all three pages and embedded assets loaded. Tests used spare loopback ports independent of daily previews.

Both sides launched the `cycle` simulator from inside the package. The API returned Atlas Linux (running), Windows Studio (powered off) and Debian Lab (suspended), and observed Atlas Linux switch to powered off. Windows Chromium visited both unpacked backends to verify the simulated source and live page updates. Go tests, cross-target vet and frontend production build passed. `npm audit` returned zero issues; `govulncheck` found no reachable vulnerabilities across all four release binaries (the Windows panel had one imported package record whose symbol was not called).

Items pending on a real Workstation Pro are listed separately in [Workstation Validation](WORKSTATION-VALIDATION.md).

## Workstation Network Details · FR-010

When a row is expanded in the VM list, current network info is queried via vmrest's `GET /api/vms/{id}/nic` and `GET /api/vms/{id}/ip`. It re-reads on re-expand, clicking refresh or power state change. When one call fails, the other result is kept.

The Linux client also supports `unix:///` endpoints. WSL socket contract tests cover successful authentication and 401. Windows and WSL Linux simulation acceptance covers multi-NIC, zero-NIC, reading config while powered off, per-endpoint permission failure and manual refresh. Real-host status is in [Workstation Validation](WORKSTATION-VALIDATION.md).

## v0.2 Development Plan

Design in [DESIGN.md](DESIGN.md#v02-managing-vms-on-the-host). Implemented in sequence; write operations are verified on test VMs only.

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M5 Hardware probing | — | Verify three open design questions on the Debian host, record vmrest version and responses, and update the design accordingly. Requires setting the host's vmrest account and allowing test VM downtime. |
| M6 Sign-in and LAN access | FR-011, 012 | Password, session, HTTPS, listen flags. Another PC can sign in and view; unauthenticated requests cannot read. |
| M7 System services | FR-015 | Three services and install script. Panel starts on full host reboot; VMs shut down cleanly and come back up. Reboot interrupts live services and needs a scheduled window. |
| M8 Power operations | FR-013, 014 | APIs, confirmation, journal and page buttons. Simulator supports writes; test VM verified item by item; production VMs verify confirmation blocking only. |

Update portable package docs, packaging script and changelog before releasing v0.2.0.

## v0.3 Development Plan

Design in [DESIGN.md](DESIGN.md#v03-operations-and-self-update). Build the first three batches that add no risky operations first; self-update involves signing keys and release workflow and follows confirmation.

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M9 Operation history, Done | FR-020 | Journal package, API, page; power actions and sign-ins recorded; persists across restarts. |
| M10 Search and notes, Done | FR-021 | List search, filter, sort; note read/write and persistence. |
| M11 Details page, Done | FR-022 | `/vms/{id}`; reuses power, CPU, network and notes; five widths and axe. |
| M12 Update detection, Done | FR-023 | Read releases page, version comparison, release notes; mock release page tests. |
| M13 One-click update, verified on Windows | FR-024 | Signed v0.2.0 released on 2026-12-11; v0.1.9 panel updated and rolled back cleanly. Pending: Linux in-place update, `apply-update` under systemd. |
| M14 Deploy & management tool | FR-025 | `owohostctl`; verified on real Windows; Linux pending Debian validation. |
| M16 Passwordless update (Linux) | FR-024 ext | Root helper service, `owohostctl update`; unit tests pass on Debian, end-to-end pending between two signed releases. |
| M15 Alerts | FR-026 | Rule engine, webhook channels, Alerts page, `owohostctl config alert`; configure and verify channels on the Debian production host. |

Debian validation for M9–M11 runs together with FR-013.

## v0.4 Development Plan

Design in [DESIGN.md](DESIGN.md#v04-creation-settings-and-snapshots).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M17 Image library and config read/write, Done | FR-028 | `images` and `vmx` packages, APIs and pages; Go and browser tests pass. |
| M18 New VM and delete, Done | FR-027 | Wizard, delete, registration and rollback; verified with doubles, real host pending. |
| M19 Edit settings and snapshots, Done | FR-029 | Edit page, snapshots section; verified with doubles, real host pending. |
| M20 Real-host validation | FR-027–029 | Verify item by item on a test VM per [Workstation Validation](WORKSTATION-VALIDATION.md#v04-creation-settings-and-snapshots); production VMs verify blocking only. |

### Progress (2026-12-11)

M6, M8 and M7 service units implemented. Power APIs, confirmation and sign-in covered by Go tests and `web/tests/power.mjs` (simulator). Confirmed on local virtual NIC address: listen refused without auth setup, self-signed certificate, cookie attributes.

On real Windows (Workstation 17.6.3, vmrest 1.3.1), test VM suspend, power on, restart (`vmrun` soft reset ~20 s), shut down and force off all succeeded, with UI state updating accordingly. Protected VMs on real hardware rejected shut down, restart and force off (400) when the name was missing or wrong, kept VMs running, and returned 401 for unauthenticated requests. SSH port on .15 was closed; M5 probing was skipped.

On the Debian host (13.8, Workstation 26.0.0, vmrest 1.3.1), two VMs were read over unix socket; shut down, power on and restart succeeded on the test VM. Probing results are in [DESIGN.md](DESIGN.md#real-host-probing-results). Blocking on production VMs was not tested because no power request should be sent to them.

Pending validation: shut down response without Tools; systemd service install (requires sudo); access from another PC; systemd install and full host reboot. Run M5 first, as findings may adjust the power channel or unit files.

## v0.5 Development Plan

Design in [DESIGN.md](DESIGN.md#v05-settings-terminal-and-extended-management). Build the three non-risky batches first, then terminal, and probe real hosts before extended VM management.

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M21 Update page feedback, Done | FR-031 | Check results and rate-limit hints; delayed restart and notice; `update.mjs`. |
| M22 Settings page, Done | FR-030 | Password change API and page; notification settings moved in. |
| M23 CLI reference, Done | FR-032 | Command table, `help` rendering, manual page. |
| M24 Terminal, verified on Windows | FR-033 | Cross-platform PTY, WebSocket, Terminal page; threat-model tests. Linux PTY cross-compiled only, pending Debian validation. |
| M25 Connections, Done | FR-034 | Local shell detection, SSH and host fingerprints (in-process SSH server tests). |
| M26 SSH keys, Done | FR-035 | `authorized_keys` management, key generation. |
| M27 Real-host probing, Windows done | — | Win11 guestOS, vTPM and `inventory.vmls` format clarified; rewriting `inventory.vmls` does not make vmrest unregister a VM. Linux vmnet interfaces and `vmrun clone` pending Debian. |
| M28 Clone and rename, verified on Windows | FR-036 | Pause/resume, clone, rename (protected by display name and file name), register; "remove from inventory" dropped. |
| M29 Hardware and guest OS, Done | FR-037, 038 | Declarative option table, NIC and bus options, guest OS table, ISO detection. |
| M30 Networks and maintenance, Done (simulator) | FR-039 | VMnet page and port forwarding, maintenance actions. |
| M31 Acceptance and release | All | Gate reassessment, real-host checklist, changelog. |

## v0.7 Development Plan

Design in [DESIGN.md](DESIGN.md#v07-host-access-wireguard-accounts-and-ssh). Build the root helper and test doubles first; verify on test hosts or test VMs only, never test sshd edits on the production host.

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M32 Helper service, Done | — | `owohost admin-agent`, socket and peer credential check, `owohostctl admin`, unit files. |
| M33 WireGuard, Done (doubles) | FR-042 | Install, interfaces, users, service control, page. |
| M34 Accounts and SSH, Done (doubles) | FR-043 | Users, groups, SSH methods, `sshd -t` and `sshd -T` verification and rollback. |
| M35 SSH certificates, Done | FR-044 | CA, issuance and encrypted export, revocation. |
| M36 Real-host validation | FR-042–044 | In a Debian test VM: install WireGuard, connect and handshake from phone or another PC; disable user and verify disconnect; create user and sign in over all four SSH methods; certificate login and rejection after revocation; invalid config blocked by `sshd -t` without dropping existing sessions. |

Run `govulncheck` and `npm audit` as usual before release and reassess the security gate: v0.7 lets the panel create login-capable system users.

## v0.8 Development Plan

Design in [DESIGN.md](DESIGN.md#v08-firewall).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M37 Firewall, Done (doubles) | FR-046 | Rule model, nftables and Windows rendering, trial and auto-revert, page. |
| M38 Windows admin service, Done (not on hardware) | FR-046 | `owohostctl admin on` installs OwOHostAdmin, socket access control. |
| M39 Real-host validation, Linux done on production host (see [validation record](WORKSTATION-VALIDATION.md#wireguard-adoption-and-firewall-2026-12-15-production-host)) | FR-045, 046 | Test VM: WireGuard adoption keeps clients connected; panel and SSH remain reachable under default-deny, unconfirmed changes revert in 90 s, rules survive reboot. Windows dev box: service install, rules written to firewall group, revert. |

## v0.9 Development Plan

Design in [DESIGN.md](DESIGN.md#v09-port-forwarding-and-dynamic-dns).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M40 Port forwarding, Done | FR-047 | Two-end check, TCP and UDP relay, status and traffic, page; verified in network namespaces. |
| M41 Dynamic DNS, Done (mock) | FR-048 | Cloudflare adapter, scheduled updates, page. |
| M42 Real-host validation | FR-047, 048 | On Windows and Debian: another LAN machine reaches SSH and a UDP service via forward, rules and counters survive panel restart, occupied ports report owning process; verify create, IP-change update and existing-record confirm on a spare subdomain. |

Port forwarding opens new listeners to the LAN (and potentially public internet if all addresses are chosen); reassess the gate and run `govulncheck` and `npm audit` before release.

## Hardware Summary and OS Distribution

Design in [DESIGN.md](DESIGN.md#hardware-summary-fr-049).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M43 Hardware summary and OS distro, Done (dev box) | FR-005, 049 | Overview shows distro and kernel; Devices page hardware summary; remove file path under name in New VM wizard. |
| M44 Real-host validation | FR-049 | Check DIMMs on Debian host before and after enabling helper service against `sudo dmidecode -t 2,4,17`; check Windows host against System Information and Task Manager; check multi-socket CPU or iGPU-only hosts. |

## v0.10 Development Plan

Design in [DESIGN.md](DESIGN.md#v010-diagnostics-vm-resources-and-categories).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M45 VM resources and categories, Done | FR-050, 056 | Sampling, charts, overview comparison, categories and quick menu. |
| M46 Drives, processes, errors and services, Done (partial doubles) | FR-051–054 | Read-only helper operations, alert rules, service allowlist. |
| M47 Toast notifications, Done | FR-055 | All operation results moved to toasts. |
| M48 Real-host validation | FR-050–054 | Debian host: drive health matches `smartctl -a`, sleeping drives are not woken; disk I/O rises during large VM copy, packets rise during ping; add a harmless service to allowlist and start/stop it. Windows: all. |

## Rename to OwO! Host

Design in [DESIGN.md](DESIGN.md#rename-to-owo-host-fr-050).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M45 Rename and migrate, Done | FR-050 | Rename code, binaries, services and docs; `owohostctl migrate`; helper migrates firewall and sshd; top-bar repo link. |
| M46 Production migration, Linux done (2026-12-16, see below) | FR-050 | Record `nft list ruleset`, `sshd -T`, service states and running VMs before migrating; after migrating verify VMs stayed up, panel/vmrest/auto-update/helper match pre-migration states, `inet owovm` is gone and `inet owohost` has identical rules, SSH cert login and WireGuard still work; same for Windows scheduled task and firewall rule group. |

On 2026-12-16 migrated two Linux hosts with `v0.6.1-dev.db3c50e` (commit `db3c50e`), backing up first and running `owohostctl migrate`, all pre/post checks passed:

- Dev host `ubuntu.owoserver.com` (v0.6.0, no helper): four services enabled and running under new names; `https://192.168.0.5:8780` title is OwO! Host, unauthenticated API returns 401. Backup at `/var/backups/owohost-migrate/20261216-010046/`.
- Production host `debian.owoserver.com` (v0.6.1-dev.55023b5, with helper, firewall and SSH CA): both running VMs stayed up; five services matched pre-migration states; `inet owovm` removed and `inet owohost` identical to old table; effective `sshd` config unchanged aside from paths; `wg0` still up. `https://192.168.0.15:8780` title is OwO! Host, unauthenticated API returns 401. Backup at `/var/backups/owohost-migrate/20261216-010343/`, rollback: `sudo <backup-dir>/rollback-host.sh <backup-dir>`.
- Not verified: authenticated pages, SSH certificate login, WireGuard client connection; Windows migration.

Later on 2026-12-16 deployed `v0.6.1-dev.ed792de` (commit `ed792de`, equal-height hardware cards) to both hosts via `owohostctl upgrade`, restarting only `owohost`: new styles loaded, unauthenticated API 401, service states unchanged, both production VMs stayed up. Previous binary kept at `/usr/local/bin/owohost.previous`; rollback via `sudo owohostctl rollback && sudo systemctl restart owohost`.

Later on 2026-12-16 deployed `v0.6.0+e33d378` (commit `e33d378`: panel title, one-step `vmrest-setup` and `doctor` fixes) to both hosts, replacing `owohost` and `owohostctl` and restarting only `owohost`. `GET /api/v1/title` readable unauthenticated, `PUT` returns 401, protected APIs 401, new styles loaded, service states unchanged, both production VMs stayed up. Dev host previously ran dirty workspace build `v0.6.0+e1b0f7f.dirty`, replaced with clean build. Old binaries kept as `owohost.previous` and `owohostctl.previous`.

Later on 2026-12-16 deployed `v0.6.0+72ca801` (commit `72ca801`: enterprise console UI, sidebar follows theme) to both hosts, replacing `owohost` and `owohostctl` and restarting only `owohost`. Web assets byte-identical to clean build, protected APIs 401, vmrest connection healthy; other services not restarted, both production VMs stayed up. Go tests, `npm audit` and `govulncheck` passed before deploy. Backups (binaries, config, data, excluding ISOs): dev `/var/backups/owohost/20261216-022154/`, prod `/var/backups/owohost/20261216-022822/`. Not verified: authenticated pages on real hosts.

Later on 2026-12-16 deployed release `v0.7.0` (tag `v0.7.0`, commit `bcd58b9`) from the GitHub release Linux package with signature and checksum verified. Replaced `owohost` and `owohostctl` on both hosts and restarted only `owohost`; running binary hash matched release archive (`ea48246a…`), index 200, unauthenticated and cross-site requests 401, other services not restarted, both production VMs stayed up. Web assets identical to `72ca801`. Backups: dev `/var/backups/owohost/20261216-023950/`, prod `/var/backups/owohost/20261216-024024/`; rollback via `sudo owohostctl rollback && sudo systemctl restart owohost`. Not verified: authenticated pages and in-panel online update on real hosts.

## USB Devices and Host Account Sign-In

Design in [DESIGN.md](DESIGN.md#usb-devices-and-host-account-sign-in). Test and commit each batch independently; ask before touching production hosts.

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M49 USB hot-plug, Done (real-host validation pending) | FR-058 | Toast and journal on plug/unplug, optional alert push; list USB storage partitions; mount, unmount, safely eject (USB-attached drives only). Unit tests, browser tests; verify USB passthrough in test VM before production host. |
| M50 Auth check study, Done | FR-059 | Compare `unix_chkpwd` vs direct Go shadow check (including yescrypt), locked and expired accounts; Windows local vs Microsoft accounts. Findings documented in DESIGN.md. |
| M51 Host account sign-in, Done | FR-059 | Remove single admin password and passwordless mode; split always-on auth mode out of helper; allowed accounts: root with password, sudo/wheel members, panel-allowed users; elevation uses own password; upgrade migration. Tests for login, lockout, CSRF and session invalidation. |
| M52 Permission groups and allowlist, Done | FR-060 | Access control page; groups contain system users or groups; every API route registers a permission; nav filters by permission; journal records username. API permission coverage, privilege escalation and browser tests. |
| M53 Sign-in entry, Done | FR-061 | 404 everywhere outside entry path; random by default, editable in Settings (signs everyone out); `owohostctl entry`; generate and print entry URL on upgrade. |
| M54 Listen port, Done (real-host validation pending) | FR-062 | Port changes share the 90-second trial: old and new ports listen simultaneously, confirmed only by signing in and clicking Keep on the new port, then signs everyone out; firewall opens both ports during trial. Range 1024–65535. |
| Wrap-up | FR-058–062 | DESIGN, README (per-OS), CHANGELOG, CLI manual, wiki; breaking change — run `govulncheck` and `npm audit` before next minor release. |

Design decisions:

- The old admin password is removed completely with no emergency fallback; recover a broken auth helper on the host with `sudo owohostctl doctor`.
- Only three account kinds can sign in: `root` with a password; members of `sudo` (`wheel` on RHEL, `Administrators` on Windows); users allowed by the panel. The first two are super administrators and cannot be demoted in the panel.
- The web terminal runs as the panel user and is restricted to super administrators.
- The sign-in entry deters scanners and does not replace authentication.

2026-12-17 implementation and automated acceptance:

- Go tests, `go vet` (Linux and Windows), frontend type check/build and CSS scoping checks all passed. All browser tests passed, including new `usb.mjs`, `access.mjs`, `entry.mjs` and port-trial checks in `settings.mjs`; `browser.mjs` (which previously failed on `main`) also passed. Test panel uses a Unix-socket double for auth, requiring no root and making no host changes.
- M50: chose `unix_chkpwd` (rationale in DESIGN.md). It requires NUL-terminated passwords, pinned by unit tests.
- Verified as root on a test VM (Ubuntu 26.04, kernel 7.0), all 14 checks passed: helper ran under systemd with `PrivateTmp` and `-access auth` for login only; verified yescrypt password for temporary user via `unix_chkpwd` (valid passed, wrong/missing 401); adding to `sudo` made super admin; locked account blocked from login and lookup; no password in logs. Mounted a FAT loop disk via `systemd-mount` from the same `PrivateTmp` service — visible on host, writable by panel user, `nosuid,nodev` set; unmounted cleanly via `systemd-umount`. Temporary user, loop disk and temp files cleaned up afterwards.
- Not verified: listing, mounting and ejecting a real USB stick (`device/delete` and port power-off); port change with firewall enabled. Windows `LogonUserW` sign-in and administrator checks compiled only, not executed on Windows. The test VM kernel lacks `dummy_hcd`, so USB storage requires a physical USB stick.

## VM Web Console

Design in [DESIGN.md](DESIGN.md#vm-web-console-fr-063).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M55 Web console, Done (test VM validation pending) | FR-063 | Edit page toggle (port, password, localhost-only; stripped on clone); panel performs VNC auth and relays WebSocket; Console page (noVNC) and links. Tests for handshake, relay, permissions, CSRF and session invalidation; browser test with mock VNC; verify on local throwaway VM then test VM. |

2026-12-17 implementation and automated acceptance: Go tests (with race detector), `go vet` (Linux and Windows), frontend type check/build, CSS scoping and `npm audit` passed; added `console.mjs`, added toggle assertions to `manage.mjs`, and `layout`, `ops`, `browser`, `power`, `usage` all passed. Local throwaway VM results in [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#web-console-2026-12-17-local-ubuntu-workstation-2600).

2026-12-25: the console got "Send keys", "Paste text" and keyboard lock in full screen (M80, FR-087); the browser test and a throwaway VM passed. Released in v0.22.0. Still to confirm on a real host: keyboard lock in full screen, the Win combinations, and Windows. A shared clipboard is not possible: VMware's VNC does not carry it.

2026-12-25: the mouse did not work in the Windows guests tried. Fixed (the page announces the pointer-type encoding, the console brings its mouse, older VMs can be given it) and checked with the real console page on a throwaway VM, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#console-mouse-2026-12-25). An installed Windows 11 desktop passed with the installed panel. Still to do: a Linux desktop guest, a guest with VMware Tools, a Windows host.

## RGB Lighting (Experimental)

Design in [DESIGN.md](DESIGN.md#rgb-lighting-experimental-fr-064).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M56 RGB lighting, experimental | FR-064 | OpenRGB protocol adapter and double; device list, off, solid color, effects; save and reapply on startup; Lighting page with preview and support scope notice. Protocol parsing, login and CSRF tests, browser test with double; verify on production host RAM sticks. |

2026-12-18 implementation and automated acceptance: Go tests, `go vet` (Linux and Windows), frontend type check/build and CSS scoping passed; added `lighting.mjs`. Without a double auth service on the Windows dev box, the page used an in-browser mock API to check 390–1440 widths, light/dark, axe, turn-off and color flows. On the production host, OpenRGB CLI verified turning off two RAM sticks and re-applying on boot; the panel UI itself has not yet been tested on the host.

## Storage Cleanup

Design in [DESIGN.md](DESIGN.md#storage-cleanup-fr-065).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M57 Storage cleanup | FR-065 | Helper lists and cleans package cache, unneeded packages, old logs and crash reports; per-category confirmation on page. Helper tests use doubles, browser test uses in-page mock with no host changes; verify on production host. |

2026-12-18 implementation and automated acceptance: helper tests, frontend build and CSS scoping passed; `cleanup.mjs` passed on the Windows dev box with an in-page mock session. Not yet verified on a real host.

## Alert Linkage and Buzzer

Design in [DESIGN.md](DESIGN.md#rgb-lighting-experimental-fr-064) (alert linkage) and [DESIGN.md](DESIGN.md#buzzer-alerts-experimental-fr-066).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M58 Alert linkage for lighting and buzzer | FR-064, FR-066 | Alert engine notifies on raise/resolve; lighting shifts color by severity and restores; buzzer plays a melody once per new alert with a test play button. Unit tests, login/CSRF tests, browser test; verify audibility on real host. |

2026-12-18 implementation and automated acceptance: Go tests, frontend build and CSS scoping passed; `buzzer.mjs` passed on the Windows dev box with an in-page mock session. After deploying to the production host on 2026-12-18, the helper played three short beeps and the user confirmed hearing them.

## Scheduled Tasks and Wake-on-LAN

Design in [DESIGN.md](DESIGN.md#scheduled-tasks-and-wake-on-lan-fr-067).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M59 Scheduled tasks | FR-067 | Scheduled VM power operations and Wake-on-LAN; protected VMs confirm at setup; runs recorded in operation history. Unit tests, login/CSRF tests, browser test; verify one scheduled power on and off on a test VM. |

2026-12-18 implementation and automated acceptance: Go tests, frontend build and CSS scoping passed; `schedules.mjs` passed on the Windows dev box with an in-page mock session. Scheduled power on/off on a test VM and real Wake-on-LAN remain to be verified.

## System Logs

Design in [DESIGN.md](DESIGN.md#system-logs-fr-068).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M60 System logs | FR-068 | Helper reads and parses SSH, sudo, session, system, kernel, package and boot logs; page filters by category. Parsing and parameter tests, browser test; compare against real host logs. |

2026-12-18 implementation and automated acceptance: Go tests, frontend build and CSS scoping passed; `logs.mjs` passed on the Windows dev box with an in-page mock session.

## Nodes: Panel Interconnect

Design in [DESIGN.md](DESIGN.md#nodes-panel-interconnect-fr-070).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M61 Panel interconnect | FR-070 | Pairing code exchange, cert pinning, token; read-only polling and unreachable alert; administrator messages; discovery broadcast during pairing; Nodes page. Two-panel E2E test, Linux helper test, browser test; live pairing between T200 and `ubuntu.owoserver.com`. |

2026-12-18 implementation and automated acceptance: two-TLS-panel E2E (pair, read, message, unpair, 404 for strangers, one-time pairing code invalidated on guess, cannot pair with self), Go tests, frontend build and CSS scoping passed; helper tests all passed on Ubuntu; `peers.mjs` passed on the Windows dev box with an in-page mock session. Live pairing between the two real hosts not yet run at that time.

## Host Keys

Design in [DESIGN.md](DESIGN.md#host-keys-fr-073).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M62 Host keys | FR-073 | Connections use private keys in `~/.ssh` directly, prompting for passphrase on connect if encrypted. Parsing and API tests, browser test; test signing into a test VM with a host key on both platforms. |

2026-12-18 implementation and automated acceptance: `sshkeys` and `httpapi` tests, frontend build and CSS scoping passed; both pages checked on the Windows dev box with double APIs. New `terminal.mjs` assertions not yet run, real-host login not yet verified. Deployed to T200 and `ubuntu.owoserver.com` (`5ae00f5`), with `sshkeys` and `httpapi` tests passing on both hosts before deploy.

## Internationalization

Design in [DESIGN.md](DESIGN.md#internationalization-fr-074).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M63 Internationalization, Done | FR-074 | Modular frontend locale catalogs (`web/src/locales/{en,zh-CN}/`, compile-time key parity), Go `internal/i18n/` catalog, `language` config key, translated API/CLI/alert/email/manual strings, English primary docs and `*.zh-CN.md` counterparts; full key/placeholder tests, frontend build, 17-page English smoke and three-mode layout screenshots. |

2026-12-18 implementation and automated acceptance: `internal/i18n` tests (complete coverage and placeholder parity), Linux and Windows `go vet`, affected Go unit tests, frontend `tsc --noEmit` and build, 17-page English smoke and desktop/narrow/dark screenshots, and bilingual documentation with verified links all passed. Linux-only tests (such as systemd and Linux helper tests) and real-host walkthroughs of the English UI were not run on this Windows machine.

## Components: Detection and Installation

Design: [DESIGN.md](DESIGN.md#components-detection-and-installation-fr-075).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M64 Components | FR-075 | Without VMware Workstation the Linux services no longer restart in a loop and sign-in works; Workstation, WireGuard, nftables and smartmontools are detected, pages with a missing one show only how to install it, and apt-installable ones install after a confirmation and elevation. Helper, API, doctor and unit-file tests, browser tests; install acceptance on a Debian host without Workstation. |

2026-12-21 implementation and automated acceptance: Go tests (plus Windows vet), frontend build and stylesheet scope check passed; `needs.mjs`, `wireguard.mjs` and the VM, settings, health, firewall, Cockpit and layout browser tests passed with stand-ins on a Linux development machine; `systemd-analyze verify` accepts the new unit files and a transient user unit confirmed the condition skips without restarts. Released in v0.10.5. Installing on a real host without Workstation is not yet accepted.

## IPv6: Listen Addresses and WireGuard

Design: [DESIGN.md](DESIGN.md#ipv6-listen-addresses-and-wireguard-fr-076).

| Milestone | Scope | Contents and exit criteria |
|---|---|---|
| M65 IPv6 | FR-076 | Several LAN listen addresses at once, never a public one (v0.11.1 took back v0.11.0's public listening); WireGuard endpoint picked from detected public and LAN addresses; WireGuard dual stack with IPv6 forwarding, masquerading and guard. Unit and helper tests, browser tests; on a real host: listen on two LAN addresses at once, check the endpoint choices behind the router, create a dual-stack gateway interface on a test machine and connect a client over IPv6 without the host losing its own IPv6 address. |

2026-12-21 implementation and automated acceptance: Go tests (plus Windows vet), frontend build, stylesheet scope check, and the settings, WireGuard, layout, i18n, forwards and related browser tests passed on a Linux development machine; the panel served `127.0.0.1` and `::1` at once. Released in v0.11.0. The real-host steps above are not done yet; the gateway's IPv6 rules have only run against a stand-in for the system commands.

2026-12-21, v0.11.1: the panel refuses public listen addresses again and `auto` is the LAN IPv4 address; the WireGuard endpoint picker was added. Go tests (plus Windows vet), the settings, WireGuard and other browser tests passed; on a dev host public addresses were refused at start-up, `auto` bound the LAN IPv4 address, and the picker preselected the router's public IPv4 address found by the outbound lookup.

## WireGuard Client Tunnels

Design: [DESIGN.md](DESIGN.md#wireguard-client-tunnels-fr-077).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M66 WireGuard client | FR-077 | Server and Client tabs; import or fill in a client tunnel, connect with the full-tunnel handshake check, change, diagnose, take over, delete. Parser and helper tests, browser test; on a test machine: import a split and a full tunnel from a real server, connect both, confirm the LAN still reaches the panel during the full tunnel, and that a wrong endpoint disconnects after 20 seconds. |

2026-12-21 implementation and automated acceptance: Go tests (plus Windows vet), frontend build, stylesheet scope check, and `wireguard.mjs`, `needs.mjs` and `i18n.mjs` passed on a Linux development machine with the helper stood in. The test-machine steps above are not done yet; `wg-quick` and the handshake check have only run against stand-ins. Released in v0.12.0, with govulncheck and npm audit clean.

2026-12-22: the user accepted v0.12.0's client tunnels on the development host `ubuntu.owoserver.com` and the production host T200, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#wireguard-client-tunnels-2026-12-22-two-real-hosts).

## Levels and New-User Guide

Design: [DESIGN.md](DESIGN.md#levels-and-new-user-guide-fr-078).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M67 Levels and guide | FR-078 | Three levels kept per account decide what is shown; first sign-in guide with an animated tour, state checks and an advanced tour; accounts from before the upgrade see no change. Unit, API and browser tests; on a real host: upgrade a host in use, confirm existing accounts still see everything, then take a new account through the whole guide |

2026-12-22 implementation and automated acceptance: Go tests (plus Windows vet), frontend build, stylesheet scope check and the browser tests passed on a Linux development machine with the simulator, with the guide walked in Chinese and English. An older fault turned up and was fixed: the collapsed sidebar did not scroll, so a low window hid the lowest icons. The real-host steps above are not done yet. Released with v0.13.0; govulncheck and npm audit found no vulnerabilities.

2026-12-22: the user accepted v0.13.0's levels and new-user guide on a real host, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#levels-and-new-user-guide-2026-12-22-real-host).

## Internal DNS

Design: [DESIGN.md](DESIGN.md#internal-dns-fr-079).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M68 Internal DNS | FR-079 | dnsmasq component and `owohost-dns` service; settings, records, hosts import, client DNS, reserved firewall inlets per interface with a refresh on WireGuard changes, check and alerts, page. Unit, helper, API and browser tests; on a test machine with default deny: a phone and a computer resolve a single name, a name below another and a public name through the tunnel, the host's LAN and public addresses do not answer on port 53, a broken configuration rolls back, stopping the service raises the alert, and everything still works after a reboot. |
| M69 DNS groups | FR-079 | A group per record, group endpoints, grouped table with fold, edit, turn all on or off and ungroup; no restart when the answers stay the same. Unit, helper, API and browser tests; on a real host: group existing names, turn a group off and on, and see it on a connected device |

2026-12-22: implemented with unit, helper, API and browser tests; the helper also passed in an isolated network with real dnsmasq and nftables. Open: the acceptance on a test machine described above. Released with v0.14.0; govulncheck and npm audit found no vulnerabilities. A reverse proxy for internal services is a separate requirement, to be designed once this is in use.

2026-12-22, M69: implemented; unit, helper, API and browser tests passed. Open: trying it on a real host. Released with v0.15.0.

## Unattended Windows 11

Design: [DESIGN.md](DESIGN.md#unattended-windows-11-fr-080).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M70 Unattended Windows 11 | FR-080 | Effects shown and accepted first; editions read from the ISO; answer disc, Secure Boot, console, power-on and "press any key". Unit, API and browser tests; on a test VM: install Pro and Home from a Microsoft ISO to the desktop, on a host without a desktop too, then boot the CD again and confirm that nothing is erased |

2026-12-22: implemented on the Windows development machine; what was checked is in [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#unattended-windows-11-2026-12-22-development-machine). Pro and Home installed to the desktop there, and booting the CD again erased nothing. The whole path through the panel and vmrest then passed on a Linux host. M70 is done. Released with v0.16.0.

## Console Resolution

Design: [DESIGN.md](DESIGN.md#resolution-fr-081).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M71 Console resolution | FR-081 | Unchanged, follow the window, common sizes, one's own; a clear message without VMware Tools. Unit, API and browser tests; on test VMs: a Windows and a Linux desktop guest, on Windows and Linux hosts |

2026-12-22: implemented. Passed with a Windows 11 guest on the Windows development machine, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#console-resolution-2026-12-22). Still to do: a Linux desktop guest, and a guest with VMware Tools on a Linux host. Released with v0.16.0.

## Hardening and Host First

The panel manages the host first; VMware Workstation is optional. Two audits of the whole project came before this batch. The rules are in the chapters of [DESIGN.md](DESIGN.md) they concern, the list of fixes is in [CHANGELOG.md](CHANGELOG.md).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M72 Hardening | — | Sessions, permissions, the privileged service, firewall, WireGuard, updates, linked clones and long disk work, schedules and alerts, `.vmx` encodings, optional VMware. Unit, race, helper, API and browser tests; then the checks on real hosts below |

2026-12-22: implemented; unit, race, helper, API and browser tests passed on a Linux development machine. Released with v0.17.0. Checked on a real Linux host, a Debian VM and a Windows 11 VM, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#hardening-2026-12-22). Still to do, on test machines and test VMs only:

- Linux: a new address from the DHCP server itself, and a machine really woken by Wake-on-LAN.
- Windows: messages on a Chinese system, `.vmx` files in a Chinese encoding, everything about VMs with Workstation installed.
- VMware: compacting and growing a disk for longer than 10 minutes, reverting a running VM without a false alert.

## Two Interface Styles

Design: [DESIGN.md](DESIGN.md#web-frontend).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M73 Interface styles | FR-082 | Classic and Glass on the same pages, switched in the user menu; overview, settings and sidebar reorganised; quieter colours; a notice after the update and a first step in the guide. Go, API and browser tests in both styles and themes; then a look in Safari, on a phone and with a screen reader |

2026-12-25: implemented; Go and browser tests, widths and axe passed in both styles, light and dark, with Chrome on a Linux development machine. Released with v0.18.0. Still to do: Safari, a real phone, a screen reader and a Windows host.

## Arranging the Overview

Design: [DESIGN.md](DESIGN.md#arranging-the-overview-fr-083).

| Batch | Feature | Content and exit criteria |
|---|---|---|
| M74 Arrange the overview | FR-083 | Add, remove, swap, insert, three widths, reset, saved per account; five cards that act directly. Go, API and browser tests with mouse, touch, keyboard and an ordinary account; then a real phone, a touchpad, Safari, and real forwards, services, lights and wake packets on a host |
| M75 View-only cards | FR-083 | Alerts, coming tasks, recent operations, WireGuard, nodes; offered only when the account can open the page. Go tests for the next start, browser tests for content, empty states, another time zone and an ordinary account; then a look on a real host |
| M76 Sync the overview | FR-084 | Paired panels, administrators of the same name: automatic or once, appearance and devices to wake optional, missing services listed. Go tests with two TLS panels, `sync.mjs` with two real ones; then two real hosts |
| M77 Safer defaults | FR-085, NFR-09, NFR-10 | Groups as good as root and the panel's own account only for those who may, fingerprints compared before pairing, limits on connections, forwards, uploads and terminals. Go tests for every rule and the browser tests; then a look on a real host |
| M78 Second security round | FR-044, FR-045, FR-059, FR-085, NFR-10 | What happens at the same time or after rights were taken, and tests from outside; every fix reviewed by someone who did not write it. Go tests that fail without the fix, and the browser tests; then a look on a real host |
| M79 VMs without VMware Tools | FR-086 | No silent power cut and no hang on shutdown, a stuck VM can be released, suspended at host shutdown. Unit, API and browser tests; temporary VMs |
| M80 Console keys and text | FR-087 | Send keys menu, paste text typed key by key, keyboard lock in full screen. Browser test; a throwaway VM |

2026-12-25: M74 and M75 implemented; Go and browser tests passed with Chrome on a Linux development machine, with stand-ins for forwards, services, lights, wake packets and the data of the view-only cards. Released with v0.19.0. Still to do: a real phone, a touchpad, Safari, a screen reader, and all these cards on a real host.

2026-12-25: M76 implemented; Go tests and a browser test with two paired panels on one Linux development machine passed. Released with v0.20.0. Accepted on real hosts the same day. Not confirmed separately: a host with other network adapters, Windows.

2026-12-25: M77 implemented; Go and browser tests passed on a Linux development machine, and pairing was tried in both directions with v0.20.0. Released with v0.21.0. Still to do on a real host: installing over the current version, signing in with sudo and SSH, real VMs, and Windows.

2026-12-25: M78 is implemented; the Go and browser tests pass on a Linux development machine, and someone who did not write the fixes reviewed them twice, the last time without a new finding of medium or higher. Released with v0.21.1. Still to confirm on a real host: changing accounts and certificates, the firewall and the listening settings, and Windows.

2026-12-25: M79 is implemented; the Go tests and the browser smoke test pass, and temporary VMs are recorded in WORKSTATION-VALIDATION. Released in v0.22.0. Still to confirm on a real host: a VM with Tools shuts down and restarts, "Release" from the panel, suspend at a real host shutdown, and Windows.
