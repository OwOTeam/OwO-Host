package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"owohost/internal/alert"
	"owohost/internal/ctl"
	"owohost/internal/manual"
	"owohost/internal/netcfg"
)

var configKeys = manual.SettingKeys()

func (a *app) showConfig() error {
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	password := "（未设置）"
	if c.VMRestPassword != "" {
		password = "******"
	}
	fmt.Fprintf(a.out, "source          %s\nendpoint        %s\nlisten          %s\nport            %d\nupdate-check    %t\nvmrun           %s\nvmrest-user     %s\nvmrest-password %s\n",
		c.Source, c.Endpoint, c.Listen, c.Port, c.UpdateCheck, c.VMRun, c.VMRestUser, password)
	fmt.Fprintf(a.out, "manage-vmrest   %t\nvmrest-path     %s\nvm-dir          %s\nimages          %s\nterminal        %t\nprotect         %s\nhost            %s\n",
		c.ManageVMRest, c.VMRestPath, c.VMDir, c.ImagesDir, c.Terminal, strings.Join(c.Protect, "、"), strings.Join(c.Hosts, "、"))
	fmt.Fprintln(a.out, "地址           ", c.URL())
	a.listAlerts(c)
	return nil
}

// listAlerts shows each channel's format and host. The address itself holds a key.
func (a *app) listAlerts(c ctl.Config) {
	if len(c.AlertWebhooks) == 0 {
		fmt.Fprintln(a.out, "告警渠道        （未配置：owohostctl config alert add <格式>=<地址>）")
		return
	}
	for i, spec := range c.AlertWebhooks {
		label := "（无效）"
		if ch, err := alert.ParseChannel(spec); err == nil {
			label = ch.Label()
		}
		fmt.Fprintf(a.out, "告警渠道 %d      %s\n", i+1, label)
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
			return false, fmt.Errorf("%s 只能是 on 或 off", key)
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
			return fmt.Errorf("port 必须是数字")
		}
		c.Port = n
	case "update-check":
		b, err := parseBool()
		if err != nil {
			return err
		}
		c.UpdateCheck = b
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
		return fmt.Errorf("不认识的配置项 %q，可用：%s", key, strings.Join(configKeys, " "))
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
	switch {
	case args[0] == "alert":
		return a.alertConfig(c, args[1:])
	case args[0] == "set" && len(args) >= 2:
		value := ""
		switch {
		case len(args) >= 3:
			value = strings.Join(args[2:], " ")
		case args[1] == "vmrest-password" && a.interactive:
			// A password given as an argument would stay in the shell history, so it is asked for.
			if value, err = a.readSecret("vmrest 密码："); err != nil {
				return err
			}
		case !slices.Contains([]string{"vmrun", "vm-dir", "images", "vmrest-user", "vmrest-password", "endpoint", "vmrest-path"}, args[1]):
			return fmt.Errorf("%w：owohostctl config set %s <值>", errUsage, args[1])
		}
		if err := setKey(&c, args[1], value); err != nil {
			return err
		}
		if args[1] == "vmrest-user" || args[1] == "vmrest-password" {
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
				return fmt.Errorf("%q 不在 %s 列表里", args[2], args[0])
			}
			*list = slices.DeleteFunc(*list, func(s string) bool { return s == args[2] })
		}
	default:
		return fmt.Errorf("%w：owohostctl config [set <项> <值> | protect add|rm <名称> | host add|rm <域名>]", errUsage)
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if !c.Loopback() && !netcfg.HasPassword(a.svc.Paths().Data) {
		fmt.Fprintln(a.out, "注意：监听局域网地址需要先设置管理员密码（owohostctl passwd），并会改用 HTTPS。")
	}
	if err := a.svc.Save(c); err != nil {
		return err
	}
	if len(args) >= 2 && args[0] == "set" && args[1] == "listen" {
		// The command line wins over an address picked on the settings page.
		if err := netcfg.Open(a.svc.Paths().Data).Forget(); err != nil {
			return err
		}
	}
	fmt.Fprintln(a.out, "已保存。")
	if st, _ := a.svc.State(); st.Running {
		if a.interactive && a.confirm("重启面板让配置生效吗", true) {
			return a.do("重启", a.svc.Restart)
		}
		fmt.Fprintln(a.out, "重启后生效：owohostctl restart")
	}
	return nil
}

// alertConfig adds, removes and lists the webhooks alerts are sent to.
func (a *app) alertConfig(c ctl.Config, args []string) error {
	usage := fmt.Errorf("%w：owohostctl config alert list | add <格式>=<地址> | rm <序号>（格式：json text wecom dingtalk feishu slack discord）", errUsage)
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
			return fmt.Errorf("这个渠道已经添加过了")
		}
		c.AlertWebhooks = append(c.AlertWebhooks, spec)
	case args[0] == "rm" && len(args) == 2:
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 1 || n > len(c.AlertWebhooks) {
			return fmt.Errorf("序号必须在 1 到 %d 之间（owohostctl config alert list 查看）", len(c.AlertWebhooks))
		}
		c.AlertWebhooks = slices.Delete(c.AlertWebhooks, n-1, n)
	default:
		return usage
	}
	if err := a.svc.Save(c); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "已保存。")
	a.listAlerts(c)
	if st, _ := a.svc.State(); st.Running {
		if a.interactive && a.confirm("重启面板让配置生效吗", true) {
			return a.do("重启", a.svc.Restart)
		}
		fmt.Fprintln(a.out, "重启后生效：owohostctl restart；生效后在面板的“告警”页点“发送测试”确认能收到。")
	}
	return nil
}
