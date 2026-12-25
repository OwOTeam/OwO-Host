# OwO! Host Design and Feature Specification

English · [简体中文](DESIGN.zh-CN.md)

OwO! Host runs on Windows or Linux x64 hosts. Users look after the machine from a browser. The panel is for the host first; with VMware Workstation installed it manages the VMs too. Without Workstation everything but the VM pages works.

## Rename to OwO! Host (FR-050)

The scope outgrew virtual machines long ago, so since 2026-12 the project is named OwO! Host: binaries `owohost` and `owohostctl`, repository `OwOTeam/OwO-Host`, release archives `owo-host-<version>-<os>-x64`. Installed hosts migrate once to the new name instead of keeping both names side by side long term.

| Object | Old | New |
|---|---|---|
| Linux config, data, helper state | `/etc/owovm`, `/var/lib/owovm`, `/var/lib/owovm-admin` | `/etc/owohost`, `/var/lib/owohost`, `/var/lib/owohost-admin` |
| systemd units | `owovm`, `owovm-vmrest`, `owovm-guests`, `owovm-update.path`, `owovm-admin`, `owovm-firewall` | `owohost…` |
| Environment variables | `OWOVM_*` | `OWOHOST_*` |
| Firewall | nftables table `inet owovm`; Windows rule group "OwO! VM" | `inet owohost`; "OwO! Host" |
| SSH | `10-owovm.conf`, `owovm_user_ca.pub`, `owovm_revoked_keys` | `owohost*` prefix |
| Windows | `%LOCALAPPDATA%\OwOVM`, scheduled task `OwOVM`, service `OwOVMAdmin`, `%ProgramFiles%`/`%ProgramData%\OwOVM` | `OwOHost`, `OwOHostAdmin` |

Migration runs in two places, both idempotent and no-op when no old installation exists:

- `owohostctl migrate` (run automatically before `install` and `upgrade`): stops panel, vmrest, auto-update and helper service, renames directories and environment variables, installs new binaries, writes new units or scheduled task, and re-enables/starts according to previous states. Because stopping old `owovm-guests` shuts down all VMs, its stop command is replaced with a no-op first before stopping it. Refuses if both old and new setups coexist instead of guessing. Requires administrator rights on Windows if the old version installed the firewall service.
- On root helper startup: loads confirmed rules into the new table and writes the new unit before stopping the old unit (whose stop removes the old table), so both tables briefly coexist with identical rules; if loading the new table fails, the old table is untouched. Rewrites the sshd drop-in with new paths and deletes the old file only after `sshd -t` and per-user checks pass, otherwise restores the old drop-in. On Windows, rewrites confirmed policy if the old rule group is present, deleting the old group.

Kept for one release, then removed: reads `OWOVM_*` environment variables (and strips them in the terminal shell too); symlinks `/usr/local/bin/owovm` and `owovmctl` to the new binaries; removes old `.owovm.bak` when deleting a VM. Not done: updating from old versions via the web UI (old versions only recognize `owo-vm-*` archive names; only our own hosts exist so migrate manually); rolling back to pre-rename binaries. Session cookies are renamed, so users sign in again after migrating.

## Requirements and Acceptance Traceability

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 001 | Standalone mock provides VM inventory, config and power state; supports empty, auth, timeout, vanished and state changes | cmd/mock-vmrest | Simulator scenarios and browser smoke |
| 002 | Service explicitly selects source; unconfigured by default; real requests use vendor media type; name from config path tail, raw state preserved | internal/vmware | Client contract tests |
| 003 | Shared 5-second sampling; per-VM fault isolation; retains last successful inventory and timestamp on disconnect; auto-updates on recovery | internal/inventory | Snapshot tests, disconnect/recovery smoke |
| 004 | Embedded web UI displays source, connection state, VMs and power state; supports empty, loading, stale and partial-failure states | web, cmd/owohost | Light/dark themes, narrow widths, keyboard and axe checks |
| 005 | Host identity (distro and kernel or build), CPU, memory, 2-second sampling and 5-minute trends | host, monitor | Cross-checked against OS tools |
| 006 | Local volume capacity and read/write speed refreshed every 5 s; NIC address, link state and rx/tx rate every 2 s | host | Disk, transfer and counter-reset tests |
| 007 | Independent collector and SSE broadcast; multi-browser shared snapshot, replay on reconnect | monitor, httpapi | Disconnect and multi-subscriber tests |
| 073 | Connections can use existing keys on host: lists private keys in panel user's `~/.ssh`, reads on connect without copying | sshkeys, httpapi, Connections, Terminal | Parsing and API tests, browser tests |
| 008 | USB and PCI/PCIe enumerated as reported by OS, refreshed ~5 s, flags missing fields and permissions | devices | Cross-platform enumeration and USB hot-plug |
| 051 | Panel title: set in Settings, shown at start of browser tab, beside top-bar brand and as Overview heading to distinguish multiple hosts | paneltitle, httpapi, Settings, main, Overview | Unit tests, login/CSRF tests, browser tests |
| 050 | Rename to OwO! Host, migrate installed hosts; top-bar link to GitHub repo | ctl, admin-agent, firewall, web/main | Migration unit tests (Linux, Windows, firewall, sshd), browser tests; production host migration |
| 049 | Hardware summary on Devices page: board and BIOS, CPU model and clock, GPU, RAM capacity and per-DIMM type and speed | devices, httpapi, admin-agent, Hardware | SMBIOS parser unit tests, API and browser tests; verified against `dmidecode` on both platforms |
| 009 | Windows/Linux release artifacts and real-host compatibility records | build, release | Per-platform install, cold start, vmrest contract check |
| 010 | Expand a VM row to inspect NICs, VMnet, MAC and guest IP; each item refreshes independently | vmware, httpapi, VMNetwork | API contract and browser tests |

## Runtime and Boundaries

The background loop reads the VMware inventory and queries config and power state per VM, waiting 5 seconds after each round before sampling again. A single VM query failure affects only that row; when the whole inventory fails, the last successful result is retained. The first time vmrest gives no answer the status is retained too, and the second time in a row shows offline. The VMs page and Overview VMware summary read this shared inventory every 2 seconds.

On Linux, with vmrest on this computer, a VM that has a `vmware-vmx` process is not asked about: CPU and memory come from its `.vmx`, and the power state is on, or paused when the last `Pause: pause = ` line of `vmware.log` says `TRUE`. If either file cannot be read, vmrest is asked as before. Why: each question about a running VM makes vmrest open a connection to it, and Workstation 26.0.0 now and then segfaults when it drops that connection seconds later. `--cnx-ttl` cannot keep the connection open instead: asked all the time, the cache never expires, vmrest misses changes made elsewhere, and the hint dialog of a VM without VMware Tools that is shut down from inside stays open. The network card on the details page, power actions and settings changes still go through vmrest.

`GET /api/v1/inventory` returns `schemaVersion`, `source`, `status`, `updatedAt` and `vms`. `updatedAt` is the UTC timestamp of the last successful inventory fetch, or `null` before the first fetch.

The service entry reads configuration, registers modules and handles shutdown. Sampling modules depend only on reader interfaces; the VMware client handles vendor protocol details. Release binaries embed the web UI and need no Node or Go runtime. The service accepts local/configured connections, reads credentials from environment variables, and logs only sources, state changes and vmrest request failure reasons.

## UI and Non-Functional Constraints

The home page shows host status and the sidebar switches to the VM list. Narrow screens move navigation to the top. Desktop uses tables and mobile wraps cleanly; blue-and-white theme, dark mode follows system while keeping blue accents; a second interface style can be chosen (FR-082); semantic tokens govern surfaces, text, borders, spacing, states and focus. Read-only statuses pair text with color, and updates never steal focus.

NFR-01 Portability is verified by dual-platform builds and standalone runs; NFR-02 Reliability by bounded timeouts, limited concurrency and recovery; NFR-03 Usability across 320–1440 px, long paths, light/dark themes, keyboard and WCAG AA; NFR-04 Security by loopback defaults and keeping credentials out of web pages and logs.

## Host Sampling and Streaming

A background loop reads CPU, memory and NIC counters every 2 seconds, and separately reads local volumes and disk read/write counters every 5 seconds. Collection uses `gopsutil`; NIC addresses come from Go's standard library. Network speed is counter delta divided by actual elapsed interval. Baselines reset on initial sample, NIC reconnect or counter wrap/decrease. Memory usage is total minus available.

Host identity is read once at startup: Linux reads `PRETTY_NAME` from `/etc/os-release` (e.g. "Debian GNU/Linux 12 (bookworm)") and kernel version; Windows reads product name and display version from the registry (e.g. "Microsoft Windows 11 Pro 23H2") and build number. Overview displays distro, kernel/build and architecture after the hostname, falling back to `linux` or `windows` if distro is unavailable.

The Overview fetches `GET /api/v1/host` first and subscribes to `GET /api/v1/host/events`. Each event carries the latest state and the last 5 minutes of trends. Reconnecting clients receive the full window. All tabs share the background collector; history resets on service restart.

## Devices Page

`/devices` uses top tabs to switch between USB and PCI devices, showing device counts on tabs and an exclamation mark when reads are restricted; supports left/right arrow keys. Windows enumerates present devices via SetupAPI; Linux reads sysfs, preferring device-provided names and consulting system `pci.ids` and `usb.ids`. When PCIe link info is available, the page labels it PCIe.

Each bus is sampled every 5 seconds. A single read exceeding 4 seconds surfaces a timeout; the same bus waits for the active syscall to finish before continuing. All pages share collected results. Snapshot endpoint is `GET /api/v1/devices`; live stream is `GET /api/v1/devices/events`.

Devices without names still show instance or port identifiers. Restricted individual attributes preserve the row; a full-bus read failure keeps the last inventory and timestamp. Initial permission denial, unavailable bus and empty inventory show distinct states.

### Hardware Summary (FR-049)

The Devices page displays the hardware summary above the bus lists. Four cards: motherboard (model, system model, BIOS version and date), processor (model, sockets, cores/threads, base and max clocks), graphics and memory (capacity, slot occupancy, type, speed and per-DIMM slot, size, vendor and part number). Cards in the same row share equal height with no half-empty rows: depending on content width, motherboard, CPU and GPU sit in 3 columns, or motherboard + CPU in 2 columns with GPU on its own row, or stacked in 1 column on narrow screens. The memory card always spans the full row.

| Data | Source |
|---|---|
| Board, system, BIOS, DIMMs, CPU base clock | SMBIOS table. Windows uses `GetSystemFirmwareTable` (no admin needed); Linux reads `/sys/firmware/dmi/tables/DMI` (root only). |
| Board, system, BIOS on Linux without root | World-readable fields under `/sys/class/dmi/id`. |
| CPU model, cores, threads, max clock | OS-reported (`gopsutil`). Max clock comes from kernel `cpuinfo_max_freq` or Windows processor power info; Linux `acpi-cpufreq` omits boost clocks and equals base clock. Only one value is shown when equal. |
| Graphics | Display controllers from PCI inventory (Linux class `0x03`, Windows device class `Display`), refreshed with the bus list. |
| Memory capacity | OS-detected total; also shows installed capacity when DIMM details are available. |

When the panel runs unprivileged on Linux and cannot read the full SMBIOS table, it queries the root helper (`sudo owohostctl admin on`, see v0.7). The helper returns only the parsed fields above, never serial numbers or UUIDs. Without the helper, board and BIOS still render while the memory card notes root is required and shows the command. Placeholder vendor strings ("To Be Filled By O.E.M.", "Default string") are treated as empty.

`GET /api/v1/hardware` returns `schemaVersion`, `system`, `board`, `bios`, `cpu` and `memory`; `memory.status` is `ready`, `denied` (needs root) or `unavailable` (not provided by firmware). Hardware summary is read once when opening the page.

## v0.2: Managing VMs on the Host

Status: confirmed and implemented. Real-host validation on Debian remains open; see [PLAN.md](PLAN.md).

Target host is headless Debian 13 (Workstation 26). Open the panel in a browser over home LAN or VPN to inspect VMs and control power. A production VM runs on it whose accidental shutdown would interrupt live services.

### Requirements

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 011 | Sign in required to read data or act; consecutive wrong passwords rate-limited (single admin password replaced by FR-059 host account sign-in) | auth, httpapi | API tests, browser smoke |
| 012 | Can listen on LAN addresses, several at once since FR-076, never on a public one; HTTPS only; generates self-signed cert when none given (refuse-to-start without password removed with FR-059) | cmd/owohost | Startup flag tests, remote PC access |
| 013 | Power on, shut down, restart, suspend, force off; outcome reflects actual power state | vmware, power, web | Simulator tests, test VM validation |
| 014 | Protected VMs require typing the name before shut down, restart or suspend; every action recorded | power, httpapi | API tests, journal check |
| 015 | Linux systemd services start at boot; VMs shut down gracefully on host poweroff | deploy/linux | Full host reboot |

