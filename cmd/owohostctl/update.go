package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"owohost/internal/services"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"owohost/internal/update"
)

// releaseUpdater is the part of update.Updater this command uses, so tests can replace it.
type releaseUpdater interface {
	Check(ctx context.Context) error
	Status() update.Status
	Install(ctx context.Context, tag string) (bool, error)
}

var failureText = map[string]string{
	"offline":        "无法连接 GitHub",
	"rateLimited":    "GitHub 暂时限制了请求，请稍后再试",
	"noRelease":      "仓库里还没有发布版本",
	"badSignature":   "签名不符，已拒绝安装，没有改动任何文件",
	"badChecksums":   "校验清单无法使用，已拒绝安装",
	"hashMismatch":   "下载内容的哈希与签名清单不符，已拒绝安装",
	"downloadFailed": "下载失败，没有改动任何文件",
	"untrustedUrl":   "下载地址不在 GitHub 允许范围内，已拒绝",
	"badArchive":     "安装包内容不符合预期，已拒绝安装",
	"verifyFailed":   "新程序没有报告预期的版本，已放弃，旧程序保持不变",
	"notNewer":       "这不是比当前更新的版本，已拒绝",
	"stale":          "最新版本已变化，请重新运行",
	"blocked":        "当前不能更新",
}

var blockedText = map[string]string{
	"dev":         "这是开发版，没有版本号，只提示不安装",
	"noKey":       "这个版本没有内置发布签名公钥，不能在线更新",
	"platform":    "在线更新只支持 Windows 和 Linux 的 x64 版本",
	"noAsset":     "这个发布没有适用于本机系统的安装包",
	"noSignature": "这个发布没有签名文件，不会安装未签名的程序",
	"disabled":    "更新检测已关闭",
}

func explain(err error) error {
	var code update.Error
	if errors.As(err, &code) {
		if text, ok := failureText[string(code)]; ok {
			return errors.New(text)
		}
	}
	return err
}

// updateProgram checks GitHub, shows what is new and installs it after a confirmation. Run it
// with sudo on Linux: the password is asked for by sudo in your terminal, never by a web page.
func (a *app) updateProgram(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("update", flag.ContinueOnError)
	flags.SetOutput(a.errOut)
	yes := flags.Bool("yes", false, "不再确认")
	if err := flags.Parse(args); err != nil {
		return errUsage
	}
	paths := a.svc.Paths()
	current, err := a.probes.Version(paths.Binary)
	if err != nil {
		return fmt.Errorf("读不到已安装程序的版本，还没有安装？%w", err)
	}
	tag := strings.TrimPrefix(current, "owohost ")
	scratch, err := os.MkdirTemp("", "owohostctl-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	u, err := a.newUpdater(tag, scratch, paths.Binary)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, "当前版本：", tag)
	fmt.Fprintln(a.out, "正在向 GitHub 查询…")
	if err := u.Check(ctx); err != nil {
		return explain(err)
	}
	st := u.Status()
	if st.Latest == nil {
		return errors.New("没有查到发布信息")
	}
	if !st.Available {
		fmt.Fprintln(a.out, "已是最新版本（", st.Latest.Tag, "）。")
		return nil
	}
	fmt.Fprintf(a.out, "最新版本：%s（%s）\n", st.Latest.Tag, st.Latest.Published.Local().Format("2006-01-02"))
	fmt.Fprintln(a.out, "\n更新说明：")
	for _, line := range strings.Split(strings.TrimSpace(st.Latest.Notes), "\n") {
		fmt.Fprintln(a.out, "  "+line)
	}
	if st.Blocked != "" && st.Blocked != "noPassword" {
		return errors.New(blockedText[st.Blocked])
	}
	// Say so before downloading 20 MB that cannot be installed.
	if probe, err := os.CreateTemp(filepath.Dir(paths.Binary), ".owohostctl-write-test-*"); err != nil {
		return fmt.Errorf("没有权限改写 %s，请用 sudo 运行：sudo owohostctl update", paths.Binary)
	} else {
		probe.Close()
		os.Remove(probe.Name())
	}
	if !*yes && (!a.interactive || !a.confirm("下载、验证签名并更新到 "+st.Latest.Tag+"，确定吗", true)) {
		return errors.New("已取消；非交互运行需要加 -yes")
	}
	fmt.Fprintln(a.out, "正在下载并验证签名…")
	replaced, err := u.Install(ctx, st.Latest.Tag)
	if err != nil {
		return explain(err)
	}
	if !replaced {
		return errors.New("没有权限改写 " + paths.Binary + "，请用 sudo 运行 owohostctl update")
	}
	fmt.Fprintln(a.out, "已更换程序，旧版保留为 "+paths.Binary+".previous。")
	if st, _ := a.svc.State(); st.Running {
		return a.do("重启", a.svc.Restart)
	}
	fmt.Fprintln(a.out, "面板当前没有运行，用 owohostctl start 启动。")
	return nil
}

// newUpdater builds the real updater. The current version is the installed program's, not this
// tool's, so a stale owohostctl cannot misjudge what is new.
func (a *app) newUpdater(current, dataDir, exe string) (releaseUpdater, error) {
	if a.updater != nil {
		return a.updater, nil
	}
	update.Version = current
	return update.New(update.Options{
		DataDir: dataDir, Exe: exe, Enabled: true, CanInstall: true,
		AutoApply: func() bool { return false },
		Interval:  time.Hour,
	}), nil
}

// autoApply switches the root helper that finishes a download started in the web page.
func (a *app) autoApply(args []string) error {
	s, ok := a.svc.(interface {
		SetAutoApply(bool) error
		AutoApplyEnabled() bool
	})
	if !ok {
		return errors.New("只有 Linux 的 systemd 服务需要这个；Windows 上面板自己就能换程序")
	}
	if len(args) == 0 || args[0] == "status" {
		fmt.Fprintln(a.out, "无密码完成网页里的更新：", yesNo(s.AutoApplyEnabled(), "开启", "关闭"))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return fmt.Errorf("%w：owohostctl autoapply on|off|status", errUsage)
	}
	if err := s.SetAutoApply(args[0] == "on"); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Fprintln(a.out, "已开启。之后在面板里点“下载并更新”，由一个 root 服务验证签名后安装，不再需要密码。")
	} else {
		fmt.Fprintln(a.out, "已关闭。面板里的更新会下载并验证，再给出一条要用 sudo 运行的命令。")
	}
	return nil
}

