# Changelog

English · [简体中文](CHANGELOG.zh-CN.md)

## v0.22.0 — 2026-12-25

### Added

- The console has "Send keys" (Win, Alt+Tab and other combinations the computer or browser keeps) and "Paste text" (typed into the VM key by key, without VMware Tools). In Chrome and Edge, full screen lets you press those keys directly.

### Changed

- While VMware Tools is not running in a guest, the panel no longer shuts it down or restarts it; the page says why and offers the console, installing the Tools or a force off, and a scheduled task is recorded as failed. Before, a shutdown cut the power and reported success.
- At host shutdown, VMs without VMware Tools running are suspended. On an existing install, run `sudo owohostctl install` again to get the new script.
- Turning on "Web console" also sets up the mouse the console needs, adding a USB 2.0 controller if the VM has none.
- A VM whose console was set up earlier says that it lacks these settings; while it is off, "Add mouse settings" on its console or details page adds them.
- The console shows a dot where the guest gives no pointer shape, so the pointer no longer vanishes over the picture.

### Fixed

- Powering off or suspending a VM without VMware Tools that has run for over 10 minutes no longer hangs. The details page of a VM that is already stuck says so and can release it.
- The mouse now works in the web console. Update the panel and give existing VMs the mouse settings; the keyboard was not affected.
- On Linux, VMware's `vmrest` service no longer crashes every few minutes while a VM is running, which showed as vmrest being offline. The list now reads a running VM from its own files instead of asking vmrest, one unanswered read no longer counts as offline, and the service restarts after 1 second instead of 5. On an existing install, `sudo owohostctl install` brings the new service file.

## v0.21.1 — 2026-12-25

### Changed

- Permission groups, firewall rules and an account's public keys: if someone else changed them while you had the page open, you are asked to make your change again, and theirs stays.
- Creating a user asks first when a home folder of that name is still on the host: old public keys in it could let the earlier person sign in.
- The SSH certificates page marks certificates to check: the account can become root now, through sudo or a group such as docker, and could not when the certificate was issued, or that was not recorded. Every certificate issued for such an account before this update is marked; revoke those you do not recognise.
- The operation history names the server and port that email settings were changed to.
- Port forwarding checks the target before every connection: when the host itself has got that address since, it stops forwarding and says why.

### Fixed

- When the panel's connections are all taken, newcomers can still open it: of the connections nobody has signed in on, the address with the most gives one up. People who are signed in are not affected.
- An SSH terminal that no longer responds does not keep others open that should close.
- Revoking an SSH certificate again makes up for a write that failed, and until it succeeds the page shows the certificate as valid.
- When two people save the email settings at once, the panel uses the ones it stored.
- After changing the listen address, it can be kept only from the new address. Switching back without a trial no longer restarts the panel.

### Security

- Rights are checked again once a request has arrived in full, so what was taken in the meantime counts at once. When you change your own password, an upload under way ends, and so it does at the moment a sign-in is 12 hours old; sign in again and repeat it.
- When too many sign-ins fail, the operation history no longer lists every one, so they do not push the rest out. The service log still has them all.
- What a mail server sends for one message is limited; more ends the connection.

## v0.21.0 — 2026-12-25

### Changed

- Arranging the overview: put a card straight into a gap, between two cards of a row or between two rows. A line shows where it will go, so there is no need to swap first and sort afterwards.
- Arranging the overview: a right-click lets go of the card in your hand. A new card is dropped, one from the page returns to its place, as with Esc.
- Pairing with another panel takes two steps: it first shows the full fingerprint of the other panel's certificate, to compare with that panel's "Nodes" page, and asks for the pairing code once all of it is the same. The code goes only to the certificate you compared. Panels of earlier versions can still be paired in either direction, and existing pairings stay. Scripts that call `POST /api/v1/peers` now have to send the compared `fingerprint` too; `POST /api/v1/peers/check` returns it.
- A panel picked from the list that shows another certificate than it announced is not paired, and the page says what to do. The list takes only panels on the LAN.
- Only super administrators can change the VM folders; other accounts can see them.
- On Linux, an existing VM can be registered only if its `.vmx` file belongs to the user the panel runs as, and its folder to that user or root.
- After changing the server, port, encryption or username of the email notifications, type the password again to save or to send a test.
- A pairing code ends after five refused requests, incomplete ones included. A paired panel that sends many messages or syncs very often is asked to wait.
- Host accounts: groups that are as good as root on the host, such as admin, docker, lxd, incus, libvirt, disk and shadow, are managed on the host only, like sudo and wheel. The panel no longer creates users or groups of these names or changes who is in them, and changing an account in one of them needs that account's own current password. Super administrators are still root and the members of sudo or wheel.
- Host accounts: only super administrators can set the password or public keys of the panel's own user and of other accounts in a permission group, or issue certificates for them.
- After an account's password changes, its sessions in the panel end within 15 seconds, and it has to sign in again with the new one. SSH connections stay open.
- Image uploads: at most three run at the same time, one that does not fit on the volume is refused at the start, and one that brings nothing for a minute ends and leaves no file. The page says which it was.
- The panel accepts up to 512 connections, 64 from one address, and ends those whose client takes or sends nothing any more. Live figures, consoles, terminals, downloads and uploads go on as long as they need.

### Fixed

- "Add a card" no longer lets you choose a card that is already on the overview, and marks it as such. Choosing one used to move it, which looked like adding it twice.
- Bringing back an overview replaced by syncing also brings back the devices to wake.
- Overviews are no longer synced when the clocks of the two hosts are more than 10 minutes apart, and the panel says to set the time. A wrong time saved earlier corrects itself.
- Port forwarding, TCP: a connection that one side has left ends after two minutes without data, so forwards no longer run out of places. One client address gets at most 256 of a forward's 512 connections.
- Port forwarding, UDP: a question with its answer, such as a DNS lookup, gives its place back after 15 seconds, and a new client always gets one.
- Terminal: closing the page ends the terminal at once, also when its program does not read what was typed or left something running in the background.
- Command reference: the example with two listen addresses uses a LAN IPv6 address, which the panel accepts.

### Security

- Signing in: a refused password is answered after at least one second, whether or not the account exists. After five wrong passwords for an account, each further wrong one takes two seconds. The account is not locked, and other accounts are not held up.
- The installation creates Workstation's list of virtual machines as the panel's user, and `owohostctl entry` replaces the sign-in entry through a new file; neither follows links.
- The panel talks to vmrest over its Unix socket only when the panel's own user or root runs it. Otherwise it shows vmrest as offline and the log names the user.

## v0.20.0 — 2026-12-25

### Added

- Keep the overview the same on two paired panels. "Edit view" → "Sync" lists the paired panels: switch on automatic syncing at one end, or copy the layout once in either direction. It works between administrators of the same name; if the other host has none, nothing is transferred and the panel says why. When the two differ, it asks first which one to keep, and the layout that was replaced can be brought back.
- Appearance can be synced along (light or dark, Classic or Glass, language, chosen network adapter), and so can the list of devices to wake. Each has a switch of its own; appearance is on and the devices are off at first.
- When a synced layout has cards this host cannot show, the overview lists them with what is missing, such as VMware Workstation or WireGuard. Their places are kept.

