package main

import (
	"fmt"
	"owohost/internal/i18n"
	"slices"
	"strconv"
	"strings"
	"time"

	"owohost/internal/alert"
	"owohost/internal/ctl"
	"owohost/internal/manual"
	"owohost/internal/netcfg"
	"owohost/internal/vmrestaccount"
)

var configKeys = manual.SettingKeys()

func (a *app) showConfig() error {
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	password := i18n.T("(not set)")
	if c.VMRestPassword != "" {
		password = "******"
	}
	fmt.Fprintf(a.out, "source          %s\nendpoint        %s\nlisten          %s\nport            %d\nupdate-check    %t\nvmrun           %s\nvmrest-user     %s\nvmrest-password %s\n",
		c.Source, c.Endpoint, c.Listen, c.Port, c.UpdateCheck, c.VMRun, c.VMRestUser, password)
	fmt.Fprintf(a.out, "manage-vmrest   %t\nvmrest-path     %s\nvm-dir          %s\nimages          %s\nterminal        %t\nprotect         %s\nhost            %s\n",
		c.ManageVMRest, c.VMRestPath, c.VMDir, c.ImagesDir, c.Terminal, strings.Join(c.Protect, i18n.T(", ")), strings.Join(c.Hosts, i18n.T(", ")))
	fmt.Fprintln(a.out, i18n.T("address        "), c.URL())
	language := c.Language
	if language == "" {
		language = "auto"
	}
	fmt.Fprintf(a.out, "language        %s\n", language)
	a.listAlerts(c)
	return nil
}

// listAlerts shows each channel's format and host. The address itself holds a key.
func (a *app) listAlerts(c ctl.Config) {
	if len(c.AlertWebhooks) == 0 {
		fmt.Fprintln(a.out, i18n.T("alert channels  (none: owohostctl config alert add <format>=<address>)"))
		return
	}
	for i, spec := range c.AlertWebhooks {
		label := i18n.T("(invalid)")
		if ch, err := alert.ParseChannel(spec); err == nil {
			label = ch.Label()
		}
		fmt.Fprint(a.out, i18n.T("alert channel %d %s\n", i+1, label))
	}
}

func setKey(c *ctl.Config, key, value string) error {
	parseBool := func() (bool, error) {
		switch value {
		case "on":
			return true, nil
		case "off":
			return false, nil
		}
		b, err := strconv.ParseBool(value)
		if err != nil {
			return false, i18n.Errorf("%s must be on or off", key)
		}
		return b, nil
	}
	switch key {
	case "source":
		c.Source = value
	case "endpoint":
		c.Endpoint = value
	case "listen":
		c.Listen = value
	case "port":
		n, err := strconv.Atoi(value)
		if err != nil {
			return i18n.Errorf("port must be a number")
		}
		c.Port = n
	case "update-check":
		b, err := parseBool()
		if err != nil {
			return err
		}
		c.UpdateCheck = b
	case "language":
		if value == "auto" {
			value = ""
		}
		c.Language = value
	case "vmrun":
		c.VMRun = value
	case "vm-dir":
		c.VMDir = value
	case "images":
		c.ImagesDir = value
	case "vmrest-user":
		c.VMRestUser = value
	case "vmrest-password":
		c.VMRestPassword = value
	case "manage-vmrest":
		b, err := parseBool()
		if err != nil {
			return err
		}
		c.ManageVMRest = b
	case "vmrest-path":
		c.VMRestPath = value
	case "terminal":
		b, err := parseBool()
		if err != nil {
			return err
		}
		c.Terminal = b
	default:
		return i18n.Errorf("unknown setting %q; available: %s", key, strings.Join(configKeys, " "))
	}
	return nil
}

