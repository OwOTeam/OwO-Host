# Workstation Pro Real-Host Validation

English · [简体中文](WORKSTATION-VALIDATION.zh-CN.md)

Status: partially passed on Windows (see below); verified Workstation 26.0.0.25388281, vmrest 1.3.1 and two running VMs on Debian 13 x64. `vmrun` inventory confirmed; REST results recorded separately. Uses packaged binaries and real vmrest. Prepare a test VM whose power state can be changed safely. Operate in Workstation and observe in OwO! Host.

| Item | Action and pass criteria |
|---|---|
| Environment | Record host OS, architecture, Workstation Pro and vmrest versions, OwO! Host package name, SHA-256, and the user running vmrest. |
| Connection and auth | Start panel with actual listen address, system-trusted cert and valid credentials. Confirm source is VMware. Verify wrong password, forbidden (403) and untrusted cert notices; check pages and logs contain no passwords. |
| Inventory visibility | Compare with VMs registered in Workstation's library under the same account. Verify ID, config path, display name, vCPU and memory for running and powered-off VMs; cover empty inventory, spaces and non-ASCII paths. |
| Power states | Passed: running, paused, resumed, suspended, force off, power on. Graceful guest shutdown not yet tested. |
| VM network | Compare against Virtual Network Editor and test guest: NIC count, type, VMnet, MAC and guest IP. Check responses when off, multi-NIC and without VMware Tools. |
| Removal and partial failure | Remove a test VM from the library during refresh; verify other rows remain readable and the next poll reflects the removal. |
| Disconnect and recovery | Stop vmrest; verify last inventory, timestamp and connection notice; verify automatic refresh once restored. Host overview continues sampling meanwhile. |
| Restart and account differences | Restart panel and vmrest; check visible VMs. If deployment uses a different service account, check its visible inventory and permissions. |

Record passed, failed or unsupported items per OS separately with timestamps and sanitized diffs. WSL mock validation covers Linux package startup and display flows; native Linux Workstation compatibility must be recorded separately.

## Windows Validation (2026-12-11)

Windows 11 Pro for Workstations x64 (Build 26200), Workstation Pro 17.6.3 build 24583834, vmrest 1.3.1. Panel built locally from source `010a69d`; release archive not re-tested. vmrest and Workstation ran under the same account at `http://127.0.0.1:8697`.

| Item | Result |
|---|---|
| Inventory visibility | **vmrest lists only VMs registered in the library.** Two running VMs started with `vmrun` without registering did not appear; they appeared immediately once opened in Workstation. Names, paths, vCPU and memory matched; Chinese and spaced paths worked. Empty inventory not tested. |
| Power states | Passed: running, paused, resumed, suspended, force off, power on. Graceful guest shutdown not tested. |
| During suspend/resume | Reading config during transitions may return HTTP 500 (Code 2); the row briefly showed "Partial information unavailable" and recovered on the next poll. The ~90 s delay seen in the first test did not reproduce. |
| VM network | NIC count, type, VMnet and MAC matched (single and dual NIC). When powered off or suspended, IP showed "Not supported in current power state." |
| Guest IP | Passed: guest with VMware Tools reported IP, consistent after suspend/resume. Without Tools, vmrest returned HTTP 500 (Code 118) and the page showed "Guest did not report an IP" (covered by tests after fix, not re-run on hardware). |
| Authentication failure | Both missing credentials and wrong password reported auth failure. Forbidden (403) not tested. |
| Untrusted certificate | Before fix, only reported "Cannot reach vmrest." Now reports untrusted certificate separately and logs the cause (covered by tests, not re-run on hardware). |
| Disconnect and recovery | Passed: stopping vmrest kept 3 rows and timestamp while host endpoints kept working; recovered automatically on restart. |
| Config file missing | That VM disappeared from the next poll while other rows worked; reappeared when the file was restored. |
| Removed from library | Passed: after removing two VMs, only the kept VM remained. |

## Debian 13 Read-Only Check (2026-12-11)

Workstation 26.0.0.25388281, vmrest 1.3.1 build 25388281. `vmrun` listed two running VMs, each `.vmx` configured with one enabled NIC. `vmrun` query obtained no verifiable guest IP.

Temporarily ran `vmrest -U -p -1` with permission. `GET /api/vms` on the Unix socket returned HTTP 401 without vmrest credentials. Confirmed the temporary process exited and the socket stopped listening while both VMs remained running. Real-host validation of inventory, NICs and IPs with valid credentials remains open. No credentials are saved in records.

