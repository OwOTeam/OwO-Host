package ctl

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"owohost/internal/vmrestaccount"
	"owohost/internal/vmware"
)

type Level string

const (
	OK   Level = "ok"
	Warn Level = "warn"
	Fail Level = "fail"
)

// Repair names what owohostctl doctor can do about a check by itself; empty when it cannot.
type Repair string

const (
	RepairStart         Repair = "start"
	RepairRestart       Repair = "restart"
	RepairAutostart     Repair = "autostart"
	RepairPasswd        Repair = "passwd"
	RepairVMRestAccount Repair = "vmrest-setup"
	RepairVMRestRestart Repair = "vmrest-restart"
)

type Check struct {
	Name   string
	Level  Level
	Detail string
	Fix    string
	Repair Repair
}

// Probes are the outside world the checks look at, replaceable in tests.
type Probes struct {
	Health  func(url string) Health
	Dial    func(address string) error
	Stat    func(path string) error
	Version func(binary string) (string, error)
	// VMRest signs in to vmrest the way the panel does: status is "" when it answered.
	VMRest func(endpoint, user, password string) (status, cause string)
}

func RealProbes() Probes {
	return Probes{
		Health: func(u string) Health { return Probe(u, 3*time.Second) },
		Dial: func(address string) error {
			c, err := net.DialTimeout("tcp", address, 2*time.Second)
			if err == nil {
				c.Close()
			}
			return err
		},
		Stat:    func(path string) error { _, err := os.Stat(path); return err },
		Version: binaryVersion,
		VMRest: func(endpoint, user, password string) (string, string) {
			client, err := vmware.New(endpoint, user, password)
			if err != nil {
				return "invalid", err.Error()
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return client.Check(ctx)
		},
	}
}

// Diagnose looks at one installation and says what is wrong and what to do about it.
func Diagnose(svc Service, cfg Config, p Probes) []Check {
	var out []Check
	add := func(name string, level Level, detail, fix string, repair Repair) {
		out = append(out, Check{name, level, detail, fix, repair})
	}
	paths := svc.Paths()

	if err := p.Stat(paths.Binary); err != nil {
		add("程序文件", Fail, paths.Binary+" 不存在", "运行 owohostctl install", "")
	} else if v, err := p.Version(paths.Binary); err != nil {
		add("程序文件", Warn, paths.Binary+" 无法报告版本："+err.Error(), "重新安装或换回 .previous", "")
	} else {
		add("程序文件", OK, paths.Binary+"（"+v+"）", "", "")
	}

	state, err := svc.State()
	switch {
	case err != nil:
		add("服务", Fail, "无法读取状态："+err.Error(), "", "")
	case !state.Installed:
		add("服务", Fail, "还没有安装", "运行 owohostctl install", "")
	case !state.Running:
		add("服务", Fail, "已安装，但没有运行", "运行 owohostctl start，仍失败则看 owohostctl logs", RepairStart)
	case !state.Enabled:
		add("服务", Warn, "正在运行，但不会自动启动", "运行 owohostctl autostart on", RepairAutostart)
	default:
		add("服务", OK, "正在运行，会自动启动", "", "")
	}

	health := p.Health(cfg.URL())
	switch {
	case health.OK:
		add("面板响应", OK, cfg.URL(), "", "")
	case state.Running:
		add("面板响应", Fail, "服务在运行，但 "+cfg.URL()+" 没有回应："+health.Err, "查看 owohostctl logs；确认端口没被占用", RepairRestart)
	default:
		if err := p.Dial(net.JoinHostPort(cfg.Listen, fmt.Sprint(cfg.Port))); err == nil {
			add("面板响应", Warn, "端口 "+fmt.Sprint(cfg.Port)+" 被别的程序占用", "改用别的端口：owohostctl config set port 8781", "")
		} else {
			add("面板响应", Warn, "面板没有运行，所以没有回应", "", "")
		}
	}

	_, passErr := os.Stat(filepath.Join(paths.Data, "password"))
	hasPassword := passErr == nil
	switch {
	case !hasPassword && !cfg.Loopback():
		add("管理员密码", Fail, "监听了局域网地址但没有设置密码，面板会拒绝启动", "运行 owohostctl passwd", RepairPasswd)
	case !hasPassword:
		add("管理员密码", Warn, "没有设置密码：面板只读，不能开关虚拟机、写备注或更新", "运行 owohostctl passwd", RepairPasswd)
	default:
		add("管理员密码", OK, "已设置", "", "")
	}

	if cfg.Source == "vmware" {
		user, password := cfg.VMRestUser, cfg.VMRestPassword
		if cfg.DataDir != "" {
			// An account entered on the settings page wins, as it does in the panel.
			user, password = vmrestaccount.Open(cfg.DataDir).Effective(user, password)
		}
		switch status, cause := p.VMRest(cfg.Endpoint, user, password); {
		case status == "":
			add("vmrest", OK, "能用账号 "+user+" 登录 "+cfg.Endpoint, "", "")
		case status == "unauthorized" && user == "":
			add("vmrest", Fail, "面板还没有 vmrest 账号，看不到虚拟机", "运行 owohostctl vmrest-setup", RepairVMRestAccount)
		case status == "unauthorized":
			add("vmrest", Fail, "vmrest 不接受账号 "+user+" 和它的密码", "运行 owohostctl vmrest-setup 重新设置", RepairVMRestAccount)
		case status == "offline":
			add("vmrest", Fail, "连不上 "+cfg.Endpoint+"："+cause, "确认 vmrest 正在运行", RepairVMRestRestart)
		default:
			add("vmrest", Fail, cfg.Endpoint+" 回答异常："+cause, "查看 owohostctl logs", "")
		}
		if cfg.VMRun != "" {
			if err := p.Stat(cfg.VMRun); err != nil {
				add("vmrun", Warn, cfg.VMRun+" 不存在，重启会失败", "用 owohostctl config set vmrun <路径> 指定", "")
			}
		}
	}
	if len(cfg.Protect) == 0 {
		add("受保护的虚拟机", Warn, "没有设置，任何虚拟机都能直接关机", "owohostctl config protect add \"名称\"", "")
	} else {
		add("受保护的虚拟机", OK, strings.Join(cfg.Protect, "、"), "", "")
	}
	return out
}
