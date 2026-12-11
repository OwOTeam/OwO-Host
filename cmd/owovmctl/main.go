// Command owovmctl installs, starts, stops and configures the OwO! VM panel on Linux and Windows.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"

	"golang.org/x/term"

	"owovm/internal/ctl"
)

// app holds what every command needs, so tests can run them against a fake service.
type app struct {
	svc         ctl.Service
	in          io.Reader
	out, errOut io.Writer
	interactive bool
	probes      ctl.Probes
	updater     releaseUpdater // replaced in tests
}

func main() {
	a := &app{
		svc: ctl.NewService(), in: os.Stdin, out: os.Stdout, errOut: os.Stderr,
		interactive: term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())),
		probes:      ctl.RealProbes(),
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := a.run(ctx, os.Args[1:]); err != nil {
		if errors.Is(err, errUsage) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "错误：", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("用法见 owovmctl help")

const help = `owovmctl：安装、启停和管理 OwO! VM 面板

  owovmctl                   打开交互菜单
  owovmctl install           安装并启动（缺少的信息会逐项询问）
  owovmctl uninstall         卸载，保留数据；加 -purge 一并删除数据
  owovmctl start|stop|restart
  owovmctl autostart on|off|status   开机（Windows 为登录）时自动启动
  owovmctl update            从 GitHub 更新面板（需要 root 时会提示 sudo）
  owovmctl autoapply on|off|status   Linux：让面板里的“下载并更新”无需密码完成
  owovmctl status            查看状态
  owovmctl logs [-n 100] [-f]
  owovmctl config            查看配置
  owovmctl config set <项> <值>
  owovmctl config protect add|rm <虚拟机名称>
  owovmctl config host add|rm <域名>
  owovmctl config alert list|add <格式>=<地址>|rm <序号>   告警推送渠道
  owovmctl passwd            设置管理员密码
  owovmctl vmrest-setup      设置 vmrest 账号
  owovmctl upgrade <owovm 程序>
  owovmctl rollback          换回升级前的程序
  owovmctl doctor            体检并给出修复建议
  owovmctl url               打印面板地址

配置项：source endpoint listen port update-check vmrun vm-dir images vmrest-user vmrest-password manage-vmrest vmrest-path
停止或重启面板不会影响运行中的虚拟机。`

func (a *app) run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		if a.interactive {
			return a.menu(ctx)
		}
		fmt.Fprintln(a.out, help)
		return nil
	}
	rest := args[1:]
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprintln(a.out, help)
		return nil
	case "version":
		fmt.Fprintln(a.out, "owovmctl", version)
		return nil
	case "install":
		return a.install(rest)
	case "uninstall":
		return a.uninstall(rest)
	case "start":
		return a.do("启动", a.svc.Start)
	case "stop":
		return a.do("停止", a.svc.Stop)
	case "restart":
		return a.do("重启", a.svc.Restart)
	case "autostart":
		return a.autostart(rest)
	case "autoapply":
		return a.autoApply(rest)
	case "update":
		return a.updateProgram(ctx, rest)
	case "status":
		return a.status()
	case "logs":
		return a.logs(ctx, rest)
	case "config":
		return a.config(rest)
	case "passwd":
		return a.svc.Passwd(a.in, a.out, a.errOut)
	case "vmrest-setup":
		if s, ok := a.svc.(interface {
			VMRestSetup(io.Reader, io.Writer, io.Writer) error
		}); ok {
			return s.VMRestSetup(a.in, a.out, a.errOut)
		}
		return errors.New("当前系统不支持")
	case "upgrade":
		if len(rest) != 1 {
			return fmt.Errorf("%w：owovmctl upgrade <owovm 程序>", errUsage)
		}
		return a.do("升级", func() error { return a.svc.Upgrade(rest[0]) })
	case "rollback":
		return a.do("回退", a.svc.Rollback)
	case "doctor":
		return a.doctor()
	case "url":
		c, err := a.svc.Load()
		if err != nil {
			return err
		}
		fmt.Fprintln(a.out, c.URL())
		return nil
	case "run-panel":
		return runPanel(ctx, a.svc, rest)
	}
	return fmt.Errorf("%w：未知命令 %q", errUsage, args[0])
}

// version is set at build time like the panel's own.
var version = "dev"