## v0.4 Creation, Settings and Snapshots

Run only on test VMs and newly created VMs; on production VMs verify only that actions are blocked. Grant the panel user read/write permission on the VM directory and images directory first, and set `owohostctl config set vm-dir <path>`.

| Item | Action and pass criteria |
|---|---|
| Verified (2026-12-12, Windows 11, Workstation 17.6.3) | Without vmrest, using the panel's own code: disk creation, `.vmx` generation and `vmrun start` booted to running; disk resize succeeded and `vdiskmanager` refused when snapshots existed; create, revert and delete snapshot worked, `listSnapshots showTree` uses tab indentation and parsed hierarchy matched; changing vCPU, memory, adding disk/NIC and clearing CD drive booted again. First `.vmx` lacked `pciBridge` and crashed on boot with "No PCIe slot available" (fixed). **Still unverified**: Linux. |
| Verified (2026-12-12, via panel API and real vmrest) | Newly created VM registered with vmrest immediately and booted; after changing vCPU, memory, adding disk/NIC and swapping ISO, vmrest inventory showed updated vCPU and memory immediately; editing while running rejected; attached ISO cannot be deleted and becomes deletable after detach; delete, edit, snapshot revert and snapshot delete on protected VMs were all blocked before reaching VMware; all actions recorded in history. **vmrest delete removes VM files but leaves `.vmxf` and the panel's `.owohost.bak`, and does not delete the folder**; the panel now cleans those files after delete and removes the folder if empty. Snapshotting a running VM took ~2.5 min (1 GiB RAM); 8 GiB on the Debian production host took ~12 min, exceeding the original 10-minute cap (moved to background with 1-hour cap); deleting that snapshot took ~3 s. Re-tested on the same machine after the fix (2026-12-13, rc.3): API returned 202 immediately, task and journal succeeded after ~12 min, and subsequent delete via panel succeeded. ISO upload/delete, hardware config reading and protected VM blocking also passed on Debian. On 2026-12-13 re-tested on powered-off TestVM: add/grow disk, reject grow with snapshots, immediate vmrest update for vCPU/memory/NIC edits, snapshot revert restoring config, and detaching disk returning `.vmx` to pre-test state. Caught `.vmx` permissions changing from 755 to 640 on edit and fixed it. On rc.4 re-tested create and delete: VM created in configured folder, `.vmx` executable, vmrest registered immediately and booted, delete while running rejected, delete while off removed the folder too. Core Debian features verified. Reverting to a running snapshot leaves the VM suspended; power on and shut down before editing settings. Disk resize with snapshots now gives a clear upfront message. |
| New VM | Create a Linux VM with an ISO attached via wizard; visible in Workstation and boots into installer. Create a UEFI one too. On failure (such as unwritable directory), no leftover folder remains. |
| Edit settings | Change vCPU and memory while off, verify inside guest after boot; add disk, CD drive and NIC and verify after boot; detached disk file stays on disk. **Confirm vmrest inventory updates vCPU and memory immediately after `.vmx` edit.** |
| Grow disk | Grow a disk without snapshots and see larger disk inside guest; with snapshots, get a clear error. |
| Snapshots | Create, revert and delete once while running and once while off; create two or more levels, **verify `vmrun listSnapshots <vmx> showTree` indentation matches the page tree**; record duration for running snapshots. |
| Protected | On protected VMs: delete is rejected, and edit, revert and delete snapshot are rejected without the VM name. |
| Images | Upload an ISO > 1 GiB; progress bar advances and file hash matches; interrupted upload leaves no fragments; attached ISO cannot be deleted. |
| Rollback | Restore `.vmx.owohost.bak` after editing settings; VM still boots. |

## v0.5 Terminal, Keys and Extended Management

Read-only check on the Windows dev box (Workstation 17.6.3) on 2026-12-13: `vmrun` 1.17.0 supports `clone`, `pause`, `unpause`, `upgradevm`, `installTools` and shared-folder commands; `vmcli` has no command to add vTPM or encryption, so the panel cannot create installable Windows 11 VMs headlessly; wizard `guestOS` values were all found in `vmware-vmx.exe`. No VMs created or modified.