func (a *app) config(args []string) error {
	if len(args) == 0 {
		return a.showConfig()
	}
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	set := args[0] == "set" && len(args) >= 2
	listening := set && (args[1] == "listen" || args[1] == "port")
	account := set && (args[1] == "vmrest-user" || args[1] == "vmrest-password")
	listenChoice, savedAccount := netcfg.Open(a.svc.Paths().Data), vmrestaccount.Open(a.svc.Paths().Data)
	switch {
	case args[0] == "alert":
		return a.alertConfig(c, args[1:])
	case set:
		value := ""
		switch {
		case len(args) >= 3:
			value = strings.Join(args[2:], " ")
		case args[1] == "vmrest-password" && a.interactive:
			// A password given as an argument would stay in the shell history, so it is asked for.
			if value, err = a.readSecret(i18n.T("vmrest password: ")); err != nil {
				return err
			}
		case !slices.Contains([]string{"vmrun", "vm-dir", "images", "vmrest-user", "vmrest-password", "endpoint", "vmrest-path"}, args[1]):
			return i18n.Errorf("%w: owohostctl config set %s <value>", errUsage, args[1])
		}
		// What was picked on the settings page becomes part of this configuration first, so that the
		// command changes only what it names and the page's choice can be dropped below.
		if listening {
			if err := adoptListenChoice(&c, listenChoice.Load(), time.Now()); err != nil {
				return err
			}
		}
		if account {
			c.VMRestUser, c.VMRestPassword = savedAccount.Effective(c.VMRestUser, c.VMRestPassword)
		}
		if err := setKey(&c, args[1], value); err != nil {
			return err
		}
		if account {
			if err := a.completeVMRestAccount(&c, args[1]); err != nil {
				return err
			}
		}
	case (args[0] == "protect" || args[0] == "host") && len(args) == 3 && (args[1] == "add" || args[1] == "rm"):
		list := &c.Protect
		if args[0] == "host" {
			list = &c.Hosts
		}
		if args[1] == "add" {
			if !slices.Contains(*list, args[2]) {
				*list = append(*list, args[2])
			}
		} else {
			if !slices.Contains(*list, args[2]) {
				return i18n.Errorf("%q is not in the %s list", args[2], args[0])
			}
			*list = slices.DeleteFunc(*list, func(s string) bool { return s == args[2] })
		}
	default:
		return i18n.Errorf("%w: owohostctl config [set <key> <value> | protect add|rm <name> | host add|rm <domain>]", errUsage)
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if err := a.svc.Save(c); err != nil {
		return err
	}
	// The command line wins over what was picked on the settings page.
	if listening {
		if err := listenChoice.Forget(); err != nil {
			return err
		}
	}
	if account {
		if err := savedAccount.Forget(); err != nil {
			return err
		}
	}
	fmt.Fprintln(a.out, i18n.T("Saved."))
	if st, _ := a.svc.State(); st.Running {
		if a.interactive && a.confirm(i18n.T("Restart the panel to apply the setting"), true) {
			return a.do(i18n.M("Restart"), a.svc.Restart)
		}
		fmt.Fprintln(a.out, i18n.T("It applies after a restart: owohostctl restart"))
	}
	return nil
}

// adoptListenChoice puts the address and port picked on the settings page into c while they apply.
// One still on trial is refused: the panel would confirm it or take it back and undo the command.
func adoptListenChoice(c *ctl.Config, choice *netcfg.Choice, now time.Time) error {
	if choice == nil || choice.Base != c.Listen || (choice.BasePort != 0 && choice.BasePort != c.Port) {
		return nil
	}
	address, port := choice.Address, choice.Port
	if choice.Pending() {
		if now.Before(choice.ConfirmBy) {
			return i18n.Errorf("an address picked on the Settings page is being tried until %s; confirm it there or wait until then, and run this again", choice.ConfirmBy.Local().Format("15:04:05"))
		}
		address, port = choice.RevertTo, choice.RevertPort
	}
	if address == "" {
		return nil
	}
	c.Listen = address
	if port != 0 {
		c.Port = port
	}
	return nil
}

// alertConfig adds, removes and lists the webhooks alerts are sent to.
func (a *app) alertConfig(c ctl.Config, args []string) error {
	usage := i18n.Errorf("%w: owohostctl config alert list | add <format>=<address> | rm <number> (formats: json text wecom dingtalk feishu slack discord)", errUsage)
	if len(args) == 0 || args[0] == "list" {
		a.listAlerts(c)
		return nil
	}
	switch {
	case args[0] == "add" && len(args) == 2:
		ch, err := alert.ParseChannel(args[1])
		if err != nil {
			return err
		}
		spec := ch.Format + "=" + ch.URL
		if slices.Contains(c.AlertWebhooks, spec) {
			return i18n.Errorf("this channel is already added")
		}
		c.AlertWebhooks = append(c.AlertWebhooks, spec)
	case args[0] == "rm" && len(args) == 2:
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > len(c.AlertWebhooks) {
			return i18n.Errorf("the number must be between 1 and %d (see owohostctl config alert list)", len(c.AlertWebhooks))
		}
		c.AlertWebhooks = slices.Delete(c.AlertWebhooks, n-1, n)
	default:
		return usage
	}
	if err := a.svc.Save(c); err != nil {
		return err
	}
	fmt.Fprintln(a.out, i18n.T("Saved."))
	a.listAlerts(c)
	if st, _ := a.svc.State(); st.Running {
		if a.interactive && a.confirm(i18n.T("Restart the panel to apply the setting"), true) {
			return a.do(i18n.M("Restart"), a.svc.Restart)
		}
		fmt.Fprintln(a.out, i18n.T("It applies after a restart: owohostctl restart. Then select \"Send test\" on the panel's Alerts page to confirm delivery."))
	}
	return nil
}
