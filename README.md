# OwO VM

部署在宿主机上的管理面板。首页实时显示本机的 CPU、内存、存储和网卡。虚拟机页面可以连接 VMware Workstation Pro 或本地模拟服务。

## 使用发布包

从 `bin/releases/v0.1.0-rc.1/` 选择 Windows x64 ZIP 或 Linux x64 tar.gz。用同目录的 SHA256SUMS.txt 校验，解压后运行 owovm。包内 README 包含两个系统的启动命令和模拟器用法。

开发者可从仓库根目录运行 `python scripts/package_release.py` 重新打包。脚本需要 Python 3.12+、Go 和 npm，使用锁文件构建前端，按发布工具链编译两个平台。验收时在目标系统运行 `python scripts/check_release.py <压缩包路径>`；末尾可追加 `node web/tests/browser.mjs` 验证网页。结果见[验收记录](docs/PLAN.md)，真实 VMware 的覆盖范围见[真机验收清单](docs/WORKSTATION-VALIDATION.md)。

## 本机启动

使用 Go 1.25+、Node.js 22.12+ 和 npm。先在仓库根目录构建网页：

```sh
npm --prefix web ci
npm --prefix web run build
```

运行 `go run ./cmd/owovm`，打开 [宿主机概览](http://127.0.0.1:8780)。无需安装 VMware。在 WSL 中运行时显示该 Linux 环境可见的资源。

打开[设备页](http://127.0.0.1:8780/devices)可查看此系统识别到的 USB 和 PCI/PCIe 设备。清单每 5 秒更新。

## 使用模拟虚拟机

以模拟模式启动时，打开两个终端，各运行一条命令：

```sh
go run ./cmd/mock-vmrest -scenario cycle
```

```sh
go run ./cmd/owovm -source mock
```

浏览器打开[虚拟机清单](http://127.0.0.1:8780/vms)。模拟器每 10 秒切换 Atlas Linux 的电源状态。停止模拟器可以观察断线提示，重新启动后会自动恢复。Ctrl+C 停止服务。

## 接入 VMware

单独运行 `go run ./cmd/owovm` 可查看未配置状态。连接已有 vmrest 时设置环境变量 `OWOVM_VMREST_USER` 和 `OWOVM_VMREST_PASSWORD`，然后运行：

```sh
go run ./cmd/owovm -source vmware -endpoint http://127.0.0.1:8697
```

vmrest 默认使用 HTTP；给它配置了证书时改用 HTTPS，证书需要受系统信任。清单只包含 Workstation 虚拟机库里登记的虚拟机。面板始终绑定回环地址。模拟器的其他场景是 steady、empty、auth、timeout、missing。

Linux 上也可以用 Unix 套接字连接 vmrest，例如 `-source vmware -endpoint unix:///tmp/vmware-USER/vmrest.sock`。路径以实际监听地址为准。vmrest 凭据仍通过上述环境变量设置。

在虚拟机清单中选择名称可展开网络详情。面板按需读取网卡、VMnet、MAC 和客户机 IP；客户机没有报告 IP 时仍可查看网卡。

## 登录、局域网访问和电源操作

设置管理员密码（至少 10 个字符）后，面板要求登录，虚拟机页面出现电源操作：

```sh
go run ./cmd/owovm passwd
```

默认只监听 127.0.0.1。要让局域网里的电脑访问，指定本机的局域网地址，面板会改用 HTTPS，首次启动生成自签证书：

```sh
go run ./cmd/owovm -source vmware -endpoint http://127.0.0.1:8697 -listen 192.168.1.10 -protect "Production VM"
```

`-protect` 指定的虚拟机在关机、重启、挂起前要输入名称，名称与页面显示一致。用域名访问时加 `-host 域名`。不要把面板暴露到公网。

### 安装为 Linux 服务

先构建网页和 Linux 程序，把程序和 `deploy/linux/` 复制到宿主机，再运行：

```sh
sudo bash install.sh ./owovm <虚拟机所属用户> <虚拟机所在目录>
```

脚本会列出剩下要做的事：设置 vmrest 账号和面板密码，填写 `/etc/owovm/env`，再把每台虚拟机向 vmrest 登记一次。无桌面的宿主机上没有虚拟机库文件，脚本会先建一个空的，否则登记会失败（错误码 146）。宿主机关机时，仍在运行的虚拟机会先正常关闭（需要 VMware Tools）。回退时把 `/usr/local/bin/owovm.previous` 换回原名并重启 owovm。Debian 宿主机上尚未验收。

## 开发与验证

前端热更新使用 `npm --prefix web run dev`，API 转发到本地 8780。修改网页后重新构建，再启动或编译 Go 程序。发布时运行 `go build ./cmd/owovm` 即可生成包含网页的程序。

```sh
go test ./...
go vet ./...
```

在 web 目录执行 `npx playwright install chromium`。启动 cycle 模拟器和面板后，运行 `npm --prefix web run test:ui`。可通过 CHROMIUM_PATH 指定本机 Chromium。

以默认模式运行服务后，在同一系统上执行 `python scripts/check_host.py http://127.0.0.1:8780` 验证采样与 SSE。浏览器测试使用 `node web/tests/overview.mjs`。测试其他端口时设置 OWOVM_TEST_URL。

登录和电源操作用 `node web/tests/power.mjs` 检查，它使用 `bin/` 下的 owovm 和 mock-vmrest，自行启动和停止。

运行 `node web/tests/devices.mjs` 可检查设备页的刷新、插拔和权限提示。在支持用户挂载命名空间的 Linux 中，可用 `python3 scripts/check_devices_linux.py ./bin/owovm-linux` 验证临时设备目录变化是否通过真实采集器传到 SSE。

[功能清单与设计](docs/DESIGN.md) · [开发计划](docs/PLAN.md) · [开发注意事项](CLAUDE.md)