Both panels need this version.

### Changed

- "Live", "Connected", "Online" and other normal states have a green dot on every page; the green is brighter than before.

### Fixed

- Nodes: running virtual machines have a green dot, as everywhere else, and an unreachable node an orange one.

## v0.19.0 — 2026-12-25

### Added

- Arrange the overview yourself. After "Edit view", click a card to pick it up and click where it should go, or drag it there: two cards swap places, and at an edge the card goes in between. Cards come in three widths, removing one asks first, and the default can be brought back. Nothing is saved until "Done". The layout belongs to your account, so another browser shows it too.
- Five cards that do something from the overview: virtual machines (power on, shut down, resume, console), port forwards, Wake-on-LAN, services and lights. "Add a card" shows them by group and finds them by name; what your account may not use or this host does not have is left out. Confirmations and passwords are the same as on their own pages.
- The Wake-on-LAN card keeps a list of devices for your account.
- Five more cards show the state of other pages: alerts, coming scheduled tasks, recent operations, WireGuard and nodes. Each links to its page.

### Changed

- Scrollbars are slim and rounded, without arrows or a groove, and darken under the pointer. The sidebar's shows only while you use the sidebar and fades about a second later. Touch screens keep the system's own.
- With the sidebar collapsed, the expand button stays at the bottom while the icons scroll, so a low window no longer hides it.

### Fixed

- Glass: the logo and the top bar no longer move away from the sidebar when the page bounces at its top or bottom.
- With the sidebar collapsed, a click near the edge of the expand button is no longer lost now and then. Classic had the same fault.

## v0.18.0 — 2026-12-25

### Added

- A second interface style, Glass: the sidebar and the top bar float above the page. Switch between Classic and Glass in the user menu; the browser remembers it. Classic stays the default. Glass turns solid when the system asks for less transparency or scrolling is slow.
- The sidebar's groups can be folded, and stay folded.
- After the update every account sees once what the new design changed and can try both interface styles right there. The new-user guide now starts with the language, the appearance and the interface style.

### Changed

