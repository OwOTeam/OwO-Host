package ctl

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Level string

const (
	OK   Level = "ok"
	Warn Level = "warn"
	Fail Level = "fail"
)

type Check struct {
	Name   string
	Level  Level
	Detail string
	Fix    string
}

// Probes are the outside world the checks look at, replaceable in tests.
type Probes struct {
	Health  func(url string) Health
	Dial    func(address string) error
	Stat    func(path string) error
	Version func(binary string) (string, error)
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
	}
}

// Diagnose looks at one installation and says what is wrong and what to do about it.
func Diagnose(svc Service, cfg Config, p Probes) []Check {
	var out []Check
	add := func(name string, level Level, detail, fix string) {
		out = append(out, Check{name, level, detail, fix})
	}
	paths := svc.Paths()

	if err := p.Stat(paths.Binary); err != nil {
		add("程序文件", Fail, paths.Binary+" 不存在", "运行 owohostctl install")
	} else if v, err := p.Version(paths.Binary); err != nil {
		add("程序文件", Warn, paths.Binary+" 无法报告版本："+err.Error(), "重新安装或换回 .previous")
	} else {
		add("程序文件", OK, paths.Binary+"（"+v+"）", "")
	}

	state, err := svc.State()
	switch {
	case err != nil:
		add("服务", Fail, "无法读取状态："+err.Error(), "")
	case !state.Installed:
		add("服务", Fail, "还没有安装", "运行 owohostctl install")
	case !state.Running:
		add("服务", Fail, "已安装，但没有运行", "运行 owohostctl start，仍失败则看 owohostctl logs")
	case !state.Enabled:
		add("服务", Warn, "正在运行，但不会自动启动", "重新运行 owohostctl install")
	default:
		add("服务", OK, "正在运行，会自动启动", "")
	}

	health := p.Health(cfg.URL())
	switch {
	case health.OK:
		add("面板响应", OK, cfg.URL(), "")
	case state.Running:
		add("面板响应", Fail, "服务在运行，但 "+cfg.URL()+" 没有回应："+health.Err, "查看 owohostctl logs；确认端口没被占用")
	default:
		if err := p.Dial(net.JoinHostPort(cfg.Listen, fmt.Sprint(cfg.Port))); err == nil {
			add("面板响应", Warn, "端口 "+fmt.Sprint(cfg.Port)+" 被别的程序占用", "改用别的端口：owohostctl config set port 8781")
		} else {
			add("面板响应", Warn, "面板没有运行，所以没有回应", "")
		}
	}

	_, passErr := os.Stat(filepath.Join(paths.Data, "password"))
	hasPassword := passErr == nil
	switch {
	case !hasPassword && !cfg.Loopback():
		add("管理员密码", Fail, "监听了局域网地址但没有设置密码，面板会拒绝启动", "运行 owohostctl passwd")
	case !hasPassword:
		add("管理员密码", Warn, "没有设置密码：面板只读，不能开关虚拟机、写备注或更新", "运行 owohostctl passwd")
	default:
		add("管理员密码", OK, "已设置", "")
	}

	if cfg.Source == "vmware" {
		add("vmrest", vmrestLevel(cfg.Endpoint, p), "地址 "+cfg.Endpoint, "确认 vmrest 正在运行，账号密码与 vmrest -C 设置的一致")
		if cfg.VMRun != "" {
			if err := p.Stat(cfg.VMRun); err != nil {
				add("vmrun", Warn, cfg.VMRun+" 不存在，重启会失败", "用 owohostctl config set vmrun <路径> 指定")
			}
		}
	}
	if len(cfg.Protect) == 0 {
		add("受保护的虚拟机", Warn, "没有设置，任何虚拟机都能直接关机", "owohostctl config protect add \"名称\"")
	} else {
		add("受保护的虚拟机", OK, strings.Join(cfg.Protect, "、"), "")
	}
	return out
}

// vmrestLevel tries the address the way the panel would: a socket path or a host and port.
func vmrestLevel(endpoint string, p Probes) Level {
	u, err := url.Parse(endpoint)
	if err != nil {
		return Fail
	}
	if u.Scheme == "unix" {
		if p.Stat(u.Path) != nil {
			return Fail
		}
		return OK
	}
	if p.Dial(u.Host) != nil {
		return Fail
	}
	return OK
}
