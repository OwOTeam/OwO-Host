# OwO! Host 便携包

解压后在本目录打开终端。Windows 运行 `.\owohost.exe`，Linux 运行 `./owohost`，然后打开 http://127.0.0.1:8780 （这台机器上设过面板密码时改用局域网地址，见下文）。宿主机监控可独立运行。网页已内嵌，无需安装 Go、Node.js 或 VMware。Ctrl+C 退出。

## 安装为后台服务

包里的 `owohostctl` 负责安装、启停和管理面板，不需要记命令：直接运行 `owohostctl`（Windows 为 `.\owohostctl.exe`）进入菜单，或：

| 命令 | 作用 |
|---|---|
| `owohostctl install` | 安装并启动，缺的信息会逐项询问 |
| `owohostctl status`、`start`、`stop`、`restart` | 状态和启停，不影响运行中的虚拟机 |
| `owohostctl logs -f` | 看日志 |
| `owohostctl config` | 查看和修改配置 |
| `owohostctl passwd` | 设置管理员密码 |
| `owohostctl doctor` | 体检，能修的逐项询问 |
| `owohostctl vmrest-setup` | 设置 vmrest 账号，同时交给面板 |

Windows 不需要管理员权限，面板在你登录后自动运行；Linux 在解压目录里运行 `sudo ./owohostctl install -vm-user <用户> -vm-dir <目录>`，之后 `owohostctl` 装在 `/usr/local/bin`，直接敲命令即可。网页里的更新只换面板，`owohostctl` 要从新的发布包里复制过去。详见项目 README。

## 用模拟器查看虚拟机

先退出面板，然后打开两个终端：

| 系统 | 终端一 | 终端二 |
|---|---|---|
| Windows | `.\mock-vmrest.exe -scenario cycle` | `.\owohost.exe -source mock` |
| Linux | `./mock-vmrest -scenario cycle` | `./owohost -source mock` |

打开 http://127.0.0.1:8780/vms 。页面应标明“模拟 vmrest”，列出三台虚拟机；Atlas Linux 的电源状态每 10 秒切换一次。面板默认端口为 8780，模拟器为 8698。需要换端口时给面板加 `-port 8781`；模拟器换端口后还要给面板传入对应的 `-endpoint http://127.0.0.1:新端口`。

## 接入已有 vmrest

在启动面板的终端设置 OWOHOST_VMREST_USER 和 OWOHOST_VMREST_PASSWORD。运行面板时传入 `-source vmware -endpoint http://127.0.0.1:8697`，地址按本机 vmrest 设置填写。使用 HTTPS 时证书须受系统信任。清单只包含虚拟机库里登记的虚拟机。

## 登录、局域网访问和电源操作

先运行 `owohost passwd` 设置面板密码。设过密码后，面板默认监听本机的局域网地址并使用 HTTPS（启动日志里写明地址）；只想本机访问就加 `-listen 127.0.0.1`。监听地址和 vmrest 账号也可以在“设置”页里改。其余用法见项目 README：`-listen` 指定地址（局域网地址需要密码），`-protect "虚拟机名"` 让关机、重启、挂起要输入名称。

Linux 包的 `deploy/` 目录带有 systemd 服务和安装脚本，用法：`sudo deploy/install.sh ./owohost 虚拟机用户 虚拟机目录...`。

更新：设置了密码后，面板的“系统 / 软件更新”页会检测 GitHub 上的新版本，点击即可下载、验证并更新。没有签名的发布不会被安装。程序文件所在目录不可写（例如 Linux 系统服务）时，页面会给出 `sudo owohost apply-update -data <数据目录>`，运行后重启服务。`-update-check=false` 关闭检测。

回退：运行 `owohost rollback` 把程序换回更新前的版本（保留为 `owohost.previous`），再重启面板。也可以手动：退出新程序，把旧版解压到另一个目录运行。

## 许可

本软件以 AGPL-3.0 发布，全文见包里的 `LICENSE`；按原样提供，不作任何担保。第三方组件的许可见 `THIRD-PARTY.txt`。管理虚拟机需要你自己安装并合法授权的 VMware Workstation。