| Item | Action and pass criteria |
|---|---|
| Linux terminal | On Debian host with `-terminal`: open bash, verify `ls --color`, `top`, `vim`; after closing tab, `ps -o pgid` finds no leftover process group; no lingering shell after panel restart. |
| systemd restrictions | In terminal `sudo -v` fails (`NoNewPrivileges`); `env` has no `OWOHOST_*` variables. |
| SSH | Connect from panel to test VM: verify fingerprint on first connect; rotate host key on test VM and verify reconnect is rejected; sign in using a panel-generated key. |
| `authorized_keys` | Add and remove keys on a test account and verify `ssh -i` changes accordingly; `.owohost.bak` holds previous contents. |
| Pause and resume | Pause and resume a running test VM; protected VMs ask for name on pause, not on resume. |
| Guest OS | Create VMs on Workstation 26 with newer `guestOS` values (such as `debian13-64`, `windows2022srvNext-64`); Workstation UI shows matching guest OS names. |
| Names | When an existing VM's display name differs from its file name, panel shows the display name; a protected VM configured by file name still requires typing the name. |
| Clone | One full clone and one linked clone from snapshot on a test VM; new VMs boot; `vmrun clone` works headless on Linux. |
| Register | Place a copied VM into the VM directory, register it from the panel and verify it boots. |
| Advanced options | Change USB, nested virtualization, secure boot, static MAC and custom VMnet; Workstation settings match and VM boots; test "enter firmware on next boot" on both BIOS and UEFI. |
| Virtual networks | `/api/vmnet` and NAT port forward add/delete take effect on Windows and Linux (connect to host port from another machine). |
| Maintenance | Upgrade hardware compatibility on a test VM (check `.vmx` backup), install VMware Tools, defragment and shrink disk. |

### Windows Validation (2026-12-13)

Windows 11 dev box (AMD, Hyper-V enabled), Workstation 17.6.3, vmrest 1.3.1, test VM Debian 13 (hardware version 21, `open-vm-tools` installed), panel build of v0.4.0 with isolated data directory. Production VMs are not on this machine.

| Item | Result |
|---|---|
| Names | Passed: display name matched file name, shown normally. |
| Advanced options | Passed: values read matched `.vmx`; USB 3.1, 2-second boot delay and static MAC modified only their lines and VMware accepted them on boot; guest received the MAC and IP. **Nested virtualization is unsupported on this host**: VMware popped a headless-unanswerable prompt and failed to boot, panel reported upstream error; documented in option hints. |
| USB downgrade to 2.0 | VMware booted, but auto-created device entries under the 3.1 controller remained; updated to remove them with the controller. |
| Power | Passed: power on, pause, resume, shut down; pausing an already paused VM succeeded immediately. |
| Snapshots and clone | Passed: background snapshot, linked clone from snapshot (2.6 MB) with auto-register, delete clone (folder cleaned too), delete and merge snapshot. **Clone copied the static MAC verbatim**; updated to regenerate MAC after cloning. |
| Unregister | **Failed**: `inventory.vmls` was rewritten cleanly with backup, yet vmrest still listed the linked clone after restart; dropped this feature for the release. |
| Maintenance | Defragment passed; shrink rejected with snapshots (`hasSnapshots`); install VMware Tools failed because Workstation 17.6 ships no Linux Tools ISO (hint updated to recommend `open-vm-tools`); hardware compatibility upgrade is irreversible and not run on hardware. |
| Terminal | Passed: PowerShell opened with no `OWOHOST_*` variables and `TERM=xterm-256color`. |
| Cleanup | Deleted clone and snapshot and restored `.vmx` from backup afterwards. |

### Debian Validation (2026-12-13)

Debian 13 host (headless), Workstation 26 (vmrest 1.3.1, unix socket), installed panel v0.3.1, test panel v0.4.0 on loopback 8790 with isolated data dir and `setpriv --no-new-privs`, accessed via SSH tunnel. Production VMs stayed running with zero requests sent to them. Unit tests ran on the host.

