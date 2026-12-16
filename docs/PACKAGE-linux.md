# OwO! Host（Linux 包）

这是 Linux x64 版本，适用于 Debian、Ubuntu 等 systemd 系统。命令都在本目录的终端里运行。完整说明见项目 README 的“Linux 部署指南”：<https://github.com/OwOTeam/OwO-Host#linux-部署指南>。

## 安装为系统服务（推荐）

需要先装好 VMware Workstation，并有 `sudo` 权限。

```sh
sudo ./owohostctl install -vm-user <虚拟机所属用户> -vm-dir <虚拟机所在目录>
sudo owohostctl vmrest-setup      # 设置 vmrest 账号，同时交给面板
sudo owohostctl doctor            # 体检，能修的逐项询问
sudo owohostctl url               # 打印面板地址
```

安装时会询问管理员密码。之后 `owohostctl` 在 `/usr/local/bin` 里，常用命令：

| 命令 | 作用 |
|---|---|
| `sudo owohostctl` | 交互菜单 |
| `sudo owohostctl status`、`start`、`stop`、`restart` | 状态和启停，不影响运行中的虚拟机 |
| `sudo owohostctl logs -f` | 看日志 |
| `sudo owohostctl config` | 查看和修改配置 |
| `sudo owohostctl passwd` | 改管理员密码 |
| `sudo owohostctl update` | 更新面板 |
| `sudo owohostctl rollback` | 换回更新前的程序 |

要在面板里新建或登记虚拟机，再运行 `sudo owohostctl config set vm-dir <虚拟机所在目录>`。设了密码后，面板监听本机的局域网地址并使用 HTTPS，证书是自签的，浏览器第一次会警告。

`deploy/` 目录是 `owohostctl install` 用的 systemd 服务和安装脚本，只在想手动安装时用：`sudo bash deploy/install.sh ./owohost <虚拟机所属用户> <虚拟机所在目录>`。

## 不安装，先看看

```sh
./owohost                          # 只看宿主机监控，打开 http://127.0.0.1:8780
./mock-vmrest -scenario cycle &    # 没有 VMware 时模拟 vmrest
./owohost -source mock             # 再打开 http://127.0.0.1:8780/vms
```

Ctrl+C 退出。模拟器列出三台虚拟机，Atlas Linux 的电源状态每 10 秒切换一次。

## 许可

本软件以 AGPL-3.0 发布，全文见包里的 `LICENSE`；按原样提供，不作任何担保。第三方组件的许可见 `THIRD-PARTY.txt`。管理虚拟机需要你自己安装并合法授权的 VMware Workstation。
