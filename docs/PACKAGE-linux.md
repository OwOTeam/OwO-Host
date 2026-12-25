# OwO! Host (Linux package)

English · [简体中文](README.zh-CN.md)

This is the Linux x64 build, for systemd systems such as Debian and Ubuntu. Run the commands in a terminal in this directory. Full instructions are in the "Linux deployment guide" of the project README: <https://github.com/OwOTeam/OwO-Host#linux-deployment-guide>.

## Install as a system service (recommended)

You need `sudo`. VMware Workstation is optional and only needed to manage VMs: without it, leave out `-vm-dir` and skip `vmrest-setup`; the VM pages stay hidden. To add it, download it yourself from the Broadcom support portal, accept its licence there, install it and run `sudo owohostctl install -vm-dir <VM directory>` again.

```sh
sudo ./owohostctl install -vm-user <user who owns the VMs> -vm-dir <VM directory>
sudo owohostctl vmrest-setup      # set up the vmrest account and hand it to the panel
sudo owohostctl doctor            # health check, offers to repair what it can
sudo owohostctl url               # print the sign-in address (with the sign-in entry)
```

Sign in with an account on this host, the same username and password as for SSH: root with a password set, or a member of sudo (wheel); they allow other users under "Access control" in the panel. `owohostctl` is then in `/usr/local/bin`. Common commands:

| Command | Purpose |
|---|---|
| `sudo owohostctl` | Interactive menu |
| `sudo owohostctl status`, `start`, `stop`, `restart` | Status, start and stop; running VMs are not affected |
| `sudo owohostctl logs -f` | Watch the log |
| `sudo owohostctl config` | Show and change configuration |
| `sudo owohostctl entry` | Show the sign-in address; `reset` picks a new random entry |
| `sudo owohostctl update` | Update the panel and `owohostctl` |
| `sudo owohostctl rollback` | Switch back to the previous program and restart what was running |

To create or register VMs in the panel, also run `sudo owohostctl config set vm-dir <VM directory>`. Before registering a VM copied from elsewhere, run `sudo chown -R <user that owns the VMs>: <VM folder>`. The "New VM" wizard can then also install Windows 11 by itself, without a TPM; see "Installing Windows 11" in the project README. The panel listens on the LAN address only (Settings can pick up to four LAN addresses, IPv4 or IPv6; never a public one), over HTTPS with a self-signed certificate, so the browser warns the first time. Without the sign-in entry every path returns 404.

The interface follows the browser's language (English or Chinese) and can be switched at the top right. Alerts and email use the system language; set it with `sudo owohostctl config set language en|zh-CN`.

Optional functions need preparation on the host:

| Function | Preparation |
|---|---|
| Lighting (experimental) | Install OpenRGB with its server on localhost only (`127.0.0.1:6742`); steps under "Lighting (experimental)" in the project README |
| Buzzer alerts (experimental) | `sudo modprobe pcspkr`; the motherboard needs a buzzer |
| Nodes (linked panels) | Other panels on the LAN use the panel port; discovery uses UDP 8781, allowed automatically when the panel's firewall denies by default |
| Cockpit shortcut | Appears when Cockpit (port 9090) is installed; otherwise install it from "Settings" or run `sudo apt install --no-install-recommends cockpit cockpit-packagekit cockpit-storaged` |

The `deploy/` directory holds the systemd services and install script used by `owohostctl install`; use it only to install by hand: `sudo bash deploy/install.sh ./owohost <user who owns the VMs> [VM directory]`.

## Try it without installing

The panel cannot read `/etc/shadow`, so first run a sign-in-only helper as root in another terminal:

```sh
sudo ./owohost admin-agent -user "$USER" -access auth -socket /tmp/owohost-try.sock -state /tmp/owohost-try
```

```sh
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock                # host monitoring only
./mock-vmrest -scenario cycle &                                              # simulated vmrest without VMware
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source mock   # VM pages with mock data
grep -o '"path":"[^"]*"' ~/.config/owohost/entry.json                        # sign-in entry
```

Open `http://127.0.0.1:8780/<entry>` and sign in with an account on this computer. Ctrl+C exits. The simulator lists three VMs; Atlas Linux changes power state every 10 seconds.

## License

Released under AGPL-3.0, full text in `LICENSE`; provided as is, without warranty. Third-party licenses are in `THIRD-PARTY.txt`. Managing VMs needs your own licensed VMware Workstation installation.
