# OwO! Host（Windows 包）

这是 Windows x64 版本，适用于 Windows 10、11。命令都在本目录的 PowerShell 里运行。完整说明见项目 README 的“Windows 部署指南”：<https://github.com/OwOTeam/OwO-Host#windows-部署指南>。

## 安装为后台运行（推荐）

需要先装好 VMware Workstation Pro。不需要管理员权限，用你平时运行虚拟机的账户安装。

```powershell
.\owohostctl.exe install -source vmware -manage-vmrest
```

安装时会询问 vmrest 地址、要保护的虚拟机和管理员密码，直接回车用默认值即可。面板装在 `%LOCALAPPDATA%\OwOHost`，在你**登录**后自动运行；`-manage-vmrest` 让它顺带启动并守护 vmrest。之后用 `%LOCALAPPDATA%\OwOHost\bin\owohostctl.exe`（下表写作 `owohostctl`）：

| 命令 | 作用 |
|---|---|
| `owohostctl vmrest-setup` | 设置 vmrest 账号，同时交给面板 |
| `owohostctl doctor` | 体检，能修的逐项询问 |
| `owohostctl url` | 打印面板地址 |
| `owohostctl` | 交互菜单 |
| `owohostctl status`、`start`、`stop`、`restart` | 状态和启停，不影响运行中的虚拟机 |
| `owohostctl logs -f` | 看日志 |
| `owohostctl config` | 查看和修改配置 |
| `owohostctl passwd` | 改管理员密码 |
| `owohostctl update` | 更新面板 |
| `owohostctl rollback` | 换回更新前的程序 |

要在面板里新建或登记虚拟机，再运行 `owohostctl config set vm-dir D:\VMs`（换成你的目录）。设了密码后，面板监听本机的局域网地址并使用 HTTPS，证书是自签的，浏览器第一次会警告；别的电脑打不开时检查 Windows 防火墙。防火墙页面需要在“以管理员身份运行”的终端里执行一次 `owohostctl admin on`。

## 不安装，先看看

```powershell
.\owohost.exe                         # 只看宿主机监控，打开 http://127.0.0.1:8780
.\mock-vmrest.exe -scenario cycle     # 没有 VMware 时模拟 vmrest（另开一个窗口）
.\owohost.exe -source mock            # 再打开 http://127.0.0.1:8780/vms
```

Ctrl+C 退出。模拟器列出三台虚拟机，Atlas Linux 的电源状态每 10 秒切换一次。

## 许可

本软件以 AGPL-3.0 发布，全文见包里的 `LICENSE`；按原样提供，不作任何担保。第三方组件的许可见 `THIRD-PARTY.txt`。管理虚拟机需要你自己安装并合法授权的 VMware Workstation。
