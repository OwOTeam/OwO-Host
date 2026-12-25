# OwO! Host

English · [简体中文](README.zh-CN.md)

A management panel for a host and its virtual machines (formerly OwO! VM), installed on the host. From a browser you can see the machine's CPU, memory, disks, network adapters and hardware, manage host access (WireGuard, internal DNS, accounts, SSH certificates, firewall, port forwarding and dynamic DNS), manage virtual machines when VMware Workstation is installed, see who did what, and let it update itself from GitHub. Source code: <https://github.com/OwOTeam/OwO-Host>, open source under AGPL-3.0, see [License](#license).

- Runs on Linux or Windows x64 as a single program with the web pages built in; no Node.js or Go needed.
- VMware Workstation is optional: without it only the VM pages are hidden, everything else works.
- Listens on the machine's LAN address and requires HTTPS there; it can listen on several LAN addresses, IPv4 and IPv6, at once. It never listens on a public address: the panel is for the LAN only. Open the sign-in entry first, then sign in with an account on the host.
- Running VMs are not affected when the panel or vmrest stops or is upgraded.
- The interface is available in English and Simplified Chinese, see [Language](#language).

Current state: feature complete. The main functions have been verified against a real Workstation on Windows and Debian, and it runs as a systemd service on Linux. A full host reboot and on-hardware acceptance of newer functions such as USB storage and port changes are still open; see the [plan](docs/PLAN.md) and the [on-hardware checklist](docs/WORKSTATION-VALIDATION.md).

## Screenshots

The screenshots use mock data (`mock-vmrest`); VM names and paths are examples. They show the Chinese interface.

![VM inventory: power state, search, filters, one common power button per row](docs/images/vms.png)

| VM details | Dark appearance |
|---|---|
| ![VM details: properties, power actions, high-risk actions and network](docs/images/vm-detail.png) | ![VM inventory in the dark appearance](docs/images/vms-dark.png) |

![CLI reference: every owohostctl command can be searched and copied](docs/images/cli.png)

## Features

| Page | Path | Content |
|---|---|---|
| Host overview | `/` | CPU, memory, capacity and read/write speed of every disk, live figures and 5-minute trends of the network adapter you choose (remembered in the browser); "Needs attention" appears at the top when something is wrong; VMware summary; running VMs can be ranked by CPU, memory, disk I/O, network or disk space; with a discrete GPU, its memory use, load, temperature and power; with Cockpit installed, one click opens it (otherwise "Settings" gives the install command or installs it in the background). "Edit view" lets you arrange the cards and add ones that act directly: VM power, port forwards, Wake-on-LAN, services and lights, or show the state of alerts, coming tasks, recent operations, WireGuard and nodes; the layout is saved with your account. Administrators with [paired panels](#sync-the-overview-with-a-paired-panel) can keep it the same there |
| Devices | `/devices` | USB and PCI/PCIe devices, refreshed every 5 seconds, searchable; devices without a name or permission are marked. On Linux, mount, unmount and safely eject USB sticks and external drives; every page shows a notice when a USB device is plugged in or removed |
| System health | `/health` | Drive health and temperature, SMART attributes and self-test log of each drive, recent serious system errors, number of unclean shutdowns |
| System logs | `/logs` | Linux only: SSH sign-ins (with the source IPs that failed most), sudo, login sessions, system and kernel logs (filter by level, service, keyword), package changes, boot history |
| Processes and services | `/processes` | Top processes; state of system services, those on the allowed list can be started and stopped |
| Virtual machines | `/vms` | Inventory, power state, search, filters, sorting, notes; one common power button per row; "New VM" opens the wizard at `/vms/new`, which can also install Windows 11 without a TPM |
| VM details | `/vms/<id>` | Properties, power actions, CPU usage, network, hardware, snapshots, note, this VM's operation history, delete; "Edit settings" opens `/vms/<id>/edit` |
| Console | `/vms/<id>/console` | See and control a running VM's screen in the browser; send Ctrl+Alt+Del, scale, change the resolution, full screen |
| Scheduled tasks | `/schedules` | Power VMs on and off by weekday and time; wake other machines on the LAN with Wake-on-LAN, on schedule or at once. Without VMware Workstation it only wakes machines |
| System images | `/images` | Install ISOs in one directory: upload (up to three at a time), view, delete, use them when creating or editing VMs |
| Virtual networks | `/networks` | VMware virtual networks (VMnet) and NAT port forwarding; on Linux vmrest cannot change port forwarding |
| Alerts | `/alerts` | Current alerts, notification channel status, history; send a test message; performance thresholds for the host and each VM |
| Operation history | `/operations` | Who did what and when: power actions (blocked ones included), sign-ins, setting changes, USB connect and remove, updates, newest first, with the account and its address |
| Software update | `/update` | Check GitHub for a new version, read the release notes, update in one click |
| Host accounts | `/accounts` | Linux only: create and delete users and groups, change group members; per user, whether and how they may sign in over SSH |
| SSH certificates | `/ssh-certs` | Linux only: create a user CA, issue certificates (the private key is exported only with a passphrase), revoke |
| WireGuard | `/wireguard` | Linux only: install WireGuard, create or adopt interfaces, IPv4 with optional IPv6 (optionally a LAN gateway, guarded over IPv4 and IPv6), add, disable and delete users, download client configurations and QR codes at any time, start/stop, diagnose and repair; as a client, import or fill in a tunnel to a server elsewhere and connect or disconnect it |
| Internal DNS | `/dns` | Linux only: give devices in your network names that work on everything connected through WireGuard, without editing hosts files; single names or a name with everything below it, import from hosts, sort into groups, replace a public name; other names go to an upstream server such as the router |
| Firewall | `/firewall` | Linux and Windows: allow and deny rules, optional deny by default; every change is a 90-second trial kept only when you confirm |
| Port forwarding | `/forwards` | Forward a TCP or UDP port of the host to another LAN device; both ends are checked before adding; expand for status, traffic, rates and connections |
| Dynamic DNS | `/ddns` | Update Cloudflare A or AAAA records when the public address changes |
| Terminal | `/terminal` | Off by default, super administrators only: a shell or SSH connection from this host in the browser |
| Connections and keys | `/connections` | Turned on with the terminal: saved SSH connections (can use private keys already in `~/.ssh`), `authorized_keys` and key pairs |
| CLI reference | `/cli` | Every `owohostctl` and `owohost` command, searchable and copyable |
| Access control | `/access` | Super administrators only: permission groups that decide which users and groups on the host can sign in and which areas they can use |
| Lighting (experimental) | `/lighting` | RGB lights of memory, coolers and motherboard through a local OpenRGB: preview, off, single color, effects; settings are applied again when the panel starts. Setup under [Lighting](#lighting-experimental) |
| Storage cleanup | `/cleanup` | Linux only: size of the package cache, unneeded packages, old system logs and crash reports; clean each category after confirming |
| Nodes | `/peers` | Pair with other OwO! Host panels on the LAN to see their host, GPU, VM and alert status (read only), get an alert when one is unreachable, leave messages for its administrator, keep the overview the same on both |
| Backups | `/backups` | Linux only: the panel's own pre-deploy, update and migration backups and deploy uploads; delete one at a time, with your password each time; the current rollback copy is kept |
| Settings | `/settings` | Five parts. Panel: title and terminal. Notifications: alert channels, email, USB messages, buzzer alerts (experimental, Linux only, needs the `pcspkr` module and a motherboard buzzer). Virtual machines: VM folders. Components: programs some pages need. Danger zone: sign-in entry, listen address and port, vmrest account |

The user menu at the top right switches the appearance (light, dark, system), the interface style (Classic: flat, the default; Glass: floating translucent sidebar and top bar) and the language. The first two are remembered in the browser. The sidebar's groups fold; on narrow screens the navigation moves to the top.

## Language

- **Web panel:** follows the browser's language; anything other than Chinese shows English. Switch it in the menu at the top right. The choice is remembered per browser.
- **`owohostctl`:** follows the terminal's locale (`LANG`, `LC_ALL`) or, on Windows, the display language. Set `OWOHOST_LANG=en` or `zh-CN` to override.
- **Alerts, email and notifications** have no reader of their own: they use the system language of the service, or what you set with `owohostctl config set language en|zh-CN|auto`.

## Before you start: pick your system

The deployment steps are written per system; read only the one for your host:

- **[Linux deployment guide](#linux-deployment-guide)**: Debian, Ubuntu and other systemd systems. The panel runs as a system service, starts at boot, and shuts VMs down cleanly before the host powers off.
- **[Windows deployment guide](#windows-deployment-guide)**: Windows 10 and 11. The panel runs as a scheduled task after sign-in; no administrator rights needed.

Using the panel afterwards is the same on both, see [Using the panel](#using-the-panel-both-systems). To try it without installing, see [Try it without installing](#try-it-without-installing).

---

## Linux deployment guide

For x64 systems with systemd such as Debian and Ubuntu. Run the commands below in a terminal on the host.

### 1. Prepare

- Optional, for managing VMs: VMware Workstation (it ships `vmrest` and `vmrun`). Without it the panel hides its VM pages. You can add it at any time. The panel never installs it for you: download it from the Broadcom support portal ([how to download](https://knowledge.broadcom.com/external/article/344595/downloading-vmware-workstation-pro.html)), accept its licence there, install it, then run `sudo owohostctl install -vm-dir <VM directory>` (again).
- An account that can use `sudo`.
- Decide which user owns the VMs (usually your own) and which directory holds them.

### 2. Install (pick one)

#### Option A: release package (recommended)

1. Download `owo-host-<version>-linux-x64.tar.gz` and `SHA256SUMS.txt` from the [GitHub releases page](https://github.com/OwOTeam/OwO-Host/releases), verify and unpack:

   ```sh
   sha256sum -c SHA256SUMS.txt --ignore-missing
   tar xzf owo-host-<version>-linux-x64.tar.gz
   cd owo-host-<version>-linux-x64
   ```

2. Install:

   ```sh
   sudo ./owohostctl install -vm-user <user who owns the VMs> -vm-dir <VM directory>
   ```

   The panel runs as the `-vm-user` account. `-vm-dir` may be repeated; leave it out without Workstation. With Workstation the installer asks which VM to protect (Enter to skip). It then starts the panel and prints the sign-in address. `owohostctl` is then in `/usr/local/bin`, so later use `sudo owohostctl …`.

#### Option B: deploy from source

Needs Go 1.26+, Node.js 22.12+, npm and git. Run as a regular user in the repository; the script calls `sudo` where root is needed:

```sh
scripts/deploy-linux.sh -vm-dir /srv/vms    # first time
scripts/deploy-linux.sh                     # later updates
```

It builds the web pages and both programs (the version is the latest release plus the commit), runs `owohostctl install`, then `owohostctl doctor`. Safe to repeat: configuration and data are kept, a reinstall keeps the previous user, directories and autostart choice and restarts a running panel, and an old OwO! VM installation is migrated first. Arguments after the script name are passed to `install`.

### 3. Set up the vmrest account

The panel reads and controls VMs through vmrest, which needs an account:

```sh
sudo owohostctl vmrest-setup
```

It asks once for an account and password, writes them into vmrest as the VM owner, hands them to the panel and restarts both. The password needs 8 to 12 characters with uppercase, lowercase, digits and symbols. You can also do this on the panel's "Settings" page after signing in.

### 4. Make the panel list your VMs

- **To create, clone or register VMs in the panel**, tell it where they live:

  ```sh
  sudo owohostctl config set vm-dir <VM directory>
  ```

- **Existing VMs** must be registered once to appear. With a desktop, open each once in Workstation; without one, choose "Register existing VM" on the panel's "Virtual machines" page and enter the full `.vmx` path (inside the directory above; the file and its folder must belong to the VM owner, so after copying one in run `sudo chown -R <user>: <VM folder>`).

### 5. Open the panel and run the health check

```sh
sudo owohostctl url       # prints the sign-in address with the sign-in entry
sudo owohostctl doctor    # health check; offers to repair what it can
```

The panel listens on the LAN address, over HTTPS (see [LAN access](#lan-access) to choose). The sign-in address looks like `https://192.168.1.10:8780/k3f9x2ab`: the last part is the sign-in entry, and without it every path returns 404. The certificate is self-signed, so the browser warns the first time; accept it.

Sign in with an account on the host, the same username and password as for SSH: root with a password set, or a member of sudo (wheel). Other users must be added to a permission group on the "Access control" page, see [Sign-in and permissions](#sign-in-and-permissions).

On Linux only root can read the panel's configuration, so put `sudo` before every `owohostctl` command.

### Everyday management (Linux)

```text
sudo owohostctl                     interactive menu with the common actions
sudo owohostctl status              status, address, whether the panel answers
sudo owohostctl start | stop | restart
sudo owohostctl logs [-n 100] [-f]  logs (from the systemd journal)
sudo owohostctl config              show configuration; config set <key> <value>; config protect add|rm <name>; config host add|rm <domain>
sudo owohostctl entry [reset]       show the sign-in address; reset picks a new random entry
sudo owohostctl autostart on|off    start at boot
sudo owohostctl uninstall [-purge]  uninstall; data is kept unless -purge
```

Without `-purge`, uninstalling also keeps `/var/lib/owohost-admin`: the key of the SSH certificate authority and the panel's WireGuard records. `-purge` deletes it for good. Either way `/etc/wireguard` stays, and WireGuard, the firewall and internal DNS keep running as they are set up.

All commands and flags are on the panel's "CLI reference" page or in `owohostctl help`. Stopping, restarting or uninstalling the panel **does not affect running VMs**. Configuration changes apply after a restart, and `config set` offers to restart.

Installed services:

| Service | Purpose |
|---|---|
| `owohost` | The panel, running as the VM owner |
| `owohost-vmrest` | vmrest running as the VM owner, on a Unix socket only |
| `owohost-guests` | Shuts down all still-running VMs together when the host powers off; VMs without VMware Tools running are suspended instead |
| `owohost-update.path` | Installs updates the panel has downloaded and verified, see [Update and rollback](#update-and-rollback-linux) |
| `owohost-admin` | Root service: checks sign-in passwords and, with host access management on, performs the actions of those pages, see below |

`uninstall` does not stop `owohost-guests`, because stopping it powers off every running VM.

### Host access functions (Linux)

The root service `owohost-admin` always runs: the panel runs as a regular user and cannot read `/etc/shadow`, so this service checks sign-in passwords with the system's `unix_chkpwd`. Nobody can sign in while it is down; `sudo owohostctl doctor` detects and repairs that.

Host accounts, SSH certificates, WireGuard, internal DNS, firewall and USB storage must be turned on separately:

```sh
sudo owohostctl admin on     # off turns off only these; sign-in is unaffected
```

The service accepts only the panel user and performs only the actions of those pages. Each change asks for your password again and is written to the operation history. The firewall uses the panel's own nftables table; when the panel changes port, both ports are allowed; with deny by default, UDP 8781 for node discovery, the ports of WireGuard interfaces and, on those interfaces only, port 53 for internal DNS are also allowed. `sudo owohostctl services add|rm <service>` decides which system services the "Processes and services" page may start and stop; none by default. Port forwarding and dynamic DNS need nothing turned on.

### Update and rollback (Linux)

- **In the web page:** choose "Download and update" on the "Software update" page. The panel downloads and verifies, the root helper (`owohost-update.path`) verifies the signature and version again, replaces the panel and `owohostctl`, and restarts the panel; no root password needed. `sudo owohostctl autoapply off` turns the helper off; the page then only downloads and verifies and shows `sudo owohost apply-update -data /var/lib/owohost`; run it in a terminal, then `sudo systemctl restart owohost-admin owohost`.
- **In a terminal:** `sudo owohostctl update` shows the new version and release notes, then downloads, verifies, replaces and restarts after you confirm.
- **Deployed from source:** pull the new code and run `scripts/deploy-linux.sh` again.
- **Rollback:** `sudo owohostctl rollback` switches the panel and `owohostctl` back to the versions before the update (`.previous` in `/usr/local/bin`) and restarts what was running; run it again to switch forward.

How updates are verified is under [Software update](#software-update).

### Upgrading from OwO! VM (Linux)

**Upgrading from v0.7 to v0.8 or later**, run `sudo owohostctl upgrade <new owohost>` (or `install`) once on the host: it gives the root password-checking service the new program. If you only updated in the web page, the sign-in page asks you to run `sudo owohostctl doctor` to repair it. Afterwards, `sudo owohostctl url` shows the new address with the sign-in entry.

Versions from before the rename cannot find the new releases in the web page and need one manual upgrade: unpack the new release and run `sudo ./owohostctl migrate` in it (`install` and `upgrade` do this first too). It renames `/etc/owovm`, `/var/lib/owovm` and the `owovm*` services to `owohost`; services that were on stay on and VMs keep running. The root helper then migrates the firewall table and sshd configuration fragment on start: the old ones are removed only after the new ones are in effect, and kept if sshd rejects them. Sign in again afterwards. The old commands `owovm`, `owovmctl` and `OWOVM_*` environment variables work until the next version.

### File locations (Linux)

| Content | Location |
|---|---|
| Programs | `/usr/local/bin/owohost`, `/usr/local/bin/owohostctl` |
| Configuration (vmrest account, listen address, extra arguments; root-readable only) | `/etc/owohost/env` |
| Data (certificate, sign-in entry, permission groups, records, notes and so on) | `/var/lib/owohost` |
| Logs | systemd journal: `sudo owohostctl logs` or `journalctl -u owohost` |

In `/etc/owohost/env`, `OWOHOST_LISTEN` is the address browsers use, `OWOHOST_LANG` is the language of alerts and email, and `OWOHOST_ARGS` holds extra arguments such as `-protect "name"` and `-host domain`. Use `owohostctl config` rather than editing by hand.

### Manual installation (without owohostctl)

`owohostctl install` does the following; use this only when you need to control each step:

1. Copy `owohost` and the release's `deploy/` directory to the host and run:

   ```sh
   sudo bash deploy/install.sh ./owohost <user who owns the VMs> <VM directory>
   ```

   Several directories may be listed; without VMware Workstation leave them out. The script can be run again: it keeps an existing `/etc/owohost/env` and what you turned off (autostart, passwordless updates), and restarts the services that were running.
2. Set up the vmrest account (only with Workstation), turn on the sign-in service, then start:

   ```sh
   sudo owohostctl admin off        # writes and starts owohost-admin, sign-in only
   sudo -u <user> -H vmrest -C
   sudo nano /etc/owohost/env       # vmrest account, listen address, -protect and so on
   sudo systemctl start owohost-vmrest owohost
   ```

### Linux troubleshooting

| Symptom | Cause and fix |
|---|---|
| `owohostctl status` shows no address or a permission error | Only root can read the configuration; use `sudo` |
| The panel says vmrest is unauthorized | `sudo owohostctl vmrest-setup` |
| The panel cannot reach vmrest | See why with `sudo systemctl status owohost-vmrest`; `sudo owohostctl doctor` can restart it |
| Without VMware Workstation, sign-in fails after installing and the service keeps restarting | Older service files required vmrest to run. Run `sudo owohostctl install` once more to get the new ones: without Workstation `owohost-vmrest` is then skipped and the panel runs |
| A VM is missing from the inventory | It is not registered yet, see [step 4](#4-make-the-panel-list-your-vms) |
| The sign-in page says the sign-in service is not running | `sudo owohostctl doctor` reinstalls and starts `owohost-admin` |
| The deploy script says npm is missing | This terminal cannot find npm; install Node.js or add npm's directory to `PATH` |
| A name from "Internal DNS" does not open on a device | Import its WireGuard configuration again, or set the `DNS = …` line shown under "Set up devices". Turn off "Secure DNS" in the browser or "Private DNS" in Android. A service on another port needs the port in the address: `http://git.home.arpa:3000` |
| "Internal DNS" says port 53 is in use | The message names the program. Stop it, or let it listen only on other addresses |
| VMs are "Suspended" after the host powered off | VMware Tools was not running in them, so they could not be shut down and were suspended to keep their state; install the Tools |

---

## Windows deployment guide

For Windows 10 and 11 x64. Run the commands below in PowerShell.

### 1. Prepare

- Optional, for virtual machines: VMware Workstation Pro (it ships `vmrest.exe` and `vmrun.exe`). Without it the VM pages are hidden and everything else works; download Workstation yourself from the Broadcom support portal and accept its licence there ([how to download](https://knowledge.broadcom.com/external/article/344595/downloading-vmware-workstation-pro.html)).
- A regular user is enough; no administrator rights. Install with the Windows account you normally run VMs with.

### 2. Install

1. Download `owo-host-<version>-windows-x64.zip` and `SHA256SUMS.txt` from the [GitHub releases page](https://github.com/OwOTeam/OwO-Host/releases) and check the hash:

   ```powershell
   Get-FileHash .\owo-host-<version>-windows-x64.zip -Algorithm SHA256
   ```

   The value must equal the matching line in `SHA256SUMS.txt`. Then unpack.
2. Install from the unpacked directory:

   ```powershell
   .\owohostctl.exe install -source vmware -manage-vmrest
   ```

   `-manage-vmrest` makes owohostctl start and watch vmrest as well (recommended); without it you run vmrest yourself (it listens on `127.0.0.1:8697` by default). The installer asks for the vmrest address and a VM to protect; press Enter for the defaults.

It does the following:

- Copies `owohost.exe` and `owohostctl.exe` to `%LOCALAPPDATA%\OwOHost\bin`.
- Registers a hidden scheduled task `OwOHost` that runs after you **sign in**, in your session (where Workstation's VMs live). It does not run while nobody is signed in; to run from boot, set up Windows automatic sign-in for this account.
- The task runs a small supervisor that restarts the panel (and vmrest with `-manage-vmrest`) after a crash, after 2 seconds at first and at most 60.
- The vmrest password is encrypted with Windows data protection (DPAPI); only your account can decrypt it.

Afterwards manage it with `%LOCALAPPDATA%\OwOHost\bin\owohostctl.exe`, or add that directory to `PATH`. Below it is written `owohostctl`.

### 3. Set up the vmrest account

```powershell
owohostctl vmrest-setup
```

It asks once for an account and password, writes them into vmrest, hands them to the panel and restarts the panel (with `-manage-vmrest`, vmrest too; without it, it reminds you to restart vmrest). The password needs 8 to 12 characters with uppercase, lowercase, digits and symbols. You can also do this on the "Settings" page.

### 4. Make the panel list your VMs

- VMs you have opened in Workstation are registered automatically and appear in the inventory.
- To create, clone or register VMs in the panel, set the VM directory first:

  ```powershell
  owohostctl config set vm-dir D:\VMs
  ```

### 5. Open the panel and run the health check

```powershell
owohostctl url       # prints the sign-in address with the sign-in entry
owohostctl doctor    # health check; offers to repair what it can
```

The panel listens on the LAN address, over HTTPS (see [LAN access](#lan-access) to choose). The sign-in address looks like `https://192.168.1.20:8780/k3f9x2ab`: the last part is the sign-in entry, and without it every path returns 404. The certificate is self-signed, so the browser warns the first time; accept it.

Sign in with a local account of this computer, the same username and password as for Windows (not the PIN): members of Administrators manage everything; other users must be added to a permission group on the "Access control" page, see [Sign-in and permissions](#sign-in-and-permissions).

### Everyday management (Windows)

```text
owohostctl                     interactive menu with the common actions
owohostctl status              status, address, whether the panel answers
owohostctl start | stop | restart
owohostctl logs [-n 100] [-f]  logs
owohostctl config              show configuration; config set <key> <value>; config protect add|rm <name>; config host add|rm <domain>
owohostctl entry [reset]       show the sign-in address; reset picks a new random entry
owohostctl autostart on|off    start after sign-in; off only disables the scheduled task
owohostctl uninstall [-purge]  uninstall; data is kept unless -purge
```

Uninstalling also removes the firewall service. If you ever ran `owohostctl admin on`, run it in a terminal opened with "Run as administrator". Firewall rules set in the panel stay in effect: change them in Windows Defender Firewall, where their names start with "OwO! Host". The `owohostctl.exe` you uninstall with is moved to your temporary folder, because Windows does not delete a running program; the output says where.

All commands and flags are on the panel's "CLI reference" page or in `owohostctl help`. Stopping, restarting or uninstalling the panel **does not affect running VMs**. Configuration changes apply after a restart, and `config set` offers to restart.

### Host access functions (Windows)

On Windows only the firewall page needs an extra service; it uses Windows Firewall. Turn it on in PowerShell opened with "Run as administrator":

```powershell
owohostctl admin on
```

This installs the `OwOHostAdmin` service. Run it again after upgrading the panel. Host accounts, SSH certificates, WireGuard, internal DNS and USB storage are Linux only. Sign-in, port forwarding and dynamic DNS do not need this service.

### Update and rollback (Windows)

- **In the web page:** choose "Download and update" on the "Software update" page; the panel downloads and verifies, replaces itself and `owohostctl`, and restarts; the page reloads.
- **In a terminal:** `owohostctl update` shows the new version and release notes, then downloads, verifies, replaces and restarts after you confirm.
- **Rollback:** `owohostctl rollback` switches the panel and `owohostctl` back to the versions before the update and restarts the panel; run it again to switch forward.

How updates are verified is under [Software update](#software-update).

### Upgrading from OwO! VM (Windows)

After upgrading from v0.7 to v0.8 or later, `owohostctl url` shows the new address with the sign-in entry; sign in with a Windows account.

Versions from before the rename cannot find the new releases in the web page and need one manual upgrade: unpack the new release and run `.\owohostctl.exe migrate` in it (`install` and `upgrade` do this first too). It renames `%LOCALAPPDATA%\OwOVM`, the scheduled task `OwOVM` and the service `OwOVMAdmin` to OwOHost, along with the firewall rule group; VMs keep running. If the old version installed the firewall service, run it in a terminal opened with "Run as administrator". Sign in again afterwards. The old commands `owovm`, `owovmctl` and `OWOVM_*` environment variables work until the next version.

### File locations (Windows)

| Content | Location |
|---|---|
| Programs | `%LOCALAPPDATA%\OwOHost\bin` |
| Configuration (vmrest password and alert addresses are encrypted) | `%LOCALAPPDATA%\OwOHost\config.json` |
| Data (certificate, sign-in entry, permission groups, records, notes and so on) | `%LOCALAPPDATA%\OwOHost\data` |
| Logs | `%LOCALAPPDATA%\OwOHost\logs\owohost.log`, or `owohostctl logs` |

### Windows troubleshooting

| Symptom | Cause and fix |
|---|---|
| The panel is not running after a reboot | The scheduled task runs only after **sign-in**; then check `owohostctl status` and `owohostctl logs` |
| The panel cannot reach vmrest | vmrest is not running: `owohostctl config set manage-vmrest on` to have owohostctl watch it, or start `vmrest.exe` yourself |
| The panel says vmrest is unauthorized | `owohostctl vmrest-setup` |
| Other computers on the LAN cannot open it | The address lacks the sign-in entry (`owohostctl url`), or Windows Firewall does not allow the panel's port |
| `admin on` fails | It was not run in a terminal opened with "Run as administrator" |
| `admin on` says a folder was not created by an administrator | Someone else made it under `%ProgramData%\OwOHost`. Check what is inside, delete the folder and run the command again |

---

## Try it without installing

To try it without installing a service, unpack the release and run the panel directly; Ctrl+C exits. The commands add `-listen 127.0.0.1` so it opens only on this machine. After it starts, first open the sign-in address `http://127.0.0.1:8780/<entry>` (the commands below show how to find the entry), then sign in with an account on this computer. Data goes to `owohost` in the user configuration directory (Linux: `~/.config/owohost`, Windows: `%APPDATA%\owohost`); the sign-in entry is in its `entry.json`. Without VMware, use the bundled simulator `mock-vmrest` for the VM pages: it lists three VMs, and in the `cycle` scenario Atlas Linux changes power state every 10 seconds.

**Linux:** the panel cannot read `/etc/shadow`, so first run a sign-in-only helper as root in another terminal:

```sh
sudo ./owohost admin-agent -user "$USER" -access auth -socket /tmp/owohost-try.sock -state /tmp/owohost-try
```

```sh
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock                # host monitoring only
./mock-vmrest -scenario cycle &                                              # simulated vmrest, no VMware needed
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source mock   # VM pages with mock data
grep -o '"path":"[^"]*"' ~/.config/owohost/entry.json                        # sign-in entry
```

With a real vmrest: set up its account with `vmrest -C`, run `vmrest` in another terminal (it listens on `http://127.0.0.1:8697`), then:

```sh
export OWOHOST_VMREST_USER=account OWOHOST_VMREST_PASSWORD=password
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source vmware -endpoint http://127.0.0.1:8697
```

**Windows:**

```powershell
.\owohost.exe -listen 127.0.0.1                  # host monitoring only
.\mock-vmrest.exe -scenario cycle                # simulated vmrest (in another window), no VMware needed
.\owohost.exe -listen 127.0.0.1 -source mock     # VM pages with mock data
Select-String '"path":"[^"]*"' "$env:APPDATA\owohost\entry.json"   # sign-in entry
```

With a real vmrest: set up its account with `& "C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe" -C`, run `vmrest.exe` once more without `-C` and leave it running, then:

```powershell
$env:OWOHOST_VMREST_USER = "account"
$env:OWOHOST_VMREST_PASSWORD = "password"
.\owohost.exe -listen 127.0.0.1 -source vmware -endpoint http://127.0.0.1:8697
```

Other simulator scenarios: `steady` (nothing changes), `empty`, `auth` (authentication fails), `timeout`, `missing` (a VM disappears).

---

## Using the panel (both systems)

`owohostctl` commands below need `sudo` on Linux.

### Sign-in and permissions

Sign in with an account on the host, using the same username and password as for SSH or the desktop; the panel stores no passwords. These can sign in:

- root with a password set; members of sudo or wheel; on Windows, members of Administrators. They are super administrators and can use everything. An ordinary group you named wheel yourself does not count.
- Users, or all members of a system group, that a super administrator added to a permission group on the "Access control" page.

A permission group grants one of "None, View, Operate, Manage" in each of four areas:

| Area | View | Operate | Manage |
|---|---|---|---|
| Monitoring | Overview, devices, alerts, system health, processes | Mount and eject USB storage, start and stop listed services | — |
| Virtual machines | VMs, images, networks, operation history | Power, notes, VM groups | Create, change, snapshot, delete |
| Host access | Accounts, SSH certificates, WireGuard, internal DNS, firewall, forwarding, dynamic DNS | — | Change them |
| System | Settings, software update | — | Change settings, alert channels and panel title, install updates |

The terminal, SSH connections, access control and changing the VM folders are for super administrators only. The terminal is off by default; turn it on with `owohostctl config set terminal on` and restart the panel. A session lasts 12 hours and ends when the panel restarts; if an account is deleted, locked, removed from its groups or given a new password, it is signed out within 15 seconds, and changing a permission group signs out at once; terminals, consoles and live pages that are open end within seconds. 5 wrong attempts in a row from one source are rate limited for 1 minute. Actions that change the host ask for your password again, then not for 5 minutes.

On "Host accounts" and "SSH certificates", changes to an account that can become root, through sudo or a group such as admin, docker, lxd, libvirt or disk, also need that account's own current password. If it has none, change it on the host, for example with `sudo passwd <name>`. Those groups themselves are changed on the host, not in the panel. Only super administrators can add accounts to a system group that a permission group lists, and set the password or keys of, or issue a certificate for, the panel's own user or someone else in a permission group.

A new password leaves SSH certificates and public keys as they are. Before adding an account to one of these groups, look through its public keys and certificates: those issued earlier go on working, and the SSH certificates page marks them "Check"; revoke those you do not recognise.

**When someone leaves**: lock their account or take it out of the permission groups (it is signed out within 15 seconds), then look through what does not end by itself: SSH certificates, the public keys of every account, WireGuard users, port forwards, scheduled tasks and nodes.

### Levels and the new-user guide

The first time an account signs in, the guide opens: choose the language, the appearance and the interface style, choose a level, follow the animated tour of the key functions, then go on to the advanced ones if you like. It can be skipped at any point; skipping before the tour uses Standard. Accounts from before v0.18.0 see a notice about the new design once instead, where both interface styles can be tried.

| Level | For | Shows |
|---|---|---|
| Basic | People managing a host for the first time | Overview, devices, alerts, system health, virtual machines (power on, shut down, restart, console), operation history, settings, software update |
| Standard | Everyday upkeep | Also creating, editing, snapshots, forced power off and deleting of virtual machines, plus images, scheduled tasks, processes and services, system logs, storage cleanup, backups, nodes, lighting, CLI reference |
| Full | People who know networking and Linux | Everything, including virtual networks, accounts, SSH certificates, WireGuard, internal DNS, firewall, port forwarding, dynamic DNS, terminal, access control and the "Danger zone" in settings |

A level only decides what the panel shows; it is not a permission. To limit what someone may do, use permission groups. It belongs to the account, so it is the same in every browser. To switch it or open the guide again, click the user name at the top right. Opening a page above the level first explains its use and risk, and can show it just this once. Scheduled tasks, WireGuard, internal DNS, the firewall, port forwarding and dynamic DNS that are already in use also show at lower levels, view only. Accounts that signed in before the upgrade, or are in a permission group, start at Full.

### Pair with another panel

Both panels must listen on a LAN address. Call the one to be added A and the other B:

1. On A's "Nodes" page, choose "Generate pairing code". It is valid for 10 minutes.
2. On B's "Nodes" page, pick A in the list with "Compare fingerprint", or type A's address and choose "Next".
3. B shows a certificate fingerprint. Compare it group by group with "Certificate fingerprint" under "This panel" on A's "Nodes" page. Tick the box only if all of it is the same, then enter A's code.

If any group differs, stop: this may not be A. Check the address; if A's certificate was just replaced, reload its page and compare again. Panels of earlier versions can be paired too; when adding from the earlier version, it does not ask you to compare.

### Sync the overview with a paired panel

For super administrators with the same user name on both hosts, once the panels are [paired](#pair-with-another-panel) on the "Nodes" page. Both need v0.20.0 or later.

1. On the overview, click "Edit view", then "Sync".
2. Tick "Sync automatically" for the other panel; doing this at one end is enough. If the two overviews differ, choose which one to keep. Or use "Copy from" or "Copy to" to transfer it once.
3. "Appearance" and "Devices to wake" are synced too when ticked.

| You see | Meaning |
|---|---|
| No administrator with your user name | Nothing was transferred. Create the account on that host and give it sudo (Windows: Administrators), then try again |
| The other panel is too old | Update it first |
| The clocks are more than 10 minutes apart | Nothing was transferred. Set the time on both hosts, then try again |
| This host lacks what these cards need | The list names the cards and what is missing. Their places are kept, and they appear once it is there |

If the layout or the devices to wake were replaced by mistake, "Bring … back" in the same dialog restores what was there before. A panel that is offline catches up later.

### Missing components

The panel checks for the programs some pages need. When one is missing, the pages that use it show only how to install it, none of their other controls; Settings → Components lists them all:

| Component | Used by | When missing |
|---|---|---|
| VMware Workstation (optional) | Virtual machines, system images, virtual networks | These pages leave the sidebar and the overview says so; "Ignore" there turns the reminder off for your account, "Remind me again" in Settings → Components turns it back on. Scheduled tasks then only wake machines; tasks for VMs can be paused or deleted. The panel never installs it: download it from the Broadcom support portal, accept its licence there, install it, then run `owohostctl install` again |
| WireGuard (wireguard-tools, iptables, qrencode) | The WireGuard page | The page offers "Install WireGuard" |
| dnsmasq (dnsmasq-base) | The internal DNS page | The page offers "Install dnsmasq" |
| nftables | The firewall page (Linux) | The page offers "Install nftables" |
| smartmontools | Drive health under System health | The drive card shows how to install it |

The last three are checked once host access is turned on (`admin on`) on Linux. With apt, click "Install", confirm and enter your password again: the privileged service installs the packages with apt in the background (without recommended packages) and records it in the journal. Without apt, run the command shown on the page yourself; pages that cannot be installed from the panel also leave the sidebar.

### Sign-in entry

The panel appears only in a browser that has opened the sign-in entry: open `https://address:port/<entry>` first, then use any page; a browser that has not gets a plain 404 on every path, including the API. The entry is random on first start; change it on the "Settings" page or with `owohostctl entry set <entry>`, and view it with `owohostctl entry`. After a change everyone signs in again at the new address. The entry only hides the panel from scans; signing in is what protects it.

### LAN access

The listen address is `auto` by default: this host's LAN IPv4 address, network cards before VMware's and other virtual networks. When the address changes, for example by DHCP, the panel follows within about a minute; open it at the new address. On the "Settings" page you can tick up to four addresses to listen on at once, from this machine and the LAN (IPv4, or LAN IPv6 such as `fd00::`; IPv6 is off unless you tick it), and pick another port (1024 to 65535). Public addresses are never offered and `-listen` refuses them: the panel is never reachable from the internet. The panel restarts on the new addresses and everyone signs in again; within 90 seconds sign in at the new address and choose "Keep" to prove it is reachable, otherwise it switches back. If the panel manages the firewall, both ports stay open during the trial. `owohostctl config set listen <IP>[,<IP>…]` and `config set port <port>` pin them. If a chosen address is missing, for example because the network is not up yet at boot, the panel keeps trying and meanwhile answers where it can; "Settings" shows what it waits for.

- HTTPS is turned on automatically when listening on a non-local address.
- Without a certificate a self-signed one is generated, and the browser warns once. It is renewed by itself 30 days before it expires. To use your own, add `-tls-cert certificate -tls-key key` to the panel.
- To use a domain name, add it to the allow list with `owohostctl config host add <domain>`, otherwise it is refused as an unknown host. The self-signed certificate is then made again with the new name and the same key: browsers warn once more, paired nodes stay connected.
- Write requests are protected against cross-site requests; cookies carry HttpOnly and SameSite=Strict, plus Secure over HTTPS. Browsers send cookies to every port of the host, also to a VM's web page published there with port forwarding, so a session works only from the address that signed in. When your computer's address changes (another network, a VPN), sign in again.
- The panel takes up to 512 connections, 64 from one address; a reverse proxy on another host counts as one address. When it is full, a connection nobody has signed in on is given up, so a newcomer can still open the panel; people who are signed in are not affected. Connections whose client no longer takes or sends anything are closed. Live figures, consoles, terminals, uploads and downloads may take as long as they need.
- The panel cannot be shown inside another web page, and its pages run only its own scripts.

### Power actions

| Action | Available when | Notes |
|---|---|---|
| Power on | Powered off, suspended | Runs at once |
| Shut down | Running | Needs VMware Tools running |
| Restart | Running | Soft reset through `vmrun`, needs VMware Tools running |
| Suspend | Running | |
| Force power off | Running, paused | Like pulling the plug; every VM asks for confirmation |

While VMware Tools is not running in a guest (not installed, or the system is still starting), the panel does not shut it down or restart it, because VMware would turn the shutdown into a power cut. The page offers three ways instead: do it inside the guest from the console, install VMware Tools, or force off. A scheduled task in this state is recorded as failed. Before a force off or a suspend the panel turns on `tools.remindInstall` in the VM's `.vmx`; without it, a VM that has run for over 10 minutes stops at a VMware prompt and never finishes. Later power-ons in a Workstation window show a note asking to install the Tools.

When a VM is stuck while powering off or suspending (asked for elsewhere, for example), its details page says which prompt it waits for. Nothing can click that prompt. "Release" restarts vmrest, which drops the prompt so the VM finishes; other VMs keep running. If it is still stuck, "End VM process" is offered (Linux hosts only). Release needs a vmrest the panel manages: any Linux service install, and on Windows only when the panel runs vmrest itself.

The list shows one common button per row; restart, suspend and force power off are under "High-risk actions" on the details page. After a click the status shows "Shutting down" and so on until the next reading sees the real state. One VM runs one operation at a time.

Add **protected VMs** with `owohostctl config protect add "name"`. Before shutting down, restarting, suspending or forcing one off, you must type the name as shown; the server checks it, and calling the API without the name is refused. A lock badge marks the name.

### VM pages

- **Search and filters:** the search box matches name, path and note; all space-separated words must match. Filter by state; sort by name, state or configured memory.
- **Notes:** up to 200 characters per VM on its details page, shown in the list. Stored only in the panel's data directory; VM files are not changed.
- **CPU usage:** running VMs show a ring and a 5-minute trend. This is **the host's view**: the CPU time used by the `vmware-vmx` process of the VM, scaled by vCPUs to 0–100%, not the load inside the guest.
- **Network:** expand to read adapter type, VMnet, MAC and guest IP. Without VMware Tools the IP cannot be read, but the adapters still show.
- **Console:** first enable "Web console" under the advanced options of "Edit settings" (change while off; takes effect at the next power-on). Then "Console" appears on the details page and under a row's "More actions". It uses Workstation's built-in VNC, listening on the host only and relayed by the panel after sign-in, so the LAN cannot reach the VNC port. Needs "Operate" on virtual machines. Click the screen before typing; the browser keeps shortcuts such as Ctrl+W, and Ctrl+Alt+Del has a toolbar button. "Resolution" changes the guest's own resolution: follow the window, a common size or your own; the guest needs VMware Tools (open-vm-tools-desktop on a Linux desktop). Turning the console on also sets up the mouse (adding a USB controller if the VM has none). If a VM enabled earlier says it lacks the mouse settings, shut it down and press "Add mouse settings". For keys your computer or browser keeps (Win, Alt+Tab, Ctrl+W), use "Send keys", or go full screen in Chrome or Edge and press them; hold Esc to leave. "Paste text" types a piece of text into the VM (Latin letters, digits and symbols, with the US layout in the VM). The clipboard is not shared.
- **Installing VMware Tools:** on the details page of a running VM, "Maintenance → Install VMware Tools" puts the installer disc into its CD drive within seconds. Then open that drive in the guest and run `setup.exe`; the previous disc comes back afterwards. This is for Windows guests; in a Linux guest install open-vm-tools, on a desktop also open-vm-tools-desktop.

### Installing Windows 11

The "New VM" wizard can install Windows 11 by itself, also on a host without a desktop. It does so **without a TPM**, because only Workstation's own window can add a virtual one. Microsoft does not support such a system: monthly updates usually arrive but are not guaranteed, yearly feature updates may be blocked, BitLocker cannot unlock by itself, and company policies or game anti-cheat that require a TPM may not work. The wizard lists this and goes on only after you accept it.

1. Download a 64-bit Windows 11 ISO from Microsoft and upload it under "System images".
2. In the wizard choose Windows 11, read the effects and tick the box. It needs at least 2 vCPUs, 4096 MiB of memory and a 64 GiB disk.
3. Choose the ISO and "Automatic", then an edition and a user name. The language is that of the ISO.
4. Click "Create and install". By starting you accept Microsoft's Windows licence terms. The panel powers the VM on and opens its console; the desktop appears after 10 to 35 minutes, depending on the host.

Afterwards:

- **Set a password in Windows.** The new account is a local administrator without one; until then it cannot sign in remotely.
- Activate Windows with your own licence, and install VMware Tools (see above), which "Resolution" in the console needs.
- Both installer discs stay in the drives. Starting from them again does not erase the system: Setup shuts the VM down when it finds Windows on the disk. To delete the ISO from the library, power the VM off and empty its drive under "Edit settings" first.

If you need a TPM, choose "By hand", add it in Workstation, then install. Such a VM is encrypted, and the panel may be unable to power it on or change it.

### Alerts

The panel checks every 5 seconds and notifies **only when a state changes** (once when it appears, once when it clears). Current alerts are always visible, and the top bar shows their count.

| Alert | Condition | Severity |
|---|---|---|
| VM stopped unexpectedly | A running VM stopped, and this panel did no power action on it and reverted no snapshot in the last 10 minutes | Critical for protected VMs, otherwise warning |
| Cannot read the VM inventory | vmrest offline, authentication failure and so on, for 2 minutes; not on a host without VMware Workstation | Critical |
| Disk almost full | A volume reached its threshold, 90% by default (cleared 5 points below) | Warning unless changed |
| Performance threshold exceeded | A reading of the host or a VM stayed at its threshold; off by default, see below | As set |
| Drive failing, damaged or too hot | SMART predicts a failure, counts errors, or the temperature is over its limit | Critical when a failure is predicted, otherwise warning |
| Node unreachable | A paired panel has not answered for about 90 seconds | Warning |
| Node certificate changed | A paired panel shows a certificate with another key; accept it or unpair on the "Nodes" page | Warning |
| Internal DNS does not answer | Turned on, and no answer for 2 minutes; a warning when only the upstream servers fail | Critical |
| Repeated sign-in failures | 5 or more wrong passwords within 10 minutes | Warning |
| New version | Once per version | Info |

Shutting a VM down by hand in Workstation also raises "stopped unexpectedly", because the panel only knows whether it did it itself.

**Performance thresholds:** the "Performance thresholds" card on the "Alerts" page sets limits for the host (CPU, memory, any mounted volume, upload and download of the busiest network card) and for each VM (CPU, memory, disk space used, network packets per second). Each has a value, how long it must last (up to 3600 seconds) and a severity. Only the host's disk limit is on to begin with. Changing them needs "Manage" on the system section.

**Webhook notifications:** a channel is `format=address`, added on the host:

```text
owohostctl config alert add wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...
owohostctl config alert add text=https://ntfy.sh/your-topic
owohostctl config alert list
owohostctl restart
```

| Format | For |
|---|---|
| `wecom`, `dingtalk` | WeCom and DingTalk group robots (if a DingTalk robot requires a keyword, use `OwO! Host`) |
| `feishu` | Feishu group robots |
| `slack`, `discord` | Slack and Discord incoming webhooks |
| `text` | Plain text, such as ntfy |
| `json` (when the format is omitted) | Generic JSON with `schemaVersion`, `event` (`firing` or `resolved`), `key`, `severity`, `title`, `detail`, `time`, `host` |

After restarting, open the "Alerts" page and choose **Send test** to confirm delivery. Robot addresses contain a key; they never appear on command lines, pages or logs, and pages show only the format and host name.

**Email notifications:** set up under "Email notifications (SMTP)" at the bottom of the "Settings" page.

1. Pick your provider (QQ, 163, Gmail, Outlook, Alibaba Mail); server, port and encryption are filled in.
2. Enter the username and the **password or app password**. QQ and 163 need the authorization code from the mailbox settings, Gmail an app password.
3. Enter the sender (many services require it to match the account) and recipients (one per line, up to 10).
4. Choose **Send test email**; when it works, tick "Enable email notifications" and save.

`STARTTLS` (usually port 587) and `SSL/TLS` (usually 465) both verify the server certificate; a server without STARTTLS is refused rather than falling back to clear text. A saved password is never shown again; after changing the server, port, encryption or username, type it again.

### Lighting (experimental)

The panel does not drive hardware itself; it connects to a local OpenRGB server (`127.0.0.1:6742`, change with `-openrgb`). Only Corsair Vengeance RGB Pro DDR4 has been tested; other devices OpenRGB supports should work and are marked "Untested". Full list: [OpenRGB devices](https://openrgb.org/devices.html).

Linux (Debian 13 as an example):

1. Download the x86_64 AppImage from [OpenRGB releases](https://codeberg.org/OpenRGB/OpenRGB/releases) to `/opt/openrgb/OpenRGB.AppImage` and make it executable. Debian 13's libraries are too old for the `.deb`. A headless server also needs `sudo apt-get install libegl1 libglx0 libopengl0 libfontconfig1 libharfbuzz0b`.
2. Memory lights sit on the motherboard's SMBus: `echo i2c-dev | sudo tee /etc/modules-load.d/i2c-dev.conf`. If `sudo dmesg | grep -i smbus` reports an ACPI resource conflict (common on AMD boards), add `acpi_enforce_resources=lax` to `GRUB_CMDLINE_LINUX_DEFAULT` in `/etc/default/grub`, run `sudo update-grub` and reboot.
3. Run the OpenRGB server at boot, listening on localhost only:

   ```ini
   # /etc/systemd/system/openrgb.service
   [Unit]
   Description=OpenRGB server
   After=systemd-modules-load.service
   [Service]
   Environment=QT_QPA_PLATFORM=offscreen
   ExecStart=/opt/openrgb/OpenRGB.AppImage --appimage-extract-and-run --server --server-host 127.0.0.1
   Restart=on-failure
   [Install]
   WantedBy=multi-user.target
   ```

   Then `sudo systemctl enable --now openrgb.service`. An older boot-time "lights off" service of your own can be disabled and replaced by the panel's saved settings.

"Alert link" sets all lights to a chosen color while there are alerts and restores them afterwards.

Writing to the SMBus has a very small chance of corrupting a memory module's SPD, so try it in a maintenance window first. Changing lights needs "Manage" on the host area and your password again, and is recorded.

### Operation history

The "Operation history" page and each VM's details page list power actions (including those blocked by name confirmation), sign-ins (success, wrong password, rate limited), setting and host changes, USB connect and remove, and software updates. Each entry has time, user, source address, target, action and result, without passwords, sessions, the sign-in entry or vmrest credentials. The page shows the latest 500; records survive restarts.

### Software update

The panel asks GitHub releases for the latest stable version at startup and every 6 hours, sending nothing about this machine. When there is one, the top bar shows it and the "Software update" page shows the version and notes.

Updating in the page needs: "Manage" on the system area; a release with an ed25519 signature (`SHA256SUMS.txt.sig`) and the matching public key built into your panel; not a development build. On "Download and update" the panel downloads the release → verifies the checksum list's signature → checks the archive hash → extracts only the panel program → runs it to confirm the version → swaps it in → restarts. Any mismatch is refused and nothing changes. Running VMs are not affected; sign in again after the restart.

Turn checks off with `owohostctl config set update-check off`; the panel then never contacts GitHub. Per-system commands: [Linux](#update-and-rollback-linux), [Windows](#update-and-rollback-windows).

### Files in the data directory

| File | Content |
|---|---|
| `cert.pem`, `key.pem` | Generated self-signed certificate |
| `entry.json` | Sign-in entry and the cookie signing key |
| `access.json` | Permission groups |
| `guide.json` | Each account's level, and whether it has seen the guide and the notice about the new design |
| `overview.json` | Each account's overview layout, devices to wake, and the panels it syncs them with |
| `notices.json` | Which notices also go to alert channels (USB connect and remove) |
| `listen.json` | Listen address and port picked on "Settings" |
| `operations.jsonl` | Operation history; over 1 MiB it moves to `operations.1.jsonl` |
| `notes.json`, `groups.json`, `places.json` | VM notes, VM groups, where new VMs go |
| `title.json` | Panel title |
| `vmrest.json` | vmrest account set on "Settings" (encrypted on Windows) |
| `thresholds.json` | Performance alert thresholds |
| `forwards.json`, `forward-stats.json` | Port forwards and their counters |
| `ddns.json` | Cloudflare token and records |
| `connections.json`, `known_hosts`, `keys/` | Saved SSH connections, confirmed host keys, key pairs |
| `images/` | System images, unless another folder is set |
| `rgb.json` | Per-device lighting settings and alert link |
| `buzzer.json` | Buzzer alert settings |
| `schedules.json` | Scheduled tasks |
| `peers.json` | Paired nodes, tokens and messages |
| `alerts.jsonl` | Alert history, latest 200 |
| `email.json` | Email settings (the password is encrypted on Windows) |
| `update/pending/` | Verified update waiting to be installed |

The data directory is under "File locations" for [Linux](#file-locations-linux) and [Windows](#file-locations-windows). It holds private keys and the sign-in entry, so only the panel's user should have access.

### Panel program flags

When installed as a service, `owohostctl config` manages these; you normally do not write them.

```text
owohost [flags]
owohost version                                 print the version
owohost apply-update [-data directory]          install an update the panel downloaded
owohost rollback                                switch back to the previous program
```

| Flag | Default | Description |
|---|---|---|
| `-source` | `none` | `none`, `mock` or `vmware` |
| `-endpoint` | empty | vmrest address; with `mock` it is `http://127.0.0.1:8698` |
| `-listen` | `auto` | `auto`, or up to four addresses of this machine or the LAN separated by commas, never a public one; a non-local address uses HTTPS |
| `-port` | `8780` | Port |
| `-data` | `owohost` in the user configuration directory | Data directory |
| `-tls-cert`, `-tls-key` | empty | Your certificate and key, given together |
| `-protect` | none | VM that needs its name typed; repeatable |
| `-host` | none | Extra host name browsers may use; repeatable |
| `-vmrun` | system default | `vmrun` executable, for snapshots and restart |
| `-vmrest` | system default | `vmrest` executable, for setting the account on "Settings" |
| `-vdiskmanager` | system default | `vmware-vdiskmanager`, for creating and growing disks |
| `-vm-dir` | empty | Directory for new VMs; without it none can be created |
| `-images` | `images` in the data directory | System image directory |
| `-update-check` | `true` | Whether to check GitHub for new versions |
| `-terminal` | `false` | Turn on the web terminal, SSH connections and keys |
| `-openrgb` | `127.0.0.1:6742` | OpenRGB server (lighting, experimental); `mock` uses stand-in devices |
| `-admin-socket` | `/run/owohost-admin/agent.sock` | Socket of the privileged service (also checks passwords on Linux) |

Environment variables: `OWOHOST_VMREST_USER`, `OWOHOST_VMREST_PASSWORD` (vmrest account), `OWOHOST_ALERT_WEBHOOKS` (alert channels, space separated), `OWOHOST_LANG` (language of alerts and email).

### Troubleshooting (both systems)

See also [Linux troubleshooting](#linux-troubleshooting) and [Windows troubleshooting](#windows-troubleshooting).

| Symptom | Cause and fix |
|---|---|
| The sidebar has no "Virtual machines", "System images" or "Virtual networks" | VMware Workstation is not installed on the host. Settings → Components says where to get it; after installing it, run `owohostctl install` again |
| The WireGuard, internal DNS or firewall page only says it needs installing | The program it uses is missing. With apt, click "Install", confirm and enter your password again; otherwise run the command shown on the page on the host |
| "No VMware data source is configured" | The panel started without `-source vmware`; an installed service does not show this |
| "The vmrest HTTPS certificate is not trusted" | Make the system trust the certificate, or let vmrest use HTTP |
| Guest IP shows "The guest reported no IP" | VMware Tools is not running in the guest |
| Shut down or restart says "VMware Tools is not running" | Do it inside the guest from the console, install VMware Tools, or force off |
| A VM is stuck while powering off or suspending | Open its details page and press "Release", see [Power actions](#power-actions) |
| Shutdown or restart fails | See `owohostctl logs` |
| The console says the guest cannot change its resolution | Install VMware Tools in the guest (open-vm-tools-desktop on a Linux desktop) and restart it. Right after a start, wait a moment: the page tries again by itself |
| Windows 11 hangs at its logo while starting | VMs made by the panel before v0.16.0 lack a timer setting. Power the VM off and add `hpet0.present = "TRUE"` to its `.vmx` |
| Windows 11 can only be installed by hand | The image is not a 64-bit Windows 11 installer, for example an Arm one; download the x64 ISO from Microsoft |
| Power buttons are grey, "The inventory is out of date" | The panel cannot read vmrest for the moment; they come back by themselves |
| Another computer cannot open it | The host's address may have changed: run `owohostctl url` on it. Check the listen address, firewall and port; for a domain name run `config host add` first |
| Cannot edit notes or power VMs, or pages are missing | Your permission group lacks that area; ask a super administrator to change it under "Access control" |
| The panel address shows 404 | The address lacks the sign-in entry; run `owohostctl url` on the host |
| "This account may not sign in to the panel" | The account is not a super administrator and in no permission group |
| "Stopped unexpectedly" after you shut a VM down by hand | The panel cannot tell who did it; use the panel to avoid this |
| CPU usage says "No running process found for this VM" | The panel and VMware are on different machines, or the process lookup failed; the mock source shows this too |
| Test email fails | The page gives the reason; common ones are no app password, mismatched port and encryption, sender differing from the account |
| "Software update" reports no public key or signature | New versions are announced but cannot be installed online, see [For publishers](#for-publishers) |
| `owohostctl doctor` shows a failure | Each item says how to fix it; in a terminal it offers to repair what it can |
| The browser keeps warning about the certificate | The self-signed certificate is not trusted; use your own or trust it in the browser |

---

## Development and verification

Running from source needs Go 1.26+, Node.js 22.12+ and npm, on Linux and Windows alike:

```sh
npm --prefix web ci
npm --prefix web run build
go run ./cmd/owohost
```

Build the web pages first, or the program says `build web assets first`. Frontend hot reload: `npm --prefix web run dev`, with the API proxied to local port 8780. The pages are compiled into the program, so rebuild them before starting or compiling the Go program.

```sh
go test ./...
go vet ./...
npm --prefix web run build
```

Browser tests use Playwright. Run `npx playwright install chromium` in the web directory once, or point `CHROMIUM_PATH` at a local Chrome. `OWOHOST_TEST_URL` changes the tested address (default `http://127.0.0.1:8780`). Test panels need no root: `web/tests/signin.mjs` stands in for the sign-in service on a Unix socket (user `admin` is in sudo, `viewer` is not) and turns the sign-in entry off, and sets both accounts to the Full level with the guide done; the account of `devpanel.mjs` is `admin` / `owohost-dev`. Tests run with the browser in `zh-CN` and assert Chinese text, except `i18n.mjs`, which checks the English interface.

| Test | Needs |
|---|---|
| `web/tests/overview.mjs` | A panel started by `node web/tests/devpanel.mjs 8780 none` (no VMware source) |
| `web/tests/browser.mjs`, `vm-network.mjs`, `devices.mjs`, `shell.mjs`, `update.mjs`, `cli.mjs`, `lighting.mjs`, `i18n.mjs` | A panel started by `node web/tests/devpanel.mjs` (cycle simulator) on 8780 |
| `web/tests/power.mjs`, `ops.mjs`, `alerts.mjs`, `manage.mjs`, `console.mjs`, `layout.mjs`, `usage.mjs`, `health.mjs`, `reach.mjs`, `access.mjs`, `entry.mjs`, `usb.mjs` | They start and stop their own panel and simulator; build `bin/owohost` and `bin/mock-vmrest` first |
| `web/tests/ranking.mjs` | A `devpanel.mjs` panel; inventory and usage are stubbed in the page |
| `web/tests/schedules.mjs` | A `devpanel.mjs` panel; the API is stubbed, so no VM is powered and no wake packet sent |
| `web/tests/backups.mjs` | A `devpanel.mjs` panel; the privileged service and deletion are stubbed, nothing is deleted |
| `web/tests/needs.mjs` | A `devpanel.mjs` panel; component detection and the service are stubbed, nothing is installed |
| `web/tests/cockpit.mjs` | A `devpanel.mjs` panel; detection and the service are stubbed, nothing is installed |
| `web/tests/buzzer.mjs` | A `devpanel.mjs` panel; the API is stubbed, this machine makes no sound |
| `web/tests/peers.mjs` | A `devpanel.mjs` panel; the API is stubbed, no other panel is contacted |
| `web/tests/gpu.mjs` | A `devpanel.mjs` panel; host data is stubbed |
| `web/tests/appearance.mjs` | A `devpanel.mjs` panel; checks both interface styles in light and dark. `node web/tests/layout.mjs glass` checks the layout of Glass |
| `web/tests/logs.mjs` | A `devpanel.mjs` panel; the privileged service is stubbed, local logs are not read |
| `web/tests/cleanup.mjs` | A `devpanel.mjs` panel; the privileged service is stubbed, this machine is not changed |
| `web/tests/terminal.mjs` | Starts its own panel with `-terminal` and a temporary home; the local `authorized_keys` is untouched |
| `web/tests/firewall.mjs`, `admin.mjs`, `wireguard.mjs`, `dns.mjs` | Linux only (firewall runs on both); the privileged service is stubbed |
| `web/tests/guide.mjs` | Starts its own panel and simulator with new accounts that have not seen the guide; it fails if the tour sends a request that changes the host |
| `web/tests/arrange.mjs` | Starts its own panel and simulator; whatever would change the host, and the data of the view-only cards, is stubbed in the page, so the host is not changed |
| `web/tests/sync.mjs` | Starts two panels and a simulator on this machine's LAN address and pairs them; skipped without one. The host is not changed |
| `web/tests/settings.mjs` | Starts its own panel and simulator; needs a LAN address; uses a temporary home |
| `web/tests/markdown.mjs`, `css-scope.mjs` | No browser or panel |

```sh
go build -o bin/owohost ./cmd/owohost
go build -o bin/mock-vmrest ./cmd/mock-vmrest
node web/tests/ops.mjs
```

Some tests (`alerts.mjs`, `cli.mjs`) expect the panel to speak Chinese, which it takes from the system: run them with `LANG=zh_CN.UTF-8`, for example over SSH.

Other checks:

- With a default-mode panel running, `python scripts/check_host.py http://127.0.0.1:8780` checks sampling and SSE.
- On Linux, `python3 scripts/check_devices_linux.py ./bin/owohost-linux` verifies in a private mount namespace that device directory changes reach SSE.
- `owohostctl` commands, the supervisor and configuration have unit tests (`go test ./internal/ctl ./cmd/owohostctl`) with a fake systemd and scheduled tasks; the machine is not changed.
- To try CPU readings on a real VM: `OWOHOST_TEST_VMX=<.vmx path of a running VM> go test ./internal/vmstats -run Windows -v`.

Packaging: `python scripts/package_release.py` needs Python 3.12+, Go and npm; accept the result on the target system with `python scripts/check_release.py <archive>`. Results are in the [plan](docs/PLAN.md), real VMware coverage in the [on-hardware checklist](docs/WORKSTATION-VALIDATION.md).

Promo video: the scripts are in `promo/`, with the steps in [promo/README.md](promo/README.md) (Chinese). Change them on the `promo-video` branch, then merge into `main`.

### Adding a language

1. **Web:** copy `web/src/locales/en/` to a folder named after the language tag (for example `de`), translate the values in the JSON files, change `index.ts` to the form of `zh-CN/index.ts`, and add one line in `web/src/locales/index.ts`. The type check fails if a key is missing.
2. **Go (CLI, API messages, alerts):** add `internal/i18n/locales/<tag>.json` mapping the English text to the translation. `go test ./internal/i18n` lists what is missing and checks format verbs.
3. New text: write English in the code (`i18n.T`, `i18n.M`, `i18n.Errorf` in Go; a key in `locales/en` for the web) and add the translations.

### For publishers

The trust root of self-update is your signing key.

```sh
go run ./cmd/release-sign keygen -out ~/owohost-release.key
```

- Add the printed public key line to `trustedKeys` in `internal/update/verify.go`, commit and publish a release, so newly installed panels trust it.
- Keep the private key yourself, outside the repository. `.gitignore` leaves out `*.key`, `*.pem` and `.env.*` as a safety net. If it leaks, others can make every installed panel accept a malicious version: rotate and publish at once.
- Tell the checkout where the key is with `git config owohost.signKeyFile ~/owohost-release.key`, or set `OWOHOST_SIGN_KEY_FILE`. The release scripts tell only the signing step; npm, the Go build and the checks do not get the variable. The panel does not install a release without a signature.
- The version comes from the newest `## vX.Y.Z — date` heading in `docs/CHANGELOG.md` and must match the GitHub tag.

To publish, commit the work, list it under "Unreleased" in both changelogs, then:

```sh
python scripts/release.py status             # what would be released, and the next version
python scripts/release.py check              # builds, Go checks, all browser tests, vulnerability checks
python scripts/release.py prepare v1.2.3     # dates the changelogs and commits
python scripts/release.py build              # packages, signs and checks the archives
python scripts/release.py publish --yes v1.2.3   # pushes main and the tag, publishes, compares
```

Only the last step changes anything on GitHub; if it stops halfway, run it again. It needs a signed-in `gh` and `openssl`. In Claude Code, `/owo-host-release` takes you through all of it and asks before publishing.

## License

### Open source license

Copyright © 2026 OwOTeam

OwO! Host is released under the [GNU Affero General Public License version 3](LICENSE) (AGPL-3.0-only). You may use, modify and distribute it, provided that:

- When you distribute the original or a modified version, you include the full license and provide the complete source code under AGPL-3.0.
- When you let others use a modified panel over a network, those users can also get your modified source code. The panel's top bar links to this repository; if you change the code, point it at your own source.
- You keep the existing copyright and license notices.

[LICENSE](LICENSE) is authoritative; the above is only a summary.

### Terms of use and disclaimer

- **Provided as is, without warranty.** The authors are not liable for data loss, service interruption or other damage from using this software, see sections 15 and 16 of LICENSE.
- **The panel changes the host directly.** Shutdown, restart, snapshot deletion, firewall, port forwarding, system accounts and SSH settings take effect at once. Try it on a test machine first, put important VMs on the [protected list](#power-actions), and do not expose the panel to the internet.
- **VMware is not included.** Managing VMs requires your own VMware Workstation installation (with vmrest and vmrun), used under its license terms.
- **Trademarks.** VMware and VMware Workstation are trademarks of Broadcom Inc. and its subsidiaries; Cloudflare, WireGuard and other names belong to their owners. This project is not affiliated with or endorsed by them.
- **Third-party components.** `THIRD-PARTY.txt` in the release lists the full licenses of the Go modules, Go standard library and frontend dependencies (React, xterm.js and others).

[Features and design](docs/DESIGN.md) · [Plan](docs/PLAN.md) · [Changelog](docs/CHANGELOG.md) · [Development notes](CLAUDE.md)