// admin switches the privileged helper behind the panel's host access pages: WireGuard, accounts,
// SSH and the firewall on Linux, the firewall on Windows.
func (a *app) admin(args []string) error {
	s, ok := a.svc.(interface {
		SetAdmin(bool) error
		AdminEnabled() bool
	})
	if !ok {
		return errors.New("当前系统不支持主机访问管理")
	}
	if len(args) == 0 || args[0] == "status" {
		fmt.Fprintln(a.out, "主机访问管理：", yesNo(s.AdminEnabled(), "开启", "关闭"))
		return nil
	}
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return fmt.Errorf("%w：owohostctl admin on|off|status", errUsage)
	}
	if err := s.SetAdmin(args[0] == "on"); err != nil {
		return err
	}
	if args[0] == "on" {
		fmt.Fprintln(a.out, "已开启。面板的“主机访问”页面现在可以修改这台主机（Linux：WireGuard、用户、SSH 和防火墙；Windows：防火墙）；每次修改都要再输一次管理员密码。")
	} else {
		fmt.Fprintln(a.out, "已关闭。面板不能再修改这台主机，已做的修改保留。")
	}
	return nil
}

// services keeps the list of system services the panel may start and stop. Only root can change it,
// so a panel that was broken into cannot widen its own reach.
func (a *app) services(args []string) error {
	s, ok := a.svc.(interface {
		AllowedServices() ([]string, error)
		SetAllowedServices([]string) error
	})
	if !ok {
		return errors.New("当前系统不支持服务管理")
	}
	names, err := s.AllowedServices()
	if errors.Is(err, os.ErrPermission) {
		return errors.New("没有权限读取名单，Linux 上请加 sudo，Windows 上请用管理员终端")
	}
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0 || (args[0] == "list" && len(args) == 1):
		if len(names) == 0 {
			fmt.Fprintln(a.out, "名单是空的，面板只能查看服务。用 owohostctl services add <服务> 允许面板启停它。")
			return nil
		}
		fmt.Fprintln(a.out, strings.Join(names, "\n"))
		return nil
	case len(args) != 2 || (args[0] != "add" && args[0] != "rm"):
		return fmt.Errorf("%w：owohostctl services list|add <服务>|rm <服务>", errUsage)
	}
	name, err := services.Name(args[1], runtime.GOOS)
	if err != nil {
		return fmt.Errorf("%q 不能加入名单：名称不正确，或是面板自己的服务", args[1])
	}
	if args[0] == "add" {
		names = append(names, name)
	} else if i := slices.Index(names, name); i >= 0 {
		names = slices.Delete(names, i, i+1)
	} else {
		return fmt.Errorf("名单里没有 %s", name)
	}
	if err := s.SetAllowedServices(names); err != nil {
		return err
	}
	fmt.Fprintln(a.out, name, yesNo(args[0] == "add", "已加入名单，面板现在可以启动、停止和重启它。", "已移出名单，面板只能查看它。"))
	return nil
}