- Overview: the host comes first, then the virtual machines. The five figures fit one row on wide screens, the charts and the network card sit side by side, and storage shows the share in use.
- Overview: the network figure shows received and sent on a line each, with an arrow and a colour of their own; the charts below use the same colours.
- Overview: a physical network card is chosen first, instead of whichever adapter sorts first (often Docker's). The list separates physical adapters from the others.
- Settings has five parts: Panel, Notifications, Virtual machines, Components and Danger zone. Each has its own address; what you typed stays when you change parts.
- Sidebar: Overview and Alerts at the top, then Host, Virtualization, Network, Accounts and security, and System.
- Quieter colours: selected items are grey instead of blue, normal states are not green, alerts are orange. The dark appearance is lighter, and scrollbars follow it.
- System health gives the instructions for turning on host access once instead of twice.

### Fixed

- Overview: the chosen network adapter stays chosen after you open another page or reload, so the network figure at the top keeps showing it instead of jumping back to the first adapter. The choice is remembered in the browser.

## v0.17.0 — 2026-12-23

### Added

- Nodes: when a paired panel shows a certificate with another key, its card says "Certificate changed" and lets you accept the new certificate or unpair. Accepting shows the old and new fingerprints and asks for your password every time; until then the new certificate is not trusted. A separate alert reports it.
- **Settings** name a chosen listen address that cannot be opened yet; the panel keeps trying and moves there by itself.
- A WireGuard interface whose file was changed outside the panel can be taken over again on the WireGuard page. Users who are still in the file keep their private keys, so their configurations can still be downloaded.
- The firewall page says when another program removed the panel's rules and how to load them again, and on Windows when the firewall is turned off for a network.
- Compacting, defragmenting and growing disks now run in the background without a time limit. The VM page shows that they are running, and you can leave it.
- A VM folder on a network share or mapped drive is now offered as a place for new VMs, instead of being ignored.
- When VMware Workstation is not installed, the reminder on the overview can be ignored. The choice belongs to your account and follows it to other browsers; Settings → Components turns the reminder back on, and installing Workstation clears it.
- Operation history shows which account did something, and "Scheduled task" or "Paired panel" when it was not a person.
- `owohostctl install` and `scripts/deploy-linux.sh` work without VMware Workstation and then ask nothing about VMs. After adding Workstation, run `sudo owohostctl install` again to set up the rest.

### Changed

- Nodes: an unreachable node can be unpaired, and pairing again replaces the old record of the same address.
- Nodes: "This panel" shows the whole certificate fingerprint, so it can be compared in full.
- `-listen auto` follows the LAN address when it changes, about a minute after the change and without a restart, and prefers a network card to VMware's, Docker's and VPN networks.
- A listen address that is missing at start, for example because the network is not up yet, is tried again until it works instead of being given up.
- A session works only from the address that signed in. After your computer's address changes, sign in again.
- A removed or locked account is signed out within 15 seconds instead of a minute.
- The self-signed certificate is renewed 30 days before it expires, with the same key, and new ones no longer name the product. Existing certificates stay until then.
- `lighting`, `cleanup`, `schedules`, `backups` and the other newer page names can no longer be chosen as the sign-in entry; an entry chosen earlier keeps working.
- Host accounts and SSH certificates: changing the password, keys or SSH sign-in of an account that can use sudo, deleting it or issuing a certificate for it needs that account's current password. Five wrong ones lock this for a minute. Accounts without a password are changed on the host.
- Installing or cleaning up packages no longer holds up other changes. Only one package job runs at a time, and one that takes longer than 15 minutes goes on in the background.
- WireGuard: a new interface or client tunnel for a network this host is already connected to is refused, because it would cut the host off. Full tunnels and existing interfaces work as before.
- WireGuard: new interface names can no longer contain `+` or `=`, because systemd could not start them.
- WireGuard: changing the IPv6 network restarts a running interface; before, the new addresses only worked after the next restart.
- Firewall comments have up to 60 characters, about 42 in Chinese, without curly single quotes. Longer ones saved earlier are shortened.
- Snapshot names can no longer contain `/` or `\`. An existing snapshot with such a name has to be renamed in Workstation before the panel can revert, delete or clone from it.
- Adding a port forward on a virtual network asks before it replaces one that uses the same port.
- Alerts are sent from a queue, so a channel that does not answer delays neither the checks nor the lights and the buzzer. The history shows "Sending…" until the channels have been tried.
- An alert about a VM, disk or drive that is gone now ends with a message instead of disappearing silently.
- VMware Workstation is presented as optional throughout: the panel is for the host first, and manages VMs when Workstation is there.
- Scheduled tasks stay available without VMware Workstation to wake devices with Wake-on-LAN. Existing VM tasks can then be paused or deleted.
- Accounts with "Operate" on virtual machines can create, rename and delete categories and move VMs between them, as the permission table always said.
- Buttons for creating, editing, cloning and deleting VMs, snapshots, images and scheduled tasks are shown only to accounts that may use them.
- `owohostctl doctor` lists a missing VMware Workstation as optional, for information only; it no longer counts as a warning.
- Reinstalling restarts the panel and its helper services when they were running, says so, and keeps autostart and passwordless updates off if you had turned them off.
- `owohostctl rollback` restarts what was running by itself. On Linux, `update`, `upgrade` and `rollback` restart `owohost-admin` before the panel.
- `sudo owohostctl uninstall -purge` also deletes `/var/lib/owohost-admin` (the SSH certificate authority key and the panel's WireGuard records) after saying so. Without `-purge` it stays and the output says so. `/etc/wireguard` is never deleted.
- On Windows, `owohostctl uninstall` also removes the firewall service. After `admin on` this needs a terminal opened with "Run as administrator".
- On Linux, `owohostctl` refuses a new port below 1024 and data sources other than `vmware`, which the service could not start with.

### Fixed

- Adding a domain name with `config host add`, or another listen address, no longer makes paired panels show each other as unreachable. The new self-signed certificate keeps its key, and nodes recognise each other by the key. A pairing that is already broken needs the new certificate accepted once on each side.
- Nodes left one connection open on both panels with every status check, every 30 seconds.
- Stopping the panel while a request was still open was reported as a failure.
- The Nodes page went blank when a paired panel sent an incomplete status.
- Pairing accepts the address copied from the browser or from `owohostctl url`.
- After a restart, the operation history missed what came after a very long entry, and everything from before the file was rotated.
- An SSH connection from the panel no longer waits forever for a host that accepts the login but never opens a shell.
- WireGuard's router address stayed empty for ten minutes when the first page was closed early or the internet was down.
- System logs leave no entries out when a message is very long or a field appears twice.
- An unexpected answer from another panel, device or program no longer stops the panel.
- Updating the panel or restarting its helper no longer interrupts a package installation, and lets a running change finish first.
- Accounts with a dot or capital letters in their name, such as `john.doe`, can sign in and be managed.
- An account whose password has been expired for longer than the system allows can no longer sign in to the panel, as with SSH.
- USB drives used by btrfs, encryption, LVM, RAID or swap are recognised as in use and are not ejected.
- Long USB drive names in Chinese and other languages are no longer cut inside a character.
- Two people changing the authorized keys at the same time no longer overwrite each other.
- A program that hangs is ended completely after its time limit and no longer blocks later changes.
- Unconfirmed firewall rules are taken back after 90 seconds even while a package is being installed, and tried again if that fails at first. The page no longer stays on "0 seconds".
- A mistyped WireGuard key is refused at once. If WireGuard does not accept a change, it is undone instead of blocking every later one.
- WireGuard backups of `wg-lan` are no longer deleted by changes to `wg`.
- Taking over a WireGuard file works with comments behind a value, and a wrong key in it is named.
- A WireGuard IPv6 gateway works on a VLAN adapter such as `enp3s0.100`.
- With deny by default, SSH ports set through `ListenAddress` stay open.
- The firewall rules survive a reboot on systems whose own `nftables` service is on.
- The panel starts without waiting for a busy helper.
- Windows: firewall comments in Chinese no longer break the rules, error messages are readable, and allowed services are found whatever the capitals.
- Deleting a VM or a snapshot that linked clones still use is refused, and the clones are named. It used to break them.
- Full clones and disk work on large disks were cut off after 10 minutes, which could damage a disk.
- A host without VMware Workstation no longer reports "Cannot read the VM inventory".
- One failed reading of the power state, a slow shutdown or a revert from the panel no longer raises "stopped unexpectedly".
- Scheduled tasks no longer miss their minute because another task is slow, run twice when the clocks go back, or get lost when they go forward. A task due right after the panel starts waits for the VM list.
- VM settings files in Chinese and other Windows encodings are read and changed correctly. Files in an unknown encoding are left alone.
- Two clones started at the same time with the same name could delete the finished one.
- Turning off or removing a dynamic DNS record also stops a check that is under way, so it no longer writes this host's address once more.
- Damaged settings of scheduled tasks, buzzer or lighting no longer keep the panel from starting; the file is kept as `.damaged`.
- Unfinished image uploads are removed when the panel starts.
- VMs in a folder with `[ ]` in its name show their CPU, memory and disk use on Windows.
- On Windows, an image a VM still uses can no longer be deleted when upper and lower case differ in its path.
- The result of an old snapshot operation no longer pops up again when the VM's power state changes.
- A refused change now says whether the account lacks the right, the sign-in has ended or the panel cannot be reached, instead of always blaming the connection.
- Operation history shows readable text for every action and result instead of internal codes.
- A page that fails no longer blanks the whole panel: it shows a short message with "Reload", and the navigation keeps working.
- The alert thresholds card lists the VMs to choose from again, and is hidden from accounts without access to settings.
- The alert channels card says when it could not be loaded instead of claiming there is no channel, and is hidden from accounts that may not see alerts.
- Changing a Wake-on-LAN task into a VM task no longer fails for want of an action.
- A task whose VM no longer exists can be paused.
- System logs: switching tabs clears the filter fields together with the filter.
- Terminal: "Reconnect" works when four terminals are already open.
- Release notes with unusual Markdown can no longer freeze the page.
- Passwords and other values with quotes, backslashes or spaces at the ends are saved so that the service reads exactly the same text.
- `config set port` and `config set listen` take effect when another address or port was picked on the Settings page. During a trial they refuse and say until when.
- A vmrest account set with `owohostctl` replaces the one saved on the Settings page.
- VM directories with spaces, quotes or `%` in their name work with the Linux services.
- Reinstalling goes on when the VM directory given earlier is gone or not mounted, and says so. `owohostctl rollback` after an installation brings back `owohostctl` too.
- On Windows, the first installation or update no longer fails with "not a runnable owohost program" while Windows still scans the new program. It waits up to a minute instead of 5 seconds.
- On Windows, `owohostctl uninstall` works from the installed program. It stopped with "Access is denied" because Windows does not delete a running program; now that one file is moved to the temporary folder and named.
- On Windows, `owohostctl rollback` without an earlier version leaves the panel running, and both systems say so in words. A failed upgrade or rollback starts the panel again.
- `owohostctl install` in a script, where nobody can answer, starts a new installation. It said it was finished and left the panel stopped. `-no-start` still leaves it stopped.
- Reinstalling the program already installed no longer overwrites the version kept for rollback.
- Host names a certificate cannot hold are refused with a hint instead of stopping the panel at start-up.
- Windows: the panel no longer restarts in a tight loop when an updated program fails at once, keeps logging when the log file cannot be rotated, runs at normal priority, and shows system messages in readable text.
- Nodes: a message you cancelled is no longer filled in when you write to another node, and Escape closes the window.

### Security

- A VM's web page published on the host's address could use the panel's session cookie from elsewhere; the cookie is now useless there.
- Open terminals, consoles and live pages end within seconds when their user signs out or loses the permission.
- Failed logins can no longer be reset by signing in to another account in between, and a flood of refused logins no longer pushes other entries out of the operation history.
- The panel cannot be framed by other pages, and its pages run only its own scripts.
- Calls to paired panels no longer follow redirects, so a paired panel cannot choose what this host contacts.
- Pairing no longer writes the other panel's sign-in entry into the operation history.
- A made-up SSH user name can no longer show a false source address on the System logs page or hide an attempt.
- A program on OpenRGB's port can no longer use up the panel's memory.
- Requests without a session have 30 seconds to send their body, and idle connections close after 2 minutes.
- An unknown host name and odd paths under `/peer/` answer 404 like an empty server.
- Someone who may manage host access could take over an account that can use sudo, and so the host. The helper now checks that account's password itself.
- Only super administrators can add accounts to a system group that a permission group lists, or create an account that would get its rights.
- An ordinary group named `wheel` no longer makes its members super administrators. Groups and users named `sudo` or `wheel` can no longer be created or managed in the panel.
- Deploy uploads are listed and deleted as the panel's user, so a link in its home folder cannot make root delete something else.
- An `authorized_keys` file that is huge or not a regular file can no longer use up the helper's memory or block it.
- Only super administrators can set the password of someone else's account that is in a permission group.
- A line break in a WireGuard DNS or endpoint address could add a command that runs as root. Such values are refused, and no file with one is written.
- Windows: the firewall service refuses a folder in `%ProgramData%\OwOHost` that somebody other than an administrator created, and checks saved rules before using them.
- Windows: a curly single quote in a firewall comment could run commands as SYSTEM. It is refused.

## v0.16.0 — 2026-12-22

### Added

- Console: a "Resolution" list changes the guest's own resolution, to the size of the window, a common size or your own. Following the window also works in full screen, and the choice is remembered per VM. The guest needs VMware Tools.
- Install Windows 11 from the panel, no desktop needed: choose an ISO, an edition and a user name, and the panel creates the VM, skips the TPM check and installs the system. The wizard first lists what is affected without a TPM, such as feature updates and BitLocker, and goes on only after you accept it.

### Changed

- New Windows 11 VMs use an NVMe disk and UEFI only.

### Fixed

- "Install VMware Tools" says within seconds that the disc is in the drive and what to do next. It used to run until someone had finished the installation in the guest, kept the VM busy meanwhile, and after ten minutes reported a failure although the disc was there.
- Reloading a VM's console page, or opening it from a bookmark, no longer answers "404 page not found".
- On a Linux host where Workstation's window was never opened, new VMs could not be created: its list of VMs did not exist yet. The panel now makes an empty one.
- Windows 11 often hung at its logo in VMs made by the panel on a host that runs Hyper-V (14 of 40 starts in a test, none of 40 after the fix): new VMs lacked the HPET timer that Workstation gives its own. For an existing VM, power it off and add `hpet0.present = "TRUE"` to its `.vmx`.

## v0.15.0 — 2026-12-22

### Added

- Internal DNS: sort names into groups. Make a group from existing names, or type a group when adding, changing or importing them. A group can be folded, searched for, renamed, turned on or off as a whole, and dissolved without losing its names.

### Changed

- Internal DNS: changing only notes or groups no longer restarts the DNS service.

## v0.14.0 — 2026-12-22

### Added

- Internal DNS (Linux): give devices in your network names on the new "Internal DNS" page, and everything connected through WireGuard can use them without editing hosts files. Add single names or a name with everything below it, import the lines of a hosts file, or replace a public name with an internal address. It answers only on the WireGuard interfaces you choose. A change that does not work is undone, and an alert is raised when it stops answering.

### Changed

- Updating the panel, in the web page or with `owohostctl update`, now replaces `owohostctl` too, after the same signature and version checks. Either both programs are updated or neither is, and a rollback takes both back. Until now `owohostctl` stayed at the version that was first installed. The program already installed does the updating, so this takes effect from the update after this version; to catch up sooner, copy `owohostctl` from the release package over the installed one.

### Fixed

- `owohostctl uninstall` on Linux also removes `owohostctl.previous`.
- With the firewall set to deny by default, a WireGuard interface that is created, adopted or given another port is reachable at once; until now its port stayed blocked until the next firewall change.

## v0.13.0 — 2026-12-22

### Added

- New-user guide: the first time an account signs in, it chooses a level and then follows an animated tour of the panel's key functions. Afterwards the guide checks the VM connection, alert channels and similar, and asks whether to go on to the advanced functions. Every step can be skipped, and the tour never changes the host.
- Levels: Basic, Standard and Full, each with a list of what it offers. A level only decides what is shown and never changes an account's permissions; switch it, or open the guide again, in the user menu at the top right. Opening a page above the level first explains its use, what can go wrong and how to undo it, and can show the page just this once. Scheduled tasks, WireGuard, the firewall, port forwarding and dynamic DNS that are already in use stay visible, view only.

### Changed

- Settings groups the sign-in entry, listen address and port, and vmrest account under "Danger zone", shown only at the Full level.
- Accounts that signed in before the upgrade, or are in a permission group, start at the Full level: nothing disappears for them and the guide does not open.

### Fixed

- Building the web UI from source on Windows no longer fails because `Needs.tsx` and `needs.ts` differ only in case.
- Collapsed sidebar and tablet widths: when the window is too low for all the icons, the icon rail now scrolls, so the lowest icons and the expand button can be reached. Names still show beside the icons.

## v0.12.0 — 2026-12-21

### Added

- WireGuard client: the WireGuard page now has Server and Client tabs. On the Client tab this host connects to a WireGuard server elsewhere: import the file the server gave you (choose it or paste it) or fill one in, then connect, disconnect, set autostart, change, diagnose or delete. Files with `PostUp` or other script lines are refused, because they would run as root. A full tunnel asks before connecting and disconnects again if the server does not answer within 20 seconds. Client files written by hand show on the Client tab and can be taken over.

### Changed

- WireGuard: Start, Add user and Take over on interface cards are outlined buttons now, like Connect on the Client tab; only Create and start (and Import on the Client tab) stays solid.

### Fixed

- WireGuard, SSH certificates, port forwarding, dynamic DNS, the health page and install prompts: with large text on a narrow screen, their lists of facts no longer run past the card.
- WireGuard on Ubuntu 26.04 and later: changing users no longer ends with "saved, but could not be applied to the running interface (fopen: Permission denied)". The stripped configuration for `wg syncconf` is now written in `/etc/wireguard`, the only place Ubuntu's AppArmor profile lets `wg` read.

## v0.11.1 — 2026-12-21

### Security

- The panel listens on this machine and the LAN only, never on a public address. v0.11.0 offered public addresses on the Settings page and made `auto` prefer a public IPv4 or IPv6 address, which could put the panel on the internet. Now `auto` is the LAN IPv4 address again, the Settings page lists only loopback and LAN addresses, and `-listen` and `owohostctl config set listen` refuse public addresses. A host that runs v0.11.0 on `auto` with a public address moves back to its LAN address after this update. Several LAN addresses at once still work; a LAN IPv6 address (such as `fd00::`) listens only when ticked.

### Added

- WireGuard: the public endpoint is picked from the addresses this host can be reached at: its public IPv4 and IPv6 addresses, the router's public IPv4 address (asked from the services dynamic DNS uses when the host has none of its own) and its LAN addresses, or typed as a domain. A public IPv4 address is preselected, else the LAN address; IPv6 is offered but not preselected. Each choice says what it needs, such as a port mapping on the router.

## v0.11.0 — 2026-12-21

### Added

- Listen addresses: the panel can listen on up to four addresses at once, IPv4 and IPv6, LAN or public. Settings lists public addresses too, marked and with a warning; `-listen` and `owohostctl config set listen` take a comma-separated list.
- WireGuard: an interface can have an IPv6 network beside its IPv4 one. Users get an IPv6 address too, client configurations carry both, and a LAN gateway forwards and masquerades IPv6 (keeping the host's router advertisements, so it keeps its own IPv6 address). Dual-stack interfaces can be adopted.

### Changed

- Settings, Alerts and the install prompts read more clearly: the listen addresses are one list with the interface under each address and a "Public" tag; the threshold table turns into cards with aligned fields when narrow; the "needs to be installed" card lists what it is for and the packages, and VMware's steps are numbered.
- `auto` now prefers a public IPv4 or IPv6 address of the host, and uses the LAN address only when there is none. An installation on `auto` whose host has a public address moves there after the upgrade; tick the LAN address on the Settings page to keep it. IPv6 privacy addresses, which change daily, are never chosen.

### Fixed

- WireGuard LAN gateway: the SSH/RDP protection now also applies over IPv6. Before, a host with a public IPv6 address left the guarded ports reachable from the internet over IPv6.
- WireGuard: the default endpoint no longer keeps the brackets when the panel was opened at an IPv6 address.

- English interface: lists, notes in brackets and "label: value" pairs no longer show Chinese punctuation (for example the listen addresses in Settings and the members on Access control).
- Alerts: the performance threshold table no longer wraps or spills its units at medium widths; when a row does not fit, each metric shows as a card with its fields aligned.

## v0.10.5 — 2026-12-21

### Added

- Components: the panel checks whether VMware Workstation, WireGuard, nftables and smartmontools are installed. When one is missing, the pages that use it show only how to install it; those apt can install are installed by the privileged service in the background after a confirmation and your password. VMware Workstation is never installed for you: the page links to Broadcom's download steps, and without it the VM pages leave the sidebar. Settings has a new "Components" list.

### Fixed

- On Linux without VMware Workstation, `owohost-vmrest` restarted every 5 seconds and stopped the panel with it, so nobody could sign in after installing. vmrest is now skipped when it is not installed and the panel keeps running; `owohostctl doctor` says where to download Workstation instead of reporting that vmrest cannot be reached. Existing installations need `sudo owohostctl install` once more to get the new service files.

## v0.10.4 — 2026-12-18

### Added

- Alerts: configurable performance metric thresholds for the host (CPU, memory, disk usage across any volume, peak interface network upload/download in MiB/s) and individually per VM (CPU, memory, host disk file usage in GiB, virtual switch network upload/download in pps), with sustained duration, severity (`warning`/`critical`), hysteresis, and automatic delivery through existing in-panel alerts, SMTP email, and webhooks (`GET/PUT /api/v1/alerts/thresholds`, stored in `thresholds.json`).

### Changed

- Nodes (Peers): when a paired node is unreachable, disable all four card actions (`Open panel`, `Open Cockpit`, `Message`, `Unpair`) and display `N/A` without progress bars for CPU, memory, disk, and GPU gauges.

## v0.10.3 — 2026-12-18

### Changed

- Dynamic DNS: aligned domain, type, IP address and proxy status into consistent columns in both the managed bindings and selected-domain tables, added Cloudflare-style orange/gray cloud proxy icons, and added an "Origin IP exposed" warning when an unproxied record shares an IP with a proxied record.

## v0.10.2 — 2026-12-18

### Added

- Dynamic DNS: multi-select support for both the selected domain's existing records and the managed bindings table, allowing batch adoption, enabling, disabling and removal with one confirmation.

## v0.10.1 — 2026-12-18

### Added

- Dynamic DNS: lists existing A and AAAA records in the selected domain so you can inspect current addresses and pick one into the form with one click.

### Changed

- Nodes: aligned the "This panel" summary card in a structured facts grid with an inline address copy button and pairing action bar.

## v0.10.0 — 2026-12-18

### Added

- English: the panel, `owohostctl`, API messages, alerts and email are available in English and Simplified Chinese, and the documentation is in English with the Chinese originals kept as `*.zh-CN.md`. The panel follows the browser's language and can be switched at the top right; `owohostctl` follows the system locale. More languages are added as translation files.
- `owohostctl config set language en|zh-CN|auto` sets the language of alerts and email. **Note after upgrading:** alerts and email now follow the service's system language; if yours is not Chinese and you want Chinese messages, set `zh-CN`.
- Connections and keys: SSH connections can use private keys already in the host's `~/.ssh` without importing them; passphrases are asked on connect. New section "Keys on the host".
- Cockpit: when missing, the Settings page shows the install command, or the privileged service installs it in the background (without recommended packages that could take over networking).
- Boot history shows how long each boot ran.
- System logs: login sessions and SSH sign-ins are a 24-hour timeline grouped by day, showing start, end and duration like a flight schedule, readable for short sessions over long ranges; failed SSH attempts are red dots; a wrong sudo password also shows the command and whether it later ran.
- Cockpit shortcut: when the host has Cockpit, the overview and node cards open it directly for package updates.
- Nodes (linked panels): OwO! Host panels on the LAN pair with a one-time code, then see each other's host, GPU, VM and alert status (read only), alert when one is unreachable, and let administrators leave messages. While pairing, a panel announces itself on the LAN.
- Backup management: a "Backups" page lists pre-deploy, update and migration backups and deploy uploads; delete them one at a time with your password; the current rollback copy and the running version are kept.
- The overview's "Storage" card shows used size, with the percentage and "available / total" below, like CPU and memory.
- Overview cards and the "Last 5 minutes" charts fill each row by count, so extra items such as GPUs leave no empty cells.
- Discrete GPU memory: with an NVIDIA GPU (Linux, Windows) or discrete AMD GPU (Linux), the overview shows memory use, load, temperature, power and 5-minute trend; integrated GPUs are not shown.
- System logs (Linux only): SSH sign-ins (with the source IPs that failed most), sudo, login sessions, system and kernel logs (filter by level, service, keyword), package changes and boot history.
- Storage cleanup (Linux only): sizes of the package cache, unneeded packages (such as old kernels), old system logs and crash reports; clean each category after confirming.
- Lighting (experimental): RGB lights of memory, coolers and motherboard through the local OpenRGB; preview each LED, turn off, set a color or switch effects per device. Settings are remembered and applied when the panel starts. Tested only on Corsair Vengeance RGB Pro DDR4; other OpenRGB devices are marked "Untested".
- "Usage of running VMs" on the overview sorts by CPU, memory, disk I/O, network or disk space.
- Scheduled tasks: power on, shut down, suspend and restart VMs by weekday and time; wake other LAN machines with Wake-on-LAN on schedule or at once.
- Buzzer alerts (experimental, Linux only): beep the motherboard buzzer once per new alert, with preset or custom patterns and a test in Settings.
- Alert lighting: set all lights to a color on critical alerts (or warnings and above) and restore them afterwards.

### Fixed

- Key sign-in connections no longer send the password in the request to the other host.
- Choosing a level without entries in the kernel or system log (such as "Critical and worse") showed an error.
- SSH connections and login sessions not closed before a reboot showed as "Still open"; they are now "Disconnected at shutdown", ending at the last log line of that boot.
- "Old system logs" in cleanup counted archives from the last 14 days, so after cleaning it still showed content and freed 0 B.

## v0.9.0 — 2026-12-17

### Added

- VM console: see and control a running VM's screen in the browser, send Ctrl+Alt+Del, scale, full screen. Enable "Web console" under the advanced options of "Edit settings"; it takes effect at the next power-on. It uses Workstation's VNC, listening on the host only and relayed by the panel after sign-in. Clones do not carry this setting.

## v0.8.1 — 2026-12-17

### Fixed

- When the data directory did not exist yet (for example running an unpacked release), creating the sign-in entry failed and the panel did not start. v0.8.0 therefore has no packages; use this version. See below for all changes of v0.8.0.
- The release check script `check_release.py` now goes through the sign-in entry and signs in before reading data.

## v0.8.0 — 2026-12-17

### Breaking changes

- Sign in with an account of the host; the single administrator password is gone: `owohost passwd`, `owohostctl passwd`, "Change password" in Settings and "read only without a password" no longer exist. root with a password, members of sudo or wheel (Administrators on Windows) and users allowed under "Access control" can sign in. The old password file is deleted after upgrading.
- The panel hides behind the sign-in entry: every path returns 404 without it. The entry is random on first start; see the full address with `owohostctl url` or `owohostctl entry`.
- On Linux the privileged service `owohost-admin` now always runs and checks sign-in passwords; `owohostctl admin off` only turns off host access management. **Upgrading from v0.7 needs `sudo owohostctl upgrade <new program>` (or `install`) run once on the host**; after a web-only update the sign-in page asks you to run `sudo owohostctl doctor`.
- `-listen auto` always listens on the LAN address.

### Added

- Access control page (super administrators only): permission groups grant "View, Operate, Manage" for monitoring, virtual machines, host access and system; members are users or system groups. Navigation shows only permitted pages and every API checks permission; unlisted APIs are for super administrators. People removed from a group are signed out at once; deleted or locked accounts within 1 minute.
- The operation history has a "User" column and records the name tried on a failed sign-in.
- A notice appears on every page when a USB device is plugged in or removed, and it is recorded; "also send to alert channels" can be ticked in Settings.
- "USB storage" on the Devices page (Linux, needs `admin on`): lists partitions of USB sticks and external drives, mounts them under `/media/owohost/<label>`, unmounts and safely ejects. A failed unmount names the programs holding it; drives mounted on system directories are only listed.
- Settings can change the sign-in entry (everyone signs in again) and the listen port. The port is trialled for 90 seconds like the address; both ports are allowed during the trial when the panel manages the firewall.
- `owohostctl entry [reset | set <entry>]`.
- System health: "Details" per drive with firmware, link speed, power cycles, data read and written, unsafe shutdowns, transfer errors and every count, the full SMART attribute table of ATA drives (failed ones in red) and the last 10 self-tests. After a web update, run `sudo owohostctl admin on` again so the privileged service matches.

### Changed

- Links in the navigation and pages switch pages without a full reload.

### Fixed

- On phones, the top navigation grew very tall on short pages such as Dynamic DNS, Terminal and Software update.
- Adjacent navigation items now have a gap, so hover no longer merges with the current item.
- On phones, opening a later page such as Software update hid the current item; it is now scrolled to the front.

## v0.7.1 — 2026-12-16

### Changed

- New logo: a teal owl with a two-unit rack server on its belly, in the style of other OwO! products, used in the top bar, sidebar, sign-in page and browser tab.

### Fixed

- The GitHub mark in the top bar rendered as a thick blob; it is now the standard solid mark.

## v0.7.0 — 2026-12-16

### Renamed

- The project is now OwO! Host: programs `owohost` and `owohostctl`, repository `OwOTeam/OwO-Host`, packages `owo-host-*`. A GitHub link was added to the top bar.
- On installed machines run `owohostctl migrate` once (`install` and `upgrade` do it first) to migrate directories, configuration, services, scheduled tasks, firewall and SSH files; VMs keep running. Older versions cannot update to this one from the web page.
- The old commands `owovm`, `owovmctl` and `OWOVM_*` variables work until the next version. Sign in again after migrating.

### Added

- Panel title: name the machine in Settings; shown first in the browser tab, in the top bar and on the overview, and on the sign-in page, so do not put secrets there.
- "Host access" group (Linux): Host accounts, SSH certificates and WireGuard, turned on with `sudo owovmctl admin on`.
- Host accounts: create and delete users and groups, change members; per user choose system default, no SSH, key only, password only, key or password, or key and password. Restored automatically if sshd rejects it or the main config overrides it.
- SSH certificates: create a user CA, issue certificates for 1–365 days; the private key is exported once, encrypted with a passphrase of at least 10 characters; revoke, and revoke automatically when a user is deleted.
- WireGuard: install, create and delete interfaces, start/stop and start at boot; add, disable and delete users; a new user's client configuration is offered once.
- Port forwarding: forward a TCP or UDP port to another LAN device, checking the listen port and target first; the list shows listening and forwarding state, connections and traffic, with rates and each connection on expand.
- Dynamic DNS: update Cloudflare A or AAAA records when the public address changes; existing records change only after confirming.
- Firewall (Linux and Windows): allow and deny rules (protocol, ports, source), optional deny by default; each change is a 90-second trial kept only when confirmed; reserved entries such as the panel and SSH (Remote Desktop on Windows) stay open. Linux uses the panel's own nftables table, Windows uses Windows Firewall.
- On Windows `owovmctl admin on` (as administrator) installs the `OwOVMAdmin` service for the firewall page.
- WireGuard can adopt hand-configured interfaces (including those of `wireguard-manager.sh`) and supports LAN gateway, QR codes, key rotation, port changes, diagnosis and repair.
- The overview shows the distribution and kernel (edition and build on Windows) instead of linux / amd64.
- Devices has a "Hardware summary": motherboard and BIOS, processor model and clock, graphics, memory capacity and each module. Memory modules on Linux need `sudo owovmctl admin on`.
- VM details show current memory, disk and network values with 5-minute trends and the makeup of disk use; the overview lists running VMs side by side. VM charts are purple, host charts blue.
- VM groups: create, rename, delete, move by drag or menu. Each row has a "More actions" menu with settings, snapshots, clone, move, restart and more.
- System health page: drive health and temperature (alerts when abnormal), serious system errors of the last 7 days, unclean shutdowns.
- Processes and services page: top CPU and memory processes; service state, with listed services startable and stoppable via `owovmctl services`.

### Changed

- Enterprise console style: no frosted glass or glow, a compact sidebar flush with the edge that follows the theme; outlined buttons with one solid primary per page.
- VM counts moved into the filter tabs; details use two columns on wide screens; the overview uses large numbers with bars instead of rings, and charts have scales.
- Open source under AGPL-3.0 with `LICENSE` in the repository and packages; README gained screenshots, a choice of usage and license notes.
- README deployment steps are split by Linux and Windows, as are the package notes.
- `owohostctl vmrest-setup` sets the vmrest account in one step and restarts both.
- `owohostctl doctor` really signs in to vmrest and in a terminal repairs what it can, then checks again.
- New `scripts/deploy-linux.sh` builds, installs or updates and checks in one command, reusing the previous user and directories.
- Action results appear as toasts at the top right and disappear by themselves; failure reasons also stay in place.
- `GET /api/v1/vms/{id}/cpu` is replaced by `…/usage`.
- The new VM wizard no longer shows the file location under the name; pick it in the hardware step.

### Fixed

- `owohostctl config set vmrest-user` and `vmrest-password` could never be saved because both had to be set together.
- The address printed after installing now reflects the password just set: LAN address and HTTPS.
- With a password set, changing configuration no longer asks to set one first.
- Without sudo on Linux, `status`, `doctor` and `url` ask for sudo instead of saying the service may not be installed.
- `doctor` no longer reports vmrest as fine when the panel cannot sign in to it.
- `doctor` waits (about 15 s) for a just-started vmrest to open its socket.
- Reinstalling on Linux no longer fails with "text file busy" while the root helper runs `owohost.previous`; the helper moves to the new program.

### Known limitations

- Tested with stand-ins only, not yet accepted on a Debian host (plan M36).
- WireGuard does not support IPv6 addresses.
- The firewall and Windows service are not yet accepted on real Debian and Windows.
- Port forwarding is relayed by the panel: connections drop on restart and the target sees the host as source; Linux cannot listen below 1024.
- Dynamic DNS is not yet accepted with a real Cloudflare domain, port forwarding not measured on Windows.
- The hardware summary was checked only on an Ubuntu development machine as a regular user.
- Per-VM network has packets per second only, none on Windows; disk I/O on Linux needs the host access service. Drive health and service control are not accepted on real hardware.
- Run `sudo owovmctl admin on` again after upgrading so system health and services can be read.

## v0.6.0 — 2026-12-13

### Added

- The overview's storage lists each mounted drive's device name and speed.
- Choose the disk when creating or cloning a VM; Settings can set a VM folder per disk. New VMs work without `-vm-dir`.

### Fixed

- Loop devices such as snap on Linux no longer count as drives (always 100%, raising false "disk almost full").

### Known limitations

- Drive detection and disk choice are not yet accepted on a Debian host, nor created and booted on a second disk.
- "Download and update" replaces only the panel; copy `owovmctl` from the package.

## v0.5.0 — 2026-12-13

### Added

- Settings can change the listen address: only local and LAN addresses; confirm from the new one within 90 seconds or it switches back.
- Settings can create or enter the vmrest account, without `vmrest -C` or editing the environment file.

### Changed

- `-listen` defaults to `auto`: with a password set the panel listens on the LAN, otherwise on localhost only. Installations with an explicit address are unaffected.

### Fixed

- Linux installs `owovmctl` to `/usr/local/bin` too and removes it on uninstall.
- The Windows web terminal no longer loses the last output before a program exits.
- Wider comment and name columns on "Connections and keys".

### Known limitations

- Listen address changes and vmrest account creation are not yet accepted on Debian; creation was tested with stand-ins only.
- "Download and update" replaces only the panel; copy `owovmctl` from the package.

## v0.4.0 — 2026-12-13

### Added

- "Settings" page: change the administrator password in the web (other devices are signed out); notification channels and email moved here from "Alerts".
- "CLI reference" page: all `owovmctl` and `owovm` commands with examples, platform and whether root is needed, searchable and copyable; `owovmctl help` reads the same table.
- Web terminal (off by default, `owovmctl config set terminal on`, needs the administrator password): a shell or custom program on the host with ANSI colors, up to 4 tabs; the password is asked again, valid 5 minutes.
- SSH connections: save connections to other hosts, check the fingerprint on first connect and refuse when it changes; sign in with the panel's key or a password asked each time.
- SSH keys: view, add and remove the host's `authorized_keys` (with a backup); generate Ed25519 or RSA 4096 pairs, stored encrypted and downloadable once.
- VMs can be paused and resumed.
- Clone: full clone from a powered-off VM, or linked clone from a snapshot, in the background with progress.
- Rename the display name on the edit page; protected VMs cannot be renamed.
- Register existing `.vmx` files in the VM directory; clones get new MAC addresses.
- "Advanced options" on the edit page: firmware, Secure Boot, USB, sound, nested virtualization, performance counters, virtual IOMMU, 3D, graphics memory, boot delay, enter setup at next boot; adapter model, VMnet, fixed MAC; SCSI, SATA or NVMe disks.
- "Virtual networks" page: view Workstation's networks, add and remove NAT port forwarding.
- "Maintenance" on details: upgrade hardware compatibility, install VMware Tools, defragment and compact disks.
- The wizard's system list grew to include Windows 11, Server 2022/2025, Debian 13, RHEL 10, Rocky, AlmaLinux, FreeBSD 14 and more, grouped with common firmware; uploaded images are recognized and suggested.

### Changed

- "Check now" on Software update shows progress and the result, and says to wait within 15 seconds; after installing it counts down 10 seconds before restarting, or restart now.
- The common button of a paused VM is now "Resume"; force power off moved to high-risk actions.
- VM names are Workstation's `displayName`, falling back to the file name; protection checks both.
- Minimum Go version is 1.26 (security fixes in `golang.org/x/crypto`).

### Known limitations

- On Linux vmrest cannot change port forwarding (the network setup belongs to root); the page says why.
- Workstation ships no VMware Tools image for Linux; install open-vm-tools.
- Nested virtualization mostly fails while Hyper-V is on the host.
- Hardware upgrade and defragmenting on Debian are not yet verified on hardware.

## v0.3.1 — 2026-12-13

### Changed

- While a snapshot is deleted, reverted or created it stays in the list with a progress button.
- The VM states on the overview are three separate cards; the network area shows link state, IPv6 addresses are folded by default, receive and send are separate, and the network icon is now up and down arrows.
- "System images" shows the image count, how many are in use and their share of the disk; the upload box can be clicked or dropped onto.
- High readings such as memory use a stronger orange on the value and card border.
- All badges have one height; inventory columns are vertically centered, with space between search and title.

## v0.3.0 — 2026-12-13

### Added

- New VM: four steps like VMware Workstation (name and system, hardware, install image, confirm); set the directory first with `owovmctl config set vm-dir <path>`.
- Delete VM: only powered-off, unprotected VMs, confirmed by name.
- "System images" page: upload, view and delete ISOs in one directory and pick them when creating or editing; attached images cannot be deleted. Default `images` in the data directory, or `owovmctl config set images <path>`.
- Edit settings: when off, change vCPU and memory; add, grow or detach disks; add, change or detach CD drives; add, retype or detach adapters; all applied after one confirmation, the old `.vmx` kept as `.owovm.bak`.
- Snapshots: create, revert and delete in a tree on the details page; protected VMs ask for the name; they run in the background and large-memory snapshots can take over ten minutes.
- The operation history records creation, deletion, configuration, snapshot and image actions with names.
- Email alerts: "Email notifications (SMTP)" on the Alerts page with server, port, encryption, account, sender and recipients and presets for QQ, 163, Gmail, Outlook and Alibaba Mail; "Send test email" uses the form values. STARTTLS, SSL/TLS and local relay; certificates are always verified and a server without STARTTLS is refused.
- The email password is write-only, encrypted with DPAPI on Windows; changing or testing needs the administrator password and is recorded without the password.

### Changed

- Appearance: frosted top bar and floating sidebar following the theme, solid cards, tables and forms; solid when the system asks for less transparency or more contrast. 56 px top bar, radii 8/12/16 px.
- Interaction: the tablet icon rail shows names on hover or focus; buttons give light press feedback (off with reduced motion); focused elements are not covered by the sticky bar; alert and update chips are 40 px targets.
- Appearance and sign-out moved into the user menu; breadcrumbs appear only on new, details and edit sub-pages.
- The sidebar collapses to an icon rail and remembers it; content is at most 1600 px.
- The overview shows problems and VM state before host figures.
- VM list: the name links to details, the separate "Details" link is gone, the arrow only expands; vCPU and memory are right-aligned with units by size (8192 MiB shows as 8 GiB).
- Type sizes 12/14/16/20/24 px with tabular digits; monospace only for paths, MACs, IDs and commands.
- Copy buttons and expand arrows are 40 px targets.
- The name is written OwO! VM everywhere, including page titles, alert headings, email subjects and certificates. **A DingTalk robot with keyword `OwO VM` must be changed to `OwO! VM`.**

### Fixed

- On phones the navigation sat 52 px below the top bar and covered the page title.
- At about 1100 px the four overview cards shrank to 195 px and wrapped word by word; now 4, 2 or 1 columns by content width.
- Alert page cards had no spacing and email inputs used half the width.

### Notes

- VM management is verified on real Windows (Workstation 17.6.3) and Debian 13 (Workstation 26), see the on-hardware checklist. Try new functions on a test VM first.

## v0.2.4 — 2026-12-11

### Changed

- "Software update" renders release notes as Markdown: headings, emphasis, code, links, lists, task lists, quotes, tables and rules, instead of the source.

## v0.2.3 — 2026-12-11

### Changed

- `owovm-vmrest` uses `Restart=always`: when vmrest exits cleanly on SIGTERM, `on-failure` did not restart it and the panel could not read VMs. New installs get it; for existing ones rerun `owovmctl install`, or set `Restart=always` in `/etc/systemd/system/owovm-vmrest.service` and `systemctl daemon-reload`.

## v0.2.2 — 2026-12-11

### Added

- On Linux "Download and update" can finish without a password: after the panel downloads and verifies, a root-owned systemd service (`owovm-update.path` triggering `owovm-update.service`) verifies the signature and version again, installs and restarts; the page reloads and shows the reason on failure. `owovmctl autoapply on|off`, on by default.
- `owovmctl update`: check, confirm, update and restart in the terminal, with `sudo` asking there.

### Changed

- Downgrades are refused: signed releases not newer than the current one are not installed; the version comes from the signed file name, not the unsigned release.json.
- As root reading the panel-writable staging directory, symlinks are refused and only own files are deleted.

## v0.2.1 — 2026-12-11

### Fixed

- After updating, the page reloads to sign-in once the panel restarts instead of staying on "restarting".
- The "new version" chip appears right after a manual check.

## v0.2.0 — 2026-12-11

### Added

- Administrator password sign-in, reachable on the LAN over HTTPS.
- VM power on, shut down, restart, suspend and force power off; protected VMs confirm by name.
- Linux system services and install script; the Linux package includes `deploy/`.
- Operation history: power actions (blocked ones included) and sign-ins, newest first, kept across restarts.
- Search, filter and sort the VM list; notes per VM stored in the data directory.
- Alerts: unexpected VM stop, unreadable inventory, disk almost full, repeated sign-in failures, new version, pushed by webhook (json, text, WeCom, DingTalk, Feishu, Slack, Discord) on change; `owovmctl config alert` manages channels, addresses encrypted or root-only.
- `owovmctl` deploy and management tool for Windows and Linux with an interactive menu; Windows runs as a hidden logon task with auto restart, Linux wraps the systemd installer.
- Self-update: detect new versions on GitHub, show notes, download, verify ed25519 signature and hash, replace and restart, keep the old one; `owovm rollback`. Without a built-in public key it only detects; `-update-check=false` turns it off.
- VM details page `/vms/{id}`: properties, power, CPU, network, note and history.
- Running VMs show CPU use and a 5-minute trend from the host's process time; `GET /api/v1/vms/{id}/cpu`.

### Changed

- The devices page uses top tabs for USB and PCI.
- New shell and style: grouped left navigation, top bar, usage bars, VM status dots, shared variables for both themes, navigation on top on narrow screens.
- One common power button per VM row, others under "High-risk actions"; protected VMs carry a lock badge and confirmations explain the effect; transitional states after actions; buttons disabled with a reason when the inventory is stale.
- "Suspended / paused" in the VM summary; copy guest IP and MAC; last refresh time.
- "Needs attention" on the overview; charts show current, peak and hover values; high usage labelled in text.
- Search on Devices; show password and Caps Lock hint at sign-in.
- Dark blue sidebar in both themes; breadcrumbs and current user in the top bar.

### Fixed

- No white flash on reload in the dark theme.
- Column names for power state on narrow screens; hidden labels use one screen reader style.
- An untrusted vmrest certificate is reported separately; request failures are logged.
- A guest without a reported IP no longer shows "vmrest request failed".

## v0.1.0-rc.1 — 2026-12-11

### Added

- First Windows x64 and Linux x64 portable packages with the web panel and a simulator.
- Live view of host resources, USB and PCI devices, and VMware VM inventory and power state.

### Changed / removed / fixed

None.
