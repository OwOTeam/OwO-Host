package main

import (
	"context"
	"fmt"
	"strings"
)

type menuItem struct {
	key   string
	label string
	run   func(ctx context.Context) error
}

func (a *app) menu(ctx context.Context) error {
	items := []menuItem{
		{"1", "查看状态", func(context.Context) error { return a.status() }},
		{"2", "启动", func(context.Context) error { return a.do("启动", a.svc.Start) }},
		{"3", "停止", func(context.Context) error { return a.do("停止", a.svc.Stop) }},
		{"4", "重启", func(context.Context) error { return a.do("重启", a.svc.Restart) }},
		{"14", "开机自启：查看或开关", func(context.Context) error {
			if err := a.autostart(nil); err != nil {
				return err
			}
			switch a.ask("改成 on 开启、off 关闭，直接回车不改", "") {
			case "on":
				return a.autostart([]string{"on"})
			case "off":
				return a.autostart([]string{"off"})
			}
			return nil
		}},
		{"5", "查看日志（最近 100 行）", func(ctx context.Context) error { return a.logs(ctx, nil) }},
		{"6", "查看配置", func(context.Context) error { return a.showConfig() }},
		{"7", "修改配置", func(context.Context) error { return a.editConfig() }},
		{"8", "设置管理员密码", func(context.Context) error { return a.svc.Passwd(a.in, a.out, a.errOut) }},
		{"9", "体检并修复", func(ctx context.Context) error { return a.doctor(ctx) }},
		{"15", "设置 vmrest 账号", func(ctx context.Context) error { return a.vmrestSetup(ctx) }},
		{"10", "升级程序（从本地 owohost 文件）", func(context.Context) error {
			path := a.ask("新的 owohost 程序路径", "")
			if path == "" {
				return nil
			}
			return a.do("升级", func() error { return a.svc.Upgrade(path) })
		}},
		{"11", "回退到升级前的程序", func(context.Context) error { return a.do("回退", a.svc.Rollback) }},
		{"12", "安装或重新安装", func(context.Context) error { return a.install(nil) }},
		{"13", "卸载", func(context.Context) error { return a.uninstall(nil) }},
	}
	for {
		fmt.Fprintln(a.out, "\nOwO! Host 管理")
		for _, it := range items {
			fmt.Fprintf(a.out, " %2s) %s\n", it.key, it.label)
		}
		fmt.Fprintln(a.out, "  0) 退出")
		choice := strings.TrimSpace(a.ask("请选择", ""))
		if choice == "0" || choice == "q" || choice == "" && ctx.Err() != nil {
			return nil
		}
		found := false
		for _, it := range items {
			if it.key == choice {
				found = true
				if err := it.run(ctx); err != nil {
					fmt.Fprintln(a.errOut, "错误：", err)
				}
			}
		}
		if !found {
			fmt.Fprintln(a.out, "没有这个选项。")
		}
	}
}

func (a *app) editConfig() error {
	if err := a.showConfig(); err != nil {
		return err
	}
	key := a.ask("要改哪一项（上面最左边的名字，protect 和 host 用 owohostctl config protect add）", "")
	if key == "" {
		return nil
	}
	value := a.ask("新的值", "")
	return a.config([]string{"set", key, value})
}
