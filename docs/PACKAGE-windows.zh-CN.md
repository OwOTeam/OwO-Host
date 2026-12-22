# OwO! Host（Windows 包）

[English](README.md) · 简体中文

这是 Windows x64 版本，适用于 Windows 10、11。命令都在本目录的 PowerShell 里运行。完整说明见项目 README 的“Windows 部署指南”：<https://github.com/OwOTeam/OwO-Host/blob/main/README.zh-CN.md#windows-部署指南>。

## 安装为后台运行（推荐）

VMware Workstation Pro 是可选的，管理虚拟机才需要（自己到博通支持门户下载并同意许可）。没装时虚拟机相关页面会隐藏；装好后再运行一次下面的命令。不需要管理员权限，用你平时运行虚拟机的账户安装。

```powershell
.\owohostctl.exe install -source vmware -manage-vmrest
```

安装时会询问 vmrest 地址和要保护的虚拟机，直接回车用默认值即可。用这台电脑的本地账户登录（和登录 Windows 的密码相同，不能用 PIN）：Administrators 组的成员能管理全部，其他用户由他们在面板的“访问控制”里放行。面板装在 `%LOCALAPPDATA%\OwOHost`，在你**登录**后自动运行；`-manage-vmrest` 让它顺带启动并守护 vmrest。之后用 `%LOCALAPPDATA%\OwOHost\bin\owohostctl.exe`（下表写作 `owohostctl`）：

| 命令 | 作用 |
|---|---|
| `owohostctl vmrest-setup` | 设置 vmrest 账号，同时交给面板 |
| `owohostctl doctor` | 体检，能修的逐项询问 |
| `owohostctl url` | 打印登录地址（带登录入口） |
| `owohostctl` | 交互菜单 |
| `owohostctl status`、`start`、`stop`、`restart` | 状态和启停，不影响运行中的虚拟机 |
| `owohostctl logs -f` | 看日志 |
| `owohostctl config` | 查看和修改配置 |
| `owohostctl entry` | 显示登录地址；`reset` 换一个随机入口 |
| `owohostctl update` | 更新面板和 `owohostctl` |
| `owohostctl rollback` | 换回更新前的程序，并重启面板 |
| `owohostctl uninstall` | 卸载；加 `-purge` 连数据一起删。用过 `admin on` 的，要在“以管理员身份运行”的终端里运行 |

要在面板里新建或登记虚拟机，再运行 `owohostctl config set vm-dir D:\VMs`（换成你的目录）。设好后，“新建虚拟机”向导也能自动安装 Windows 11（不带 TPM），见项目 README 的“安装 Windows 11”。面板只监听局域网地址（设置页可选最多 4 个局域网地址，IPv4、IPv6 都行，从不监听公网地址），并使用 HTTPS，证书是自签的，浏览器第一次会警告；不带登录入口打开任何路径都是 404；别的电脑打不开时检查 Windows 防火墙。和局域网里的其他面板配对（“节点”页）走面板端口；自动发现用 UDP 8781，需要的话在 Windows 防火墙里放行。有 NVIDIA 显卡时概览会显示显存。防火墙页面需要在“以管理员身份运行”的终端里执行一次 `owohostctl admin on`。

## 不安装，先看看

```powershell
.\owohost.exe -listen 127.0.0.1                  # 只看宿主机监控
.\mock-vmrest.exe -scenario cycle                # 没有 VMware 时模拟 vmrest（另开一个窗口）
.\owohost.exe -listen 127.0.0.1 -source mock     # 虚拟机页面用模拟数据
Select-String '"path":"[^"]*"' "$env:APPDATA\owohost\entry.json"   # 登录入口
```

打开 `http://127.0.0.1:8780/<入口>`，用 Windows 账户登录。Ctrl+C 退出。模拟器列出三台虚拟机，Atlas Linux 的电源状态每 10 秒切换一次。

## 许可

本软件以 AGPL-3.0 发布，全文见包里的 `LICENSE`；按原样提供，不作任何担保。第三方组件的许可见 `THIRD-PARTY.txt`。管理虚拟机需要你自己安装并合法授权的 VMware Workstation。
