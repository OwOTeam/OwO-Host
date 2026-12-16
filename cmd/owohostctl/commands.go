package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"owohost/internal/ctl"
)

func (a *app) do(verb string, fn func() error) error {
	if err := fn(); err != nil {
		return err
	}
	fmt.Fprintln(a.out, verb+"完成。")
	if verb == "停止" || verb == "重启" {
		fmt.Fprintln(a.out, "面板的启停不影响运行中的虚拟机。")
	}
	return nil
}

func yesNo(b bool, yes, no string) string {
	if b {
		return yes
	}
	return no
}

func (a *app) status() error {
	st, err := a.svc.State()
	if err != nil {
		return err
	}
	paths := a.svc.Paths()
	state := "未安装"
	switch {
	case st.Installed && st.Running:
		state = "运行中"
		if st.PID > 0 {
			state += "（进程 " + strconv.Itoa(st.PID) + "）"
		}
	case st.Installed:
		state = "已停止"
	}
	fmt.Fprintf(a.out, "服务      %s（%s）\n状态      %s\n自启      %s\n", a.svc.Name(), "OwO! Host", state, yesNo(st.Enabled, "是", "否"))
	if !st.Installed {
		fmt.Fprintln(a.out, "\n还没有安装，运行 owohostctl install。")
		return nil
	}
	if v, err := a.probes.Version(paths.Binary); err == nil {
		fmt.Fprintf(a.out, "程序      %s（%s）\n", paths.Binary, v)
	} else {
		fmt.Fprintf(a.out, "程序      %s\n", paths.Binary)
	}
	fmt.Fprintf(a.out, "数据      %s\n配置      %s\n", paths.Data, paths.Config)
	if c, err := a.svc.Load(); err == nil {
		h := a.probes.Health(c.URL())
		answer := "没有回应"
		if h.OK {
			answer = "正常" + yesNo(h.AuthRequired, "，需要登录", "，只读（未设置密码）")
		}
		fmt.Fprintf(a.out, "地址      %s\n面板响应  %s\n", c.URL(), answer)
	} else {
		fmt.Fprintf(a.out, "地址      不知道：%v\n", err)
	}
	return nil
}

// autostart turns starting at boot on or off. Windows has no boot trigger without administrator
// rights, so the task starts when its user signs in.
func (a *app) autostart(args []string) error {
	if len(args) == 0 || args[0] == "status" {
		st, err := a.svc.State()
		if err != nil {
			return err
		}
		if !st.Installed {
			return fmt.Errorf("还没有安装，运行 owohostctl install")
		}
		fmt.Fprintln(a.out, "开机自启：", yesNo(st.Enabled, "是", "否"))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return fmt.Errorf("%w：owohostctl autostart on|off|status", errUsage)
	}
	on := args[0] == "on"
	if err := a.svc.SetAutostart(on); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "已设置：开机自启", yesNo(on, "开启", "关闭")+"。")
	if on && a.svc.Name() == "计划任务" {
		fmt.Fprintln(a.out, "Windows 上面板在你登录后启动；要开机就运行，请为这个账户设置自动登录。")
	}
	if !on {
		fmt.Fprintln(a.out, "面板现在的运行状态不变，只是下次开机不会自动启动。")
	}
	return nil
}

