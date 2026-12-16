package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"golang.org/x/term"

	"owohost/internal/ctl"
	"owohost/internal/vmrestaccount"
)

// vmrestService is the part of a service that runs vmrest as the user owning the virtual machines.
type vmrestService interface {
	VMRestCommand() (command, env []string, err error)
	RestartVMRest() error
}

// terminalSecret reads a password from the terminal without showing it.
func (a *app) terminalSecret(prompt string) (string, error) {
	fmt.Fprint(a.out, prompt)
	raw, err := term.ReadPassword(int(inFd(a)))
	fmt.Fprintln(a.out)
	return string(raw), err
}

// vmrestSetup creates the vmrest account and gives the same account to the panel, so the password
// is typed once and both sides always agree.
func (a *app) vmrestSetup(ctx context.Context) error {
	host, ok := a.svc.(vmrestService)
	if !ok {
		return errors.New("当前系统不支持")
	}
	if !a.interactive {
		return errors.New("vmrest-setup 要在终端里运行：它会询问账号和密码")
	}
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	command, env, err := host.VMRestCommand()
	if err != nil {
		return err
	}
	user, password, err := a.askVMRestAccount(c.VMRestUser)
	if err != nil {
		return err
	}
	fmt.Fprintln(a.out, "正在设置 vmrest 账号…")
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := a.createVMRestAccount(ctx, command, env, user, password); err != nil {
		return fmt.Errorf("vmrest 没有接受这个账号：%w", err)
	}
	c.VMRestUser, c.VMRestPassword = user, password
	if err := a.svc.Save(c); err != nil {
		return err
	}
	fmt.Fprintln(a.out, "vmrest 账号已设置，并已交给面板。")
	if err := host.RestartVMRest(); err != nil {
		fmt.Fprintln(a.out, "注意：", err)
		return nil
	}
	fmt.Fprintln(a.out, "vmrest 和面板已重启，运行中的虚拟机不受影响。")
	return nil
}

// askVMRestAccount asks until the account meets vmrest's rules, at most three times.
func (a *app) askVMRestAccount(current string) (user, password string, err error) {
	if current == "" {
		current = os.Getenv("SUDO_USER")
	}
	fmt.Fprintln(a.out, "vmrest 的密码要 8 到 12 位，含大写字母、小写字母、数字和符号。")
	for range 3 {
		user = a.ask("vmrest 账号", current)
		if password, err = a.readSecret("vmrest 密码："); err != nil {
			return "", "", err
		}
		again, err := a.readSecret("再输入一次：")
		if err != nil {
			return "", "", err
		}
		switch err := vmrestaccount.Valid(user, password); {
		case password != again:
			fmt.Fprintln(a.out, "两次输入的密码不一样，请重新输入。")
		case errors.Is(err, vmrestaccount.ErrUsername):
			fmt.Fprintln(a.out, "账号只能是一个不含空格的英文单词，请重新输入。")
		case err != nil:
			fmt.Fprintln(a.out, "密码不符合 vmrest 的要求，请重新输入。")
		default:
			return user, password, nil
		}
	}
	return "", "", errors.New("没有得到可用的账号和密码，什么都没有改")
}

// completeVMRestAccount fills in the other half after one of the pair was set: the panel can only
// sign in with both, so saving one alone is refused.
func (a *app) completeVMRestAccount(c *ctl.Config, changed string) error {
	switch {
	case changed == "vmrest-user" && c.VMRestUser == "":
		c.VMRestPassword = "" // clearing the account clears its password
	case changed == "vmrest-user" && a.interactive:
		prompt := "vmrest 密码："
		if c.VMRestPassword != "" {
			prompt = "vmrest 密码（直接回车不改）："
		}
		password, err := a.readSecret(prompt)
		if err != nil {
			return err
		}
		if password != "" {
			c.VMRestPassword = password
		}
	case changed == "vmrest-password" && c.VMRestUser == "" && a.interactive:
		c.VMRestUser = a.ask("vmrest 账号", "")
	}
	if (c.VMRestUser == "") != (c.VMRestPassword == "") {
		return errors.New("vmrest 账号和密码要一起设置：在终端里运行 owohostctl vmrest-setup，或 owohostctl config set vmrest-user <账号>（会接着问密码）")
	}
	return nil
}
