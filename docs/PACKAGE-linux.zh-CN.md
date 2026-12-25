# OwO! Host（Linux 包）

[English](README.md) · 简体中文

这是 Linux x64 版本，适用于 Debian、Ubuntu 等 systemd 系统。命令都在本目录的终端里运行。完整说明见项目 README 的“Linux 部署指南”：<https://github.com/OwOTeam/OwO-Host/blob/main/README.zh-CN.md#linux-部署指南>。

## 安装为系统服务（推荐）

需要 `sudo` 权限。VMware Workstation 是可选的，管理虚拟机才需要：没装时不写 `-vm-dir`，也不用运行 `vmrest-setup`，虚拟机相关页面会隐藏。需要时自己到博通支持门户下载并同意许可，装好后再运行一次 `sudo owohostctl install -vm-dir <虚拟机所在目录>`。

```sh
sudo ./owohostctl install -vm-user <虚拟机所属用户> -vm-dir <虚拟机所在目录>
sudo owohostctl vmrest-setup      # 设置 vmrest 账号，同时交给面板
sudo owohostctl doctor            # 体检，能修的逐项询问
sudo owohostctl url               # 打印登录地址（带登录入口）
```

用这台主机的账户登录，和 SSH 的用户名、密码相同：设了密码的 root，或 sudo（wheel）组的成员；其他用户由他们在面板的“访问控制”里放行。之后 `owohostctl` 在 `/usr/local/bin` 里，常用命令：

| 命令 | 作用 |
|---|---|
| `sudo owohostctl` | 交互菜单 |
| `sudo owohostctl status`、`start`、`stop`、`restart` | 状态和启停，不影响运行中的虚拟机 |
| `sudo owohostctl logs -f` | 看日志 |
| `sudo owohostctl config` | 查看和修改配置 |
| `sudo owohostctl entry` | 显示登录地址；`reset` 换一个随机入口 |
| `sudo owohostctl update` | 更新面板和 `owohostctl` |
| `sudo owohostctl rollback` | 换回更新前的程序，并重启正在运行的服务 |

要在面板里新建或登记虚拟机，再运行 `sudo owohostctl config set vm-dir <虚拟机所在目录>`。登记从别处拷来的虚拟机前，先运行 `sudo chown -R <虚拟机所属用户>: <虚拟机文件夹>`。设好后，“新建虚拟机”向导也能自动安装 Windows 11（不带 TPM），见项目 README 的“安装 Windows 11”。面板只监听局域网地址（设置页可选最多 4 个局域网地址，IPv4、IPv6 都行，从不监听公网地址），并使用 HTTPS，证书是自签的，浏览器第一次会警告。不带登录入口打开任何路径都是 404。

可选功能需要宿主机这边准备：

| 功能 | 准备 |
|---|---|
| 灯光（实验性） | 安装 OpenRGB 并让它的服务端只监听本机（`127.0.0.1:6742`），步骤见项目 README 的“灯光（实验性）” |
| 蜂鸣器告警（实验性） | `sudo modprobe pcspkr`，主板上要有蜂鸣器 |
| 节点（面板互联） | 局域网里的其他面板走面板端口；自动发现用 UDP 8781，面板的防火墙默认拒绝时会自动放行 |
| Cockpit 快捷入口 | 装了 Cockpit（9090 端口）就会出现；没装时可在“设置”页一键安装，或运行 `sudo apt install --no-install-recommends cockpit cockpit-packagekit cockpit-storaged` |

`deploy/` 目录是 `owohostctl install` 用的 systemd 服务和安装脚本，只在想手动安装时用：`sudo bash deploy/install.sh ./owohost <虚拟机所属用户> [虚拟机所在目录]`。

## 不安装，先看看

面板读不到 `/etc/shadow`，先在另一个终端用 root 运行只做登录的辅助服务：

```sh
sudo ./owohost admin-agent -user "$USER" -access auth -socket /tmp/owohost-try.sock -state /tmp/owohost-try
```

```sh
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock                # 只看宿主机监控
./mock-vmrest -scenario cycle &                                              # 没有 VMware 时模拟 vmrest
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source mock   # 虚拟机页面用模拟数据
grep -o '"path":"[^"]*"' ~/.config/owohost/entry.json                        # 登录入口
```

打开 `http://127.0.0.1:8780/<入口>`，用这台电脑的账户登录。Ctrl+C 退出。模拟器列出三台虚拟机，Atlas Linux 的电源状态每 10 秒切换一次。

## 许可

本软件以 AGPL-3.0 发布，全文见包里的 `LICENSE`；按原样提供，不作任何担保。第三方组件的许可见 `THIRD-PARTY.txt`。管理虚拟机需要你自己安装并合法授权的 VMware Workstation。