func (a *app) logs(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("logs", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	n := flags.Int("n", 100, "行数")
	follow := flags.Bool("f", false, "持续输出新日志，Ctrl+C 结束")
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	return a.svc.Logs(ctx, *n, *follow, a.out)
}

// doctor checks the installation. In a terminal it offers to repair what it can, one thing at a
// time, and checks again after each repair; in a script it only reports.
func (a *app) doctor(ctx context.Context) error {
	checks, err := a.diagnose()
	if err != nil {
		return err
	}
	if c := findCheck(checks, "vmrest"); c.Repair == ctl.RepairVMRestRestart {
		// vmrest needs a few seconds to open its socket after it starts, as right after an install.
		fmt.Fprintln(a.out, "vmrest 还没有回应，等它几秒…")
		if checks, err = a.diagnoseUntilOK(ctx, "vmrest"); err != nil {
			return err
		}
	}
	tried := map[ctl.Repair]bool{}
	for {
		a.printChecks(checks)
		name := a.offerRepair(ctx, checks, tried)
		if name == "" {
			break
		}
		fmt.Fprintln(a.out, "\n再体检一次：")
		if checks, err = a.diagnoseUntilOK(ctx, name); err != nil {
			return err
		}
	}
	failed := 0
	for _, c := range checks {
		if c.Level == ctl.Fail {
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d 项需要处理", failed)
	}
	return nil
}

func (a *app) diagnose() ([]ctl.Check, error) {
	cfg, err := a.svc.Load()
	if errors.Is(err, fs.ErrPermission) {
		return nil, err
	}
	if err != nil {
		cfg = ctl.DefaultConfig() // not installed: the checks say so
	}
	return ctl.Diagnose(a.svc, cfg, a.probes), nil
}

func (a *app) printChecks(checks []ctl.Check) {
	for _, c := range checks {
		mark := map[ctl.Level]string{ctl.OK: "[正常]", ctl.Warn: "[注意]", ctl.Fail: "[失败]"}[c.Level]
		fmt.Fprintf(a.out, "%s %s：%s\n", mark, c.Name, c.Detail)
		if c.Fix != "" && c.Level != ctl.OK {
			fmt.Fprintf(a.out, "       怎么办：%s\n", c.Fix)
		}
	}
}

// offerRepair asks about the first problem it can repair and has not tried yet. It returns the
// name of the check it repaired, or "" when there was nothing more to do.
func (a *app) offerRepair(ctx context.Context, checks []ctl.Check, tried map[ctl.Repair]bool) string {
	if !a.interactive {
		return ""
	}
	for _, c := range checks {
		if c.Level == ctl.OK || c.Repair == "" || tried[c.Repair] {
			continue
		}
		tried[c.Repair] = true
		if !a.confirm("\n现在修复“"+c.Name+"”吗", true) {
			continue
		}
		if err := a.repair(ctx, c.Repair); err != nil {
			fmt.Fprintln(a.errOut, "修复失败：", err)
			continue
		}
		return c.Name
	}
	return ""
}

func (a *app) repair(ctx context.Context, r ctl.Repair) error {
	switch r {
	case ctl.RepairStart:
		return a.do("启动", a.svc.Start)
	case ctl.RepairRestart:
		return a.do("重启", a.svc.Restart)
	case ctl.RepairAutostart:
		return a.autostart([]string{"on"})
	case ctl.RepairPasswd:
		if err := a.svc.Passwd(a.in, a.out, a.errOut); err != nil {
			return err
		}
		if st, _ := a.svc.State(); st.Running {
			return a.do("重启", a.svc.Restart) // the panel reads the password when it starts
		}
		return nil
	case ctl.RepairVMRestAccount:
		return a.vmrestSetup(ctx)
	case ctl.RepairVMRestRestart:
		host, ok := a.svc.(vmrestService)
		if !ok {
			return errors.New("当前系统不支持")
		}
		return host.RestartVMRest()
	}
	return fmt.Errorf("不认识的修复 %q", r)
}

// diagnoseUntilOK gives a repaired service time to come up: vmrest needs a few seconds to open its
// socket, the panel a moment to listen.
func (a *app) diagnoseUntilOK(ctx context.Context, name string) ([]ctl.Check, error) {
	for wait := 0; ; wait++ {
		checks, err := a.diagnose()
		if err != nil || wait == 15 || findCheck(checks, name).Level == ctl.OK {
			return checks, err
		}
		select {
		case <-ctx.Done():
			return checks, nil
		case <-time.After(a.settle):
		}
	}
}

func findCheck(checks []ctl.Check, name string) ctl.Check {
	for _, c := range checks {
		if c.Name == name {
			return c
		}
	}
	return ctl.Check{}
}

type listFlag []string

func flagSet(flags *flag.FlagSet, name string) bool {
	set := false
	flags.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// ask prints a question and returns the answer, or def for an empty line.
func (a *app) ask(question, def string) string {
	if !a.interactive {
		return def
	}
	if def != "" {
		fmt.Fprintf(a.out, "%s [%s]：", question, def)
	} else {
		fmt.Fprintf(a.out, "%s：", question)
	}
	var line strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := a.in.Read(buf)
		if n > 0 {
			if buf[0] == '\n' {
				break
			}
			if buf[0] != '\r' {
				line.WriteByte(buf[0])
			}
		}
		if err != nil {
			break
		}
	}
	if answer := strings.TrimSpace(line.String()); answer != "" {
		return answer
	}
	return def
}

func (a *app) confirm(question string, def bool) bool {
	d := "y"
	if !def {
		d = "n"
	}
	return strings.HasPrefix(strings.ToLower(a.ask(question+"（y/n）", d)), "y")
}

func exeDir() string {
	exe, _ := os.Executable()
	return filepath.Dir(exe)
}

func (a *app) install(args []string) error {
	c := ctl.DefaultConfig()
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	binary := flags.String("binary", filepath.Join(exeDir(), "owohost"+exeSuffix()), "要安装的 owohost 程序")
	source := flags.String("source", "", "none、mock 或 vmware")
	endpoint := flags.String("endpoint", "", "vmrest 地址")
	listen := flags.String("listen", "", "监听的 IP 或 auto（默认：设了密码后用局域网地址），局域网访问需要密码")
	port := flags.Int("port", 0, "端口")
	manage := flags.Bool("manage-vmrest", false, "Windows：由本工具一并启动 vmrest")
	vmUser := flags.String("vm-user", os.Getenv("SUDO_USER"), "Linux：虚拟机所属用户")
	noStart := flags.Bool("no-start", false, "只安装，不启动")
	autostart := flags.Bool("autostart", true, "开机（Windows 为登录）时自动启动；-autostart=false 关闭")
	var protect, hosts, dirs listFlag
	flags.Var(&protect, "protect", "需要输入名称确认的虚拟机，可重复")
	flags.Var(&hosts, "host", "浏览器可使用的额外域名，可重复")
	flags.Var(&dirs, "vm-dir", "Linux：虚拟机所在目录，可重复")
	if err := flags.Parse(args); err != nil {
		return errUsage
	}

	if old, err := a.svc.Load(); err == nil {
		c = old // reinstalling keeps what was set before
	}
	if *source != "" {
		c.Source = *source
	} else if c.Source == "none" || c.Source == "" {
		c.Source = a.ask("数据来源（vmware 连接 Workstation，mock 模拟，none 只看宿主机）", "vmware")
	}
	if *endpoint != "" {
		c.Endpoint = *endpoint
	}
	if *listen != "" {
		c.Listen = *listen
	}
	if *port != 0 {
		c.Port = *port
	}
	if len(protect) > 0 {
		c.Protect = protect
	}
	if len(hosts) > 0 {
		c.Hosts = hosts
	}
	if c.Source == "vmware" && c.Endpoint == "" && runtime.GOOS == "windows" {
		c.Endpoint = a.ask("vmrest 地址", "http://127.0.0.1:8697")
	}
	if c.Source == "vmware" && c.VMRestUser == "" {
		c.VMRestUser, c.VMRestPassword = ctl.Setting("VMREST_USER"), ctl.Setting("VMREST_PASSWORD")
	}
	if *manage {
		c.ManageVMRest = true
	}
	if len(c.Protect) == 0 && a.interactive {
		if name := a.ask("需要输入名称确认才能关机的虚拟机（可留空，以后用 config protect add 添加）", ""); name != "" {
			c.Protect = []string{name}
		}
	}
	opt := ctl.InstallOptions{Config: c, Binary: *binary, VMUser: *vmUser, VMDirs: dirs, Start: !*noStart, NoAutostart: !*autostart}
	if runtime.GOOS == "linux" {
		// Reinstalling keeps the user and directories given before, unless new ones are given.
		if earlier, ok := a.svc.(interface {
			VMUser() string
			VMDirs() []string
		}); ok {
			if u := earlier.VMUser(); u != "" && !flagSet(flags, "vm-user") {
				opt.VMUser = u
			}
			if len(opt.VMDirs) == 0 {
				opt.VMDirs = earlier.VMDirs()
			}
		}
		if opt.VMUser == "" {
			opt.VMUser = a.ask("虚拟机所属的用户", "")
		}
		if len(opt.VMDirs) == 0 {
			if d := a.ask("虚拟机所在的目录", ""); d != "" {
				opt.VMDirs = []string{d}
			}
		}
	}
	if err := a.svc.Install(opt); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "安装完成。")
	return a.afterInstall(c)
}

func (a *app) afterInstall(c ctl.Config) error {
	paths := a.svc.Paths()
	if _, err := os.Stat(filepath.Join(paths.Data, "password")); err != nil {
		fmt.Fprintln(a.out, "\n还没有设置管理员密码。没有密码时面板只读，监听局域网地址则无法启动。")
		if a.interactive && a.confirm("现在设置吗", true) {
			if err := a.svc.Passwd(a.in, a.out, a.errOut); err != nil {
				return err
			}
		} else {
			fmt.Fprintln(a.out, "之后运行 owohostctl passwd。")
		}
	}
	if st, _ := a.svc.State(); st.Installed && !st.Running {
		if a.interactive && a.confirm("现在启动面板吗", true) {
			if err := a.svc.Start(); err != nil {
				return err
			}
		}
	}
	if st, _ := a.svc.State(); st.Running {
		time.Sleep(500 * time.Millisecond)
		if saved, err := a.svc.Load(); err == nil {
			c = saved // knows the data directory, so the address reflects the password set above
		}
		fmt.Fprintln(a.out, "\n面板地址：", c.URL())
	}
	return nil
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func (a *app) uninstall(args []string) error {
	flags := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	purge := flags.Bool("purge", false, "同时删除密码、记录、备注和配置")
	yes := flags.Bool("yes", false, "不再确认")
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	if !*yes {
		question := "卸载面板（保留数据）"
		if *purge {
			question = "卸载面板并删除所有数据（密码、操作记录、备注）"
		}
		if !a.interactive || !a.confirm(question+"，确定吗", false) {
			return fmt.Errorf("已取消；非交互运行需要加 -yes")
		}
	}
	if err := a.svc.Uninstall(*purge); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "已卸载。运行中的虚拟机没有受到影响。")
	return nil
}