| Item | Result |
|---|---|
| Unit tests | 11 packages passed; PTY cleanup test failed once by checking too early (process group exited 20 ms later), test updated to poll. |
| Terminal | Passed: bash had no `OWOHOST_*` variables, `TERM=xterm-256color`, right dimensions; `sudo` refused due to `NoNewPrivileges`; background `sleep` exited on close. |
| SSH | Passed (temporary user-space sshd with temp authorized file): first connect matched host key fingerprint, signed in with panel key; rotated host key rejected even with trusted fingerprint. Read-only check of local `authorized_keys` parsed all 5 lines. |
| Power | Passed: pause, resume, shut down, power on. |
| Advanced options | Passed: USB 3.1, nested virtualization and boot delay applied and booted normally. |
| Snapshots and linked clone | Passed (headless `vmrun clone` worked); clone generated a new MAC on first boot. Snapshot delete/merge succeeded. |
| Inventory residue | After vmrest deleted a VM, its entry stayed in `inventory.vmls` (not shown in vmrest inventory); test entry cleaned up manually. |
| Maintenance | Shrink rejected with snapshots; Tools install failed because Workstation 26 ships only `windows.iso`; defragment skipped because the test VM shares a 62 GB disk with production VMs; hardware compatibility upgrade skipped. |
| Virtual networks | List readable; port forwarding rejected by vmrest (`/etc/vmware/vmnet8/nat/nat.conf` owned by root), reason shown on page. |
| Production blocking | Not tested: no power requests sent to production VMs. |

One operator mistake during testing: restoring the pre-snapshot `.vmx` before deleting the snapshot caused "disk in use multiple times"; pointing the disk back to the snapshot file resolved it. The panel's own workflow avoids this.

## Listen Address and vmrest Account (Not Verified on Real Hardware)

| Item | Action and pass criteria |
|---|---|
| Change listen address | Switch to another LAN address from Settings on Debian host, confirm after systemd restart; change again without confirming and verify auto-revert after 90 s. |
| First account creation | Host without `~/.vmrestCfg`: install, set up panel, create account in Settings; VM inventory appears immediately. |
| Overwrite account | Page asks first when an account exists; after confirming, `owohost-vmrest` is started by systemd while running VMs are unaffected. |

## Drive Monitoring and Target-Drive Creation (Not Verified on Real Hardware)

| Item | Action and pass criteria |
|---|---|
| Drive list | Compare with `df` and `lsblk` on Debian host: all data drives present, no loop devices; read/write rates rise when copying a large file. |
| Create on selected drive | Create test VM on a non-default drive, verify files appear in the shown folder and boot; unwritable drives marked unselectable. |
| Custom folder | Set a folder for a data drive, verify both New VM and Clone land inside it. |

## Host Accounts: Password and Sign-In Public Keys (2026-12-15, Debian 13 Container)

Environment: throwaway local Docker container `debian:trixie` (13.8, OpenSSH 10.0p2) with `openssh-server`, running real `owohost admin-agent` as root (built from `e3fa754` plus fixes from this pass), panel user `vmowner` (UID 1000), requests sent as the panel user over the Unix socket just like the panel proxy. No systemd in the container, so sshd reload and SSH login methods were out of scope. Container deleted afterwards. This is not the Debian test VM; M36 in PLAN still needs the test VM.

| Item | Result |
|---|---|
| Set and reset password | Passed: password login rejected before setting; login worked once set; old password rejected and new one worked after reset; panel user could also change and sign in; `root` and system user `_apt` returned 403, too-short password 400; passwords absent from helper and sshd logs. |
| Write public keys | Passed: two public keys (including `#` comment and `from=` option) both logged in; `.ssh` mode 700, `authorized_keys` mode 600, owned by user; fingerprints read back, count 2; deleting one blocked it while the other still worked; no temp files left. |
| Reject and keep intact | Passed: bad line returned line number without altering file; `root` read/write returned 403; panel user could set keys and sign in. |
| Symlink attacks | Passed: reading `authorized_keys` symlinked to `/etc/shadow` was rejected without leaking contents (list showed unreadable), saving replaced the symlink itself; pre-planted temp symlink to `/etc/shadow` rejected on write; `.ssh` symlinked to `/root/.ssh` rejected for both read and write. Checksums of `/etc/shadow`, `/etc/passwd` and root's `authorized_keys` unchanged. |
| No home directory | Passed: user created with `useradd -M` read empty and returned `noHome` on write. |

Found and fixed: writing temp files originally used `tee`, whose echoed key on failure entered error details and logs — switched to `dd of=… status=none`; missing home directory previously returned raw `mkdir` error — added `test -d` check returning `noHome`. Note: OpenSSH 10's default `PerSourcePenalties` temporarily drops connections after multiple failed attempts from the same IP, causing two false failures until disabled for re-test; on production hosts consecutive failed attempts will similarly be throttled by sshd.

