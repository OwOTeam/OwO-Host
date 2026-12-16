package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"owohost/internal/ctl"
	"owohost/internal/entry"
)

// entryURL is where a browser opens the panel: its address and the login entry.
func (a *app) entryURL(c ctl.Config) (string, error) {
	f, err := entry.Read(a.svc.Paths().Data)
	if err != nil || f.Path == "" {
		return c.URL(), err
	}
	return c.URL() + "/" + f.Path, nil
}

// entryProblem says, in a line, why the entry could not be read.
func entryProblem(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "登录入口在面板第一次启动时生成，启动后再运行 owohostctl entry 查看"
	case errors.Is(err, os.ErrPermission):
		return "读登录入口需要 sudo：sudo owohostctl entry"
	}
	return "读不到登录入口：" + err.Error()
}

// showAddress prints where to open the panel, with the entry when it can be read.
func (a *app) showAddress(label string, c ctl.Config) {
	u, err := a.entryURL(c)
	fmt.Fprintln(a.out, label, u)
	if err != nil {
		fmt.Fprintln(a.out, "（"+entryProblem(err)+"）")
	}
}

// entry shows or changes the login entry: the first path a browser must open.
func (a *app) entry(args []string) error {
	c, err := a.svc.Load()
	if err != nil {
		return err
	}
	dir := a.svc.Paths().Data
	var next string
	switch {
	case len(args) == 0:
		u, err := a.entryURL(c)
		if err != nil {
			return errors.New(entryProblem(err))
		}
		fmt.Fprintln(a.out, u)
		return nil
	case len(args) == 1 && args[0] == "reset":
		next = entry.Random()
	case len(args) == 2 && args[0] == "set":
		next = args[1]
	default:
		return fmt.Errorf("%w：owohostctl entry [reset | set <入口>]", errUsage)
	}
	if _, err := entry.Write(dir, next); err != nil {
		switch {
		case errors.Is(err, os.ErrPermission):
			return errors.New("改登录入口需要 sudo")
		case errors.Is(err, entry.ErrInvalid):
			return errors.New("入口要 6 到 64 个字符，只能有字母、数字、- 和 _")
		case errors.Is(err, entry.ErrTaken):
			return errors.New("这是面板自己用的路径，换一个")
		}
		return err
	}
	// Written as root, the file must still belong to the panel's user, like the folder it is in.
	if err := sameOwner(dir, filepath.Join(dir, entry.FileName)); err != nil {
		return err
	}
	if st, _ := a.svc.State(); st.Running {
		if err := a.svc.Restart(); err != nil {
			return err
		}
	}
	a.showAddress("新的登录地址：", c)
	fmt.Fprintln(a.out, "所有人都要从新地址重新登录。")
	return nil
}
