# OwO! Host (Windows package)

English · [简体中文](README.zh-CN.md)

This is the Windows x64 build, for Windows 10 and 11. Run the commands in PowerShell in this directory. Full instructions are in the "Windows deployment guide" of the project README: <https://github.com/OwOTeam/OwO-Host#windows-deployment-guide>.

## Install to run in the background (recommended)

VMware Workstation Pro is optional and only needed to manage VMs: download it yourself from the Broadcom support portal, where you accept its licence. Without it the VM pages stay hidden; after adding it, run the command below again. No administrator rights are needed; install with the account you normally run VMs with.

```powershell
.\owohostctl.exe install -source vmware -manage-vmrest
```

The installer asks for the vmrest address and a VM to protect; press Enter for the defaults. Sign in with a local account of this computer (the Windows password, not the PIN): members of Administrators manage everything, and they allow other users under "Access control" in the panel. The panel is installed in `%LOCALAPPDATA%\OwOHost` and starts after you **sign in**; `-manage-vmrest` makes it start and watch vmrest too. Then use `%LOCALAPPDATA%\OwOHost\bin\owohostctl.exe` (written `owohostctl` below):

| Command | Purpose |
|---|---|
| `owohostctl vmrest-setup` | Set up the vmrest account and hand it to the panel |
| `owohostctl doctor` | Health check, offers to repair what it can |
| `owohostctl url` | Print the sign-in address (with the sign-in entry) |
| `owohostctl` | Interactive menu |
| `owohostctl status`, `start`, `stop`, `restart` | Status, start and stop; running VMs are not affected |
| `owohostctl logs -f` | Watch the log |
| `owohostctl config` | Show and change configuration |
| `owohostctl entry` | Show the sign-in address; `reset` picks a new random entry |
| `owohostctl update` | Update the panel and `owohostctl` |
| `owohostctl rollback` | Switch back to the previous program and restart the panel |
| `owohostctl uninstall` | Uninstall; add `-purge` to delete the data too. After `admin on`, run it in a terminal opened with "Run as administrator" |

To create or register VMs in the panel, also run `owohostctl config set vm-dir D:\VMs` (use your directory). The "New VM" wizard can then also install Windows 11 by itself, without a TPM; see "Installing Windows 11" in the project README. The panel listens on the LAN address only (Settings can pick up to four LAN addresses, IPv4 or IPv6; never a public one), over HTTPS with a self-signed certificate, so the browser warns the first time; without the sign-in entry every path returns 404; if another computer cannot open it, check Windows Firewall. Pairing with other panels on the LAN ("Nodes") uses the panel port; discovery uses UDP 8781, allow it in Windows Firewall if needed. With an NVIDIA GPU the overview shows video memory. The firewall page needs `owohostctl admin on` run once in a terminal opened with "Run as administrator".

The interface follows the browser's language (English or Chinese) and can be switched at the top right. Alerts and email use the system language; set it with `owohostctl config set language en|zh-CN`.

## Try it without installing

```powershell
.\owohost.exe -listen 127.0.0.1                  # host monitoring only
.\mock-vmrest.exe -scenario cycle                # simulated vmrest without VMware (in another window)
.\owohost.exe -listen 127.0.0.1 -source mock     # VM pages with mock data
Select-String '"path":"[^"]*"' "$env:APPDATA\owohost\entry.json"   # sign-in entry
```

Open `http://127.0.0.1:8780/<entry>` and sign in with a Windows account. Ctrl+C exits. The simulator lists three VMs; Atlas Linux changes power state every 10 seconds.

## License

Released under AGPL-3.0, full text in `LICENSE`; provided as is, without warranty. Third-party licenses are in `THIRD-PARTY.txt`. Managing VMs needs your own licensed VMware Workstation installation.