NFR-05 Security: unauthenticated LAN clients can neither read data nor act; passwords, sessions and vmrest credentials never appear in logs. NFR-06 Reliability: stopping or upgrading the panel or vmrest never affects running VMs. NFR-09 Root in the panel user's folders: what the installation and `owohostctl` write there as root follows no link. It is written as that user (`runuser`), or to a new file with a random name that gets its owner through the open file and is then renamed into place. NFR-10 Bounded load: no client can take the panel's memory or connections by opening many, or by no longer reading or sending; what still moves is never cut (see [Connection limits](#connection-limits-nfr-10)).

### Access and Sign-In

`-listen` defaults to `auto`: the default route's LAN IPv4 address, falling back to `127.0.0.1`, and follows it when it changes (see [Listen Address and vmrest Account](#listen-address-and-vmrest-account)). Enables HTTPS when listening on a LAN address. Certificates are passed via `-tls-cert` and `-tls-key`, or generated self-signed on first start; the self-signed one is renewed 30 days before it expires, with the same key, and names only `localhost` and the panel's addresses. Never expose to the public internet.

Sign in with host OS accounts, see [Host Account Sign-In](#host-account-sign-in-fr-059) (before v0.7 this used a single admin password). Sessions live in memory for 12 hours and require re-signing in after service restarts. Cookies carry `HttpOnly` and `SameSite=Strict`, plus `Secure` over HTTPS. State-changing requests use standard-library cross-origin checks and `Host` validation. Browsers send cookies to every port of a host, so a session is valid only from the client address that signed in (see [Sessions](#host-account-sign-in-fr-059)). Every answer carries `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer` and a Content-Security-Policy that allows only the panel's own scripts (inline styles stay allowed: the terminal and the console need them). Idle connections close after 2 minutes; a request without a session has 30 seconds to send its body.

### Connection Limits (NFR-10)

| Item | Rule |
|---|---|
| Number | 512 connections in all, 64 from one address and 256 from one IPv6 network (`/64`), since one machine can use any number of its addresses. When it is full, a newcomer still gets in: of the connections nobody has signed in on, the address with the most gives up its newest. An address that already holds as much as the others has its new connection closed at once. Connections someone signed in on are not given up, so no number of addresses throws out people at work; nor do they count against them when they open another. Every request decides anew whether it is signed in, so an account that was locked or removed does not go on holding places. Noted in the log at most once a minute. Loopback counts only toward the 512. A proxy on another host counts as one address. An HTTP/2 connection carries up to 100 requests at the same time |
| Answers | Ends when the client takes nothing for 30 seconds: over HTTP/1.1 the connection, over HTTP/2 only the request that stalls, or the connection when it takes nothing at all |
| Request bodies | End when nothing arrives for 60 seconds; without a session the whole body has 30 seconds |
| Not limited | How long a request takes. Event streams, consoles and terminals may be silent, and downloads and uploads take as long as they need while something moves |

`internal/connlimit` does this for every listen address together, in front of all routes. The service has no `MemoryMax`: programs in the terminal and VMs may share its control group and would be ended along with it.

### Power Operations

| Action | Allowed state | Channel |
|---|---|---|
| Power on | Powered off, suspended | vmrest `PUT /api/vms/{id}/power` |
| Shut down | Running (requires VMware Tools running) | Same |
| Suspend | Running | Same |
| Force off | Running, paused | Same |
| Restart | Running (requires VMware Tools running) | `vmrun reset <vmx> soft` |

Endpoint is `POST /api/v1/vms/{id}/power` with body `{"action":"shutdown","confirm":"name"}`. Returns success immediately if already in the target state. Only one operation runs per VM at a time; concurrent requests return 409. Errors use `{"error":"code"}`.

Protected VMs are configured via `-protect <name>`, verified server-side. Force off always requires confirmation on every VM. The UI does not optimistically flip state and waits for the next sample.

#### Without VMware Tools (FR-086)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 086 | With Tools not running: no silent power cut and no hang; the page says why and offers ways; a stuck VM can be released from the panel | vmware, vmrestaccount, httpapi, VMPower, VMStuck, deploy/linux | Unit and API tests, browser smoke, temporary VMs |

Measured 2026-12-25 (Workstation 26.0.0, Linux): with Tools not running, VMware turns vmrest's `shutdown` into a hard power off and reports success. A VM that has run for over 10 minutes without `tools.remindInstall = "TRUE"` also posts the prompt `msg.tools.toolsImage` while powering off; it goes to the vmrest connection that is waiting for the power off, so both wait for ever, with `shutdown`, `off` and `suspend` alike. `vmrun reset soft` and `stop soft` just keep waiting; `vmrun suspend` and reverting a snapshot do not hang.

- Tools are judged by `vmrun checkToolsState`, and only `running` counts (`vmcli Tools Query` reports the firmware at boot as running). It exits non-zero on `unknown`, so the printed state counts.
- Shut down and restart: without Tools running, 409 `noTools` and nothing is sent to VMware. A dialog offers the web console, installing VMware Tools (`manage`) and force off (full level). Scheduled tasks record `noTools`.
- Force off and suspend: without Tools running, first `vmcli <vmx> ConfigParams SetEntry tools.remindInstall TRUE`, which applies to a running VM and is written to the `.vmx`. Old Workstation versions without `vmcli` cannot, may still get stuck, and use the release below.
- Detection: `GET /api/v1/vms/{id}/prompt` (`view`) reads the end of `vmware.log` for an unanswered `MsgHint`/`MsgQuestion` posted after the processors stopped, on a VM still in `vmrun list`. The details page asks every 10 seconds.
- Release: `POST /api/v1/vms/{id}/release` (`operate`). `{"action":"release"}` ends vmrest (SIGTERM, SIGKILL after 10 s); systemd starts it again and the prompt is dropped with the connection; `stillStuck` if it is still there after 30 s. `{"action":"end","confirm"}` sends SIGTERM to the VM's `vmware-vmx` (Linux only; protected VMs need the name). `notStuck` when nothing waits, `vmrestUnmanaged` when the panel does not manage vmrest. Both are journaled.
- Not done: clicking the prompt (VMware has no interface for it), `msg.autoAnswer` (it answers every question).

### System Services

| Service | Purpose |
|---|---|
| `owohost-vmrest` | Runs `vmrest` as the VM owner on a Unix socket only. The socket lies in `/tmp`, so on every connection the panel checks with `SO_PEERCRED` that its own user or root opened it; otherwise it sends nothing, shows vmrest as offline and names the other user in the log. `owohostctl doctor` checks for the panel's user, whoever runs it. TCP addresses carry no such information. `KillMode=process`, so stopping it leaves VMs untouched. `ConditionFileIsExecutable=/usr/bin/vmrest`: skipped, not restarted over and over, when Workstation is not installed (FR-075). `RestartSec=1`, `StartLimitIntervalSec=0`: back before the next read after a crash, and retrying for as long as it cannot start. |
| `owohost` | Panel. Reads vmrest credentials from a root-only environment file. Only `Wants=` `owohost-vmrest`, never `Requires=`: the panel keeps running when vmrest cannot start. |
| `owohost-guests` | On host shutdown, shuts down all running VMs in parallel, suspending those without Tools running (FR-086), waiting up to 10 minutes. |

Existing `owo-vm-production` and `owo-vm-test` units continue handling boot auto-start. Their `active` state does not prove the VM is running; the panel shows the live state reported by vmrest. VMs started from the panel are caught at host shutdown by `owohost-guests`.

Install scripts are idempotent: a reinstall restarts what was running and keeps autostart and passwordless updates off when they were turned off. A VM directory given earlier that is gone is only pointed out and kept, because its disk may just not be mounted; a new one must exist. Update, upgrade and rollback restart `owohost-admin` first and `owohost` after it, each only if it was running: a new panel may ask for something an old helper does not know. Running VMs are not affected.

### Key Decisions

| Decision | Rationale |
|---|---|
| Local host auth instead of OwO SSO | SSO runs inside a managed production VM; the panel is needed most when that VM is down. |
| Built-in HTTPS in panel | Single-host LAN use avoids introducing a reverse proxy. |
| vmrest remains inventory authority | vmrest lists only VMs registered in the library. Register once on deploy; if headless Linux cannot register, supplement with `vmrun list`. |

### Out of Scope (v0.2)

Per-VM metrics beyond CPU (see "VM CPU Usage"), browser console (added later in [VM Web Console](#vm-web-console-fr-063)), auto-start management and multi-user tenancy. Snapshots, creation, deletion and config edits are in [v0.4](#v04-creation-settings-and-snapshots).

### Security Gate

Moving from local read-only to LAN writable stays at tier A, adding: mandatory tests for login, confirmation and CSRF protection; `govulncheck` and `npm audit` before release; power operations verified on a test VM first.

### Real-Host Probing Results

2026-12-11 on Debian 13.8, Workstation 26.0.0, vmrest 1.3.1:

1. Registration works, provided `~/.vmware/inventory.vmls` exists first. Headless setups lack it and fail with error 146; creating a file with `.encoding = "UTF-8"` makes `POST /api/vms/registration` succeed. The install script creates it as the panel's user when nothing is there, and goes on with a note when that fails.
2. VMs started via vmrest do not depend on the vmrest process and need no display. Graceful shutdown with Tools takes ~20 s. For behaviour without Tools see [Without VMware Tools](#without-vmware-tools-fr-086).
3. Killing `vmrest` leaves VMs started by either vmrest or `vmrun` running. systemd `KillMode=process` behavior remains to be tested on hardware.

## VM CPU Usage

Status: implemented. Verified on real Windows; Linux path has unit tests, Debian validation remains open.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 019 | Running VMs show a CPU donut and 5-minute trend on details; omitted in other states | vmstats, httpapi, VMCpu | Go unit tests, browser tests, local real VM readings |

Host-side measurement: locate the `vmware-vmx` process running the VM, read cumulative CPU time, and divide the delta between two samples by elapsed wall time and vCPU count to get 0–100% utilization. Sampled every 2 seconds, keeping the last 5 minutes. Resets baseline when the VM stops or restarts without spikes.

| OS | Process lookup | CPU time source |
|---|---|---|
| Windows | Restart Manager queries locks on `.nvram`, `.vmem` and `.vmdk` in the VM dir, verifying image name `vmware-vmx.exe` | `GetProcessTimes` |
| Linux | Scan `/proc` for `vmware-vmx` whose args include the `.vmx` path | `utime` + `stime` in `/proc/<pid>/stat` at 100 ticks/sec |

Combined into `GET /api/v1/vms/{id}/usage`. Missing process, unsupported OS and read failure map to `notRunning`, `unsupported` and `unavailable`; unknown VM returns 404.

Memory, disk and network are in [v0.10](#v010-diagnostics-vm-resources-and-categories). 2026-12-11 Windows probe: process working set approximates configured RAM rather than guest usage; disk counters stay flat when idle (not stress-tested); network only reflects VMnet virtual NICs shared across VMs on the same VMnet. 2026-12-11 read-only check on Debian 13 production host: `vmware-vmx` cmdline includes `.vmx` path, same user can read `/proc/<pid>/stat` (52 fields), 100 ticks/sec. Load-correlated rise not yet stress-tested.

## v0.3: Operations and Self-Update

Inspired by Proxmox VE's task panel, resource search and VM details: adds "who did what, find it easily, see everything." No clustering, live migration, backup scheduling or multi-tenancy. FR numbers continue after FR-019. (Read-only panel interconnect was added later in [Nodes](#nodes-panel-interconnect-fr-070); cluster management and migration remain out of scope.)

Status: FR-020–024 implemented. Signed update and rollback verified on Windows; Linux in-panel online update remains unverified on hardware, see [PLAN.md](PLAN.md).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 020 | Operation history: every power action (including blocked) and login attempt recorded; reverse-chronological page, filterable per VM | journal, httpapi, Operations | API tests, browser tests, persistence across restarts (unit test) |
| 021 | VM list searchable, filterable by state, sortable; 200-char note per VM | notes, httpapi, Inventory | API tests, browser tests |
| 022 | VM details page `/vms/{id}`: properties, power, CPU, network, note, per-VM history | web | Browser tests, 5 widths, axe |
| 023 | Update check: reads latest stable release from GitHub, compares versions, shows release notes | update, httpapi, web | API tests, mock releases page |
| 024 | One-click update: downloads archive, verifies signature and hash, swaps the panel and owohostctl and restarts; keeps the old programs for rollback | update, cmd/owohost | Unit tests, test machine validation |

### Operation History

Fields: timestamp, source IP, account, VM name, action, result. Scheduled runs show "Scheduled task" and requests from a paired panel "Paired panel" as the account. The words for actions and results are in `web/src/operationLabels.ts` and the pages' own error texts; `labels_test.go` collects every code the server writes and fails when one has no words. Result reuses power error codes (`ok` on success); blocked actions record too, providing the sole audit trail for attempted production shutdowns. Sign-ins log success, wrong password and rate-limited, the last once per lockout. Fields are cut at 1000 characters; the page also reads the file from before the last rotation. Never logs passwords, sessions or vmrest credentials.

Appended to `operations.jsonl` in the data dir, keeping the last 500 entries in memory. Rotates to `operations.1.jsonl` above 1 MiB (one backup kept). Without a writable data dir, keeps in memory and logs a warning. `GET /api/v1/operations?vm={id}&limit=100` requires sign-in.

### Search, Sort and Notes

Search matches name, path and note case-insensitively with all space-separated terms required. State filter: all, running, powered off, suspended / paused. Sort: name, state, configured memory. Summary counts remain independent of filters.

Notes live in `notes.json` in the data dir keyed by VM ID, without touching `.vmx` files. Write requires auth: `PUT /api/v1/vms/{id}/note` with `{"text":"…"}`, empty text deletes. Inventory responses include `note`.

### Details Page

VM name links to details while row expand remains for quick inspection. Top-to-bottom layout: identity bar (name, state, protected badge, path, primary power button), properties block (vCPU, configured memory, power state, source), CPU, high-risk actions, network, note and VM operation history. Missing VM shows a notice and back link. Breadcrumb: "Virtualization / Virtual machines / Name".

### Update Check and Self-Update

Status: implemented and tested. Signed v0.2.0 released on 2026-12-11; a v0.1.9 panel on Windows detected, downloaded, verified, swapped, restarted, rolled back and updated forward cleanly via real GitHub Releases. Linux in-place swap and `apply-update` under systemd remain unverified on hardware.

Threat: a panel that can power off production VMs turns an update hijack into remote code execution. Updates therefore require explicit action, verification first and rollback, with no silent auto-update.

| Stage | Rule |
|---|---|
| Source | Repository hardcoded (`OwOTeam/OwO-Host`), never from UI or config; reads `releases/latest` only, ignoring prereleases and drafts, never downgrades. |
| Check | On startup and every 6 hours with ETag; manual "Check now" throttled to once per 15 s; `-update-check=false` disables. Standard HTTP headers only, no host telemetry. |
| Version | Injected via `-ldflags "-X owohost/internal/update.Version=vX.Y.Z"`; `dev` builds skip comparison and install. SemVer comparison (`v0.1.0-rc.1 < v0.1.0`). |
| Trust root | Release signs `SHA256SUMS.txt` with ed25519 into `SHA256SUMS.txt.sig` (base64). Public keys live in `trustedKeys` in `internal/update/verify.go` for key rotation. Empty key list detects only, never installs. |
| Download | URLs must stay on `github.com` or its release asset domains across all redirects over HTTPS. Verify signature first, read expected hash from checksum file, hash while streaming to disk, delete on mismatch. Max archive 100 MiB. |
| Install | Extract only `owohost(.exe)` and, when it is installed beside the panel, `owohostctl(.exe)` from `owo-host-<version>-<os>-x64/`, without trusting archive paths. Run `version` on each new program and require its name and `<version>` before replacing any. If a swap fails, those already done are undone, so both are updated or neither is. Old programs kept with `.previous` added. On Windows the supervisor is a running `owohostctl.exe`, which can be renamed but not overwritten: a `.previous` still running is set aside as `.previous.old-*` and deleted by a later update. |
| Auth & UI | Install route requires auth and confirmation; release notes render as safe DOM elements via built-in Markdown parser (no third-party library, no `innerHTML`; allows `http`, `https`, `mailto` links only, raw HTML escaped as text, images rendered as links, bounded nesting and length); accepts only the version just detected. |
| Replace | If the binary's directory is writable, panel swaps directly, releases its port and restarts itself (exec in place on Linux, spawn new process on Windows); otherwise downloads and verifies only, showing the CLI command. |
| System service | systemd binaries belong to root and cannot be overwritten by the panel user, so a root helper unit finishes the swap without any password (see below). Without the helper installed, the panel downloads and verifies and shows `sudo owohost apply-update -data /var/lib/owohost`. |
| Rollback | `owohost rollback` swaps the panel with `.previous`; running it again swaps back. `owohostctl` goes along only when its `.previous` reports the same version as the panel's, as it may have been installed separately. |
| Scope | Replaces `owohost` and `owohostctl` only. The program already installed does the replacing, so a change to this process takes effect one update later. Changes to unit files under `deploy/` require manual reinstall per release notes; the panel never alters system config during update. |
| Impact | Panel restarts leave running VMs unaffected (NFR-06). Update outcome is recorded in operation history with target version. |

Maintainer workflow: generate keys with `go run ./cmd/release-sign keygen -out <keyfile>`, add the printed public key to `trustedKeys` and keep the private key offline; set `OWOHOST_SIGN_KEY_FILE` when running `scripts/package_release.py` to produce `SHA256SUMS.txt.sig` for GitHub Releases. The release scripts take the variable out of the environment first and pass the path to the signing step only. Unsigned releases show "No signature file" and are refused. If a private key leaks, anyone holding it could serve malicious builds to installed panels — rotate keys and publish a new release immediately.

### Passwordless Update (Linux)

Entering the root password in the browser was rejected: it passes through browser and panel memory, and `owohost.service` sets `NoNewPrivileges` anyway so `sudo` cannot run. Instead, the root password only ever appears in the operator's terminal:

1. User clicks "Download and update"; the panel (running as the VM user) downloads and verifies into `/var/lib/owohost/update/pending/`, writes `release.json`, and reports "Handed off to system service for install."
2. `owohost-update.path` watches `release.json` and triggers root-owned `owohost-update.service`, running the **already installed, root-owned** `owohost apply-update -auto`.
3. The helper **trusts nothing in staging**: re-verifies ed25519 signature and archive hash; requires archive name `owo-host-<version>-<os>-x64.<ext>` and reads the version from that signed filename rather than `release.json`; requires version strictly newer than installed (signed old releases cannot downgrade); refuses symlinks along the staging path, requires regular files (re-checking inode on read), and deletes only its own files.
4. On success, swaps both programs, keeps `.previous` and restarts the panel via `ExecStartPost`; on failure, skips restart and removes staged files to avoid retry loops on a bad archive.
5. Writes outcome to `/run/owohost-update/result.json` (root-writable, panel-readable), which the UI polls for up to 2 minutes before showing troubleshooting steps.

The unit itself is sandboxed (`NoNewPrivileges`, `PrivateTmp`, `ProtectHome`, `ProtectSystem=full`), writable only on `/usr/local/bin` and `/var/lib/owohost`. Residual risk: anyone able to write `/var/lib/owohost` can trigger an install, but only a newer release signed by your key will ever install — worst case is deploying your own newer release early. Run `owohostctl autoapply off` for fully manual control.

Also `owohostctl update`: checks, prints release notes, confirms, downloads/verifies, swaps and restarts in the terminal. On Linux run `sudo owohostctl update` so sudo prompts in the terminal; checks binary write permission **before** downloading.

Page: "System / Software update". When a new version exists, a "New vX" chip appears in the top bar across all pages.

## v0.4: Creation, Settings and Snapshots

Status: implemented; Go and browser tests pass with VMware tool doubles; real-host validation pending in [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md).

Gap closed: previously the panel could only change power state — no create/delete VM, hardware edits, snapshots or ISO store.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 027 | New VM: 4-step wizard (name & OS, hardware, install ISO, confirm); delete powered-off, unprotected VMs | manage, vmx, httpapi, NewVM, VMDelete | Go unit and API tests, browser tests |
| 028 | System images: `.iso` files in one directory; upload, list, delete on page; pick during create and edit | images, httpapi, Images | Go tests, browser upload and delete |
| 029 | Edit VM settings: vCPU, memory, disks (add, grow, detach), CD drives (add, swap ISO, detach), NICs (add, retype, detach); snapshots (create, revert, delete) | manage, vmx, VMEdit, VMSnapshots | Go tests, browser tests |

### Implementation

Because vmrest cannot create blank VMs or manage snapshots:

| Feature | Mechanism |
|---|---|
| Create | Create folder under VM dir, create disk with `vmware-vdiskmanager`, write `.vmx` directly, register via vmrest `POST /api/vms/registration`. On any failure, remove the newly created folder. |
| Delete | vmrest `DELETE /api/vms/{id}` |
| Edit settings | Read/write `.vmx`; disk grow via `vmware-vdiskmanager -x` |
| Snapshots | `vmrun listSnapshots / snapshot / revertToSnapshot / deleteSnapshot`, no shell |

VM directory is set via `-vm-dir` (`owohostctl config set vm-dir <path>`); creation is disabled until set, while other features work normally. Images directory is set via `-images`, defaulting to `images` inside the data dir. `-vdiskmanager` defaults to the binary inside the Workstation installation. Active only when VMware is connected and authenticated; under mock source, only the image library is active while other actions report unsupported.

### Rules

| Subject | Rule |
|---|---|
| Delete | Powered off only; protected VMs cannot be deleted from the panel; requires typing the VM name. Refused with `hasClones` and their names while existing linked clones use its disks, see [Clone and Register](#clone-and-register). |
| Edit settings | Powered off only; all edits in one submission apply atomically or none apply; protected VMs require name; writes original to `.vmx.owohost.bak` first. The file is read and written in the encoding its `.encoding` line names; an unknown one, or a value it cannot hold, is refused with `vmxEncoding`. |
| Disks | Detach only removes from `.vmx`, keeping the disk file on host; grow is increase-only and guest partitions must be expanded inside guest; disks with snapshots cannot grow (checked upfront with clear hint). Growing runs in the background like other disk work, see [Maintenance](#virtual-networks-and-maintenance); the other edits of the same submission are written when it ends. |
| Snapshots | Create and revert require running or powered off; name non-empty, ≤ 60 chars, cannot start with `-` or contain `/` or `\`, unique; an existing snapshot with such a name is refused with `snapshotPath`, because `vmrun` reads the name as a path and could act on another one; one that linked clones need cannot be deleted (`hasClones`); protected VMs require name for revert and delete; create/revert/delete run asynchronously (API returns 202 after checks, UI polls progress, outcome logged); running snapshots write memory (8 GiB measured ~12 min, 1-hour timeout); deleting snapshot remains visible until merge finishes; progress does not survive panel restart. |
| Images | `.iso` only, no path separators in name, never overwrites existing file, 20 GiB max; writes to temp file then renames so interrupted uploads leave no fragments, and what a stop of the panel cut off is removed at the next start; cannot delete while attached to any VM. |
| Concurrency | Shares the per-VM single-active-operation lock with power actions; concurrent requests return 409. |
| History | Creation, deletion, config edit, snapshots and image upload/delete all write operation history with `detail` (snapshot/image name, change summary). |

Windows 11 has its own flow, see [Unattended Windows 11](#unattended-windows-11-fr-080). Other systems can use BIOS or UEFI.

### Endpoints

All require sign-in; write endpoints are CSRF-protected. Errors use `{"error":"code"}`.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/manage` | Manageability flag, VM dir, images dir, supported guest OSes and numeric limits |
| `POST /api/v1/vms` | Create; body `name, guest, firmware, cpu, memoryMiB, diskGiB, network, image`, returns `id` |
| `DELETE /api/v1/vms/{id}` | Delete; body `{"confirm":"name"}`. 409 `{"error":"hasClones","clones":[names]}` while linked clones need it; deleting a snapshot answers the same |
| `GET`, `POST /api/v1/vms/{id}/config` | Read hardware; submit `{"confirm","changes":[{op,…}]}`; returns 202 when a disk grows, then see `…/maintenance` |
| `GET`, `POST /api/v1/vms/{id}/snapshots`, `…/snapshots/revert`, `…/snapshots/delete` | Snapshot tree and latest job; create, revert and delete (latter three return 202) |
| `GET /api/v1/images`, `PUT`, `DELETE /api/v1/images/{name}` | Image library with disk capacity; `PUT` streams raw file content in request body. At most 3 uploads at the same time (429 `tooManyUploads`); refused at the start when the volume lacks the room for it and for what running uploads still bring (507 `noSpace`); ended, with the unfinished file removed, when nothing arrives for 60 seconds (400 `stalled`) |

### Pages

Adds "System images" under Virtualization. "New VM" on the top right of the VM list opens `/vms/new`; details adds "Hardware settings" (with "Edit settings" to `/vms/{id}/edit`), "Snapshots" and "Delete VM" at the bottom. The Edit page stages changes locally with a pending count at the bottom, listing all changes for confirmation when clicking "Apply changes."

### Limitations and Open Checks

- Verified on Windows (see validation checklist): `vmrest DELETE` removes VM files but leaves `.vmxf` and the panel's `.vmx` backup, so the panel cleans those two and deletes the folder only when empty; `showTree` uses tab indentation; vmrest reflects edited configs immediately. Linux remains unverified.
- Reverting to a running snapshot leaves the VM suspended.
- Editing a VM while it is open in the Workstation GUI may be overwritten by the GUI; headless Linux hosts do not have this issue.
- The panel user needs read/write permissions on both VM and images directories.

## v0.5: Settings, Terminal and Extended Management

Status: FR-030 through FR-039 implemented (FR-036 omits "remove from inventory", see below); Go and browser tests pass. Verified on a test VM on the Windows dev box on 2026-12-13, see [checklist](WORKSTATION-VALIDATION.md#v05-terminal-keys-and-extended-management); terminal, SSH, clone and virtual networks also verified on Debian (see checklist); on Linux vmrest cannot edit port forwarding.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 030 | Settings page: notification channels and email settings moved from Alerts (admin password change removed with FR-059) | auth, httpapi, Settings | API tests (rate limit, session revoke, atomic writes), browser tests |
| 031 | Update page: "Check now" shows progress and result, reports remaining seconds when throttled; shows countdown notice after install before restarting and requiring sign-in | update, httpapi, Update | Go tests, `update.mjs` |
| 032 | CLI reference: all `owohostctl` and `owohost` commands, examples, platforms and privileges; `help` and the page read one table | ctl, httpapi, CLIGuide | Command table coverage test, browser tests |
| 033 | Host terminal: Linux PTY, Windows ConPTY, ANSI colors in browser, resizable, up to 4 tabs | pty, terminal, httpapi, Terminal | Dual-platform PTY tests, browser tests |
| 034 | Connections: other local shells or custom commands; SSH to arbitrary hosts with host fingerprint check on first connect | sshconn, terminal | In-process SSH server tests |
| 035 | SSH keys: view, add and delete local `authorized_keys`; generate key pairs with encrypted private key stored for connections | sshkeys, httpapi | Parse/write tests, browser tests |
| 036 | Clone (full, linked), rename display name, register existing `.vmx`, pause and resume | manage, vmware, power | Double tests, test VM validation |
| 037 | More hardware & advanced options: USB, sound, display, nested virt, IOMMU, secure boot, boot options, disk bus/type, NIC model, custom VMnet, static MAC, shared folders | vmx, manage, VMEdit | Allowlist tests, browser tests |
| 038 | Expanded guest OS list (Windows 11, Server 2022/2025, etc.); uploaded ISOs auto-detect OS and pre-select | manage, images, NewVM | Synthetic ISO tests |
| 039 | Virtual networks (VMnet, NAT port forwarding, MAC-to-IP lookup) and maintenance (upgrade compatibility, install Tools, defragment and shrink disks) | vmware, manage, Networks | Simulator tests, test VM validation |

### Threat Model Changes

The terminal turns the panel from "can shut VMs down" into "can run arbitrary commands over the LAN." Therefore:

| Rule | Measure |
|---|---|
| Off by default | Terminal, Connections and Keys endpoints register only when started with `-terminal` (`owohostctl config set terminal on`); otherwise endpoints do not exist and nav hides them. |
| Elevation | Opening terminal, saving SSH connections, editing `authorized_keys`, generating or downloading private keys require re-entering your own password, valid for 5 minutes; failures count toward login rate limit. |
| Session cleanup | Sign-out, session expiry or losing super administrator rights closes all terminals of that session within seconds; max 4 terminals per session, 30-minute idle timeout. A lost browser connection ends its terminal at once, also while the program takes no input or a program left in the background keeps the terminal open (that program goes on, as before). Up to 1 MiB of input waits for the program; if that is full and nothing is taken for 30 seconds, the terminal ends (`inputFull`). Several terminals close side by side and wait at most 5 seconds, so one that does not respond holds none of the others up; an SSH terminal drops its connection first and then ends the remote shell. |
| Audit | Open, close, target, duration and outcome written to operation history; terminal contents, passwords and private keys are never recorded. |
| CSRF | WebSocket upgrade is a `GET` request bypassed by standard-library CSRF protection, so the server verifies `Origin` explicitly. |
| Privileges | Terminal runs as the panel user. On Linux `NoNewPrivileges` prevents `sudo` inside the terminal by design. |
| Processes | Under `KillMode=process`, exiting the panel does not kill child processes, so each terminal gets its own process group, sent `SIGHUP` then force-killed on close. |

Run `govulncheck` and `npm audit` before release alongside tests for every item above.

### Dependency Choices

| Purpose | Choice | Rationale |
|---|---|---|
| WebSocket | `github.com/coder/websocket` | Zero transitive deps; isolated to terminal adapter |
| SSH | `golang.org/x/crypto/ssh` | Official Go extended library; isolated to `sshconn` and `sshkeys` |
| PTY | Existing `golang.org/x/sys` | Only a few syscalls on both platforms, no extra dependency |
| Terminal UI | `@xterm/xterm`, `@xterm/addon-fit` | Full ANSI, cursor and full-screen TUI support; impractical to reimplement |

### Restart After Update

After installing an update, the panel waits 10 seconds before restarting, showing a notice and countdown with a "Restart now" button (`POST /api/v1/update/restart`). Sessions live in memory and require signing in again; the UI explains this once a new version is detected and transitions back to sign-in. When installed by the system service, restart timing comes from the service while the UI notice stays the same.

Clicking "Check now" within 15 s returns `throttled` with remaining seconds, which the page counts down.

### Endpoints

All require sign-in; writes are CSRF-protected. Terminal, Connections and Keys endpoints exist only when terminal is enabled; writes and opening a terminal require `POST /api/v1/elevate` first.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/settings` | Whether terminal is enabled |
| `POST /api/v1/elevate` | `{"password"}`; skips re-prompting for sensitive actions for 5 minutes |
| `GET /api/v1/cli` | CLI reference |
| `GET /api/v1/terminal/targets` | Detected local shells and saved connections |
| `POST /api/v1/terminal/sessions` | `{"target","cols","rows","password?","passphrase?","trust?"}`, returns `id`; unknown SSH host returns 409 `unknownHost` with fingerprint, resend with `trust` after confirming |
| `GET /api/v1/terminal/sessions/{id}/io` | WebSocket; binary frames are terminal data, text frames `{"type":"resize","cols","rows"}`; close reasons: `exited`, `idle`, `signedOut`, `closed`, `inputFull` |
| `POST`, `PUT`, `DELETE /api/v1/connections[/{id}]` | Saved connections |
| `GET`, `POST /api/v1/keys`, `DELETE /api/v1/keys/{id}` | Key pairs; creation can add to `authorized_keys` and offer one-time private key download |
| `POST /api/v1/keys/authorized`, `…/authorized/remove` | `{"version","line"}`, `{"version","fingerprint"}`; `version` mismatch indicates external edit and returns 409 |

### Host Keys (FR-073)

`GET /api/v1/keys` also returns `hostKeyDir` and `hostKeys` (`id`, `name`, `type`, `fingerprint`, `publicKey`, `encrypted`).

| Item | Design |
|---|---|
| Source | `~/.ssh` of the panel user (same directory as `authorized_keys`). Lists all parseable private keys regardless of filename; skips files over 64 KiB. |
| Reference | Connection `keyId` stores `host:<filename>` and reads on connect, reflecting edits or deletions immediately. Accepts bare filenames inside that directory only. |
| Read-only | Panel never copies, edits or deletes these files; the API exposes only public keys and fingerprints. |
| Passphrase | Encrypted keys prompt at connect time: request takes `passphrase`, returning `passphraseRequired` when missing or `badPassphrase` when wrong. Used only to unlock in memory; never saved, logged or sent to remote host. |
| Legacy PEM | Encrypted legacy PEM keys without a matching `.pub` leave type and fingerprint empty and remain usable. |

Decision: do not import copies to avoid duplicate private keys and drift. Users permitted to use the web terminal can already read these files and run `ssh`, so no new privilege is granted. Does not read `ssh-agent`, PuTTY `.ppk` or `~/.ssh/config`.

| `POST`, `GET /api/v1/vms/{id}/clone` | `{"name","linked","snapshot"}` returns 202; `GET` returns progress of latest clone |
| `POST /api/v1/vms/register` | `{"path"}` |
| `POST /api/v1/vms/{id}/config` | Adds ops `rename` (`name`), `option` (`slot` as option, `type` as value), `nicModel`, `nicVMnet`, `nicMAC`; `addDisk` accepts `type` bus. `GET` also returns `options`, `optionTable`, `buses`, `nicModels` |
| `POST`, `GET /api/v1/vms/{id}/maintenance` | `{"action":"upgrade"\|"installTools"\|"defragment"\|"shrink","confirm"}`; the last two return 202. `GET` returns the latest disk work, `{"task":{"action","running","error"}}` with `defragment`, `shrink` or `growDisk`, or `null` |
| `GET /api/v1/networks`, `PUT`, `DELETE /api/v1/networks/{vmnet}/forwards/{tcp\|udp}/{port}` | Virtual networks and port forwarding; `PUT` body `{"guestIp","guestPort","desc","replace"}`; 409 `exists` when that port is forwarded already and `replace` is not set |

### Listen Address and vmrest Account

Both live in Settings, require "System" management permission, and require elevation before editing.

Listen address: one to four loopback or private LAN addresses at once (RFC 1918, IPv6 ULA, FR-076); public addresses and wildcard listeners are refused everywhere, the command line included. Attempts binding the new address before saving; persists choice in `listen.json` in the data dir alongside the CLI `-listen` value at the time so changing the CLI flag invalidates it (`owohostctl config set listen|port` first takes over the address and port in force, changes the one named, then deletes the file; while a trial runs it refuses and says until when). After restarting on the new address, the panel enters a trial: sign in on the new address and click "Keep" within 90 seconds, otherwise it reverts to the previous address and restarts. A saved address that cannot be opened is tried again every 5 seconds; until one of the choice works, the panel answers on `-listen`. Self-signed certs regenerate, with the same key, when missing the new IP.

vmrest account: "Create new account" or "Use existing account." Creation runs `vmrest -C` inside a PTY and answers prompts; because `vmrest -C` always overwrites the caller's `vmrest.cfg` (`~/.vmrestCfg` on Linux) without asking, the UI confirms first when one exists. Credentials are saved in `vmrest.json` in the data dir (DPAPI-encrypted on Windows, 0600 on Linux) and invalidated if CLI flags or env vars change; `owohostctl vmrest-setup` and `config set vmrest-user|vmrest-password` delete the file, so the account given last applies. Taking effect requires restarting vmrest: on Linux, kills only the process in `owohost-vmrest.service` so systemd restarts it; on Windows, kills vmrest only when managed by `owohostctl`; otherwise asks the operator to restart manually.

Decision: passwords configured via web UI must live in the panel data dir rather than root-only `/etc/owohost/env`, and are readable from the web terminal when enabled — the panel user already has direct control over these VMs. The panel stores no login passwords of its own and authenticates against host OS accounts (FR-059).

Endpoints: `GET`, `POST /api/v1/settings/listen`, `POST …/listen/confirm`, `…/listen/revert`; `GET`, `POST /api/v1/settings/vmrest` (`{"action":"create"|"use","username","password","overwrite"}`, password never returned).

### VM Name and Protection

Renaming updates only `displayName` in `.vmx` (matching Workstation's Rename), leaving folder and filenames intact. Inventory names therefore prefer `displayName` and fall back to the `.vmx` filename (amending FR-002). Protected VMs are matched by either display name or filename so renaming a production VM keeps it protected. Protected VMs cannot be renamed, and no VM can be renamed to a protected name. Confirmations prompt for the display name.

### Clone and Register

vmrest refuses to register machines while `~/.vmware/inventory.vmls` is missing, as on a Linux host where Workstation's window was never opened. The panel then writes an empty one and tries again; it never changes an existing file.

| Action | Rules |
|---|---|
| Clone | Powered-off VMs only; `vmrun clone` into a new folder under the VM dir (linked clone requires a snapshot); runs in background while UI polls progress; no time limit; one creation or clone per name at a time; deletes new folder on failure; clears static MAC to auto-generated (since `vmrun` copies it verbatim, which would collide if both boot); registers on success. |
| Register | Accepts existing `.vmx` files inside the VM dir only; returns `exists` if already in inventory. |

Linked clones keep using the source's disks, so deleting the source or a snapshot first looks for them. Two things count: the clones the source's `.vmsd` lists per snapshot (`snapshotN.cloneM`), and the disks of the other registered VMs, followed through `parentFileNameHint` from disk to disk. A clone that no longer exists does not block; a listed one whose files cannot be read does. A clone from a later snapshot also needs every earlier one it builds on. A clone that is neither registered here nor listed in the `.vmsd` cannot be found. The key names come from Workstation 17's own libraries; not yet tried on a real linked clone.

"Remove from inventory (keep files)" was dropped: vmrest only exposes delete-with-files. Rewriting Workstation's `inventory.vmls` was tested on hardware and vmrest still listed the removed linked clone on restart (tracked in the source VM's `.vmsd`), so removal is left to the Workstation UI.

### Advanced Options

Edit page "Advanced options" comes from the declarative table in `internal/vmx/options.go`: each entry lists allowed values and the `.vmx` keys written per value, and the API rejects anything outside the table. Currently covers: firmware, secure boot (UEFI only), USB controller, sound card, nested virtualization, performance counters, virtual IOMMU, 3D acceleration, graphics memory, boot delay and enter firmware on next boot. NICs can change model (`e1000e`, `vmxnet3`, `e1000`), attach to a specific VMnet and set a static MAC (VMware OUI `00:50:56:00–3F` only); new disks accept SCSI, SATA or NVMe. All changes follow "powered off only, apply atomically, keep `.owohost.bak`."

### Virtual Networks and Maintenance

"Virtualization / Virtual networks" reads vmrest `/api/vmnet`; NAT networks also list, add and delete port forwards (host port 1–65535, guest IPv4, description ≤ 60 chars), recording every change in operation history. A port that is forwarded already is replaced only after asking. Creating or deleting VMnets remains in Workstation's Virtual Network Editor.

Details "Maintenance": upgrade hardware compatibility (off, irreversible, backs up `.vmx`), install VMware Tools (running; answers once the installer disc is in the drive, as `vmrun installTools` itself waits until someone has run the installer in the guest. VMware puts the previous disc back afterwards), defragment disk (off), shrink disk (off and no snapshots). Irreversible actions confirm first; protected VMs require typing the name.

Defragmenting, shrinking, growing a disk and cloning can take hours on a large disk. They run in the background without a time limit, hold the VM meanwhile, and their outcome goes to the operation history. When the panel stops, on Linux the tool goes on to its end (`KillMode=process`, and its output goes to a file instead of the panel). On Windows it goes on when only the panel restarts, but ends with the supervisor, as snapshots do. A new panel does not know of the work: the page shows none, the VM is not held (VMware's own lock on the disk still applies), and what was to follow is missing. That is the other edits after growing a disk, and registering a finished clone; register it by hand.

### Guest OS and ISO Recognition

The wizard guest table lives in `internal/manage/guests.go`, verified against Workstation 17.6 binaries. Selecting a guest OS defaults its typical firmware. The image library inspects ISO 9660 volume labels (Primary Volume Descriptor at sector 16) plus filename heuristics to guess the OS; Microsoft Windows ISO labels (`CCCOMA_X64FRE…`) do not distinguish editions and detect only as Windows. For Windows 11 see [FR-080](#unattended-windows-11-fr-080).

## Drive Monitoring and Target-Drive Creation

Status: implemented; Go and browser tests pass (Windows dev box); Linux real-host validation pending.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 040 | Overview lists each mounted local drive: device, filesystem, capacity, read/write rate; 90% full alerts as before | host, monitor, Overview | Rate calculation unit tests, browser screenshots |
| 041 | Choose target drive on New VM and Clone; Settings can override per-drive VM folder | places, manage, httpapi, NewVM, Settings | `places` and `manage` unit tests, browser tests |

Drives are sampled every 5 seconds. Multiple mounts of the same device appear once; Linux loop devices (snap, etc.) and `squashfs` are excluded. Read/write speed is the delta of OS counters between two samples. Network shares are excluded, except the one `-vm-dir` is on: it is offered as a drive of its own and is the default while it can be written.

Each drive has one VM folder resolved in order: Settings override, `-vm-dir` (if on that drive), most common parent directory of registered VMs on that drive, `<drive>/OwOHost` (created on first VM creation). Drives where the panel user cannot create folders are marked unwritable. The browser sends only drive letter or mount point, never paths; only Settings overrides (super administrators only, requiring elevation and constrained to that drive) add custom paths; other accounts see the folders, persisted in `places.json` in the data dir. Creation defaults to the drive of `-vm-dir`, else the first writable drive; cloning defaults to the source VM's drive. Registering an existing `.vmx` works from any drive's folder; on Linux the file must belong to the user the panel runs as, and its folder to that user or root, else 409 `notOwned`. Thus New VM works even without `-vm-dir` (amending v0.4).

Endpoints: `GET /api/v1/places`; `PUT /api/v1/places` (`{"volume","dir"}`, empty `dir` restores default); `POST /api/v1/vms` and `…/clone` accept optional `location`.

## v0.7: Host Access (WireGuard, Accounts and SSH)

Status: implemented; Go and browser tests pass (CLI commands mocked, pages use mock APIs); Debian real-host validation open, see [PLAN.md](PLAN.md#v07-development-plan). Linux only (systemd, OpenSSH, apt).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 042 | WireGuard: install `wireguard-tools`; create/delete interfaces; add, disable, enable, delete and rotate peers, download client config and QR anytime; start/stop/restart/autostart interface; edit endpoint and port; show handshakes, online status and traffic | hostadmin, agent, httpapi, WireGuard | Render/parse unit tests, fake-command tests, browser tests |
| 043 | Host accounts: create/delete users; set passwords and manage authorized keys for regular users (including panel user); create/delete groups and manage membership; per-user SSH login policy | hostadmin, agent, httpapi, Accounts | Fake-command tests, `sshd -t` failure rollback tests, browser tests |
| 044 | SSH certificates: create user CA; issue user certs with passphrase-protected private key export; list and revoke | agent, httpapi, SSHCerts | CA verification, passphrase-required private key, revocation file tests |
| 045 | Adopt manual interfaces (including legacy `wireguard-manager.sh` layout) and LAN gateway mode: NAT, IP forwarding, SSH/RDP guard; diagnose, logs, repair; auto-backup before edits | hostadmin, agent, WireGuard | Parse and equivalence unit tests, fake-command tests, browser tests, production adoption |

### Privileges: Root Helper Service

The panel runs as the VM user with `NoNewPrivileges` and cannot edit `/etc`. Instead a separate root service `owohost-admin` (`owohost admin-agent`) handles privileged actions — **disabled by default**, enabled via `sudo owohostctl admin on`.

| Rule | Design |
|---|---|
| Channel | Listens only on Unix socket `/run/owohost-admin/agent.sock`, owned by panel user, mode `0600`; verifies every connection via `SO_PEERCRED` as panel user or root, dropping anything else. |
| Allowlist | Exposes only the operations below, invoking OS tools with fixed arguments and no shell, never arbitrary commands or paths; inputs are validated inside the helper (the true trust boundary). |
| Account scope | Manages regular users and groups with UID/GID 1000–59999 only; root, system accounts and system groups like `sudo` cannot be edited, and nothing with a name that is as good as root can be created or managed, whatever its number: `sudo`, `wheel`, `admin`, `docker`, `lxd`, `incus`, `incus-admin`, `libvirt`, `libvirtd`, `microk8s`, `disk`, `shadow`, `kmem`, `staff` (`rootGroups` in the helper). None of these but `sudo` and `wheel` makes a super administrator (FR-059). The panel's own user can only change password and public keys, never be deleted or have SSH disabled. |
| Accounts as good as root | Members of one of the groups above (primary or supplementary group). Setting the password, keys or SSH mode, issuing a certificate and deleting need that account's current password in `current`; the helper checks it itself with `unix_chkpwd`, as whoever can sign in as this account is root. Refusals: `sudoPassword` (missing), `sudoWrongPassword`, `sudoNoPassword` (the account has none, so change it on the host), `sudoLocked` (429: 5 wrong ones for an account lock it for 1 minute). Reading public keys stays open. A new password leaves SSH certificates and public keys as they are. A certificate issued before its account joined one of these groups is marked “Check” on the SSH certificates page, with the advice to revoke it; so are those of earlier versions, which did not record this. |
| Panel side | Routes require sign-in and matching permissions (FR-060), and writes require elevation (5-minute window); every write logs to operation history without passwords or private keys. |
| Serialization | Helper executes at most one write operation at a time. Package jobs (component and Cockpit install, package cleanup) are apart: one at a time among themselves, and other changes do not wait for them (FR-075). |
| Limits | A program that runs out of time is ended with all its children; output is capped at 64 MiB. When stopped, the helper takes no new requests and lets running changes finish, up to 80 seconds (`KillMode=mixed`, `TimeoutStopSec=90`). |

Threat change: if the panel is compromised, an attacker can create an SSH-capable user via these operations, but cannot gain root (cannot touch system groups or root, nor the groups that are as good as root and the accounts in them without their password). Compared to the web terminal (already panel-user access), this adds "create user" and "edit sshd" — hence it is disabled by default just like the terminal.

### WireGuard

Uses only `wg`, `wg-quick` and systemd `wg-quick@<iface>`. Panel-created interfaces store state (including server private key and PSKs) in `/var/lib/owohost-admin/wireguard/<iface>.json` (`0600`) and regenerate `/etc/wireguard/<iface>.conf` on each change, keeping disabled peers in state while omitting them from the active config. Manually created interfaces list status and support start/stop without peer editing.

| Action | Rules |
|---|---|
| Install | Through the component install (FR-075): installs `wireguard-tools iptables qrencode` via `apt-get` (`--no-install-recommends`); prompts manual install if apt is absent. |
| Create interface | Name 1–15 chars `[A-Za-z0-9_.-]` (wg-quick also takes `+` and `=`, but systemd escapes them, so `wg-quick@` never starts; interfaces that have one stay manageable); server address is IPv4 host with prefix (e.g. `10.8.0.1/24`, prefix 16–30), plus an optional IPv6 one (FR-076); port 1–65535, unique across interfaces; endpoint written into client configs, picked from detected addresses or typed (FR-076); default client routes cover interface subnet or `0.0.0.0/0` for full tunnel; optional DNS. A network this host is already connected to on another interface is refused with `networkTaken` and its name (interfaces that already overlap can still be started, stopped, edited and deleted). Runs `systemctl enable --now wg-quick@<iface>`. |
| Add peer | Name ≤ 40 chars, unique; assigns next free subnet IP or uses specified IP; accepts client-supplied public key or generates key pair server-side (private key saved in helper state `0600` root so config and QR can be re-downloaded anytime with elevation and audit); each new peer gets a unique preshared key. |
| Disable, enable, delete peer | Updates state and regenerates config; if running, applies `wg syncconf` with `wg-quick strip` so connected peers stay online. The stripped file is written next to the configuration in `/etc/wireguard` and removed afterwards: Ubuntu's AppArmor profile for `wg` (26.04 and later) does not let it read anywhere else. If wg refuses the change, the record and the file go back to how they were (`syncFailed`). |
| Delete interface | `disable --now`, then removes config and state. |
| Runtime status | `wg show <iface> dump`; returns only public keys, IPs, latest handshake and byte counters; private keys and PSKs never leave the helper. |
| Rotate | Issues a new key pair keeping the same IP; old config stops working immediately. |
| Edit settings | Endpoint, DNS and client routes affect future config downloads only; port changes restart the interface and update guard rules (router port forwards must be updated manually). A changed IPv6 network restarts it too, because `wg syncconf` does not set addresses; if it does not start again, the old settings come back (`restartFailed`). |
| File text | Values are checked when they come in: keys must be exactly the base64 wg writes, DNS and endpoint addresses carry no `%zone`. As a last check, a file in which any value contains a line break is not built (`lineBreak`), since a line of its own could be a `PostUp` that runs as root. |

Not included: IPv6-only interfaces, in-panel backup restore (backups sit in `/var/lib/owohost-admin/backups` for manual host recovery).

### LAN Gateway Mode and Adoption (FR-045)

Replaces the legacy manual `wireguard-manager.sh` script. Optional "LAN gateway" when creating an interface, auto-detected on adoption:

| Feature | Mechanism |
|---|---|
| NAT forwarding | `PostUp`/`PostDown` configure iptables `FORWARD` allow and `MASQUERADE` for the tunnel subnet out the LAN NIC; NIC detected via `ip route get <lanGateway>`. |
| IP forwarding | Writes `/etc/sysctl.d/99-wireguard.conf` and runs `sysctl -w net.ipv4.ip_forward=1`; with an IPv6 network also IPv6 forwarding, after `accept_ra=2` on the LAN device (FR-076). |
| SSH/RDP guard | systemd unit `wg-home-firewall.service` runs `/usr/local/sbin/wg-home-firewall.sh`: chain `WG-HOME-GUARD` allows SSH/RDP only from LAN and tunnel subnets plus WireGuard UDP port. Keeps legacy unit/script names so adoption causes zero interruption; rewritten by panel afterwards. |
| Diagnose | Checks IP forwarding, UDP port allow rule, guard chain, listening port and endpoint DNS resolution; attaches last 80 lines of `journalctl -u wg-quick@<iface>`. |
| Repair | Re-enables IP forwarding, rewrites guard rules, enables and restarts interface. |
| Backup | Copies existing config to `/var/lib/owohost-admin/backups/` before every write, keeping last 20 per interface; adoption also creates a full tar backup. |

Adopting a manually configured interface:

1. Preview (read-only): parses `/etc/wireguard/<iface>.conf`. Interface lines outside `Address`, `ListenPort` and `PrivateKey` (`PostUp`, `PostDown`, `MTU`, `DNS`, etc.) are preserved verbatim, without the comment behind a `#`, which wg-quick does not read either. Peer names read from `# client:name` comments. Refuses adoption with explanation if `SaveConfig = true`, there is more than one IPv4 or IPv6 address, a peer's `AllowedIPs` is not one IPv4 host plus at most one IPv6 host, or a peer's key is not a valid one.
2. Legacy script files: reads `/etc/wireguard/home-manager.env` (LAN CIDR, gateway, SSH/RDP ports, endpoint) and `/root/wireguard-clients/`: `<name>.conf` imports client private key, DNS and routes for re-download; `<name>.disabled.peer` imports as disabled peer.
3. Pre-fills endpoint, DNS and client routes in UI; adopts on confirmation.
4. Before writing, checks effective equivalence (interface settings and every peer's public key, PSK and IP), aborting if unequal. When equivalent, replaces files and runs `wg syncconf` without dropping active clients.
5. Legacy script is no longer needed afterwards; the panel tracks what it wrote and refuses further edits if modified externally until re-adopted. Taking the file over again uses the same preview and confirmation: the file's settings and users apply, users who are still in it keep their name, private key and state from the panel's record, disabled users stay unless someone else now has their address (the preview names those), and the panel's folder of records and `/etc/wireguard` are archived first. `/root/wireguard-clients/` and `home-manager.env` stay untouched as backups.

### Accounts and SSH Sign-In

| Action | Channel and rules |
|---|---|
| Create user | `useradd --create-home --user-group --shell /bin/bash [--groups …]`; username `^[a-z_][a-z0-9_-]{0,31}$`; optional password 10–128 chars via `chpasswd` stdin; can set SSH mode together. A folder of that name in `/home` is refused at first (409 `homeExists`) and used only with `keepHome`: public keys an earlier user left in it would sign in as the new one. |
| Delete user | Requires typing name; `userdel` with optional home removal; revokes all user certs and clears SSH rules (preventing future name reuse from inheriting access). |
| Set password | 10–128 chars via `chpasswd` stdin; SSH connections stay open, sessions in the panel end within 15 seconds (FR-085). |
| Authorized keys | Atomically replaces `<home>/.ssh/authorized_keys`. Every non-empty, non-`#` line must be a valid public key (options allowed), max 100 keys; invalid lines report line number with zero changes. Read/write run via `runuser -u <user> --` as that user (`dd`, at most 64 KiB and without waiting on a pipe, otherwise `keysTooLarge`; `test -d` home returning `noHome` if missing; `mkdir -p -m 700`, `rm -f` and `dd conv=excl` for the adjacent temp file, `chmod 600`, `mv -f`), preventing symlinks in a user's home from touching other users' files. |
| Groups | `groupadd`, `groupdel`, `gpasswd -a/-d`; `groupdel` refusal when primary group of a user is surfaced directly. |

Per-user SSH sign-in mode: inherit system default, deny SSH, key only, password only, key or password, key plus password (both required). Certificate sign-in counts as "key."

Implementation: helper writes `/etc/ssh/sshd_config.d/10-owohost.conf`: denied users in one `DenyUsers` line, others in `Match User` blocks (`PasswordAuthentication`, `KbdInteractiveAuthentication`, `PubkeyAuthentication`, `AuthenticationMethods`), ending with `Match all` so trailing main config lines are not captured. Refuses with explanation if main config lacks `Include /etc/ssh/sshd_config.d/*.conf`. On every edit:

1. Write new file and run `sshd -t`; restore previous file on failure and return sshd's message.
2. Run `sshd -T -C user=…` for every configured user to confirm effective policy; revert and explain if an earlier `Match` in main config overrides it.
3. `systemctl reload ssh` (falling back to `sshd`). Reload leaves active sessions open.

"Password only" is meaningful only when a password is set; the UI warns on passwordless accounts. The panel does not block disabling your own current account; confirmation states the consequence explicitly.

### SSH Certificates

| Item | Rule |
|---|---|
| CA | Ed25519; private key in `/var/lib/owohost-admin/user_ca` (`0600` root), never leaves helper; public key at `/etc/ssh/owohost_user_ca.pub`, with `TrustedUserCAKeys` and `RevokedKeys /etc/ssh/owohost_revoked_keys` added to sshd config (revocation file created upfront, as sshd rejects all pubkey auth if missing). |
| Issue | Regular users only; username is sole principal; validity 1–365 days, valid-from backdated 5 min for clock skew; standard pty and forwarding flags; KeyId `owohost:<user>:<serial>`. |
| Export | Generates a fresh Ed25519 key pair per issuance; private key **must** be encrypted with a 10–128 char passphrase (OpenSSH format) before returning; private key, public key and cert return once and helper never retains the private key (unlike WireGuard, SSH private keys grant direct shell login). |
| Revoke | Writes certificate public key into `RevokedKeys`, which sshd checks on every auth without reload; deleting a user revokes all their certs. |
| Registry | Serial, user, fingerprint, validity and revocation status stored in `/var/lib/owohost-admin/certs.json`. |

### Endpoints

All require sign-in; writes require CSRF protection and elevation. Panel proxies `/api/v1/admin/…` to helper `/v1/…`; returns 503 `agentOff` when helper is disabled. Errors use `{"error":"code"}` plus `detail` (last lines of tool output, never passwords) on tool failure.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin` | Platform support and helper running state |
| Helper `GET /v1/smbios` | Read-only SMBIOS fallback when panel cannot read firmware table; returns parsed board, BIOS, CPU and DIMMs without proxying via `/api/v1/admin` |
| `GET /api/v1/admin/wireguard` | Installed status, version, interfaces, peers and runtime state |
| `POST /api/v1/admin/components/wireguard/install` | Install (the FR-075 component install, action `componentInstall`) |
| `POST …/wireguard/interfaces`, `DELETE …/interfaces/{iface}` | `{"name","address","listenPort","endpoint","dns","routes","gateway"}`; optional `gateway` `{"lanCidr","lanGateway","guardPorts"}` |
| `POST …/interfaces/{iface}/service` | `{"action":"start"\|"stop"\|"restart"\|"enable"\|"disable"}` |
| `POST …/interfaces/{iface}/peers` | `{"name","address?","publicKey?"}`, returns peer and one-time `config` |
| `PUT`, `DELETE …/interfaces/{iface}/peers/{id}` | `{"disabled"}`; delete |
| `POST …/peers/{id}/config`, `…/peers/{id}/rotate` | Download config (with SVG QR); rotate keys. Both count as modifications requiring elevation and audit |
| `PUT …/interfaces/{iface}` | `{"endpoint","listenPort","dns","routes"}` |
| `GET`, `POST …/interfaces/{iface}/adopt` | Adoption preview; adopt `{"endpoint","dns","routes"}` |
| `GET`, `POST …/interfaces/{iface}/diagnose`, `POST …/repair` | Diagnostics and logs; repair |
| `GET /api/v1/admin/accounts` | Users (UID, home, groups, hasPassword, keyCount, SSH mode, `sudo`, `privileged`: in a group as good as root), groups, sshd state |
| `POST …/accounts/users`, `DELETE …/users/{name}` | `{"name","password?","groups","ssh","keepHome?"}`; `{"removeHome","current?"}` |
| `PUT …/users/{name}/ssh` | `{"mode":"system"\|"deny"\|"key"\|"password"\|"any"\|"both","current?"}` |
| `PUT …/users/{name}/password` | `{"password","current?"}` |
| `GET`, `PUT …/users/{name}/keys` | Raw keys file, its `revision` and per-key type, fingerprint and comment; `{"keys":"full file","current?","revision?"}`, 409 `changed` when someone else changed the file meanwhile |
| `POST …/accounts/groups`, `DELETE …/groups/{name}`, `POST …/groups/{name}/members` | `{"name"}`; `{"user","member":true\|false}` |
| `GET`, `POST /api/v1/admin/certs` | CA and cert list (`promoted`: still valid, the account is as good as root, and was not when it was issued, or that was not recorded); issue `{"user","days","passphrase","current?"}` returning one-time `privateKey`, `publicKey`, `certificate` |
| `POST …/certs/ca`, `POST …/certs/{serial}/revoke` | Create CA; revoke. The file sshd reads is written first and the record after it, so when that fails the page still shows the certificate as valid and it can be revoked again. The helper writes the file once more when it starts, for what an earlier version left out, unless there are no certificate records |

### Pages

Sidebar pages (grouped under "Network" and "Accounts and security" since FR-082): Host accounts (`/accounts`), SSH certificates (`/ssh-certs`), WireGuard (`/wireguard`). Shown only on Linux to users with "Host access" permission; displays `sudo owohostctl admin on` when helper is off. SSH certificate private keys and WireGuard configs open in result cards with download and copy buttons; cert card notes the private key cannot be retrieved after closing. Deleting users, deleting interfaces and denying SSH require confirmation; deleting users and interfaces requires typing the name. Host accounts table puts one fact per column on wide screens with password/key edit buttons beside their status; below 70 rem each user renders as a card. Password and public key edits happen in modals. Accounts that are as good as root show a field for their current password in each of these dialogs and on the certificate form; others do not.

## v0.8: Firewall

Status: implemented; Go and browser tests pass (commands mocked); real-host validation pending on both Linux and Windows.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 046 | Inbound firewall: allow/deny rules (protocol, port/range, source CIDR, comment, enabled); optional default deny; every change runs a 90-second trial and persists only when confirmed, else reverts automatically; Linux uses dedicated nftables table, Windows uses Windows Firewall | firewall, agent, httpapi, Firewall | Render/validation unit tests, trial/revert tests, browser tests |

### Implementation

| OS | Mechanism |
|---|---|
| Linux | Manages only its own table `inet owohost` (inbound chain, priority `filter - 10`), replaced atomically via `nft -f` without touching iptables, Docker or WireGuard rules. Confirmed rules save to `/var/lib/owohost-admin/firewall.nft` and load at boot via `owohost-firewall.service`, after the distribution's `nftables.service`, whose usual configuration empties the whole ruleset. When the table is gone although rules were confirmed, `status.missing` is set and the page names the command that loads them again. Warns if `ufw` or `firewalld` is active because their deny rules cannot be overridden by panel allows. |
| Windows | Inbound rules in Windows Firewall group `OwO! Host`, replacing the whole group in order on each apply (PowerShell `New-NetFirewallRule`); "default deny" maps to `DefaultInboundAction` on all three profiles. Persisted by Windows itself. Scripts reach PowerShell as one ASCII line (the UTF-8 script in Base64), so the console's code page cannot change a comment, and stop at the first error. Profiles whose firewall is off are listed in `status.off` and named on the page. |

Semantics match on both platforms: **deny takes precedence over allow** (native on Windows; nftables writes deny rules before allow rules); unmatched traffic uses the default policy. Covers inbound host traffic only; bridged and NAT VM traffic does not traverse this chain.

### Anti-Lockout Safeguards

| Safeguard | Design |
|---|---|
| Trial window | Changes take effect at once and must be confirmed by clicking "Keep" within 90 seconds (proving the panel is still reachable). Timeout, helper restart or clicking "Revert" restores the last confirmed rules. New edits are blocked during an active trial. The firewall has a lock of its own, so a package install or another long change cannot delay going back; if going back fails, the trial stays on record and is tried again every 15 seconds. Rules read back from disk are checked like a request; a damaged trial falls back to the confirmed rules. |
| Reserved inlets | Under default deny, always allows: established connections, loopback, ICMP (required for IPv6 neighbor discovery) and the panel port; Linux also allows sshd ports (`port` and the ports in `listenaddress`), panel-managed WireGuard ports and DHCP/DHCPv6 client; Windows also allows RDP 3389. Listed on page and cannot be deleted. |
| Deny warnings | Because deny rules override reserved inlets, denying the panel port or SSH port from any source asks for explicit confirmation first. |

### Windows Admin Service

The panel installs per-user on Windows without admin rights, while firewall edits require them. `owohostctl admin on` (run as Administrator) copies the binary to `%ProgramFiles%\OwOHost\owohost-admin.exe` (unwritable by standard users to prevent privilege escalation) and registers auto-start service `OwOHostAdmin` running `owohost-admin.exe admin-agent`. On Windows it handles firewall only.

Transport remains a Unix socket (supported since Windows 10 1803) under `%ProgramData%\OwOHost\admin\`, ACLed strictly to SYSTEM, Administrators and the installing panel user (used in place of peer credentials on Windows). Every user may create folders in `%ProgramData%`, so the helper and `owohostctl` make `OwOHost`, `admin` and `admin-state` with their access list from the start; an existing one is taken only if it is a real folder owned by SYSTEM or Administrators, otherwise they stop and say which folder to check and delete. Panel upgrades do not update this binary; rerun `owohostctl admin on`.

### Endpoints

All require sign-in and "Host access" permission; edit, confirm and revert require elevation and audit.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin/firewall` | Backend, availability, other active firewalls, confirmed rules with their `revision`, trial rules with remaining seconds, reserved rules |
| `PUT /api/v1/admin/firewall` | `{"defaultInbound":"accept"\|"drop","rules":[{"id","action":"allow"\|"deny","protocol":"tcp"\|"udp"\|"any","ports","source","comment","enabled"}]}`, returns trial seconds; with `revision`, 409 `changed` when someone else changed the rules meanwhile |
| `POST …/firewall/confirm`, `…/firewall/revert` | Keep; revert |
`GET /api/v1/admin` also returns `features`: WireGuard, Accounts, Certificates and Firewall on Linux; Firewall only on Windows. The sidebar shows the pages accordingly, adding "Firewall" (`/firewall`).

## v0.9: Port Forwarding and Dynamic DNS

Status: implemented; Go and browser tests pass; real packet forwarding verified across three Linux network namespaces. Windows, Debian production host and a real Cloudflare domain remain unverified.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 047 | Port forwarding: forward a host TCP or UDP port to another LAN device's port. Probes both ends before adding; list shows listener state, forward state and active connections, expanding to cumulative traffic, live rate and per-connection list | forward, httpapi, Forwards | Real-socket unit tests, API tests, browser tests, network namespace tests |
| 048 | Dynamic DNS: automatically updates Cloudflare A or AAAA records when the host's public IP changes | ddns, cloudflare, httpapi, DDNS | Mock Cloudflare unit tests, API tests, browser tests |

Both pages sit in the "Network" group, work on both Windows and Linux, and do not require `owohost-admin`. Modifications require elevation and are recorded in operation history.

### Port Forwarding

The panel listens and relays traffic itself instead of writing iptables, nftables or netsh rules. Rationale: requires no root, behaves identically across OSes, and directly observes per-connection source and bytes. Trade-offs:

- Connections traversing the panel drop when the panel restarts or upgrades, so clients must reconnect.
- The destination device sees the host's IP as the source rather than the original visitor.
- On Linux the panel runs unprivileged and cannot bind ports below 1024 by default.

This differs from NAT port forwarding in "Virtual networks": that delegates to VMware for NAT-mode guests, whereas this relays to any LAN device (including bridged VMs).

| Item | Rules |
|---|---|
| Listen address | Host loopback, private NIC address or all IPv4 addresses; defaults to LAN address. Choosing "all addresses" warns if the host has a public IP. |
| Target address | Private addresses only (RFC 1918, IPv6 ULA). Rejects the host's own addresses (preventing source-based guard bypass or loopback loops), network addresses and broadcast addresses. Checked again before every connection: when the host has got the target's address since, or the file of rules was edited, nothing is forwarded, the status says why, and it goes on by itself once the address is somebody else's. |
| Listen probe | Binds and releases once; also queries the OS listener table to name the occupying process when visible. Overlaps with existing forwards fail too. Blocked if probe fails. |
| Target probe | Single TCP connect up to 3 s: reachable, refused (nothing listening) or timed out. The latter two require confirming "Add anyway" (target may just be powered off). UDP has no handshake and only detects explicit refusal, marking others "unconfirmed." |
| Listen status | Listening, failed (with reason, retries every 10 s), disabled. |
| Forward status | Reflects the latest connection attempt to target. Avoids background probing while healthy so target logs stay clean; retries every minute when TCP fails, plus manual "Re-test." |
| Traffic | Uplink is visitor-to-target, downlink is target-to-visitor. Totals persist to `forward-stats.json` every minute and on shutdown, continuing across restarts (at most one minute lost on crash). |
| Limits | 50 forwards max; 512 concurrent connections per forward, 256 of them from one client address (excess closed and counted). Once one side of a TCP connection has ended, the other goes on while data moves and ends after 2 minutes without any; a connection open both ways may stay silent. UDP tracks sessions by source address and port: they end after 2 minutes without data, and a single packet that has its answer after 15 seconds, since many programs use a new port for every question. A new UDP client always gets a place: when the forward is full, or its address has 256 sessions, the one that was silent longest ends (in the second case one of its own). |

Rules are stored in `forwards.json` in the data dir. Host firewall and router still need separate openings, noted on the page.

### Dynamic DNS

Adapted from our desktop app OwO! WinDeployer's Cloudflare DDNS with four improvements:

| Aspect | WinDeployer | OwO! Host | Rationale |
|---|---|---|---|
| Update check | Compares against locally saved last IP | Fetches live record value from Cloudflare each time | Detects out-of-band edits |
| Existing record adoption | Picks from record list | Enter name; shows existing value and asks confirmation if present | Avoids accidentally overwriting a live site |
| Duplicate matching records | Updates selected one | Rejects | Ambiguous which record to update |
| Credential | API token or Global API Key | API token only | Global key grants full account control |

Public IP is queried sequentially from `www.cloudflare.com/cdn-cgi/trace` and `api64.ipify.org` over pinned IPv4 or IPv6, accepting public unicast addresses only. Makes no changes if both fail. AAAA uses the host's outbound IPv6 address, which may be an OS temporary address.

| Item | Rules |
|---|---|
| Interval | 1, 5, 10, 30 or 60 minutes (default 5 min); manual "Check now." |
| Update | Creates missing records; updates IP only on existing ones without altering proxy toggle, TTL or comments. New DNS-only records use 60 s TTL; proxied records use Auto. |
| Disable / remove | Stops updating while leaving Cloudflare records intact. Existing zone records and managed bindings render in column-aligned tables (domain, type, address, proxy status with Cloudflare orange/gray cloud icons, plus an origin-IP-exposed warning when a DNS-only record shares an IP with a proxied record) and support multi-select for batch adopt, enable, disable and remove. |
| Failures | Surfaces reason and raw Cloudflare message, retries after 5 min (or shorter interval); logs to operation history only on state transitions to avoid spam. |
| Token | Requires Zone:Read and DNS:Edit (recommended scoped to target zones). Verified against zone list before saving. Stored in `ddns.json` (`0600`, DPAPI on Windows, file permissions on Linux); never returned by APIs or logged. |

Providers plug in via `ddns.Provider`, so adding others only requires a new adapter.

### Endpoints

All require sign-in; `*` routes also require elevation. Errors use `{"error":"code"}`, with raw Cloudflare messages in `detail`.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/forwards` | Available listen addresses, all forwards with status, traffic and last 100 connections |
| `POST /api/v1/forwards/check` * | Probe without saving; returns `{"listen","process","target"}` |
| `POST /api/v1/forwards` * | `{"name","protocol","listenIp","listenPort","targetIp","targetPort","force"}`; returns 409 if target unreachable without `force` |
| `PUT`, `DELETE /api/v1/forwards/{id}` * | `{"enabled"}`; delete |
| `POST /api/v1/forwards/{id}/probe` | Re-probe target |
| `GET /api/v1/ddns` | Token configured flag, interval, public IPs, check time, all records |
| `PUT`, `DELETE /api/v1/ddns/token` * | `{"token"}`; remove token |
| `PUT /api/v1/ddns/interval` * | `{"minutes"}` |
| `GET /api/v1/ddns/zones` | Zones accessible by the token |
| `GET /api/v1/ddns/zones/{id}/records` | Existing A and AAAA records in the selected zone |
| `POST /api/v1/ddns/records` * | `{"zoneId","name","type","proxied","overwrite"}`; returns 409 with current value if record exists without `overwrite` |
| `PUT`, `DELETE /api/v1/ddns/records/{id}` * | `{"enabled"}`; remove |
| `POST /api/v1/ddns/check` | Check now |

## v0.10: Diagnostics, VM Resources and Categories

Status: implemented; Go and browser tests pass. Verified memory, CPU and disk footprint against a throwaway VM on local Ubuntu (Workstation 26) on 2026-12-15, plus real system logs and service list. Drive health, per-VM disk I/O and network packet counts require root or active virtual networks and remain unverified on hardware; Windows side unverified.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 050 | VM resources: live values and 5-minute trends for CPU, memory, disk I/O and network, plus storage breakdown by purpose; Overview ranks running VMs by CPU, memory, disk I/O, network or disk space descending (unsampled last) | vmstats, agent, VMUsage | Unit tests, browser tests, local real VM |
| 051 | Drive health (SMART) and temperature, wired to alerts | diskhealth, agent, alert, Health | Sample tests across 3 drive types, alert rule tests, browser tests |
| 052 | Top processes by resource usage, read-only | host, Processes | Unit tests, browser tests |
| 053 | Serious system errors in last 7 days, unclean shutdown count in last 30 days | sysevents, agent, Health | Unit tests, local real logs |
| 054 | System service status; allowlisted services can be started, stopped, restarted and tailed | services, agent, owohostctl, Processes | Fake-command tests, browser tests |
| 055 | Operation outcomes shown as auto-dismissing toasts at top right | web/toast | Position checks across 6 viewport sizes |
| 056 | VM categories: create, rename, delete, move via drag-and-drop or menu; "More actions" row menu | groups, httpapi, VMMenu | Unit tests, browser tests (mouse and keyboard) |
| 057 | Drive details: firmware, interface, power-on count, bytes read/written, full ATA SMART attribute table, last 10 self-tests | diskhealth, agent, Health | ATA and NVMe sample tests, browser tests (390 & 1280 widths, axe) |

051–054 and 057 require "Monitor" permission. All except top processes read through the helper; an older helper returns `agentOld`, prompting the user to rerun `owohostctl admin on`.

### VM Resources

All host-side, sampled every 2 seconds and kept for 5 minutes. Supersedes the CPU-only `/cpu` endpoint (FR-019).

| Metric | Linux | Windows |
|---|---|---|
| Memory | Resident memory from `/proc/<pid>/statm` | Process working set |
| Disk I/O | `/proc/<pid>/io` (`vmware-vmx` is setuid so root-only, read via helper) | `GetProcessIoCounters` (includes non-disk I/O) |
| Network | `/proc/vmnet/userif*` from vmnet module, matched to VM by NIC MAC; packet counts only, no bytes | No per-VM stats |
| Disk footprint | Actual usage of files in the VM folder, sampled every minute, split into virtual disks, snapshots, memory files and other | Same, by file size |

VMs do not automatically return used RAM to the host, so high memory or disk usage never turns red — only CPU does.

Host and VM metrics are distinguished in three ways: explicit label ("Host" vs "VM · Name"), distinct icons, and purple (`--vm`) charts/bars for VMs vs brand blue for the host.

### Drive Health

`smartctl -j` reads only needed sections (`-H -i -A -l selftest -l devstat`), avoiding `-a` because some USB enclosures take a minute to dump error logs. Self-test log is one page and fast; read-only, never initiates tests. Sleeping drives are not woken and retain their last readings. Up to 15 s per drive, every 5 minutes. Windows uses `%ProgramFiles%\smartmontools\bin\smartctl.exe` only, since standard users cannot modify it.

| Condition | Alert | Recovery |
|---|---|---|
| Drive failing predicted, or NVMe spare below threshold | Critical | Stops predicting failure |
| Unreadable/uncorrectable sectors, media errors or wear above lifetime | Warning | All clear |
| Temperature threshold reached: HDD 55 °C, SATA/SAS SSD 70 °C, NVMe 75 °C | Warning | Drops 5 °C below threshold |

Reallocated sectors are noted on the page without alerting.

Cards show only decision-making numbers; the Details modal lists every reported counter, full ATA SMART attributes (red when at threshold, "Critical" badge on pre-fail attributes) and the last 10 self-tests. Raw values follow `smartctl` formatting, e.g. `36 (Min/Max 19/45)`. When no self-tests exist, shows the CLI command to run a short self-test on the host. When the helper is older than the panel, missing fields are omitted gracefully.

### System Errors

Linux queries `journald` in three separate passes (critical, kernel errors, all errors) so a noisy failing unit cannot crowd out other errors; messages from the same unit differing only in numbers are grouped with a count. Unclean shutdowns match journald boot messages containing "uncleanly shut down", deduplicated per boot. Windows reads Critical and Error events from System and Application logs plus Event ID 6008.

### System Services

The panel lists all services but controls only allowlisted ones. The allowlist lives in the helper's directory and can only be edited on the host via `sudo owohostctl services add <service>`: compromising the panel cannot expand the allowlist. Services starting with `owohost` cannot be added (`owohost-guests` would shut down all VMs on stop). Stop and restart require confirmation and log to operation history.

### Toasts

Success results appear only as toasts and dismiss after 5 s; failures stay 10 s and remain beside the offending form. In-progress indicators stay inline. Hovering or keyboard focus pauses dismissal. Toasts persist across page transitions and stack above modals.

Positioned dynamically below the top bar at top-right of the visible viewport, adapting to bar height, zoom and on-screen keyboards; spans full width below 650 px while respecting safe areas. Max 4 visible at once.

### VM Categories

Categories affect only panel grouping without touching VM files or Workstation's library; saved in `groups.json` in the data dir. Each VM belongs to one category or "Uncategorized", up to 50 categories. Deleting a category moves its VMs to Uncategorized. Touch screens without drag-and-drop use "Move to category" in "More actions."

### Endpoints

All require sign-in.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/vms/usage`, `GET /api/v1/vms/{id}/usage` | Latest metrics for all VMs; 5-minute trend for one VM |
| `GET /api/v1/host/drives`, `GET /api/v1/host/processes` | Drive health; top CPU and memory processes |
| `GET /api/v1/admin/events`, `GET /api/v1/admin/services` | System errors; service list |
| `POST /api/v1/admin/services/{name}`, `GET …/logs` | `{"action":"start"\|"stop"\|"restart"}` (requires elevation); last 100 log lines |
| `POST /api/v1/groups`, `PUT`, `DELETE /api/v1/groups/{id}` | `{"name"}` |
| `PUT /api/v1/vms/{id}/group` | `{"group":"category id"}`, empty for Uncategorized |

## USB Devices and Host Account Sign-In

Plan in [PLAN.md](PLAN.md#usb-devices-and-host-account-sign-in).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 058 | Show toasts and write journal entries across all pages when USB devices are plugged/unplugged, with optional alert push; list USB storage on Devices page with mount, unmount and safe eject | devices, alert, admin-agent, httpapi, UsbStorage | Unit tests (diffing, drive scope, mount args, busy processes), browser tests; validate with USB storage on test machine |
| 059 | Sign in with host OS accounts; remove single admin password | auth, admin-agent, httpapi, Login | Login, lockout, CSRF and session expiry tests |
| 060 | Permission groups and allowlist: per-area access levels for system users or groups | auth, httpapi, Access | Route permission coverage, privilege escalation and browser tests |
| 061 | Sign-in entry: 404 everywhere outside entry path | httpapi, ctl, Settings | Entry and session tests, upgrade tests |
| 085 | Guessing a password is slow and tells nothing: each account is checked one password at a time, and after 5 wrong ones every further wrong one takes 2 seconds, without locking anyone out. The panel answers every wrong password after at least 1 second, whether or not the account exists. A new password ends the account's sessions from before | auth, sysauth, admin-agent, turns | `auth_test.go` in both: timing, unknown names, guesses sent together, the mark |
| 062 | Custom listen port: takes effect only after signing in on new port and confirming during trial | httpapi, admin-agent, Listen | Port trial, timeout revert and firewall allow tests |

### USB Plug and Unplug (FR-058)

The panel scans the USB bus every 5 seconds (FR-008) and compares against the previous readable inventory. Same port plus vendor/product ID identifies a device, so swapping a different stick in the same port triggers one remove and one add. The initial scan after startup is recorded silently; unreadable rounds do not count as changes.

Each change gets a monotonic sequence ID seeded from startup epoch milliseconds so restarts do not overlap old IDs. Retains the last 50 events. Every page polls `GET /api/v1/devices/usb-changes?after=<id>` every 5 s: opening with `after=0` fetches only the latest ID without replaying past events; navigating across pages passes the last ID so nothing is missed mid-navigation. Single events name the device; multiple events summarize added/removed counts.

Every change writes to operation history (category `device`, source `host`). Settings' alert-channel card has an opt-in checkbox "Also push USB plug/unplug events to alert channels" (off by default, saved in `notices.json`). These notices have no recovery state: channel title is "OwO! Host notice", email subject carries "Notice", and alert history marks state as "Notice."

### USB Storage (FR-058)

Linux only, executed by the helper. Lists only drives attached to a USB port (`/sys/block/<disk>` path must contain a USB device such as `2-1.4`, excluding internal SATA/NVMe). Filesystem type and label come from udev (`/run/udev/data`), and mounts come from host PID 1's mount table, matched by device number or by source device (btrfs has a device number of its own), because the helper runs in its own mount namespace (`PrivateTmp`).

| Action | Mechanism |
|---|---|
| Mount | `systemd-mount --no-ask-password --collect -o nosuid,nodev[,ro] /dev/<part> /media/owohost/<label>`. Mounting via systemd makes mounts visible on the host rather than trapped inside the helper's namespace. FAT/exFAT/NTFS lack POSIX ownership and mount owned by the panel user (`uid`, `gid`, `umask=022`) so VMs can use them. Folder names sanitize non-alphanumeric chars to `_`, appending `-2`, `-3` on collision. |
| Unmount | `systemd-umount` each mount point and remove empty panel-created folders. On busy failure, scans `/proc` open FDs and CWDs to list up to 5 holding processes. |
| Eject | Unmounts all partitions, `sync`, writes `1` to `/sys/block/<disk>/device/delete` to detach the device, then writes `1` to `/sys/bus/usb/devices/<port>/remove` to power down the port. Re-plugging is required afterwards. |

Rules:

- If any partition on a drive is mounted outside `/media/`, `/mnt/` or `/run/media/` (e.g. a USB disk mounted at `/srv/vms`), the entire drive is flagged "In system use" and all actions are refused (`systemDisk`). The same holds when encryption, LVM or RAID (`holders`), swap, or a mounted btrfs spread over several devices uses a partition; imported ZFS pools are not recognised.
- Mounts only `vfat`, `exfat`, `ntfs`, `ext2/3/4`, `xfs`, `btrfs`, `f2fs`, `iso9660`, `udf`, `hfsplus`; encrypted partitions and LVM members are listed read-only.
- Partitions auto-mounted by a desktop environment still show and can be unmounted.
- All three actions modify the host, requiring elevation and writing operation history.

Windows currently shows plug/unplug notices only; Windows auto-mounts USB drives and safe eject (`CM_Request_Device_Eject`) is deferred until a Windows test machine is available.

### Host Account Sign-In (FR-059)

The single admin password is removed entirely: `owohost passwd`, `owohostctl passwd`, "Change password" in Settings and "read-only without password" are gone, and upgrading deletes the old password file. `-listen auto` always binds the default route's LAN address.

Allowed accounts (Linux):

- `root` with a password set;
- Members of `sudo` or `wheel` (primary or supplementary group), as long as the group is a system one (GID below 1000): on Debian and Ubuntu a `wheel` made later means nothing;
- Users allowed in the panel's "Access control" (FR-060).

The first two are super administrators with full panel rights who cannot be demoted in the panel — they already hold full privileges on the host. Locked (`!`, `*`), passwordless or expired accounts, those whose password is past its maximum age and inactive days, and system accounts whose UID is neither 0 nor 1000–59999, cannot sign in. On Windows, members of `Administrators` and allowed users can sign in unless disabled or locked.

**Verification mechanism (M50 decision).** On Linux the panel runs unprivileged with `NoNewPrivileges` and cannot read `/etc/shadow`, delegating to the root helper. Two approaches were evaluated:

| Approach | Decision |
|---|---|
| Helper invokes `unix_chkpwd <user> nonull` with NUL-terminated password on stdin | Adopted. Standard helper used by `pam_unix`; supports all system hashes (`yescrypt`, SHA-512 crypt) with zero third-party deps and works for any user as root. |
| Direct Go `/etc/shadow` hash check | Rejected. Standard library lacks `yescrypt` (default since Debian 11 / Ubuntu 22.04), requiring third-party crypto and ongoing hash tracking. |

Both inspect local accounts only without passing through other PAM modules (LDAP, faillock); lock/expiry checks read shadow in the helper while the panel limits attempts per address and the helper slows them per account (FR-085). On Windows any process can verify local accounts via `LogonUserW` (network logon) directly without a helper; admin status uses `NetUserGetInfo` privilege level and groups use `NetUserGetLocalGroups`. Microsoft accounts and Windows Hello PIN remain unverified on Windows hardware.

**Two-tier helper service.** On Linux `owohost-admin` now always runs: `-access auth` exposes only the three auth routes; `owohostctl admin on` switches to `-access full` enabling host-access management. `admin off` reverts to `auth` instead of stopping the service. Install, `owohostctl upgrade` and in-panel updates all upgrade it. If unreachable, the sign-in page points to `sudo owohostctl doctor`, which detects and repairs it.

| Helper endpoint | Purpose |
|---|---|
| `POST /v1/auth/verify {"user","password"}` | Verify password, returning username, groups and super-admin flag; every rejection returns 401 `wrongPassword` without leaking user existence. One check at a time per name, in order; after 5 wrong ones (forgotten a minute after the last, or with a right one) each wrong one takes 2 seconds, also when the caller hangs up. Whoever has the password gets in when it is their turn, and other accounts do not wait. Names without an account are slowed down alike (up to 4096 are remembered; real accounts always are) |
| `GET /v1/auth/users/{name}` | Lookup account without password; returns 404 if missing or locked. This and `verify` also return `mark`: 16 hex digits of a SHA-256 of the password's hash with its salt, which differ after a password change |
| `GET /v1/auth/directory` | List sign-in-capable users and their groups for Access control page, without marks |

The panel keeps the mark with the session and compares it at every re-check; it never reaches a browser or a log. An older helper sends none, and then sessions go on as before. On Windows the mark is the moment the password was set, from the age `NetUserGetInfo` gives (2 seconds of rounding allowed; an age of 0 counts as unknown); not yet tried on Windows hardware.

When connecting to the helper socket, the panel verifies the peer is `root` (or the panel's own user in tests) so an impostor cannot spoof the auth service.

**Sessions.** Sign-in requires username and password. Sessions remember the account for 12 hours and re-check the account every 15 seconds: deleted, locked, removed from `sudo` or removed from allowlist ends the session at once, and so does a new password; temporary helper unavailability keeps current state. A session belongs to the client address that signed in (all loopback addresses count as one): from another address the same cookie counts as signed out, and the real session goes on. Open terminals, consoles and event streams check every 5 seconds that their account may still use them. Elevation (5 minutes) checks the user's own password. 5 failed attempts from one source IP within 1 minute locks it for 1 minute; each address is checked one password at a time, and a refusal takes at least 1 second (FR-085), so its timing does not tell whether the account exists; a success clears only the failures for the same account, so nobody can reset the count with an account of their own; unknown users, empty passwords and passwords > 512 bytes count as failures, whereas helper unavailability does not. Operation history gains a `user` field: failed logins log the attempted username (max 32 chars) and never passwords. The account is checked while a request's body arrives too: once it may no longer do this, the request ends (401 `loginRequired`), so one that was sent halfway before does nothing after the rights were taken; when people change their own password, or have been signed in for 12 hours, an upload under way ends as well. Whether a super administrator is needed is decided by the account as it is after the body was read. Failed sign-ins of people who are not signed in are kept in the operation history up to 20, then one a minute, with a single “too many failures” in between, so they do not push the rest out; the service log still has every one. IPv6 is not limited by network: on a LAN one network is everybody, and one machine could then keep everyone from signing in.

Endpoints: `POST /api/v1/login {"user","password"}` returning 401 `wrongPassword`, 403 `notAllowed`, 429 `locked` or 503 `authUnavailable`; `GET /api/v1/session` returns `authenticated` and `user` (`name`, `groups`, `super`).

### Permission Groups (FR-060)

Super administrators (FR-059) manage permission groups at `/access`, stored in `access.json` in the data dir. Each group defines a name, access levels across four areas, and members (usernames or OS group names, applying dynamically to future members of those OS groups). Multi-group users receive the highest level per area. Only super administrators can add an account to an OS group listed here, or create an account whose name or group is listed (403 `superOnly`); otherwise anyone managing Host access could grant themselves more. For the same reason only they can set the password or public keys of, or issue an SSH certificate for, another account that is in a permission group or the panel's own system user, who owns the data dir; one check in `httpapi/admin.go` covers all three. Users must belong to at least one group (or be super admin) to sign in. `GET /api/v1/access` returns a `revision` to send back when saving; if someone else saved meanwhile the answer is 409 `changed`, so an old page does not bring back a member who was just removed. Scripts that leave it out replace everything as before.

| Area | View | Operate | Manage |
|---|---|---|---|
| Monitor `monitor` | Overview, Devices, Alerts, System health, Processes & services | Mount/eject USB storage, start/stop allowlisted services | — |
| Virtual machines `vms` | VMs, Images, Networks, Operation history | Power actions, notes, categories | Create, edit config, snapshots, maintenance, delete, images, virtual networks |
| Host access `access` | Host accounts, SSH certs, WireGuard, Firewall, Port forwarding, DDNS | — | Modify any of them |
| System `system` | Settings, Software update | — | Edit settings, alert channels and email, panel title, sign-in entry, listen address, check and install updates |

Terminal, Connections & Keys, and Access control are restricted to super administrators.

**Enforcement.** `httpapi/permissions.go` maps route patterns to area/level using `http.ServeMux` specificity rules; unregistered routes default to super-admin-only so new endpoints can never leak accidentally. Middleware checks permissions after session validation and returns 403 `forbidden` when insufficient. `permissions_test.go` verifies every route's requirement. In the UI, `/api/v1/session` returns area levels so nav hides inaccessible pages and direct visits explain lack of permission. Buttons that need Manage (new and registered VMs, edit, snapshots, clone, delete, images, scheduled tasks) are shown only with it. A refused change says whether the right is missing, the session has ended or the panel cannot be reached (`failure.ts`); a refusal by vmrest is `vmrestForbidden`, not `forbidden`. Settings show the alert channels only with Monitor, because they come with the alerts. Inventory `canOperate`/`canNote` and host-access `features` are computed per user.

**Edits.** Saving groups requires elevation, logs group count to operation history, and immediately re-validates all active sessions so removed users sign out at once. Names 1–40 unique chars; max 50 groups, 200 members per group; member names reject control chars and `:/\,`. Account suggestions come from `/v1/auth/directory` on Linux or manual input on Windows.

### Sign-In Entry (FR-061)

Entry path is a 6–64 char segment (`[A-Za-z0-9_-]`) stored in `entry.json` in the data dir, randomly generated to 10 chars on first start. `owohostctl` replaces the file as NFR-09 says. Middleware checks entry right after `Host` validation:

- Visiting `/<entry>` issues an `owohost_entry` cookie (HMAC of the entry with `entry.json` key, `HttpOnly`, `SameSite=Lax`, 30 days) and redirects to `/`.
- Requests without a valid cookie — pages, static assets, APIs and login — return Go's default `404 page not found`, indistinguishable from missing paths. So does a request with an unknown `Host`, except on the entry itself, which explains it (421).
- Entry cannot collide with reserved top-level segments (`api`, `assets`, page routes).

Changing it in Settings (System Manage, requires elevation) or via `owohostctl entry reset|set` rotates both path and HMAC key, invalidating old cookies and ending all sessions; Settings immediately redirects to the new entry. Operation history records only "sign-in entry changed" without logging the path itself. `owohostctl url`, `status`, `install` and `upgrade` print the URL with entry; `doctor` treats 404 as a responsive panel. Empty entry `""` disables the check for dev/tests only and is not exposed in the UI.

The sign-in entry hides the panel from scanners; authentication remains the security boundary.

### Listen Port (FR-062)

The Listen card in Settings also changes the port (1024–65535: panel runs unprivileged with `NoNewPrivileges` and cannot bind privileged ports). Uses the same trial flow: tries binding the new address and port first (`unavailable` on failure); saves new IP/port, current `-listen`/`-port` flags and rollback pair into `listen.json`; restarts onto the new address (clearing sessions); requires signing in on the new address and clicking "Keep" within 90 seconds to confirm reachability, else reverts and restarts. Changing CLI `-listen` or `-port` invalidates the UI choice. Legacy `listen.json` without port still loads. Keeping counts only once the panel listens on the new addresses and on no other, otherwise the answer is 409 `notYet`; without a trial, switching back does nothing and does not restart.

When the panel manages the firewall (Linux nftables or Windows Firewall via `admin on`), the helper previously opened only the unit's `-panel-port`. Now the panel calls `PUT /v1/firewall/panel-ports` to update allowed panel ports: both old and new during a trial, only the new one once kept, and resynced on every panel startup, in the background so a busy helper does not delay it. Stored in `panel-ports.json` and reloaded immediately when rules exist.

Redirect links to the new address include the sign-in entry because cookies are host-bound and changing IP requires re-entering through the entry path.

## VM Web Console (FR-063)

Plan in [PLAN.md](PLAN.md#vm-web-console).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 063 | View and control a running VM's screen in the browser: keyboard, mouse, send Ctrl+Alt+Del, scale, full screen; toggle in Edit page Advanced options | vmx, manage, vnc, httpapi, VMConsole | VNC handshake & relay tests, permission & CSRF tests, browser tests (mock VNC); test VM validation |

Workstation includes a built-in VNC server (verified on 26.0.0). The panel relays it without capturing video itself:

Browser (noVNC) ⇄ WebSocket (panel HTTPS & auth) ⇄ Panel ⇄ `127.0.0.1:59xx` ⇄ `vmware-vmx`

### Enabling

"Web console" toggle under Edit page "Advanced options." Like other hardware edits, changes while powered off and takes effect on next boot.

| Item | Rules |
|---|---|
| Writes | Enable sets `RemoteDisplay.vnc.enabled`, `ip = 127.0.0.1`, port and password; disable removes these plus VMware-generated `key`. |
| Port | First port in 5901–5999 unused by any other VM's `.vmx` and currently unbound locally. Keeps existing non-conflicting port. |
| Password | Random 8-char password (VNC auth cap), written to `.vmx`; VMware stores an encrypted `key` on boot. Panel authenticates on the backend and never sends the password to the browser. |
| Loopback only | VNC port is unreachable from the LAN. VMware's built-in WebSocket port is left disabled because it bypasses panel sign-in. |
| Clone | Cloned VMs strip console settings to avoid port and password collisions. |

### Relay

The panel connects to VNC, completes password auth, tells the browser "no authentication required," and relays frames verbatim. Connection errors reject before WebSocket upgrade and record in operation history.

| Rule | Design |
|---|---|
| Permission | VM "Operate" permission, matching power actions. Protected VMs require no extra confirmation since console does not alter host state and guest OS login still applies. |
| CSRF | WebSocket upgrade is a `GET` request; server checks `Origin` explicitly (same as Terminal). |
| Session | Disconnects within 5 seconds of sign-out, session expiry or losing the permission. |
| Audit | Open, close and duration logged to operation history (category `vm`, action `console`); screen contents and keystrokes are never recorded. |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/vms/{id}/console` | `{"enabled","running","pointer"}` so the page explains why console cannot open |
| `GET /api/v1/vms/{id}/console/ws` | WebSocket carrying raw VNC binary frames; returns 409 `consoleOff` / `notRunning` or 502 `unreachable` / `authFailed` |

### Mouse

VMware's VNC passes the mouse on only when both of the first two rules hold; the keyboard works regardless (verified on Workstation 26.0.0, see [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.md#console-mouse-2026-12-25)).

| Item | Rules |
|---|---|
| Announcement | The page announces QEMU's "pointer type" pseudo-encoding (-257), which noVNC does not, and skips that message should it come (`consoleClient.ts`). |
| Mouse device | A USB controller, `mouse.vusb.enable = "TRUE"` and `mouse.vusb.useBasicMouse = "FALSE"`. Written when the console is first set up (Edit page or Windows 11 wizard), with a USB 2.0 controller if there is none. Later edits leave them alone. |
| Machines without them | The console page says so, and so does the details page of a stopped one; both offer "Add mouse settings" (the `consolePointer` change of `POST /api/v1/vms/{id}/config`: powered off, "Manage" permission, name required for a protected VM). |
| Pointer shape | VMware sends an empty pointer when the guest gives no shape; the page shows a 7 × 7 dot instead. |

### Page

`/vms/<id>/console`: single toolbar row (Back, status, Resolution, Ctrl+Alt+Del, Send keys, Paste text, Fit/Actual size, Full screen, Reconnect) with display filling the rest. Linked from Details "Console" button and row "More actions" only when running and permitted. Guides to Edit page when disabled.

When focused, keys route to the guest. For the keys the browser and the system keep, see "Keys and text" below.

### Keys and Text (FR-087)

| ID | Requirement | Modules | Verification |
|---|---|---|---|
| 087 | Press the keys the computer or browser keeps for itself, and type a piece of text into the VM, both without VMware Tools | VMConsole, ConsoleKeys, keymap | Browser test; a throwaway VM |

VMware's VNC tells the guest which key was pressed, not which character was meant: without Shift held, capitals and symbols arrive as small letters and digits (verified on Workstation 26.0.0).

| Item | Rules |
|---|---|
| Send keys | The combinations of the menu are pressed in order and let go in reverse: Win, Win+R, Win+E, Alt+Tab, Alt+F4, Ctrl+Shift+Esc, Ctrl+W, Ctrl+Alt+F3, PrintScreen. Ctrl+Alt+Del keeps its own button. |
| Paste text | Up to 2000 characters, pressed one key after another as on a US keyboard, with Shift where needed and Enter for a new line. Characters no key types (Chinese, for example) are listed and nothing is sent. The guest needs the US layout with Caps Lock off. The text stays in the dialog, with spell checking off. |
| Keyboard lock | Where the browser has Keyboard Lock (Chrome, Edge), full screen hands the VM the system's keys too; a long press on Esc leaves. Without it, or refused, full screen works as before. The system still handles Ctrl+Alt+Del and the like. |

### Resolution (FR-081)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 081 | Choose the guest's resolution on the Console page: unchanged, follow the window, a common size or one's own | vmware, httpapi, VMConsole, consoleSize | Go tests (stand-in `vmcli`), permission and CSRF tests, browser test; a Windows 11 guest |

"Fit to window" only scales the picture. "Resolution" changes the guest itself, so a followed window shows every pixel one to one.

| Item | Rules |
|---|---|
| How | `vmcli <vmx> MKS SetGuestResolution`, which goes through VMware Tools. VMware's VNC server does not offer a change of size, and closes the connection when asked. `vmcli` is looked for beside `vmrun`. |
| Follow the window | The size of the picture's area, rounded to even numbers, 0.4 s after the last change; full screen counts. At least 640 × 480, smaller windows scale. One request at a time, only the latest size waits. |
| Limits | 320–7680 × 200–4320, checked by the server. |
| Remembered | Per VM in the browser, and asked for again on the next connection. "Unchanged" sends nothing. Two browsers that follow different windows: the last change wins. |
| Guest not ready | Without VMware Tools the page says what to install. It tries again every 15 s for five minutes, as Tools starts after the console. |
| Permission | "Operate", like the console. Not in the operation history: following a window asks often and nothing lasting changes. |

`PUT /api/v1/vms/{id}/console/size` takes `{"width","height"}`; 400 `invalidSize`, 409 `noTools` / `notRunning`, 501 `unsupported` (no `vmcli`), 502 `screenFailed`.

### Dependency Choices

| Purpose | Choice | Rationale |
|---|---|---|
| VNC client | `@novnc/novnc` (MPL-2.0, zero extra deps) | Complete framebuffer decoding and key mapping; loaded lazily on Console page only |
| VNC auth | Go stdlib `crypto/des` | Only VNC password auth is needed |

### Limitations

No shared clipboard: VMware's VNC does not carry it, with VMware Tools running either (tried 2026-12-25); "Paste text" types into the VM instead; keyboard layout assumes VMware's default `us`.

## RGB Lighting (Experimental, FR-064)

Plan in [PLAN.md](PLAN.md#rgb-lighting-experimental).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 064 | List local RGB devices and preview current colors; set per-device off, solid color or hardware mode; persist settings and reapply on panel startup | openrgb, rgb, httpapi, Lighting | Protocol parser and fake server tests, login/CSRF tests, browser tests (mock OpenRGB); verify on production host RAM sticks |

Motivation: Corsair RGB DIMMs reset to rainbow after power loss and need resetting on every boot. Since the panel already starts with the host, managing them here is natural.

### Decisions

| Decision | Rationale |
|---|---|
| Delegate all hardware drivers to OpenRGB, talking only via its SDK TCP protocol (localhost 6742) | RAM, coolers and motherboards use disparate protocols (SMBus, USB HID, vendor proprietary); reimplementing is impractical and wrong SMBus writes risk corrupting RAM SPD. |
| User installs and runs OpenRGB as root separately; panel does not elevate | SMBus and HID access require root; the panel only connects locally. |
| SDK protocol v3 with zero third-party deps | Supported since OpenRGB 0.7; parser lives in `internal/openrgb`. |
| Solid color prefers `Static` then `Direct`; off prefers device `Off` mode then black | `Static` persists in hardware; Corsair RAM has no `Off` mode and setting black was verified on hardware. |
| Settings keyed by "device name + location" | OpenRGB device indices shift with probe order. |

### Rules

| Item | Rule |
|---|---|
| Permission | View requires "Monitor" View; changes require "Host" Manage plus elevation. |
| Audit | Every change logs to operation history (category `rgb`, action `set`, detail off/color/mode). |
| Startup | Panel retries every 30 s for up to 10 minutes after boot until all saved devices are applied. |
| Preview | Renders per-LED colors reported by OpenRGB grouped by zone, arranging matrix zones in rows and columns; animated hardware effects such as rainbow do not animate in preview. |
| Alert linkage | When enabled, active alerts at or above the chosen severity (`critical` only, or `warning`+) shift all devices to one color; once all alerts clear, saved devices return to saved settings and others return to their pre-alert mode/color. Alert engine notifies RGB module on raise/resolve. |
| Storage | `rgb.json` (data dir, `0600`): per-device settings and alert linkage. |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/rgb` | `{"available","error","devices","tested"}`; `available` false when OpenRGB is unreachable |
| `PUT /api/v1/rgb/alert` | `{"enabled","color","level"}` (`critical` or `warning`); returns `showing` (whether alert color is currently active) |
| `PUT /api/v1/rgb/{id}` | `{"action":"off"}`, `{"action":"color","color":"#rrggbb"}` or `{"action":"mode","mode":"name"}`. Errors: 400 `invalid`, 404 `notFound`, 503 `rgbUnavailable`, 409 `rgbUnsupported`, 502 `rgbFailed` |

Panel flag `-openrgb` (default `127.0.0.1:6742`); `mock` runs an in-process fake device for dev and tests.

### Support Scope

| Category | Status |
|---|---|
| Verified on hardware | Corsair Vengeance RGB Pro DDR4 (Gigabyte X570 I AORUS PRO WIFI, Debian 13): off and re-apply off at boot |
| Memory (untested) | Corsair, G.Skill, Kingston Fury, TeamGroup, ADATA XPG and other OpenRGB-supported DIMMs |
| Coolers (untested) | Corsair iCUE AIOs and fan controllers, NZXT Kraken, Cooler Master, Thermaltake, Lian Li, etc. |
| Motherboards (untested) | Gigabyte RGB Fusion 2, ASUS Aura, MSI Mystic Light, ASRock Polychrome |

The UI badges each device "Verified" or "Untested." The verified list sits in `Tested` in `internal/rgb`, updated only after real-host confirmation.

### Limitations

RAM lighting uses the motherboard SMBus: Linux requires `i2c-dev`, and some AMD boards where ACPI claims SMBus ports need `acpi_enforce_resources=lax` in kernel args (relaxes BIOS exclusivity over those ports and may contend with sensor reads). No custom animations, temperature/music sync or multi-host sync. Not verified on Windows hosts.

## Storage Cleanup (FR-065)

Plan in [PLAN.md](PLAN.md#storage-cleanup).

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 065 | List safe-to-delete file categories and sizes on the host; clean per category after confirmation via helper | agent (cleanup), httpapi (admin proxy), Cleanup | Helper tests (fake commands), browser tests (in-page mock) |

Covers only categories safe to delete on a live host, each using a fixed command without accepting arbitrary paths:

| Category | Size calculation | Cleanup |
|---|---|---|
| Package cache | `.deb` files in `/var/cache/apt/archives` | `apt-get clean` |
| Unneeded packages | Packages listed by `apt-get --simulate --purge autoremove`, sized via `dpkg-query` | `apt-get autoremove --yes --purge` (never removes running kernel) |
| Old system logs | Archived journal files in `/var/log/journal` older than 14 days, excluding active files (measures only what vacuum will actually remove so count drops to 0 and button disables afterwards) | `journalctl --vacuum-time=14d` |
| Crash reports | Files in `/var/crash` | Delete one by one |

Excluded: VM dirs, system ISOs (deleted on System images page), home dirs, `/tmp`; "drop caches" (Linux uses free RAM as page cache and clearing only slows the system). Linux only. Viewing requires "Host access" View; cleaning requires Manage plus elevation and writes operation history (action `cleanup`).

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin/cleanup` | `{"items":[{"id","bytes","count","names"}]}` (`names` capped at 20) |
| `POST /api/v1/admin/cleanup/{id}` | Clean one category and return remaining items; returns 502 `cleanupFailed` with last line of output in `detail` on failure |

## Buzzer Alerts (Experimental, FR-066)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 066 | Play a chosen melody once on the motherboard buzzer when a new alert fires; presets or custom notes, with test playback | buzzer, agent (beep), httpapi, Buzzer (Settings) | Helper tests (verify events written to temp file), login/CSRF tests, browser tests (in-page mock) |

| Item | Rule |
|---|---|
| Tone output | Helper writes `EV_SND`/`SND_TONE` events to kernel `pcspkr` input device (`/dev/input/by-path/platform-pcspkr-event-spkr`), always writing `0` at the end to silence. Returns 409 `noSpeaker` if absent. Audibility depends on whether a motherboard speaker is fitted. |
| Melodies | Presets: three short beeps, one long beep, rising chime, SOS; custom format `Hz:ms`. Frequency 100–5000 Hz (`0` = rest), segment 20–3000 ms, max 32 segments and 10 s total; re-validated inside helper. |
| Trigger | Notified by alert engine on alert raise/resolve; plays once per newly raised alert at or above selected level, never loops continuously. |
| Permission | "System" area: View shows settings; edit and test playback require Manage plus elevation and write operation history (category `buzzer`). |
| Storage | `buzzer.json` (data dir, `0600`). A damaged one is set aside as `.damaged` and the panel starts without it, like `rgb.json` and `schedules.json` |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/buzzer` | `{"present","error","settings","presets"}`; `error` is `agentOff` when helper is off |
| `PUT /api/v1/buzzer` | `{"enabled","level","pattern","notes"}` |
| `POST /api/v1/buzzer/test` | `{"notes":[{"hz","ms"}]}`, test play |

Linux only.

## Scheduled Tasks and Wake-on-LAN (FR-067)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 067 | Power on, shut down, suspend or restart VMs by weekday and time; send Wake-on-LAN magic packets on schedule or immediately | schedule, httpapi, Schedules | Scheduler and magic-packet unit tests, login/CSRF tests, browser tests (in-page mock); validate scheduled power on/off on test VM |

| Item | Rule |
|---|---|
| Timing | Host local timezone, `"HH:MM"` plus weekdays. Checked every 20 s, looking at every minute since the last check, so a late check misses nothing. After a gap of more than 5 minutes (the host slept, or its clock jumped) and while the panel was stopped, missed runs are not caught up. Once per local date and time: a time that comes twice when the clocks go back runs the first time only, and one that is skipped when they go forward runs in the next valid minute. |
| Without VMware | The page stays: it offers Wake-on-LAN only. Existing VM tasks are listed and can be paused or deleted, not changed or resumed. |
| VMs | Uses the same `power.Service` as UI buttons (per-VM concurrency lock, state checks). Protected VMs: power on needs no confirmation; scheduled interrupting actions require typing the VM name when creating/editing the task and reuse it at runtime. Each task runs on its own; tasks of the same VM follow each other. A task that is due before the VMs have been read for the first time waits up to a minute for that. |
| Wake-on-LAN | Broadcasts magic packet (6 × `0xFF` + 16 × MAC) to `255.255.255.255:9` without root. Single broadcast domain only. |
| Permission | "Virtual machines" area: View lists tasks; create, edit, delete and Wake Now require Manage plus elevation, and without Manage their buttons are not shown. Waking a device uses the same area, also without VMware. |
| Audit | Create/edit/delete write operation history (category `schedule`); each execution logs under user `schedule` (`power` for VM, `wol` for wake) and updates task's last run time and result. |
| Storage | `schedules.json` (data dir, `0600`) |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/schedules` | `{"tasks":[…],"now","next":{"<task id>":"<time>"}}`; `next` is when a task starts next, missing while it is paused. Both carry the host's offset, since tasks run by its clock |
| `POST /api/v1/schedules`, `PUT /api/v1/schedules/{id}` | Task: `name`, `kind` (`vm` or `wol`), `vmId` + `action` or `mac`; `at`, `days`, `enabled`; `confirm` when protected |
| `DELETE /api/v1/schedules/{id}` | Delete |
| `POST /api/v1/schedules/wake` | `{"mac"}`, wake immediately |

## System Logs (FR-068)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 068 | Inspect host logs in the panel: SSH sign-ins (succeeded, failed, top failing source IPs), sudo, login sessions, system journal (filter by priority, unit, keyword), kernel, package changes, boot history | syslog, agent (logs), httpapi (admin proxy), Logs | Parser tests (real format fixtures), helper tests (fixed args & filter validation), browser tests (in-page mock); check real logs on host |

Because the unprivileged panel user cannot read all journal entries, the root helper invokes `journalctl --output=json` and parses read-only.

| Category | Source |
|---|---|
| SSH sign-ins | `--identifier=sshd --identifier=sshd-session` (Debian 13 uses `sshd-session`): pairs accepted login and disconnect by source IP and port into one session; wrong password/key or unknown user counts as a failed attempt ("Invalid user" plus following failure within 1 minute deduplicated as one); incomplete auth omitted. The user name is whatever the client sent, so the address is read from the end of the line, where sshd writes it. Counts top 10 failing source IPs; sessions render on the same daily timeline as login sessions, with failures as red dots. |
| sudo | `--identifier=sudo`: who ran what command as whom, plus denials and auth failures. Since PAM "authentication failure" omits the command, pairs with the same user's next `sudo` entry within 2 minutes and marks "succeeded after retry" or "aborted after N failures" without duplicating sudo's abort record. |
| Login sessions | `--identifier=systemd-logind` session start/stop (console and SSH) paired into spans. Grouped by day on a 00–24h timetable: user, session ID, start, end, duration and a bar scaled so 1 hour is always 1/24 of day width regardless of filter range. Spans crossing midnight extend to 24h marked `+N days`; spans started before the range start at 0h marked "earlier"; active sessions fade out. Sessions from an earlier boot lacking a close record were cut off by shutdown/reboot: end time uses that boot's last log entry marked "closed at shutdown" (same for SSH sessions). Defaults to latest 100 with fixed column widths; narrow screens keep only user and bar. |
| System & kernel logs | Full journal or `--dmesg`; optional priority (`--priority=0..N`), unit (`--unit`, unit chars only) and escaped case-insensitive `--grep` keyword (≤ 100 chars). |
| Package changes | `/var/log/apt/history.log`: command, actor, installed, upgraded and removed packages. |
| Boot history | `journalctl --list-boots`: boot time, last log time, uptime (up to now for current boot, up to last log for past boots; power loss lacks shutdown entry) with comparative bars. |

Ranges: 1 h, 24 h, 7 d, 30 d; max 1000 entries per query, newest first. Empty matches return `[]` (never `null`). Viewing requires "Host access" View (logs contain usernames, source IPs and commands). Linux only.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin/logs/{kind}` | `kind` is `ssh`, `sudo`, `sessions`, `system`, `kernel`, `packages`, `boots`; query params `range`, `priority`, `unit`, `q` forwarded verbatim to helper |

Out of scope: firewall drop logs (nftables table does not log yet), export, live tail streaming, rotated old apt logs.

## Discrete GPU VRAM (FR-069)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 069 | When a discrete GPU is installed, Overview shows per-GPU VRAM usage plus driver-reported load, temperature, power and 5-minute trend; VRAM ≥ 90% triggers "Needs attention" | host (gpu), Overview | Parser tests, local RTX 5070 Ti live read, production host (iGPU only) confirmed hidden, browser tests |

| Vendor | Mechanism |
|---|---|
| NVIDIA | `nvidia-smi --query-gpu=uuid,name,memory.used,memory.total,utilization.gpu,temperature.gpu,power.draw --format=csv,noheader,nounits` on both Linux and Windows; `[N/A]` fields omitted. Probes `nvidia-smi` existence once if missing. |
| AMD (Linux only) | `amdgpu` sysfs: `mem_info_vram_total`, `mem_info_vram_used`, `gpu_busy_percent`, `hwmon` temp and power. Counts as discrete only when `mem_info_vram_vendor` is present, excluding APU carved-out VRAM (e.g. 5700G). |

Sampled every 2 seconds alongside CPU and RAM inside `history[].gpus` of the host snapshot without needing the helper. Intel GPUs and AMD GPUs on Windows are not yet supported.

## Nodes: Panel Interconnect (FR-070)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 070 | OwO! Host panels on a LAN pair via one-time code, then poll read-only status every 30 s (CPU, RAM, disks, GPU VRAM, VMs & power states, active alerts) and alert if unreachable; admins can leave messages; pairing panels broadcast on LAN for discovery | peer, httpapi (peers, Secure), alert, agent (firewall), Peers | Discovery source and limit tests; two-TLS-panel tests (pair, compare fingerprint, requests of earlier versions, read, message, unpair, stranger & bad-code 404); Linux helper tests; browser tests (in-page mock); live two-host pairing |

Decisions: read-only (the host cannot be changed from the other panel; click "Open panel" to sign into that host directly), with one exception: the overview of an administrator of the same name (FR-084); auto-discovery plus manual URL entry; includes both status polling and admin messages; independent of any co-located coordinator services.

### Trust and Communication

| Item | Design |
|---|---|
| Prerequisite | Panel listens on a LAN address with HTTPS enabled (self-signed cert); interconnect is disabled when listening loopback-only. |
| Pairing code | Host A admin (with elevation) generates an 8-char pairing code valid 10 minutes, single-use, invalidated after 5 refused requests (a wrong code or an incomplete request); requests from a web page are ignored and not counted; Host B admin compares A's certificate fingerprint (next row), then enters the code. Every pairing attempt logs to operation history. |
| Comparing the fingerprint | Pairing takes two steps. First B only connects to A's address and reads the certificate; it sends nothing. The page shows the full fingerprint, says where to find it on A ("Nodes" → "This panel") and what to do when they differ, and goes on only after "Every group is the same on both panels" is ticked. Then the code is sent together with the compared fingerprint, which the server pins: when another certificate answers, the handshake fails, the code is not sent and the answer is 409 `certChanged`. For a panel picked from the discovered list, a certificate other than the announced one ends the first step with 409 `certMismatch`, recorded in the operation history. The protocol between panels is unchanged, so earlier versions pair in either direction; an earlier version does not compare on its side. |
| Certificates | B pins the SHA-256 fingerprint of A's cert that was compared, and A pins B's self-reported fingerprint from the request. The first successful call also records the hash of the peer's public key (`publicKey`), and from then on the key is what is compared. The self-signed cert is regenerated with the same `key.pem` when a listen address or `-host` name is added, so the pairing survives. Pairings from before this rule record the key on their first successful call; the pairing protocol is unchanged. This panel's card shows its full fingerprint for manual verification. |
| New certificate | A cert with another key is not trusted: no token is sent, the node shows "Certificate changed" at once instead of "Unreachable", and the warning alert `peer:<id>:cert` is raised. The card offers "Accept new certificate" or "Unpair". Accepting shows the old and new fingerprints in full, asks for the password every time (the 5-minute elevation does not apply), takes only the fingerprint that was shown, and polls the node right away. Each side accepts for itself. |
| Tokens | Each side issues a 32-byte random token to the other and stores only a hash of the peer's token; requests send `Authorization: Bearer`. |
| Calls out | Redirects are not followed. The name in a status is checked like in pairing (1–64 characters, no control characters). An address pasted with the sign-in entry works; only scheme, host and port are kept and recorded. |
| Routes | Peer calls hit `/peer/v1/…` only: bypasses browser entry and session cookies, restricted strictly to those routes; other `/peer/` paths, unclean ones such as `/peer//v1`, and missing/invalid tokens return 404, revealing nothing like any un-entered path. |
| Discovery | For 10 minutes after generating a code, broadcasts name, URL and cert fingerprint every 5 s to `255.255.255.255:8781` (UDP); silent otherwise. All panels listen on 8781 and show unpaired peers heard in the last minute without auto-trusting. Only announcements from private addresses count, and the address in them must be a private IP; at most 64 are kept, 4 per sender, and a full list drops the one not heard for the longest; announcements that claim one address with different fingerprints are all listed. Under default-deny firewall, helper always opens UDP 8781. |
| Status | Read-only summary above plus local Cockpit URL if available; never includes tokens, accounts, logs or config. Wide node cards split into 2 columns (resources left, VMs and alerts right) with actions in the header. |
| Unreachable | 3 consecutive failed polls (~90 s) mark the node unreachable and raise a warning alert `peer:<id>`, cleared on recovery or unpair. |
| Unpair | Unpairing from either side removes the peer on both sides. It also works while the peer is unreachable or its certificate is not trusted; then only this side's record goes, and the dialog says to unpair on the other panel too. Pairing again replaces the earlier record with the same address or certificate. |
| Messages | Up to 1000 chars, keeping latest 200 per side; unread badge shows on page and marks read on open. |
| Storage | `peers.json` (data dir, `0600`): peer name, URL, fingerprint, public key hash, outbound token, inbound token hash, messages. |

| Peer-to-peer endpoint | Purpose |
|---|---|
| `POST /peer/v1/pair` | `{"code","name","url","fingerprint","token"}` → `{"name","token"}`; wrong code 403; 404 when no active pairing code |
| `GET /peer/v1/status` | Read-only summary |
| `POST /peer/v1/messages` | `{"from","text"}`; each panel may send 30 at once, then one every 20 s; beyond that 429 `tooFast` |
| `DELETE /peer/v1/pair` | Peer unpaired |
| `POST /peer/v1/overview` | Reads or exchanges an administrator's overview (FR-084) |

| UI endpoint | Purpose |
|---|---|
| `GET /api/v1/peers` | Local node, paired nodes and status, messages, unread count, discovered peers, active pairing code flag ("System" View) |
| `POST /api/v1/peers/code` | Generate pairing code (Manage + elevation) |
| `POST /api/v1/peers/check` | `{"url","fingerprint"}` → `{"url","fingerprint"}`, read the certificate fingerprint at that address (same); the optional `fingerprint` in the request is the announced one, 409 `certMismatch` when it differs |
| `POST /api/v1/peers` | `{"url","fingerprint","code"}`, pair with peer (same); `fingerprint` is the compared one and required, 409 `certChanged` when the peer shows another certificate |
| `DELETE /api/v1/peers/{id}` | Unpair (same) |
| `POST /api/v1/peers/{id}/certificate` | `{"fingerprint","password"}`, trust the new certificate, `newFingerprint` in the list (Manage, password every time); 409 `certChanged` when that is not the certificate waiting |
| `POST /api/v1/peers/{id}/messages`, `POST /api/v1/peers/read` | Send message, mark read (Manage) |

Out of scope: mutating remote VMs, cross-subnet auto-discovery (manual URL works across subnets or VPN), embedding full remote pages inside the local UI.

## Cockpit Shortcut (FR-071)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 071 | When Cockpit is installed on the host, Overview header and paired node cards show "Open Cockpit" opening in a new window | host (cockpit), httpapi, Overview, Peers | Unit tests, browser tests; verified on T200 |

When undetected, Settings' Cockpit card shows the install command; when the helper is active, offers "Install in background" (Manage + elevation, logs `cockpitInstall`): `apt-get update`, `apt-get install -y --no-install-recommends cockpit cockpit-packagekit cockpit-storaged`, `systemctl enable --now cockpit.socket`. Omits recommended packages because `cockpit-networkmanager` pulls in NetworkManager which could take over host networking; `cockpit-packagekit` handles package updates. When already installed, ensures the socket is enabled. Endpoints: `GET /api/v1/admin/cockpit` → `{"installed","apt"}`, `POST /api/v1/admin/cockpit/install`. Probe cached up to 15 s so the link appears promptly after install.

Package updates, storage and networking stay in Cockpit rather than being duplicated in the panel — all require root and reimplementing them only adds root-privileged code. The panel probes local port 9090 at most every 15 s and offers `https://<panel-host>:9090/` when reachable without reading Cockpit's config or proxying its auth. `GET /api/v1/cockpit` returns `{"url"}` ("Monitor" View).

## Backup Management (FR-072)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 072 | List the panel's own backups and deploy uploads so admins can delete them one by one; every delete prompts for password without reusing the 5-minute elevation window | agent (backups), auth (Confirm), httpapi (backups), Backups | Helper tests (list, kept, delete by ID, reject unlisted paths), login/CSRF and per-delete password tests, browser tests |

| Kind | Location |
|---|---|
| Pre-deploy backups | `/var/backups/owohost-<date>-<time>` |
| Update backups | `/var/backups/owohost/<timestamp>` (created by `owohostctl` install/update) |
| Migration backups | `/var/backups/owohost-migrate/<timestamp>`, `/var/backups/owovm/<timestamp>` (from rename migration) |
| Deploy uploads | `owohost-deploy/<version>` in the panel user's home dir |

| Item | Rule |
|---|---|
| Kept | The latest pre-deploy backup (needed to roll back the running version) and the upload dir matching the running version cannot be deleted and are badged "Kept." |
| Delete | Browser sends only the backup ID (`kind/name`); helper re-enumerates and deletes only an exact ID match, rejecting separators or `..` and returning 404 for anything unlisted. Deploy uploads are listed and deleted as the panel user (`runuser`), so a link in the home dir cannot lead root elsewhere. |
| Password | `POST /api/v1/backups/delete` takes `{"id","password"}`; panel checks once via `Gate.Confirm` without starting or reading the 5-minute elevation window; wrong password counts toward lockout and logs (`login`/`confirm`). Deletion logs (`admin`/`backupDelete`) without the password. |
| Permission | "System" area: View lists, Manage deletes. |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin/backups` | `{"backups":[{"id","kind","path","bytes","modified","kept"}]}` newest first |
| `POST /api/v1/backups/delete` | `{"id","password"}`; 403 `wrongPassword`, 409 `kept`, 404 `notFound` |

Linux only.

## Internationalization (FR-074)

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 074 | English as default language alongside Simplified Chinese; web UI, CLI, API messages, alerts, email and docs use modular translation catalogs so adding a language only adds a folder or file and one registry entry | internal/i18n, httpapi (lang), ctl, manual, alert, web/locales, web/i18n | Go full-coverage and format-verb parity tests, TypeScript key-set check, multilingual smoke tests |

Catalog structure:

- **Frontend (`web/src/locales/`)**: split by feature into JSON modules; English lives in `locales/en/`, each additional language in a matching folder (such as `locales/zh-CN/`) registered in `locales/index.ts`. `locales/types.ts` enforces every key in `en` at compile time; `web/src/i18n.ts` loads catalogs via `i18next`, using `fmt` `{name}` placeholders instead of string concatenation. Punctuation is part of the catalog too: lists join with `t.listSeparator` (`, ` / `、`), a text with a note in brackets goes through `withNote()` (`a (b)` / `a（b）`), and a label with its value through `t.labelValue`; code never writes Chinese punctuation itself.
- **Go (`internal/i18n/`)**: English source text in code doubles as keys; `locales/*.json` (currently `zh-CN.json`, embedded at build time) maps English to translations, supporting nested `i18n.Message`, `i18n.List` joining and `%w` error wrapping. Unit tests assert every string is translated and format verbs match.
- **Documentation**: English at primary paths (`README.md`, `docs/*.md`), Simplified Chinese at `*.zh-CN.md`, cross-linked at the top of each file; release archives ship both `README.md` and `README.zh-CN.md`.

Language selection:

| Entry | Resolution order | Notes |
|---|---|---|
| Web UI | Browser `localStorage` (`owo-lang`) → `navigator.languages` match → `en` | Switchable in top-right user menu; writes `localStorage` and `owo-lang` cookie and reloads; Intl formatting uses browser's matching regional tag (e.g. `en-GB`) |
| HTTP API | `owo-lang` cookie → `Accept-Language` → panel default `i18n.Default()` | Error messages, operation history descriptions and alert lists respond in reader's language; alerts and emails store all languages with backward compatibility for older history |
| `owohostctl` / `owohost` | `OWOHOST_LANG` → `LC_ALL` / `LC_MESSAGES` / `LANG` → OS display language (Windows `GetUserDefaultUILanguage`) → `en` | Unknown locales (e.g. `C`, `fr_FR`) fall back to English |
| Alerts, email & daemon logs | `owohostctl config set language en\|zh-CN\|auto` (stored in Linux `OWOHOST_LANG` or Windows `config.json`) | `auto` follows the service's OS language for readerless notifications |

The performance threshold table keeps one row per metric while a row fits its card; narrower (container width below 50rem, not the window's), each metric becomes a small card like other tables (`.row-cards`): the name across the top, the fields side by side with their labels above.

## Components: Detection and Installation (FR-075)

| FR | Deliverable and acceptance | Modules | Verification |
|---|---|---|---|
| 075 | The panel checks for the programs its pages need. When one is missing, the page shows only how to install it; packages apt can install are installed by the privileged service after a confirmation and elevation. VMware Workstation is detected, never installed (its licence is accepted on the Broadcom support portal); without it the Linux services no longer restart in a loop and the panel keeps running. | agent (components), httpapi (components, admin), ctl (doctor), deploy/linux, Needs, main, Overview, Settings | Helper tests; API, sign-in, cross-site and elevation tests; doctor and unit-file tests; browser test `needs.mjs`; install acceptance on a Debian host without Workstation |

| Component | Detection | Used by | Install |
|---|---|---|---|
| `vmware` | The panel looks for the `-vmrest` program (Linux `vmrest`, Windows default install path) on every request, so Workstation installed later shows without a restart. Reported only with `-source vmware`. | Virtual machines, system images, virtual networks | Never. Links to Broadcom's download steps; after installing, run `owohostctl install` again. |
| `wireguard` | `wg`, `wg-quick` | WireGuard page | `wireguard-tools iptables qrencode` |
| `nftables` | `nft` | Firewall page (Linux) | `nftables` |
| `smartmontools` | `smartctl` | Drive health | `smartmontools` |

| Topic | Rule |
|---|---|
| Pages | A page whose component is missing shows only its title and the install card, none of its other controls; the card says what is missing, then lists "Used by" and "Packages" as facts (the style of the WireGuard interface facts), VMware as numbered steps, commands in the shared command style with a copy button; also when opened directly (VM sub-pages included). Pages installable from the panel stay in the sidebar; VMware and components without apt leave it. Without VMware the overview hides the VMware summary; Settings hides the vmrest account and VM folder cards and lists everything under "Components". |
| VMware reminder | VMware is optional, so "not installed" is neutral under "Components". The overview's notice has an "Ignore" button, kept per account (FR-078); "Components" then says the reminder is off and can turn it back on. The steps shown end with `owohostctl install` (VM folder, protection) and `owohostctl doctor` (vmrest account). Finding Workstation installed clears the choice for every account, so a later removal is reported again. |
| Install | Confirm first (listing the packages), then elevation (5 minutes); the helper runs `apt-get update` and `apt-get install -y --no-install-recommends <packages>`, and does nothing when already installed. Cockpit's install uses the same function. Only one package job runs at a time; another gets 409 `packagesBusy`. Each `apt-get` runs in a systemd unit of its own (`owohost-apt-<command>`, via `systemd-run`) without a time limit, so restarting or updating the helper never cuts dpkg off; after 15 minutes, or when the helper stops, the request answers `packagesBusy` and the job goes on. Without `systemd-run`, `apt-get` runs directly. Only accounts with manage rights on Host access get the button; others see the command. |
| Linux services | `owohost-vmrest` has `ConditionFileIsExecutable=/usr/bin/vmrest`; `owohost` only `Wants=` it; `stop-guests.sh` exits when vmrun is missing. Unit files are written only by `owohostctl install`, so installed hosts need it once more. |
| Install | Workstation is optional. Without it `owohostctl install` asks for no VM directory and no protected VM, and `owohost-guests` gets no `RequiresMountsFor`. Running `install` again after adding Workstation asks for them. |
| Health check | Without Workstation `owohostctl doctor` lists it as optional, for information only, says how to add it and skips vmrest and the protection check. The overall result is not affected. |

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/components` | `{"components":[{"id","installed","canInstall","packages"}]}`; readable by any signed-in account (the sidebar uses it). Only `vmware` when the helper is off, too old or on Windows. |
| `POST /api/v1/admin/components/{id}/install` | Host access manage rights and elevation; journaled (`admin`/`componentInstall`, detail is the component id). Unknown component 404 `notFound`, no apt 501 `noApt`, failure 502 `installFailed`. |
| Helper `GET /v1/components`, `POST /v1/components/{id}/install` | Linux `full` level only; components and packages are defined only in the helper. |

## IPv6: Listen Addresses and WireGuard (FR-076)

| FR | Deliverable and acceptance | Modules | Verification |
|---|---|---|---|
| 076 | The panel listens on one to four LAN addresses at once and never on a public one; `auto` is the LAN IPv4 address. WireGuard's endpoint is picked from this host's public IPv4/IPv6 and LAN addresses and the router's public IPv4 address, preselecting a public IPv4 address. WireGuard interfaces may add an IPv6 network beside the IPv4 one; a LAN gateway forwards, masquerades and guards IPv6 too | netcfg, ctl, cmd/owohost, httpapi (system, forwards, endpoints), Listen, hostadmin, agent (wireguard, gateway), WireGuard, WireGuardEndpoint | netcfg, ctl, settings and endpoint API tests; dual-stack model, adoption and gateway helper tests; `settings.mjs`, `wireguard.mjs`; public addresses refused at start-up on a dev host |

Listen addresses (the panel is for the LAN only, never reachable from the internet):

| Topic | Rule |
|---|---|
| Value | `-listen` (and `owohostctl config set listen`) is `auto` or 1–4 loopback or private LAN addresses (RFC 1918, IPv6 ULA) separated by commas. Public, unspecified (`0.0.0.0`, `::`), multicast and link-local addresses are refused at start-up, by `owohostctl` and by the settings page; a `listen.json` holding one is ignored. The first address makes the panel's links and URL; each address gets its own listener and certificate SAN, and one that cannot be opened is tried again every 5 seconds. While none of a Settings choice works, the panel answers on the command line's addresses; while this host has none of those, on `127.0.0.1`. A port in use at start-up is still an error. |
| `auto` | A LAN IPv4 address on a network card (or a bridge, bond or VLAN on one), else one of a network inside this host such as VMware's or Docker's, else `127.0.0.1`; of either kind the one the default route sends from comes first. Checked every 5 seconds: the panel moves at once when the first LAN address appears, otherwise after a different one has stayed for a minute, and never from the LAN back to a virtual network or `127.0.0.1`. Listeners, accepted host names and the certificate change in place; open connections stay. IPv6 is never chosen automatically: a LAN IPv6 address listens only when ticked. |
| Settings page | Lists the loopback and the LAN addresses on interfaces that are up (IPv6 addresses that change, such as privacy addresses, left out) in one list with thin separators: the address on top, the interface below in muted small text, the whole row clickable, ticked rows shaded; the legend says how many of at most how many are ticked; ticks up to four. The trial, keep and revert work as before for the whole set. Addresses the panel still waits for are named above the list (`waiting` in `GET /api/v1/settings/listen`). |
| Peers | Announce the first LAN address. Discovery itself is IPv4 broadcast. |

v0.11.0 briefly allowed public addresses and made `auto` prefer them; v0.11.1 takes that back.

WireGuard endpoint (`GET /api/v1/wireguard/endpoints`, Host access view):

| Topic | Rule |
|---|---|
| Choices | Public IPv4 addresses on this host's adapters; without one, the router's public IPv4 address, asked from the services dynamic DNS uses (`www.cloudflare.com/cdn-cgi/trace`, `api64.ipify.org`, over IPv4 only) and kept 10 minutes, or 30 seconds when none was found; public IPv6 addresses on the adapters (stable ones only); LAN IPv4 addresses; and "domain or other address" typed in. Answer: `{"choices":[{"address","public","interface","router"}],"default"}`. |
| Preselected | A public IPv4 address (an adapter's before the router's), else the LAN IPv4 address of the default route. A public IPv6 address is offered but never preselected. New interfaces and adoption fill it in once; settings keep the saved endpoint, and one not among the choices shows as typed. |
| Hints | The router's address says the router must forward the UDP port to this host; a public IPv6 address that clients need IPv6; a LAN address that only the LAN can connect. |

WireGuard IPv6 (dual stack; IPv4 stays required):

| Topic | Rule |
|---|---|
| Interface | Optional `address6`: a host address in a /48–/120 network that is not link-local or multicast, such as `fd42:8::1/64`. `Address = <v4>, <v6>` in the server file; default client routes add the IPv6 network (and the gateway's LAN IPv6 network). |
| Users | Each user also gets the lowest free IPv6 address; a manual `address6` must be free inside the network. `AllowedIPs = <v4>/32, <v6>/128` on the server, `Address = <v4>/32, <v6>/128` for the client. |
| Changing it | Settings may add, change or clear the IPv6 network, which restarts a running interface: users are renumbered into a new one (their configurations must be downloaded again), and a gateway's forwarding lines that the panel wrote are rewritten; lines written by hand stay. |
| Gateway | Optional `lanCidr6`. With an IPv6 network, `PostUp`/`PostDown` add `ip6tables` forwarding and masquerading; `99-wireguard.conf` adds `net/ipv6/conf/<lan>/accept_ra=2` (with slashes, since a VLAN device such as `enp3s0.100` has a dot in its name) before `net.ipv6.conf.all.forwarding=1`, because a host that forwards IPv6 otherwise ignores router advertisements and loses its own address and route. |
| Guard | The guard script repeats its rules with `ip6tables` whenever it is installed, also on IPv4-only interfaces (before, a host with a public IPv6 address left SSH/RDP open over IPv6). Allowed IPv6 sources: `fe80::/10`, `fc00::/7`, the tunnel's IPv6 network and the LAN IPv6 network. |
| Adoption | Files with one IPv4 and at most one IPv6 address, and users with one /32 and at most one /128, are adopted as they are. |
| Diagnose | Adds an IPv6 forwarding check when the interface has an IPv6 network. |

## WireGuard Client Tunnels (FR-077)

| FR | Deliverable and acceptance | Modules | Verification |
|---|---|---|---|
| 077 | The WireGuard page has a Server and a Client tab. On the client side this host connects to someone else's WireGuard server: import a client file (chosen or pasted) or fill one in, connect, disconnect, autostart, change, diagnose, delete; take over a hand-written client file. Only standard settings are accepted, so a file cannot run commands as root. A full tunnel that gets no handshake within 20 seconds disconnects again | hostadmin (wgclient), agent (wgclient, wireguard), httpapi (admin), WireGuard, WireGuardClient, wgParts | Parser and settings tests; helper tests with stand-in commands (import, refusal, full-tunnel check, restart on change, take-over, delete); journal and elevation test; `wireguard.mjs` |

| Topic | Rule |
|---|---|
| Records | `/var/lib/owohost-admin/wireguard-clients/<name>.json` (`0600`, root) holds the tunnel, private key included; `/etc/wireguard/<name>.conf` (`0600`) is written from it, the old file kept in the backups. Runs as `wg-quick@<name>` like a server interface. The private key never leaves the helper; the list shows this host's public key for the server's administrator. |
| Accepted settings | `[Interface]`: `PrivateKey`, `Address` (1–4, a bare address is one host), `DNS` (addresses or search domains, up to 8), `MTU` (576–9000), `ListenPort`. Exactly one `[Peer]`: `PublicKey`, `PresharedKey`, `Endpoint` (`host:port`, `[v6]:port`), `AllowedIPs` (1–64, masked), `PersistentKeepalive`. Anything else, `PostUp`, `PreUp`, `PostDown`, `PreDown`, `SaveConfig`, `Table` and `FwMark` included, is refused with `configKey` and the setting's name: those lines run as root. The file is always rewritten from the parsed settings, never copied. |
| Name | As for a server interface (1–15 of `[A-Za-z0-9_.-]`); it must not already exist in `/etc/wireguard`. A chosen file's name fills it in. |
| Routes | An address or `AllowedIPs` entry that is, or lies within, a network this host is connected to on another interface is refused with `networkTaken`: it would take the LAN away. Wider routes, `0.0.0.0/0` and its halves included, are fine, because the LAN's own route is more specific. Routes the tunnel already had are not checked again, and neither is a file being taken over. |
| Filling in | Without a private key the helper generates one and returns the public half once in a window. On a change, empty private and preshared keys keep the current ones; a new server key clears the preshared key. A connected tunnel restarts to take the change. |
| Connecting | `systemctl start`. A full tunnel (`AllowedIPs` with `0.0.0.0/0` or `::/0`) asks first: all internet traffic goes through it (LAN access to the panel stays, wg-quick keeps the main table's LAN routes), replies to inbound internet connections (this host's WireGuard server, port forwards) go into it, dynamic DNS reports the exit address. It then waits up to 20 s for a handshake (`wg show <name> latest-handshakes`), sending a keepalive meanwhile if none is configured; without one it stops the tunnel and answers `noHandshake`, or `noHandshakeStillUp` with the command to run when stopping fails. Split tunnels connect without asking or waiting. Autostart of a full tunnel asks first too. |
| Hand-written files | A file with no `ListenPort`, one `[Peer]` and an `Endpoint` is listed as a client, not a server interface. It can connect, disconnect and autostart; taking it over parses it like an import, so a file with script lines cannot be taken over and the list says why. |
| Status | Connected (handshake in the last 3 minutes), waiting for handshake, not connected; latest handshake and traffic seen from this host. Diagnose: running, server name resolves, recent handshake, `resolvconf` present when DNS is set; last 80 log lines. The page warns when a tunnel sets DNS and `resolvconf` is missing (wg-quick needs it). |
| Endpoints | `POST …/wireguard/clients` (settings) and `…/clients/import` `{"name","config"}` return `{"name","publicKey"}`; `PUT`, `DELETE …/clients/{name}`; `POST …/clients/{name}/service` `{"action":"start"\|"stop"\|"enable"\|"disable"}`; `POST …/clients/{name}/adopt`; `GET …/clients/{name}/diagnose`. `GET /api/v1/admin/wireguard` adds `clients` and `resolvconf`. Writes need elevation and are journaled by name only. |
| Page | Two tabs with counts above the cards. The client tab starts with a folded "Add a client tunnel" card: "Import a file" unfolds a form below the heading (file or paste), "Fill in" opens a window. Each tunnel is a card like a server interface: name, state and autostart; connect or disconnect; server, addresses, routed networks ("All traffic" for a full tunnel), DNS, latest handshake, traffic, this host's public key; then change, diagnose, autostart and delete (typing the name). Each tab has one solid button, the one that adds: "Create and start" on the server side, "Import" on the client side (shown while unfolded). Start, Connect, Add user and Take over on the cards are outlined; dialogs keep their own solid button. |

Not included: several peers in one client file, `Table`/`FwMark` policy routing, keeping inbound internet connections working beside a full tunnel.

## Levels and New-User Guide (FR-078)

| FR | Deliverable and acceptance | Modules | Verification |
|---|---|---|---|
| 078 | The first time an account signs in, the guide opens: choose how the panel looks, choose a level, follow an animated tour, check the state, then decide whether to see the advanced functions; every step can be skipped. Levels are Basic, Standard and Full; they decide which pages and actions the UI shows and never change permissions. Kept per account, switched in the user menu. Accounts in use before the upgrade keep seeing everything | guide, httpapi (guide, permissions), cmd/owohost (guide), tiers, Guide, Tour, main, Settings, VMDetail, VMPower, Inventory | Store, API, sign-in and cross-site tests; browser test `guide.mjs`; a walk-through on a real host by someone new to the panel |

Code says `tier` (`basic`, `standard`, `full`) to keep it apart from the permission `Level`; the UI says "level".

| Topic | Rule |
|---|---|
| Not a permission | A level only hides things in the frontend; the server still decides by permission groups alone. The UI says so, and a level never counts as protection. |
| Pages | Every page registers a `tier` in `main.tsx`. Basic: overview, devices, alerts, health, virtual machines, operations, settings, update. Standard adds processes, logs, images, schedules, nodes, lighting, cleanup, CLI reference, backups. The rest is Full. Creating and editing a VM start at Standard. |
| Actions | At Basic a VM offers power on, shut down, resume, restart and console only. The sign-in entry, listen address and port, and vmrest account in Settings are the "Danger zone", shown at Full only. |
| Appearance | The first step offers the language, the appearance and the two interface styles (FR-082) with a small picture each; a choice applies at once. The language is left out when the guide is opened again from the menu, as changing it loads the page anew. |
| After the update | Accounts that finished the guide before the interface styles existed get one notice, "The panel has a new design" (`LookNews`): what moved, both styles to try there, and where to switch later. Closing it, or finishing the guide, sets `lookSeen`; it belongs to the account, so other browsers do not repeat it. |
| Choosing | Each level lists what it offers and what it cannot do, without demo accounts. Functions the account may not use or the host does not have are left out, and so is a level that would add nothing. |
| Pages above the level | Opened directly, they first explain their use, what can go wrong and how to undo it, then offer "show this page only" (for as long as the panel stays open) or a change of level. The foot of the sidebar says how many functions are not shown. |
| Functions in use | Schedules, WireGuard, firewall, port forwarding and dynamic DNS with something set up also show at lower levels, tagged "in use" and view only, so nobody misses that they are active. |
| Tour | A light and a pointer glide to the real place in the UI, with a card beside it. The tour only turns pages and never clicks or submits; it covers only what the account may use and the host has; without VMware the texts speak of the host alone. Arrow keys move between steps, Escape skips; with reduced motion it jumps instead of gliding. |
| Afterwards | Checks the VM connection, alert channels, protection of important VMs and updates, then asks whether to go on. The advanced tour shows every page for its duration; the account's level stays. |
| When it opens | At most once per sign-in while `done` is false, and not during a listen-address trial. Skipping the first two steps uses Standard and counts as done; so does skipping the tour. |
| Storage | `guide.json` in the data dir (0600): `{"schemaVersion":1,"accounts":{"<user>":{"tier","done","ignoreVmware","lookSeen"}}}`; `ignoreVmware` (FR-075) and `lookSeen` are left out when false. When it is first created, accounts with a successful sign-in in the journal and users in permission groups are recorded as Full and done; later accounts start as Standard and not done. |
| Endpoints | `GET`, `PUT /api/v1/guide`, `{"schemaVersion":1,"tier","done","ignoreVmware","lookSeen"}`; `PUT` changes only the fields it is sent. Only for the signed-in account itself; any signed-in account may use it, writes are cross-site protected, need no elevation and are not journaled. Errors `invalid`, `saveFailed`. |

## Internal DNS (FR-079)

Status: implemented 2026-12-22; acceptance on a host with real clients is open.

| FR | Deliverable and acceptance | Modules | Verification |
|---|---|---|---|
| 079 | Names kept in the panel resolve on every device connected to this host's WireGuard server, so the hosts file no longer has to be edited on each computer: add, change, disable, delete and import records, one name or a name with everything below it; other names go to the upstream servers. Answers only on the chosen WireGuard interfaces, never on a public or LAN address. A failed change goes back to the previous configuration, and an outage raises an alert. Linux only | hostadmin (dns), agent (dns, firewall, components), firewall, httpapi (admin), alert, DNS page, WireGuard, tiers | Model and rendering tests; helper tests with stand-in commands (apply, roll back, port taken, firewall refresh); journal, sign-in, cross-site and elevation tests; browser test `dns.mjs`; acceptance on a test host with real clients |

DNS turns a name into an address and knows nothing about ports: `git.home.arpa` can lead to `192.168.0.20`, but a service on port 3000 is still opened as `git.home.arpa:3000`. Opening it without the port needs a reverse proxy, which is a later requirement of its own.

### Decisions

| Decision | Rationale |
|---|---|
| dnsmasq, run by the helper | Fits the existing component install and root helper. A resolver inside the panel would need rights to port 53, which the panel's user does not have, and would stop with every panel restart. AdGuard Home and Pi-hole bring their own web page and accounts. |
| Package `dnsmasq-base`, not `dnsmasq` | It holds only the program. `dnsmasq` also starts a system-wide service that competes for port 53. |
| Own service `owohost-dns` with its own file | Leaves `/etc/dnsmasq.conf`, `/etc/dnsmasq.d` and the dnsmasq instances of libvirt and others alone. |
| Only on WireGuard interfaces | Matches the purpose and cannot become an open resolver. Serving the LAN also means changing the router's DHCP, so it is left out for now. |
| `home.arpa` as the default suffix | Reserved for home networks (RFC 8375). `.local` belongs to mDNS and is refused. |

### Rules

| Topic | Rule |
|---|---|
| Interfaces | One or more server interfaces the panel manages (created or adopted). Hand-written ones must be taken over first; client tunnels are not offered. Deleting an interface takes it out of the DNS settings; without any left, the service stops. |
| Suffix | One, `home.arpa` by default. Names below it that have no record answer "does not exist" and never leave the host. With a domain of one's own, use a part of it such as `home.example.com`: public names below the suffix can no longer be reached through the tunnel. Changing the suffix renames the records below it. |
| Upstream | 1–4 IP addresses. Filled in from the interface's current client DNS, for a gateway the router, so everything else resolves as before; otherwise from the host's own name servers. Loopback, unspecified, multicast and this host's own addresses are refused, because they would loop. |
| Records | Up to 300. Full name (ASCII, unique; a name without a dot gets the suffix), an IPv4 or IPv6 address or both, "also everything below it", comment up to 60 characters, enabled. Loopback, unspecified, multicast and link-local addresses are refused. The record for the exact name wins over the one of a name above it. |
| Groups | A name of up to 30 characters that a record carries, so a group exists as long as it has records and each record is in one at most. Groups only order the page; answers do not depend on them. A change that leaves `dns.conf` as it was (groups, notes) is saved without restarting the service. |
| Names outside the suffix | Allowed, as in a hosts file; the page marks them "replaces a public name". The missing address family answers empty instead of the public address, otherwise devices would go to the public server over IPv6. Without "everything below it", names below still go upstream. |
| Import | Paste hosts lines. The page shows what it will add and leaves out loopback lines, comments and names that already exist. All of them are added or none. |
| Reachability | A record whose address is outside the interface's client routes is marked "No route"; without a LAN gateway the same goes for LAN addresses other than this host's. |
| Panel's own name | The panel refuses unknown host names, so a record that points to this host shows `sudo owohostctl config host add <name>`. |
| This host | Its own name resolution does not change. |
| Query log | None is kept. |

### Clients

The settings have "Write it into the client configurations" per interface, ticked when the interface is added. It sets the interface's client DNS to the server's IPv4 tunnel address and, when no client route covers that address, adds it as a `/32`. Whether it is on is read from the interface, so a DNS server typed on the WireGuard page counts too. Unticking it puts the upstream servers back.

- Configurations already on devices do not change. The page lists the interface's users, links to their configuration and QR code, and shows the one line to edit (`DNS = 10.8.0.1`) for users whose private key the panel does not have.
- No second DNS server is written: devices ask either one, so names would work only sometimes.
- Turning DNS off, or removing an interface from it, asks first: devices that still use it cannot resolve any name while connected until their configuration is changed.
- Secure DNS with a chosen provider in a browser, or Private DNS with a host name on Android, goes around it; the page says so. `use-application-dns.net` answers "does not exist", which tells Firefox not to turn on its own secure DNS by default.

### Applying a change

Settings and records are kept in `/var/lib/owohost-admin/dns.json` (`0600`); `dns.conf` beside it is written from them. The service is `owohost-dns.service`, running `/usr/sbin/dnsmasq --keep-in-foreground --conf-file=/var/lib/owohost-admin/dns.conf --pid-file=`; it needs dnsmasq 2.86 or later for `/*.name/`. dnsmasq opens port 53 as root and then changes to its own user.

1. Look for another program that holds port 53 on all addresses or on the tunnel address; refuse with `dnsPortTaken` and its name.
2. Write the new file beside the old one and check it with `dnsmasq --test`.
3. Replace the file, restart the service and ask it for one of its records (without records, a made-up name below the suffix must answer "does not exist").
4. If a step fails, put the old file back, restart, and return `dnsFailed` with dnsmasq's message.
5. Refresh the firewall's reserved inlets.

An interface that is stopped is not an error: dnsmasq waits and answers once it is up. A restart takes the cache with it and nothing else. Uninstalling the panel leaves DNS running, like WireGuard and the firewall, so connected devices keep working.

| Setting | Lines in `dns.conf` |
|---|---|
| Always | `no-resolv`, `no-hosts`, `bind-dynamic`, `except-interface=lo`, `address=/use-application-dns.net/` |
| Interface, upstream, suffix | `interface=wg0`, `server=192.168.0.1`, `local=/home.arpa/` |
| One name | `host-record=git.home.arpa,192.168.0.21`, `local=/git.home.arpa/` |
| A name and everything below it | `address=/nas.home.arpa/192.168.0.20`, `local=/nas.home.arpa/` |
| One name outside the suffix | also `server=/*.www.example.com/#`, so names below it still go upstream |
| One name below a record with everything below it | also `address=/*.x.nas.home.arpa/192.168.0.20` and `local=/*.x.nas.home.arpa/`, so names below it keep the outer record's address |

### Firewall

Reserved inlets gain an optional interface. While DNS is on, UDP and TCP 53 are reserved on its WireGuard interfaces only (`iifname "wg0" udp dport 53 accept`); a rule without the interface would open the port on every adapter. A deny rule for port 53 still wins and is reported by the check, as are `ufw` and `firewalld`.

The refresh in step 5 is shared: a new panel port and creating, adopting, deleting or changing the port of a WireGuard interface call it too. During a firewall trial both the rules on trial and the confirmed ones get the new inlets.

### Check and alerts

The check covers: service running, an answer on each interface, each upstream answers, client DNS and routes, firewall, plus the last 80 log lines of the service. A name can be typed in to see what clients get and whether it comes from a record or from upstream. The check asks from this host, so it cannot prove that a client gets through.

The panel asks the helper once a minute while DNS is on. After 2 minutes without an answer it raises a critical alert "Internal DNS does not answer" (`dns:service`); when only the upstream fails, a warning (`dns:upstream`). Both resolve by themselves.

### Endpoints

"Host access" permission; writes need elevation and are journaled.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/admin/dns` | `{"installed","enabled","active","interfaces":[{"name","address","clientDns"}],"suffix","upstreams","records","health"}` |
| `PUT …/dns` | `{"enabled","interfaces":[{"name","clientDns"}],"suffix","upstreams"}` |
| `POST …/dns/records` | `{"records":[{"name","address","address6","below","comment","group","enabled"}]}`, one or an import |
| `PUT`, `DELETE …/dns/records/{name}` | Change or delete one record; its full name identifies it |
| `POST …/dns/groups` | `{"name","names"}`: a new group made of these records |
| `PUT`, `DELETE …/dns/groups/{name}` | Change: `name` renames it, `names` lists exactly the records in it, `enabled` turns all of them on or off; what is left out stays. Delete dissolves it and keeps the records |
| `GET …/dns/diagnose` | `{"checks":[{"id","ok","detail"}],"logs"}`; with `?name=` only `{"lookup":{"name","addresses","source","record"}}`, source `record`, `suffix`, `upstream` or empty |

Turning off takes `{"enabled":false}` alone and keeps the settings. Errors: `notInstalled`, `dnsPortTaken`, `suffix`, `upstream`, `interface`, `name`, `address`, `comment`, `duplicate`, `tooMany`, `notFound`, `group`, `groupExists`, `groupEmpty`, `groupGone`, `dnsFailed`. Journal actions: `dnsSettings`, `dnsRecordAdd`, `dnsRecordChange`, `dnsRecordDelete`, `dnsGroupAdd`, `dnsGroupChange`, `dnsGroupDelete`, with the names as detail. The helper reports the feature `dns` on Linux at the `full` level.

### Page

"Internal DNS" (`/dns`) in the "Network" group, after WireGuard; level Full, shown as "in use" at lower levels once it is on. Without dnsmasq it shows the install card (component `dnsmasq`, package `dnsmasq-base`); without a managed WireGuard interface, a link to the WireGuard page.

The top card shows state, interfaces with their DNS address, suffix and upstream, with "Settings", "Set up devices" (the users to update), "Diagnostics and logs", "Turn off" and a field to look up a name. Below it is the names table: name, address, scope, state, notes, actions; search, "Import hosts" and the page's one solid button, "Add name" (while DNS is off it is "Turn on internal DNS"). Adding, changing, importing and settings open in dialogs; deleting asks first. Narrow screens show the records as cards.

Once a record has a group, the table is split by group, in order of name, with "No group" last; without groups it stays flat. A group's heading looks like the one in the machine list: it folds (remembered in the browser; a search opens what it finds) and has "Edit" (name and members), "Turn all on", "Turn all off" and "Ungroup", which asks first. "New group" picks from the existing records.

### Verified so far

2026-12-22, dnsmasq 2.92 in an isolated network namespace on a Linux development machine with stand-in interfaces: every line in the table above, exact name before the name above it, empty answers for the missing address family, UDP and TCP, no answer on another adapter's address, starting before the interface exists, answering again after it was deleted and created anew, and refusing to start when port 53 is taken on all addresses. The same day the helper itself ran there with real dnsmasq, `ss` and nftables under default deny, asked from the other end of the link: names, names below, a replaced public name and upstream names over UDP and TCP, port 53 closed on the LAN side, `dnsPortTaken`, 300 records, and the previous records back after a failed change. Not yet tried: the systemd service with the change of user, Debian's older dnsmasq, and real WireGuard clients.

Not included: reverse proxy and certificates for internal services, serving the LAN, different answers per user, ad blocking, other record types (CNAME, MX, TXT, SRV), DNSSEC checks, encrypted upstream, Windows hosts.

## Arranging the Overview (FR-083)

Each account arranges its own overview. An account that never does sees it as before.

| No. | Requirement | Modules | Verification |
|---|---|---|---|
| FR-083 | The overview's cards can be added, removed, moved, resized and reset, saved per account; five cards act directly: VM power, port forwards, Wake-on-LAN, services, lights; five more only show state: alerts, coming tasks, recent operations, WireGuard, nodes | overview, httpapi (overview, permissions), Overview, OverviewCards, OverviewEdit, QuickCards, ViewCards, overviewLayout, schedule | Go unit and API tests; `arrange.mjs`: mouse, touch, keyboard, picker, confirmation before removing, saving per account, the actions of the five cards, the content and empty states of the view-only ones, widths and axe; `access.mjs`: an ordinary account is offered only what it may use |

| Aspect | Rule |
|---|---|
| Cards | Key figures, last 5 minutes, network, storage, VM summary, running VMs' usage, virtual machines, Wake-on-LAN, port forwards, services, lights, alerts, coming tasks, recent operations, WireGuard, nodes; registered in `kinds` in `overviewLayout.ts`, one of each at most. "Needs attention" always stays on top and cannot be removed |
| What is offered | A card is neither shown nor offered when the account may not use it, its level leaves the page out or the host lacks the function; its saved place is kept for when it returns. Needed: VMs operate for VM power; VMs manage for Wake-on-LAN; host access manage for forwards and lights; monitor operate and the privileged helper for services. View-only cards follow their page: who can open it can place the card; WireGuard must also be installed |
| View-only cards | They read the endpoints of their page and link to it beside the title. Alerts lists the active ones, or names the latest when there are none. Tasks are sorted by their next start, with "Today" and "Tomorrow" by the host's calendar; without VMware only those that wake other machines are listed. Recent operations shows 8 and marks only what did not succeed. When no new data can be read, the last known state stays with a note |
| Widths | Narrow, half and full on a grid of 6 columns (2, 3, 6). The last card of a row takes what is left. Below 66 rem of content, narrow and half take half a row and charts a full one; below 44 rem there is one column and no width buttons |
| Editing | "Edit view" starts it; the cards' own controls rest. Click to pick up and click to put down, or drag. On a card means swap (a new card takes the place and the rest move back), at its edge or in a gap means in between: beside each other between two cards of a row, or above the next row, with a line marking the place; next to where it already is means back. The card in the hand and the one to be swapped shake; the bar at the bottom says in words what will happen. Keyboard: "Pick up", arrows to choose, Enter to place, Esc to put back, and buttons to move a card back or forth by one. With a card in the hand a right-click does the same as Esc: a new card is let go, one from the page returns to its place; a long press on a touch screen does not count |
| Picker | A blurred veil fades in over the page and a lamp lights the chosen card while the others are dimmed. Jump by the sidebar's groups, filter by typing, drag sideways, or use the arrows and Enter. Cards already on the page have a dashed frame and say so; they can be seen but not chosen. Opening, filtering and jumping light a card that can still be added first |
| Saving | Only "Done" saves; "Cancel" drops everything, and a failed save stays in editing. Removing asks first. A layout equal to the default is saved as none, so it follows later changes of the default. When the layout cannot be read, the default is shown and cannot be edited |
| Actions | Same confirmations, passwords and protection as on the original pages, through the same endpoints; the server checks permissions as always |
| Motion | With reduced motion nothing shakes or glides; outlines and text stay. With reduced transparency, or glass turned off, the veil does not blur |

Storage: `overview.json` in the data dir (0600), `{"schemaVersion":1,"accounts":{"<user>":{"widgets":[{"id","size"}],"devices":[{"name","mac"}]}}}`. `size` is `narrow`, `half` or `full`; at most 40 cards and 50 devices. A damaged file is renamed and kept, and everyone starts from the default.

| Endpoint | Content |
|---|---|
| `GET /api/v1/overview` | `{"schemaVersion":1,"widgets":null or […],"devices":[…]}`; `null` means the default layout |
| `PUT /api/v1/overview/layout` | `{"widgets":null or […]}`; an empty list is an empty page |
| `PUT /api/v1/overview/devices` | `{"devices":[…]}`; MAC addresses are normalised to lower case with colons |

Only for the signed-in account itself; any signed-in account may use it, protected against cross-site requests, without the password again and without a journal entry. Error codes `invalid`, `saveFailed`.

## Syncing the Overview (FR-084)

| No. | Requirement | Modules | Verification |
|---|---|---|---|
| FR-084 | An administrator keeps the overview the same on paired panels (FR-070), automatically or by copying once; appearance and devices to wake are optional; cards this host cannot show are listed with what is missing | overview (sync), peer, httpapi (overview, peers, permissions), OverviewSync, lookSync, Overview | `sync_test.go`: last change, clocks, optional parts, undo, ends of a link; `overview_sync_test.go`: two TLS panels, refusals, strangers, nonsense, older panel; `sync.mjs`: two real panels in the browser |

| Aspect | Rule |
|---|---|
| Who | Super administrators only. An account of exactly the same name on the other host counts as the same person. Every request checks that it exists there and is an administrator; if not, nothing is transferred and the panel says so. A peer can therefore read and replace the overview of such an account, and nothing else |
| Where | "Edit view" → "Sync"; the button shows once a panel is paired |
| Automatic | Switched on at one end, it counts for both; switched off at either end, both keep what they have. A change goes out at once, and the panels compare every 30 s and when the overview opens. A panel that was away catches up |
| Once | "Copy from" and "Copy to" transfer the current state and leave no link |
| What | Layout always. Appearance (theme, interface style, language, chosen adapter) on by default, devices to wake off by default, each with its own checkbox |
| First time | If layouts or appearances differ, the panel asks whose to keep, with the time of the last change. Device lists are joined by MAC address when their syncing starts and when copying |
| Conflicts | Each part carries the time of its last change; the later one wins. A change is always dated after the one it replaces, so a clock that is ahead does not freeze the page. A request with a time more than 10 minutes ahead of this host is refused as a whole (`clockAhead`), and the page says to set the clocks; such a time already saved counts as now when it is read, and is saved so |
| Undo | The layout and the devices to wake that another panel's replaced last are each kept once and can be brought back; linked panels follow. What was replaced together comes back together; otherwise the latest first, and another click brings back the one before |
| Appearance | Belongs to the browser otherwise. While it is synced, all browsers of the account follow it: `owo-look-at` holds the time of the look a browser has. An adapter chosen elsewhere counts only where this host has one of that name |
| Missing | While a layout is synced or came from another panel, the overview lists its cards that cannot be shown by reason: VMware Workstation or WireGuard not installed, host access management off, left out by the account's level, not permitted. "Got it" hides the list until it changes; places are kept |

`overview.json` additionally holds per account `look`, `changed` (`widgets`, `devices`, `look`), `links` (`{"<peer id>":{"look","devices"}}`), `previous`, `previousDevices` and `from`. Links to panels no longer paired are dropped.

| Endpoint | Content |
|---|---|
| `GET /api/v1/overview` | Also `look`, `lookAt`, `from`; for administrators with a paired panel `nodes` (`id`, `name`, `online`, `auto`, `look`, `devices`, `problem`, `at`) and `previous` (`from`, `at`, and what undoing covers: `layout`, `devices`) |
| `PUT /api/v1/overview/look` | `{"theme","style","lang","adapter"}`; any signed-in account, its own |
| `POST /api/v1/overview/sync` | Exchanges now, for at most 4 s |
| `PUT /api/v1/overview/sync/{id}` | `{"look","devices","use":"" or "mine" or "theirs"}`; without `use`, 409 `differs` with `mineAt`, `theirsAt` |
| `DELETE /api/v1/overview/sync/{id}` | Ends it on both panels; one that is away learns it at its next exchange |
| `POST /api/v1/overview/sync/{id}` | `{"look","devices","to"}`: copies once, to the node if `to` |
| `POST /api/v1/overview/undo` | Brings back the layout, the devices or both, whichever was replaced last |
| `POST /peer/v1/overview` | `{"op","account","link","parts"}` with `op` `read`, `link`, `exchange`, `copy` or `unlink`; answers with the parts of the page. Each panel may ask 60 times at once, then twice a second; `link`, `copy` and `unlink`, which the operation history records, 30 times at once, then once every 20 s; beyond that 429 `tooFast` |

Error codes: `noAccount`, `notLinked`, `outdated` (the other panel answers 404), `unreached`, `notFound`, `syncInvalid`, `clockAhead`, `tooFast`, `differs`, `saveFailed`. Switching on and off and copying are in the operation history of both panels; regular exchanges are not. No password is asked again, as nothing on the host changes.

## Unattended Windows 11 (FR-080)

Windows 11 Setup requires TPM 2.0. Workstation adds a virtual TPM only in its window and only to an encrypted VM, which a host without a desktop cannot do. The panel therefore installs Windows 11 without a TPM, after the user has seen what that costs.

| No. | Requirement | Modules | Verification |
|---|---|---|---|
| FR-080 | Create a Windows 11 VM and install it unattended without a TPM; the wizard lists what is affected first and goes on only after the user accepts it | winsetup, manage, vmx, vnc, NewVM, Windows11 | Go tests (image written by Windows, fuzzing), browser test, throwaway VM; a full installation on a test VM |

### Flow

1. **Basics**: choosing Windows 11 shows the effects (updates, feature upgrades, BitLocker, Windows Hello, policies and anti-cheat) and a box to tick. Firmware is UEFI only.
2. **Hardware**: at least 2 vCPUs, 4096 MiB and 64 GiB, as Setup requires.
3. **Image**: the panel reads the editions in the chosen ISO. The user picks automatic or by hand; automatic asks for an edition and a user name.
4. **Review**: shows the choice and says that starting accepts Microsoft's licence terms. The button reads "Create and install".
5. The panel creates the VM, powers it on, passes "Press any key to boot from CD" and opens the console page.

By hand only creates the VM. It is the way to go for users who add a TPM in Workstation before installing.

### Rules

| Topic | Design |
|---|---|
| Reading the image | `sources/install.wim` or `install.esd` is found in the ISO's UDF file system; only the WIM's XML description is read. Needs x64, client, build 22000 or later. Images are uploads, so every length is checked and the reader is fuzzed. |
| Answer file | `autounattend.xml` on a small ISO, `owohost-setup.iso`, in the VM's folder, attached as a second drive; Setup finds it by itself. Language comes from the image. |
| Checks skipped | Only the TPM (`LabConfig\BypassTPMCheck`). Secure Boot is on, as it needs no TPM. |
| No accidental wipe | The disc stays attached. Its first command shuts Setup down when a disk already holds Windows, so booting the CD again erases nothing. Should the shutdown fail, it waits for ever instead of going on. |
| Account | One local administrator without a password, so the disc holds no secret. Windows refuses remote sign-in for it until a password is set. |
| Edition | Chosen by its index in the image. An empty product key keeps Setup from asking for one; the user activates Windows afterwards. |
| "Press any key" | After power-on the panel signs in to the VM's console (VNC on 127.0.0.1) and presses the letter x once a second, 25 times. Not Enter: on a fast host that could reach the Cancel button of Setup. |
| Timer | Every new VM gets `hpet0.present`, as in Workstation. Without it Windows 11 often hangs while starting on hosts that run Hyper-V. |
| Disk | New Windows 11 VMs get an NVMe disk, as in Workstation; Windows has the driver. |
| Clone, delete | A clone is detached from the answer disc; deleting the VM deletes it. |

The server checks the same rules: `limitsNotAccepted` without the user's acceptance, `notWindows11` for another image, `invalidSpec` otherwise.

| Endpoint | Purpose |
|---|---|
| `GET /api/v1/images/{name}/windows` | `editions` (`index`, `name`, `id`), `language`, `build`; 422 `notWindows11`. Needs "manage" on virtual machines |
| `POST /api/v1/vms` | Also `acknowledged` (required for Windows 11) and `windows` (`edition`, `user`) for an unattended installation; the answer has `startError` when the VM was created but not powered on |

Not done: storing a password for encrypted VMs. `vmrun -vp` would show it in the process list, vmrest cannot pass one, and the TPM would still have to be added in the window.


## Deployment and Management Tool: owohostctl

Status: implemented. Tested end-to-end from install to uninstall on a Windows dev box; Linux has unit tests, Debian validation open. On 2026-12-11 binaries were uploaded to the production host and rehearsed with `DRY_RUN`; install requires root and has not yet run.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 025 | `owohostctl`: install, start, stop, restart, status, logs, config, password, update, rollback, doctor, uninstall; interactive menu with no args. One binary each for Linux and Windows | cmd/owohostctl, internal/ctl | Unit tests; real Windows install-to-uninstall |

Decision: CLI tool rather than web UI, because management is needed most when the panel is down.

| OS | Design |
|---|---|
| Windows | Installs per-user under `%LOCALAPPDATA%\OwOHost` (`bin`, `data`, `logs`, `config.json`), **no administrator rights needed**. A hidden scheduled task runs `owohostctl run-panel` at user logon as a lightweight supervisor: launches and watches `owohost` (and optional `vmrest`), restarting on crash with 2, 4, 8… up to 60 s backoff and logging to `logs\owohost.log` (5 MiB rotation, 1 backup). Child processes sit in a Job Object so exiting the supervisor always terminates children without leaving port-holding orphans. |
| Linux | Uses the systemd units from `deploy/linux`. `install` extracts embedded `install.sh` and unit files to a temp dir, runs them, writes `/etc/owohost/env`, then restarts the panel if it was running; manages via `systemctl`/`journalctl`; requires root. |
| Config | Windows stores `config.json` and DPAPI-encrypts vmrest password into `config.secret` (decryptable only by the same Windows user); Linux updates `/etc/owohost/env` preserving comments and foreign keys at mode `0600`. Values are quoted so that systemd and `owohostctl` read back the same text; for a repeated key both use the last. |
| Scheduled task | Defined via XML logon trigger created by the current user without elevation; task passes `-root` without relying on env vars. Priority 5: the default 7 would run the panel and vmrest below normal. |
| Autostart | `owohostctl autostart on\|off\|status`, enabled by default on install (`-autostart=false` disables); a reinstall keeps the earlier choice unless `-autostart` is given. Linux toggles `systemctl enable\|disable` on `owohost` and `owohost-vmrest`, never touching `owohost-guests` (host shutdown hook is independent); Windows enables/disables the logon task (boot triggers need admin, so unattended start requires Windows auto-logon). State read from systemd and task XML `<Enabled>`. |
| Status | Windows checks supervisor PID file + process image name instead of parsing localized `schtasks` output; `status` also probes the panel and notes whether sign-in is required. |
| Update | When supervised, `owohost` exits with code 75 after self-updating so the supervisor restarts it after its shortest pause (2 s) without spawning a detached process (`OWOHOST_SUPERVISED=1`). |

Security constraints:

- Stopping Linux `owohost-guests` shuts down all running VMs, so `uninstall` only disables it and never runs `stop`; stopping or restarting the panel touches only `owohost`. Covered by tests.
- vmrest password is never passed on the command line: read from env var or interactive prompt, hidden in `config`.
- Listen LAN address, source and port are validated before writing; invalid values are rejected.
- `uninstall` keeps data by default; `-purge` removes secrets, logs and notes after confirmation (`-yes` in scripts).
- On Linux `-purge` also deletes `/var/lib/owohost-admin` (SSH certificate authority key, WireGuard records) and says so before asking; without it the output says the folder stays. `firewall.nft` and `dns.conf` in it stay while `owohost-firewall` and `owohost-dns` are installed, because those services read them at boot. `/etc/wireguard` is never deleted.
- On Windows `uninstall` also removes the `OwOHostAdmin` service and its program, and with `-purge` its records. That needs administrator rights; without them it refuses before removing anything. The firewall rules stay, as on Linux. The running `owohostctl.exe` cannot be deleted, so it is moved to the temporary folder first.
- `install` starts a new panel; in a terminal it asks first. A panel that was stopped before a scripted reinstall stays stopped.

Out of scope: Windows system service (needs admin and service account cannot see user-session VMs), pre-login Windows autostart, self-updating `owohostctl` from GitHub.

## Alerts

Status: implemented. Verified end-to-end on Windows dev box from simulated unexpected VM stop to webhook delivery, recovery and test alert; channels not yet configured on Debian production host.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 026 | Notify only on state transitions: unexpected VM stop, inventory unreadable, drive almost full, repeated login failures, new version; push via webhook; page shows active alerts, channel status and history | alert, httpapi, Alerts | Unit tests, browser E2E (local receiver) |

Rules evaluate every 5 s (aligned with inventory) and fire only on raise and resolve, never repeating unchanged states.

| Rule | Trigger | Severity | Recovery |
|---|---|---|---|
| Unexpected VM stop | Running last round, not running now, and the panel did nothing within 10 min that explains it: a power action, also one it stopped waiting for, or reverting a snapshot. An unread power state is not a stop, and while the panel works on the VM the check waits | Critical for protected VMs, Warning otherwise | Back to running, or gone from the inventory |
| Inventory unreadable | vmrest offline, cert, auth, request or parse error for 2 continuous minutes | Critical | Inventory readable again, or Workstation removed |
| Drive almost full | Volume used ≥ its threshold, 90% by default | As set, Warning by default | Drops 5 points below the threshold, or is no longer mounted |
| Performance threshold | A reading stays at or above its threshold for the set time, see below | As set | Percentages 5 points below, others below 90% of the threshold; also when turned off or the VM stops |
| Repeated login failures | ≥ 5 wrong passwords or rate-limits in 10 min, listing source IPs | Warning | No new failures for 30 min |
| New version | Installable newer release detected, once per version | Info | Updated |

Details:

- On startup or before first inventory, records initial state without alerting so restarts do not fire on already-off VMs.
- Powering off manually inside Workstation counts as unexpected because the panel only knows it did not initiate it; operate via the panel or expect the alert.
- A host without VMware Workstation is a normal setup: when the `vmrest` program is missing and vmrest is expected on this host, the inventory rule stays quiet. Installed but unreachable still alerts.
- VM states are not evaluated while inventory is disconnected to avoid false stop alerts.
- Stops shorter than the 5 s poll interval (off and back on within 5 s) are not observed.

Channels are one or more webhooks written `format=url` (default format `json`): `json` (generic), `text` (plain text, e.g. ntfy), `wecom` and `dingtalk` (both `msgtype: text`), `feishu`, `slack`, `discord`. First line is `OwO! Host Alert` (`OwO! Host 告警` in Chinese; configure DingTalk custom keyword to match). Messages go through a queue of up to 100 on a goroutine of their own, so a dead channel delays neither the rules nor the lights and the buzzer, which are told first; what does not fit counts as failed. The history shows an event at once, as being sent until the channels have been tried. Each channel retries 3 times on failure (1, 3, 5 s backoff); HTTP 200 responses carrying error codes (WeCom, Feishu) count as failures.

Security (webhook URLs embed secrets):

- Passed only via `OWOHOST_ALERT_WEBHOOKS` env var (whitespace-separated), never CLI flags (visible in process listings).
- Linux stores in `/etc/owohost/env` (root-only); Windows DPAPI-encrypts alongside vmrest password.
- Pages, logs and errors show only format and hostname, never full URL or path.
- "Send test" is restricted to authenticated admins since it makes the server issue outbound requests.
- Email differs from webhooks: webhook URLs live in env vars while SMTP settings live in the panel UI.

### Performance Thresholds

The card on the Alerts page sets one rule per reading: on or off, value, duration (0–3600 s) and severity. Only the host's disk rule is on by default, so an upgrade raises no new alerts.

| Scope | Readings |
|---|---|
| Host | CPU, memory and any mounted volume in percent; upload and download of the busiest network card in MiB/s |
| Each VM | CPU and memory in percent; space of its files in GiB; upload and download in packets per second, the only unit VMware counts |

`GET` and `PUT /api/v1/alerts/thresholds` read and replace the whole document (`{"schemaVersion","host","vms"}`, each rule `{"enabled","value","duration","severity"}`), stored in `thresholds.json`. Reading needs "View" and changing "Manage" on the system section; changes go to the operation history.

### Email (SMTP)

Configured in "Email notifications (SMTP)" on Settings without editing files or env vars:

| Item | Notes |
|---|---|
| Settings | Host, port, encryption, username, password/app-password, sender, recipients (max 10), enabled; built-in presets for QQ, 163, Gmail, Outlook / Microsoft 365 and Alibaba Mail (filling host, port, encryption and hinting app/auth password). |
| Test email | "Send test email" uses the **form's current values** without saving first; empty password reuses saved password while host, port, encryption and username are the saved ones. Throttled to once per 3 s. A server may send up to 1 MiB for one message; more ends the connection, and the message says it does not answer like a mail server. |
| Storage | `email.json` (`0600`) in data dir; password DPAPI-encrypted on Windows, file permissions on Linux. **Write-only password**: API returns only whether set; saving empty keeps existing, with an explicit Clear option. A saved password belongs to its host, port, encryption and username: after changing any of them, both saving and testing need it typed again (`passwordNeeded`), and the form says so next to the field. |
| Permission | Modifying and sending test require "System" Manage permission since the server connects to the entered host. Both write operation history with the server and port, without the password. |
| Encryption | `STARTTLS`: **refuses to send** if server lacks STARTTLS (never downgrades to plaintext); `SSL/TLS`: implicit TLS; `None`: allowed only without auth or to a loopback relay. Certificates are always verified including hostname. |
| Auth methods | `PLAIN`, `LOGIN`, `CRAM-MD5`, chosen in server-advertised order. |
| Message format | UTF-8, base64 body, RFC 2047 subject and sender display name; subject `[OwO! Host Critical]`, `[OwO! Host Alert]` or `[OwO! Host Resolved]` plus event name; strips newlines from headers and validates addresses against header injection. |
| Error hints | Translates common causes into plain language while keeping raw server reply: auth failure (hints app password), sender/recipient rejected, connection refused/timeout, DNS failure, untrusted cert/hostname mismatch, port/encryption mismatch; never includes password. |
| Delivery | Up to 3 attempts like webhooks, recording status per channel; one channel's failure never blocks others. |

Manage channels with `owohostctl config alert list|add|rm` (validating format and URL on add). History persists in `alerts.jsonl` (last 200 kept, rotates above 1 MiB). Top bar shows "N alerts" when active, turning red on critical alerts.

## Web Frontend

Status: implemented. Browser tests and axe pass in light and dark themes. Inspired by aaPanel's left nav and metric cards and Proxmox VE's compact tables and status dots; enterprise console look: flush sidebar, solid surfaces separated by hairlines and surface layers, color reserved for actions and anomalies. This is the Classic interface; Glass (FR-082) changes values and the shell, not the pages. Keeps existing pages, APIs and flows intact.

| FR | Deliverable and acceptance | Module | Verification |
|---|---|---|---|
| 016 | Shared shell: top bar (brand, sub-page breadcrumbs, notices, user menu), flush collapsible grouped sidebar, content area; shared by all pages and sign-in. In-app links navigate without full reload; history and open-in-new-tab work normally | web/main, nav, style | Zero horizontal overflow across 5 widths, keyboard accessible, nav never obscures headings; `layout.mjs` verifies geometry, mobile nav height/scroll position and SPA navigation |
| 017 | Light, dark and system themes share one set of semantic tokens; live-tracks OS theme changes | web/style | Dual-theme axe checks |
| 018 | Overview puts Needs attention first, then the host (metrics, trends beside the network card, storage), then VM state and ranking; this is the default, which accounts can change (FR-083). VM list uses status dots and counted filter tabs, VM name links to details, row chevron expands inline with power above and network below | Overview, Inventory | Existing and extended browser tests |
| 082 | Two interface styles, Classic (default) and Glass, switched in the user menu without a reload, on the sign-in page too; same pages, features and routes in both. Sidebar groups fold; settings are split into parts | appearance, glass.css, theme.js, main, Settings, settings.css | `appearance.mjs`: switching, before the first paint, solid fallback, folding, widths and axe in both styles and themes; `layout.mjs` and `layout.mjs glass` |

NFR-07 Accessibility: body contrast ≥ 4.5:1; status never color-only; touch targets ≥ 44 px (coarse pointer) for buttons, inputs and nav items; mouse targets 36 px for buttons/inputs, 32 px for sidebar/table row buttons, with pseudo-elements expanding smaller icon buttons; visible focus never hidden behind sticky top bar; supports 200% zoom and 320 px width; honors reduced transparency, increased contrast and reduced motion preferences.

### Layout

| Width | Navigation |
|---|---|
| ≥ 1024 px | 216 px left sidebar flush with top bar, group headings and labels, 32 px items; footer toggle collapses to 56 px icon rail and persists choice |
| 650–1023 px | 56 px left icon rail; shows labels on hover/focus to the right, dividers between groups. In a low window the rail scrolls (also when collapsed at ≥ 1024 px, where the expand button stays at the foot); labels stay outside it, unclipped |
| < 650 px | Brand in top bar, horizontally scrollable nav row right underneath, fixed height regardless of page length; active item scrolls first and trailing items display cleanly; breadcrumbs hidden |

Overview metric cards and trend charts auto-flow by content width: ≥ ~240 px per metric card and ≥ ~384 px per chart, fitting as many per row as possible with the last row stretching evenly (metric count varies with GPUs, etc.).

Groups: Overview and Alerts at the top without a heading, then Host, Virtualization, Network, Accounts and security, System (`groups` and `pages` in `main.tsx`). From 1024 px a heading folds its group (`owo-nav-folded` in the browser; all open at first); the open page stays visible, and the icon rail and the phone row always show every page. Top bar, sidebar and content all follow theme: light sidebar in light theme, dark-blue sidebar in dark theme. Top bar is 56 px sticky: brand (`web/src/logo.svg`, also favicon), breadcrumbs, alert/update chips, GitHub repo link (`OwOTeam/OwO-Host`, icon-only below 650 px with sr-only label) and user menu.

### Panel Title (FR-051)

When managing multiple hosts, browser tabs all read "OwO! Host." "Panel title" at the top of Settings names this host (max 40 chars, single line, empty = default):

| Location | Display |
|---|---|
| Browser tab | Prefixed first: `Prod · Devices · OwO! Host`, truncating trailing parts when narrow |
| Top bar | Replaces "Host Panel" beside brand, truncates if long with full text on hover; hidden < 650 px |
| Host overview | Replaces "Host overview" page title; hostname and distro stay on next line |

Stored in `title.json` in data dir. `GET /api/v1/title` is public so the sign-in page identifies the host (Settings warns against secrets); `PUT /api/v1/title` (`{"title"}`) requires auth and CSRF, logs to operation history, and needs no elevation (display label only). Other open tabs pick up changes within 15 s on session poll. Breadcrumbs appear only on sub-pages (new, details, edit). User menu holds appearance, language, level, new-user guide (FR-078) and sign-out, closing on selection, Escape or outside click. Max content width 1600 px.

The four Overview metrics sit in one card divided by hairlines, flowing into rows by content width (≥ ~240 px each; ~192 px from 66 rem, so that five fit one row). From 66 rem the five-minute trends and the network card sit side by side at the same height. Storage shows the share in use like the others.

The network metric shows received (down arrow, brand colour) and sent (up arrow, `--sent`) on a line each; the charts in the network card use the same colours, and screen readers hear the words. The metric and the network card below show the same adapter, chosen in the network card. The choice is remembered in the browser (`owo-overview-interface`) and can be synced (FR-084); while that adapter is away the default stands in (a connected network card with an address, then any connected adapter with one), and it returns when the adapter does. `virtual` in the interfaces of `GET /api/v1/host` marks adapters of VMware, Docker, bridges and VPNs (`netcfg.Virtual`); the list shows them in a group of their own.

Settings has five parts: Panel, Notifications, Virtual machines, Components, Danger zone. `/settings?part=notices` opens one; parts not shown stay mounted, so typed input survives. Without a part, Panel opens.

Spacing ownership: `main` owns padding, centering and 20 px vertical gaps between sections; sections have zero outer margin; helper subtitles and connection badges sit 8 px below headings; connection and power badges sit immediately right of titles. All styles bundle into one sheet, so page CSS selectors prefix with a page/component class while shared primitives (buttons, fields, rows, cards) live once in `style.css`.

### VM Actions

| Location | Content |
|---|---|
| List row | Status dot, protected badge, one common outlined button (solid button reserved for "New VM"): "Power on" when off/suspended, "Shut down" when running, "Resume" when paused |
| Details "High-risk actions" | Restart, Suspend, Pause, Force off when running; Force off when paused; separate right-column card apart from common actions, only "Force off" in red |
| Confirm dialog | Protected VMs show consequences first, then require typing the VM name |

After submission, the status dot shows "Powering on / Shutting down / Restarting / Suspending / Powering off" until the next sample changes or timeout (15 s restart, 60 s others). Buttons disable with reason when inventory is stale; actions column hides without permission. Guest IPs are queried per VM and omitted from the list table.

### Other UI Rules

- A page that throws shows its title, a short message and "Reload" in the page area (`Boundary.tsx`); navigation and the other pages stay usable.
- VM inventory counts appear on filter tabs (All, Running, Powered off, Suspended / Paused), with no separate summary cards.
- VM details uses two columns on wide screens (usage and network left; config, high-risk actions and note right) and one column on narrow screens with config first.
- Overview "Needs attention" renders only when anomalies exist: CPU or RAM ≥ 90%, volume ≥ 90%, no connected NIC, VMware data issue.
- Trend charts show current and peak values with hover readout; usage ≥ 75% labels "High", ≥ 90% labels "Near full."
- Devices search filters the active list by name, vendor or ID without changing tab counts.
- Inline script in `index.html` applies saved theme before first paint to prevent white flash in dark mode.
- Buttons, links and nav items define hover, active, focus and disabled states; slight scale-down on press unless reduced motion is set. Focused elements scroll clear of the sticky top bar.
- UI strings live in modular locale catalogs (`web/src/locales/{en,zh-CN}/`), using `fmt` placeholders without string concatenation.
- List sorting uses a toolbar dropdown rather than clickable column headers (headers hide on mobile).

### Theme

Keeps project blue-and-white palette with no new brand colors. Colors use variables with `light-dark()` so light and dark values live in one declaration rather than duplicated blocks: `--surface-2`, `--on-primary`, `--danger`, `--hover`, `--side-bg`, `--side-text`, `--track`, `--line-button` (inputs use `--line-strong` ≥ 3:1 contrast). Status colors: running green, off gray, suspended/paused amber, danger red, always paired with text.

Typography: five scale steps (`--fs-s` 12 px, `--fs` 14 px body, `--fs-m` 16 px section headings, `--fs-l` 22 px page headings, `--fs-xl` 28 px hero stats); card titles 14 px bold. Numbers use `tabular-nums` and right-align in tables; monospace reserved for paths, MACs, IDs and commands. Memory and capacity auto-scale units (8192 MiB displays as 8 GiB).

Cards: single style with header row (title plus optional action or sample time) and body, undecorated titles. Stats use body text color (status numbers use status color); brand primary reserved for links, primary buttons and active states.

Colour budget: selected items and states that are off are neutral (`--pick`, `--muted`), a normal state is a green dot (`--live`) beside plain words, one solid blue button per page (`--action`), orange for what needs attention, red for errors and deletion.

Interface styles (FR-082): `data-interface` on `<html>` is `classic` or `glass`, stored as `owo-interface` in the browser and set by `public/theme.js` before the first paint. `style.css` is Classic; `glass.css` only gives the same variables other values and lets the shell float, every rule starting with `:root[data-interface="glass"]`. Page styles use variables only, so new pages work in both. Glass is for the sidebar, top bar, user menu and toasts; cards, tables, charts and modals stay solid. It turns solid with reduced transparency, forced colours, or `data-glass="off"`, which `appearance.ts` sets when scrolling drops frames.

From 650px the Glass top bar and sidebar are both `fixed` to the window. With only one of them `sticky`, they come apart when the page bounces at its end.

Scrollbars: 12px for the page, 8px for areas inside it, with a slimmer rounded thumb coloured by `--thumb`, no arrows and no groove. The standard properties `scrollbar-color` and `scrollbar-width` switch this design off, so only browsers without `::-webkit-scrollbar` get them; touch screens keep the system's own. The sidebar's thumb is transparent at rest: `useQuietScrollbar` shows it on scrolling, pointer movement and keyboard focus, and it fades one second later. Room for it stays free on both sides, so nothing moves. With increased contrast it is always visible.

Buttons in the icon rail do not shrink when pressed: a `transform` would position the `fixed` name beside them relative to the button, the rail would overflow, and its scrollbars would push the button away from the pointer, losing the click.

Surfaces in Classic: top bar, sidebar, cards and modals are all solid (no frosted glass, gradients or glow). Cards use 1 px borders with no shadows; shadows appear only on floating menus, modals, toasts and the sticky edit-apply bar. Increased-contrast mode darkens borders. Radii: 6 px controls, 8 px cards, 12 px modals.

Statuses: dotted statuses use plain text with color only on the dot; powered off is a hollow ring so color is never the sole cue. Dotless badges (such as alert severity) keep tinted backgrounds.

Meters: large numbers pair with 4 px progress bars (`Meter`, `Bar` in `charts.tsx`), shared across Overview, VM usage and Images; amber when high, red when near full.

### Unchanged Contracts

Routes, APIs, payloads, polling intervals and confirmation flows. Existing browser test selectors (`.pill`, `.vm-network`, `.meters`, `.panel`) remain valid; detail links moved from "Details" to VM names.

### Usability Goals

NFR-08 measures usability per ISO 9241-11 effectiveness and efficiency. Before each major release, ask 3–5 users unfamiliar with development to complete the following tasks on a test VM and record success rate, time and errors:

| Task | Target |
|---|---|
| Spot an issue under Needs attention on Overview and open the matching page | 100% completion within 30 s |
| Find a specific VM and shut it down gracefully | 100% completion within 20 s, no wrong-VM clicks |
| Look up a VM's guest IP and copy it | 100% completion within 15 s |
| Configure email alerts and send a test email | 100% completion within 3 min |
| Revert a snapshot on a protected VM | 100% completion, no wrong snapshot reverted |

Status: first walkthrough not yet conducted.