## WireGuard Adoption and Firewall (2026-12-15, Production Host)

Per user decision, verified directly on the production host (Debian 13.8, kernel 6.12, `wireguard-tools` 1.0.20210914, `iptables` 1.8.11 `nf_tables`). Binary `v0.6.1-dev.ef3f9d9`; requests sent as the panel user over the helper's Unix socket, so these actions are not in the panel's operation history. Host was not rebooted because production VMs were running.

| Item | Result |
|---|---|
| Deploy | Passed: panel back within 60 s; `owohostctl admin on` restarted helper; both VMs stayed running. Backups at `/var/backups/owohost/20261215-225608/` and `…/20261215-230002/` (including `wireguard-manager.sh` and original WireGuard files). |
| Adoption preview | First run missed LAN settings (`home-manager.env` of old script unreadable); fixed to read from protection script, yielding `192.168.0.0/24`, gateway `192.168.0.1`, protected ports 22 and 3389; imported names, IPs and private keys for 5 users from client files. |
| Adopt wg0 | Passed: all 5 users kept their public keys, IPs and byte counters without restarting the interface (log still showed last start on Dec 11); all 6 diagnostics passed (up, IPv4 forward, UDP 51820 allowed, SSH/RDP protection, port listening, endpoint resolution). Originals archived at `/var/lib/owohost-admin/backups/adopt-wg0-20261215-220016.tar.gz`. |
| Re-download configs | Passed: matched format of old script (address, DNS, endpoint, routes, keepalive); QR code rendered. |
| Default-deny trial | Passed: kept ports ICMP, panel 8780, SSH 2045, WireGuard 51820, DHCP 68, DHCPv6 546; during trial, LAN panel access, new SSH and ping all worked; adding "LAN allow 9090" plus "deny 192.168.0.5 on 9090" blocked local Cockpit access, confirming deny precedes allow. |
| Auto-revert | Passed: unconfirmed changes reverted to original rules after 90 s and Cockpit recovered; no boot service created. |
| Keep | Passed: confirming enabled `owohost-firewall.service` with `ExecStart=/usr/sbin/nft -f /var/lib/owohost-admin/firewall.nft`; switched back to "default allow, no rules" and kept afterwards. |

