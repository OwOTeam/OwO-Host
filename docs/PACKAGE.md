# OwO VM 便携包

解压后在本目录打开终端。Windows 运行 `.\owovm.exe`，Linux 运行 `./owovm`，然后打开 http://127.0.0.1:8780 。宿主机监控可独立运行。网页已内嵌，无需安装 Go、Node.js 或 VMware。Ctrl+C 退出。

## 用模拟器查看虚拟机

先退出面板，然后打开两个终端：

| 系统 | 终端一 | 终端二 |
|---|---|---|
| Windows | `.\mock-vmrest.exe -scenario cycle` | `.\owovm.exe -source mock` |
| Linux | `./mock-vmrest -scenario cycle` | `./owovm -source mock` |

打开 http://127.0.0.1:8780/vms 。页面应标明“模拟 vmrest”，列出三台虚拟机；Atlas Linux 的电源状态每 10 秒切换一次。面板默认端口为 8780，模拟器为 8698。需要换端口时给面板加 `-port 8781`；模拟器换端口后还要给面板传入对应的 `-endpoint http://127.0.0.1:新端口`。

## 接入已有 vmrest

在启动面板的终端设置 OWOVM_VMREST_USER 和 OWOVM_VMREST_PASSWORD。运行面板时传入 `-source vmware -endpoint http://127.0.0.1:8697`，地址按本机 vmrest 设置填写。使用 HTTPS 时证书须受系统信任。清单只包含虚拟机库里登记的虚拟机。

## 登录、局域网访问和电源操作

先运行 `owovm passwd` 设置面板密码。其余用法见项目 README：`-listen` 开放局域网（需要密码，自动使用 HTTPS），`-protect "虚拟机名"` 让关机、重启、挂起要输入名称。

Linux 包的 `deploy/` 目录带有 systemd 服务和安装脚本，用法：`sudo deploy/install.sh ./owovm 虚拟机用户 虚拟机目录...`。

更新时退出旧程序，把新包解压到另一个目录，再启动新程序。要回退，退出新程序后运行旧目录中的程序。
