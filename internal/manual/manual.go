// Package manual is the command-line manual. `owohostctl help` and the panel's CLI reference page both
// print this table, so the two never disagree. Tests in cmd/owohostctl check it against the commands
// each program accepts.
package manual

import (
	"slices"

	"owohost/internal/i18n"
)

// Command is one command line, with what it does.
type Command struct {
	Name      string   `json:"name"`  // the first word after the program, used to find it
	Usage     string   `json:"usage"` // the full syntax
	Summary   string   `json:"summary"`
	Details   string   `json:"details,omitempty"`
	Examples  []string `json:"examples,omitempty"`
	Platforms []string `json:"platforms,omitempty"` // "linux", "windows"; empty means both
	Admin     bool     `json:"admin,omitempty"`     // needs root on Linux
}

// Section groups commands by task.
type Section struct {
	Title    string    `json:"title"`
	Program  string    `json:"program"`
	Commands []Command `json:"commands"`
}

// Setting is a key of `owohostctl config set`.
type Setting struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	Example string `json:"example"`
}

var Sections = []Section{
	{Title: "Install and service", Program: "owohostctl", Commands: []Command{
		{Name: "", Usage: "owohostctl", Summary: "Open the interactive menu", Details: "Run without arguments in a terminal to open a menu with the common actions; in a script it prints this help."},
		{Name: "install", Usage: "owohostctl install [-source vmware] [-listen <IP>] [-port 8780] [-protect <name>]…", Summary: "Install and start the panel, asking for anything that is missing",
			Details:  "Other flags: -binary program to install, -endpoint vmrest address, -host extra domain name, -vm-user and -vm-dir (Linux), -manage-vmrest (Windows: this tool starts vmrest), -no-start install only, -autostart=false no start at boot. VMware Workstation is optional; after adding it, run install again. Safe to run again: settings stay, autostart and passwordless updates that were turned off stay off, and a running panel is restarted.",
			Examples: []string{"sudo owohostctl install -source vmware -listen 192.168.1.10 -protect owo-vm-production", "owohostctl install -source vmware -manage-vmrest"}},
		{Name: "uninstall", Usage: "owohostctl uninstall [-purge] [-yes]", Summary: "Uninstall; data is kept by default", Details: "-purge also deletes the sign-in entry, permission groups, records, notes and configuration, after confirmation; add -yes in scripts. On Linux it also deletes /var/lib/owohost-admin, with the key of the SSH certificate authority and the panel's WireGuard records; /etc/wireguard always stays. The shutdown hook is only disabled, not stopped, so running VMs are not affected. On Windows the firewall service is removed too: once admin on was used, run this in a terminal opened with \"Run as administrator\".", Admin: true},
		{Name: "start", Usage: "owohostctl start", Summary: "Start the panel", Admin: true},
		{Name: "stop", Usage: "owohostctl stop", Summary: "Stop the panel; running VMs are not affected", Admin: true},
		{Name: "restart", Usage: "owohostctl restart", Summary: "Restart the panel to apply configuration changes", Admin: true},
		{Name: "autostart", Usage: "owohostctl autostart on|off|status", Summary: "Start the panel automatically at boot", Details: "On Windows it starts after sign-in; unattended use needs automatic sign-in for that account.", Admin: true},
		{Name: "status", Usage: "owohostctl status", Summary: "Show whether it is running, the version, the address and whether sign-in is required"},
		{Name: "logs", Usage: "owohostctl logs [-n 100] [-f]", Summary: "Show the panel log", Details: "-n number of lines, -f keep printing, Ctrl+C ends.", Examples: []string{"owohostctl logs -n 300", "owohostctl logs -f"}},
		{Name: "url", Usage: "owohostctl url", Summary: "Print the panel address"},
		{Name: "doctor", Usage: "owohostctl doctor", Summary: "Health check; in a terminal it offers to repair what it can", Details: "It really signs in to vmrest; without VMware Workstation, which is optional, it says how to add it and skips vmrest. It can repair: start the panel, enable start at boot, repair the sign-in service (Linux), set up the vmrest account and restart vmrest, checking again after each. In a script it only reports."},
		{Name: "version", Usage: "owohostctl version", Summary: "Print the version of this tool"},
		{Name: "help", Usage: "owohostctl help", Summary: "Print this help"},
	}},
	{Title: "Configuration", Program: "owohostctl", Commands: []Command{
		{Name: "config", Usage: "owohostctl config", Summary: "Show the current configuration", Details: "Passwords only show whether they are set; alert channels show only the format and host name."},
		{Name: "config", Usage: "owohostctl config set <key> <value>", Summary: "Change one setting; the keys are listed below", Details: "It then offers to restart the panel. listen, port and the vmrest account win over what was picked on the Settings page. vmrest-password without a value is asked for in the terminal, so it stays out of the shell history.",
			Examples: []string{"owohostctl config set vm-dir /srv/vms", "owohostctl config set listen 192.168.1.10", "owohostctl config set listen 192.168.1.10,2001:db8::7", "owohostctl config set vmrest-password"}, Admin: true},
		{Name: "config", Usage: "owohostctl config protect add|rm <VM name>", Summary: "Protected VMs: shutting down, restarting, suspending, reverting or deleting a snapshot needs the name typed, and the panel cannot delete them", Examples: []string{"owohostctl config protect add owo-vm-production"}, Admin: true},
		{Name: "config", Usage: "owohostctl config host add|rm <domain>", Summary: "Extra domain names browsers may use for the panel", Admin: true},
		{Name: "config", Usage: "owohostctl config alert list|add <format>=<address>|rm <number>", Summary: "Alert push channels",
			Details:  "Formats: json, text, wecom, dingtalk, feishu, slack, discord. The address holds a key, so it is stored only in a root-readable file (encrypted on Windows) and pages show only the host name.",
			Examples: []string{"owohostctl config alert add wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…", "owohostctl config alert rm 1"}, Admin: true},
		{Name: "entry", Usage: "owohostctl entry [reset | set <entry>]", Summary: "Show or change the sign-in entry: the browser must first open https://address/<entry>; every other path returns 404",
			Details: "Without arguments it shows the full sign-in address. reset picks a new random one, set uses yours (6 to 64 letters, digits, - or _). The panel then restarts and everyone signs in again at the new address. Needs sudo on Linux.", Examples: []string{"sudo owohostctl entry", "sudo owohostctl entry reset"}, Admin: true},
		{Name: "vmrest-setup", Usage: "owohostctl vmrest-setup", Summary: "Set the vmrest account and password and hand them to the panel", Details: "Written into vmrest as the user who owns the VMs and saved in the panel configuration, then vmrest and the panel restart. The password needs 8 to 12 characters with uppercase, lowercase, digits and symbols.", Admin: true},
	}},
	{Title: "Update and rollback", Program: "owohostctl", Commands: []Command{
		{Name: "update", Usage: "owohostctl update [-yes]", Summary: "Check GitHub, download, verify the signature and update the panel and owohostctl", Details: "On Linux, sudo is needed when root owns the program; the password is typed in the terminal only.", Examples: []string{"sudo owohostctl update"}, Admin: true},
		{Name: "autoapply", Usage: "owohostctl autoapply on|off|status", Summary: "Let \"Download and update\" in the panel finish without a password", Platforms: []string{"linux"}, Admin: true},
		{Name: "admin", Usage: "owohostctl admin on|off|status", Summary: "Turn on host access management in the panel: WireGuard, users and groups, SSH, firewall and USB storage on Linux, firewall on Windows",
			Details: "The privileged service accepts only the panel user and performs only the actions of those pages. On Linux it always runs to check sign-in passwords; off only turns off host access management and does not affect sign-in. On Windows, run it in a terminal opened with \"Run as administrator\", and again after upgrading the panel. Turning it off does not undo changes already made.", Admin: true},
		{Name: "services", Usage: "owohostctl services list|add <service>|rm <service>", Summary: "Choose which system services the panel may start and stop; none by default",
			Details: "The list can only be changed on the host, not in the web page. The panel's own services cannot be added. Turn on host access management with owohostctl admin on first.", Examples: []string{"sudo owohostctl services add nginx"}, Admin: true},
		{Name: "upgrade", Usage: "owohostctl upgrade <owohost program>", Summary: "Replace the panel with a local program file", Admin: true},
		{Name: "migrate", Usage: "owohostctl migrate [owohost program]", Summary: "Migrate an OwO! VM installation from before the rename to OwO! Host",
			Details:  "Directories, configuration, services and scheduled tasks take the new names, services that were on stay on, and VMs keep running. install and upgrade do this first automatically. On Windows, if the old version installed a firewall service, run it in a terminal opened with \"Run as administrator\". To be removed in the next version.",
			Examples: []string{"sudo ./owohostctl migrate"}, Admin: true},
		{Name: "rollback", Usage: "owohostctl rollback", Summary: "Switch back to the programs before the upgrade and restart what was running; run again to switch forward", Admin: true},
	}},
	{Title: "The panel program owohost", Program: "owohost", Commands: []Command{
		{Name: "", Usage: "owohost [-source none|mock|vmware] [-listen 127.0.0.1] [-port 8780] [-data <directory>]", Summary: "Start the panel",
			Details: "Common flags: -endpoint vmrest address, -protect protected VM (repeatable), -host extra domain name, -tls-cert and -tls-key certificate, -vm-dir directory for new VMs, -images image directory, -update-check=false turns update checks off, -terminal turns the web terminal on, -admin-socket socket of the privileged service. Sign in with an account on this host. Usually started by the service owohostctl installs."},
		{Name: "version", Usage: "owohost version", Summary: "Print the panel version"},
		{Name: "apply-update", Usage: "owohost apply-update [-data <directory>] [-auto]", Summary: "Install an update the panel has downloaded and verified", Details: "When the panel cannot overwrite the program file, the \"Software update\" page shows this command.", Examples: []string{"sudo owohost apply-update -data /var/lib/owohost"}, Admin: true},
		{Name: "rollback", Usage: "owohost rollback", Summary: "Switch back to the programs before the last update (.previous)", Admin: true},
		{Name: "admin-agent", Usage: "owohost admin-agent -user <panel user> [-access auth|full] [-panel-port 8780] [-socket <socket>] [-state <directory>]", Summary: "Privileged service: checks sign-in passwords and, with host access management on, performs the actions of those pages; started by owohost-admin.service (Linux) or the OwOHostAdmin service (Windows)", Details: "auth only checks passwords, full adds host access management. Set by the owohostctl installation and owohostctl admin on|off; you do not run it yourself.", Admin: true},
	}},
}