Not verified: new phone or PC connection over WireGuard to LAN (requires user's device); boot-time loading via `owohost-firewall.service` (needs reboot or `sudo systemctl restart owohost-firewall`); helper restart reverting mid-trial rules (unit tests only); Windows side.

## Web Console (2026-12-17, Local Ubuntu, Workstation 26.0.0)

Tested with a diskless VM in a temporary directory (`vmrun start … nogui`, outside inventory), deleted afterwards.

| Item | Result |
|---|---|
| VMware VNC | Passed: writing `RemoteDisplay.vnc.enabled`, `ip = 127.0.0.1`, port and password and powering on bound VNC strictly to `127.0.0.1`; VNC password auth required, VMware generated encrypted `key` at boot. |
| Auth | Passed: panel challenge-response accepted; wrong password caused VMware to drop connection without reply. |
| Panel relay | Passed: `.vmx` written by Edit page code opened via authenticated WebSocket; browser side received "no auth required", 720×400 screen params and framebuffer updates; open logged in operation history. |

Not verified: real browser noVNC rendering of VMware display (browser test uses mock VNC), guest OS install, Windows host.

## Lighting, Cleanup, Logs, GPU and Nodes (2026-12-18, Two Real Hosts)

T200 (Debian 13, Ryzen 7 5700G, X570 I AORUS PRO WIFI, production host) and `ubuntu.owoserver.com` (Ubuntu 26.04.1, RTX 3070). Deployed sequentially at `7439c84`, `bb03de5`, `758052b`, `eb898d2`, each rehearsed first on port 8799 with a copied data dir and health-checked within 60 s after switch with zero rollbacks; both running VMs on T200 stayed unaffected throughout.

| Item | Result |
|---|---|
| Lighting | Panel's OpenRGB client detected two Corsair Vengeance RGB Pro DDR4 sticks and motherboard on T200 with accurate mode lists. Real RAM sticks lack Static mode, so solid color and off use Direct. Requires `acpi_enforce_resources=lax` for RAM SMBus access. Settings page and alert linkage not yet tested in browser on hardware. |
| Storage cleanup | Helper measured accurately on both hosts (~1.2 GB cleanable on Ubuntu); actual clean not executed. |
| Buzzer | Helper played three short beeps on T200; user confirmed hearing them. |
| System logs | Read real logs as root: SSH sign-ins (logged as `sshd-session` on Debian 13), sessions, sudo, packages and boot history parsed accurately. Regular users cannot read successful logins or session logs, confirming the helper is required. |
| GPU VRAM | Detected RTX 3070 on Ubuntu (~1.5 / 8 GB); T200 has only integrated graphics and omitted the meter as expected. |
| Nodes | Paired both hosts via pairing code (operated by user in browser); bidirectional read-only status and messages worked. Pairing survived upgrades and reflected updated version, VMs, GPUs, alerts and Cockpit links. Stranger page access, `/peer/` paths, wrong token and pairing without code all returned 404. |
| Cockpit | Port 9090 reachable on both hosts; status carried link. |
| Not tested | Scheduled power on/off and real Wake-on-LAN; alert linkage to lighting; UDP 8781 discovery on T200 under default-deny firewall. |

## WireGuard Client Tunnels (2026-12-22, Two Real Hosts)

v0.12.0 (FR-077, M66) on `ubuntu.owoserver.com` (Ubuntu 26.04.1, the development host) and T200 (Debian 13, production host).

| Item | Result |
|---|---|
| Client tunnels | Accepted by the user on both hosts. |
| Not recorded | Which tunnels were used (split or full), and the outcome of each step listed for M66 in [PLAN.md](PLAN.md#wireguard-client-tunnels). |

## Levels and New-User Guide (2026-12-22, Real Host)

v0.13.0 (FR-078, M67) on `ubuntu.owoserver.com` (Ubuntu 26.04.1, the development host).

| Item | Result |
|---|---|
| Update in the panel | Updated to v0.13.0 from the panel: the signature was accepted, the panel started normally afterwards, and the installed program matches the release. |
| Levels and new-user guide | Accepted by the user. |
| Not recorded | The outcome of each step listed for M67 in [PLAN.md](PLAN.md#levels-and-new-user-guide), and whether T200 was checked too. |

## Unattended Windows 11 (2026-12-22, Development Machine)

Working copy for FR-080 (M70) on Windows 11 with Hyper-V on, Workstation 17.6.3, ISO `Windows11_Client_x64_en-us_26300_9457.iso` (26H2, 11 editions). Throwaway VMs, created by the panel's code and started with `vmrun`; vmrest was not running.

| Item | Result |
|---|---|
| Reading the ISO | Passed: all 11 editions, language and build. |
| Pro and Home | Passed: from power-on to the desktop without a touch in about 10 minutes, signed in as the chosen user; `winver` shows the chosen edition. |
| "Press any key" | Passed with Secure Boot on. On this host the key presses still arrive when Setup's window opens, so the panel presses a letter, not Enter. |
| Product key | Without a key in the answer file Home stopped at the key page. **Fixed**: an empty key with the page turned off; both editions install. |
| Booting the CD again | Passed 7 times: Setup shut the VM down within 30 seconds, and Windows started normally afterwards. |
| Hang at the Windows logo | **Found and fixed**: 14 of 40 starts from the CD hung without `hpet0.present`, none of 40 with it. |
| Not tested | Other languages and older Windows 11 ISOs. |

### Linux Host

`ubuntu.owoserver.com` (Ubuntu 26.04.1, Xeon E5-2630L v4, Workstation 26.0.0, vmrest 1.3.1), the same day and ISO. A temporary panel with its own vmrest account, VM list and folder, used in a real browser over SSH; everything was removed afterwards. The host has a desktop, but the temporary account had never opened Workstation, as on a host without one.

| Item | Result |
|---|---|
| Wizard to desktop | Passed: Pro created in the wizard, powered on through vmrest, installed without a touch (between 21 and 34 minutes on this slow processor), and used through the web console. |
| First VM of an account that never opened Workstation | **Found and fixed**: vmrest refused to register it without `inventory.vmls`; the panel now makes an empty one. |
| Console page after a reload | **Found and fixed**: the server answered 404 for the address. |
| Booting the CD again | Passed: the VM shut down by itself, and Windows started normally afterwards. |
| Force off, delete | Passed: deleting is refused while running; afterwards folder and answer disc are gone. |
| Automated tests | All Go tests, `manage.mjs`, `console.mjs` and `i18n.mjs` passed there. |
| Effect on the installed panel | The Go tests ended its vmrest once, and vmrest and the panel were back within 13 seconds: a test called the real restart. **Fixed**: it uses a stand-in. |

## Console Resolution (2026-12-22)

FR-081 (M71) on the Windows development machine, Workstation 17.6.3, with a throwaway Windows 11 guest (VMware Tools 12.5.0): the real console page, relay, VNC and `vmcli`.

| Item | Result |
|---|---|
| `SetGuestResolution` | Passed for eight sizes from 320 × 200 to 3000 × 2000, odd numbers included; each took about 0.6 s. |
| Follow the window | Passed: the guest had exactly the size of the picture's area, also in full screen and after leaving it. Sixteen changes in a row led to one request. |
| Fixed, custom, remembered | Passed. |
| Without VMware Tools | `vmcli` refuses and `Tools Query` says `resolutionSet: false`, during Setup too. |
| VNC's own resize request | Not usable: VMware does not offer it, and closed the connection when it was sent. |
| "Install VMware Tools" with an installer ISO in the drive | Changed the disc in 3 s, but `vmrun installTools` did not return until the installation in the guest had ended. **Fixed**: the panel answered after 4.2 s and ended `vmrun`; the installation then finished normally and VMware put the Windows ISO back. |
| Linux host | On `ubuntu.owoserver.com` (Workstation 26.0.0) `vmcli` reached a running VM without a system and answered as on Windows. All browser tests of the console, wizard and English pages passed there, and the Go tests except one unrelated UDP forwarding test, which failed once and then passed 45 times. A guest with VMware Tools was not tested there. |
## Hardening, 2026-12-22

Ubuntu 26.04, test build v0.17.0-test.2 over v0.16.0.

- **Reinstalling:** the panel and the helper ran the new program afterwards, `owohostctl doctor` passed and settings stayed. The first try stopped because the VM directory given earlier had been deleted; the installer now goes on with a note. A second installation from the installed program kept v0.16.0 for rollback. The rollback itself was not run.
- **Firewall**, the helper's code with real nftables in a separate network namespace, IPv4 and IPv6: deny by default kept SSH and the panel open, a change that was not confirmed was taken back in time, rules flushed by the distribution's `nftables.conf` were reported as missing and worked again after loading the panel's file. No reboot.
- **WireGuard**, in the same way with real tunnels: a gateway whose LAN is on a VLAN adapter, a changed IPv6 network on a running interface, taking over a file edited by hand, and refusing a network the host is on.
- **VMware**, the panel's VM code with real `vmrun` and `vmware-vdiskmanager` on a blank VM of 4 GB that was not registered: a VM or snapshot with a linked clone is not deleted, even when the clone is not in the list; full clone, grow, defragment, compact; snapshot and revert of a running VM.

On test VMs, the same build and then the repaired programs:

- **Debian 13 without Workstation**, created and started in the panel: installing, signing in, an upgrade and rolling back and forth. A package installation went on while the panel and its helper restarted. After a reboot with the `nftables` service on, the panel's firewall rules were in force. The panel followed a changed address after about a minute, without a restart. A Wake-on-LAN task sent its packet at the planned minute.
- **A real USB drive** in that VM with FAT, btrfs, LUKS, LVM and swap: mounting and unmounting, a drive in use is not ejected, ejecting.
- **Windows 11 without Workstation**, installed by the panel's unattended setup: installing, signing in, rolling back, the firewall service with its folder permissions, rules with Chinese comments, a trial taken back, uninstalling. 49 of 54 Go test packages passed. The others hold tests that expect Linux, one that is too tight for a slow machine, and one where Windows reports a closed UDP port as unknown.

Found and repaired: a scripted installation left the new panel stopped; on Windows the first installation could fail while the system scanned the program, `uninstall` could not delete itself, and `rollback` without an earlier version stopped the panel.

## Console Mouse (2026-12-25)

FR-063 on `ubuntu.owoserver.com`, Workstation 26.0.0, throwaway VMs booted from the Windows 11 ISO, without disk and network.

| Item | Result |
|---|---|
| Before the change | The mouse reached neither Windows Setup nor an installed Windows 11 desktop without a USB controller; the keyboard did. |
| Mouse device | With the pointer-type encoding announced: no USB controller, USB 2.0 and USB 3.1 with the ordinary mouse did nothing; USB 2.0 or 3.1 with `mouse.vusb.useBasicMouse = "FALSE"` worked. |
| Announcement | Same VM, same settings: nothing without encoding -257, pointer and clicks with it. |
| The fix | Passed: a VM configuration written by the new code, the built console page with noVNC, hover highlighted a button and a click opened a list in Windows Setup. The panel's relay, unchanged, was replaced by a plain pipe. |
| Installed desktop | Passed, tried by the owner with the installed panel: a Windows 11 test VM without VMware Tools got the settings from its details page, and the mouse worked in the console. |
| Not tried | Linux guests, guests with VMware Tools, a Windows host. |

## Power Operations Without VMware Tools (2026-12-25)

FR-086 on a Linux development machine, Workstation 26.0.0, temporary VMs without a system or disk only; the host's own VMs were not touched.

| Item | Result |
|---|---|
| Before the change | vmrest `shutdown` cut the power and reported success. After 10 minutes of running, `shutdown`, `off` and `suspend` stopped at the prompt `msg.tools.toolsImage` and never finished; `vmrun reset soft` and `stop soft` kept waiting. |
| Panel API (new program, private vmrest) | After more than 11 minutes: shut down and restart answered `noTools` and the VM went on running; force off and suspend finished without a prompt, `tools.remindInstall = "TRUE"` was written to the `.vmx`, suspend left a `.vmss`, and the VM started again. |
| Stuck VM | Made stuck by asking vmrest for a force off directly: `/prompt` named the prompt and was empty for a running VM; ending a protected VM without its name was refused; ending the process worked and the VM started again. |
| Release | Ending a private vmrest (SIGTERM, SIGKILL) dropped the prompt and the VM exited by itself. The panel's "Release" button was not pressed on this machine: it restarts the system's `owohost-vmrest`. |
| Shutdown script | A VM without Tools was suspended (11 minutes after power-on, about 5 s). |
| Revert to snapshot | Reverting a running VM does not hang. |
| Not verified | A VM with Tools (`checkToolsState` should say `running`), a real host shutdown, a Windows host, old Workstation without `vmcli`. |

Found on the way: `vmrun checkToolsState` exits with 254 when the state is `unknown`; the panel goes by what it prints.

## vmrest segfaults with a running VM (2026-12-25)

Linux development machine, Workstation 26.0.0, a private `vmrest` with temporary VMs without an operating system. The host's `owohost-vmrest` service and existing VMs were not touched.

| Item | Result |
|---|---|
| Before | The service segfaulted 36 times in about three hours with one VM running. A private `vmrest` with default options and 4 running VMs crashed 4 times in 200 seconds, with the same stack (`cnxCache.gcLoop` → `VigorOnline_Release`) |
| `--cnx-ttl 60` | No crash, but vmrest served the old configuration and power state after changes made elsewhere, and the hint dialog of a VM shut down from inside stayed open. Not used |
| After | New list reading against a private `vmrest`, 3 running VMs, 227 rounds in 240 seconds: no connection opened, no crash. Paused (by `vmrun` and by the panel's call), suspended, started and stopped elsewhere all read correctly. With vmrest stopped, the first read kept the state, the second showed offline, and it recovered |
| Not verified | The installed service running the new program and unit, pausing from the Workstation window, a Windows host, a vmrest on another computer |

## Console Keys (2026-12-25)

FR-087 on `ubuntu.owoserver.com`, Workstation 26.0.0, a throwaway VM booted from the Windows 11 ISO, with the built console page; the panel's relay was replaced by a plain pipe.

| Item | Result |
|---|---|
| Keys pressed in the browser | Passed: Shift and Caps Lock, symbols, Ctrl+C, Shift+F10, Alt+Space, Alt+F4, F7, arrows. |
| Without Shift held | Capitals and symbols arrived as small letters and digits, so typed text holds Shift itself. |
| Paste text | Passed: all printable ASCII characters and three lines arrived exactly. |
| Send keys | Alt+F4 closed the window. The Win combinations were not tried: Windows Setup has no Start menu. |
| Shared clipboard | Not possible. A second viewer offered text to a Windows 11 VM with VMware Tools running: Ctrl+V in the guest gave nothing, and no copied text came back. |
| Not tried | Keyboard lock with a real system (the browser test stands in for it), Linux guests, a Windows host. |