// Settings are the keys `owohostctl config set` accepts, in the order it lists them.
var Settings = []Setting{
	{"source", "Data source: vmware; on Windows also mock or none", "vmware"},
	{"endpoint", "vmrest address; a unix:/// socket works on Linux", "http://127.0.0.1:8697"},
	{"listen", "Loopback or LAN IPs to listen on, separated by commas, or auto: this host's LAN IPv4 address, followed when it changes; never a public address; anything but the loopback uses HTTPS", "auto"},
	{"port", "Port; on Linux 1024 to 65535", "8780"},
	{"update-check", "Whether to check for a new version every 6 hours", "true"},
	{"language", "Language of alerts, email and the panel's messages when the reader has no preference: auto, en or zh-CN", "auto"},
	{"vmrun", "Path of the vmrun program", "/usr/bin/vmrun"},
	{"vm-dir", "Directory for new VMs; without it no VM can be created", "/srv/vms"},
	{"images", "System image directory, under the data directory by default", "/srv/iso"},
	{"vmrest-user", "vmrest username", "owohost"},
	{"vmrest-password", "vmrest password; without a value it is asked for in the terminal", ""},
	{"manage-vmrest", "Windows: let this tool start vmrest too", "true"},
	{"vmrest-path", "Windows: path of the vmrest program", `C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe`},
	{"terminal", "Web terminal, SSH connections and key management, for super administrators only; off by default", "on"},
}

// Localized returns the manual worded in l.
func Localized(l i18n.Lang) ([]Section, []Setting) {
	tr := func(s string) string {
		if s == "" {
			return ""
		}
		return i18n.M(s).In(l)
	}
	sections := slices.Clone(Sections)
	for i := range sections {
		sections[i].Title = tr(sections[i].Title)
		sections[i].Commands = slices.Clone(sections[i].Commands)
		for j := range sections[i].Commands {
			c := &sections[i].Commands[j]
			c.Usage, c.Summary, c.Details = tr(c.Usage), tr(c.Summary), tr(c.Details)
		}
	}
	settings := slices.Clone(Settings)
	for i := range settings {
		settings[i].Summary = tr(settings[i].Summary)
	}
	return sections, settings
}

// SettingKeys lists the keys of Settings.
func SettingKeys() []string {
	keys := make([]string, len(Settings))
	for i, s := range Settings {
		keys[i] = s.Key
	}
	return keys
}
