# OwO! Host

[English](README.md) · 简体中文

管理宿主机和虚拟机的面板（原名 OwO! VM），装在宿主机上。用浏览器查看这台机器的 CPU、内存、磁盘、网卡和硬件，管理主机访问（WireGuard、内网 DNS、账户、SSH 证书、防火墙、端口转发和动态域名），装有 VMware Workstation 时还能管理虚拟机，记录谁做过什么操作，并能从 GitHub 更新自己。源代码：<https://github.com/OwOTeam/OwO-Host>，以 AGPL-3.0 开源，见[许可](#许可)。

- 运行在 Linux 或 Windows x64 上，单个程序，网页已内嵌，不需要另装 Node.js 或 Go。
- VMware Workstation 可装可不装：没装时只隐藏虚拟机相关页面，其他功能照常使用。
- 默认监听本机的局域网地址，强制使用 HTTPS；可以同时监听多个局域网地址，IPv4、IPv6 都行。面板只给局域网用，永远不监听公网地址。先打开登录入口，再用这台主机的账户登录。
- 面板或 vmrest 停止、升级时，运行中的虚拟机不受影响。
- 界面支持英语和简体中文，见[语言](#语言)。

当前状态：功能齐全，Windows 和 Debian 上都在真实 Workstation 上验证过主要功能，Linux 上已作为 systemd 服务运行；整机重启，以及 USB 存储、改端口等较新功能的真机验收还没有完成，见[开发计划](docs/PLAN.zh-CN.md)和[真机验收清单](docs/WORKSTATION-VALIDATION.zh-CN.md)。

## 演示

截图用的是模拟数据（`mock-vmrest`），虚拟机名称和路径都是示例。

![虚拟机清单：电源状态、搜索、筛选，每行一个常用电源按钮](docs/images/vms.png)

| 虚拟机详情 | 深色外观 |
|---|---|
| ![虚拟机详情：属性、电源操作、高风险操作和网络](docs/images/vm-detail.png) | ![深色外观下的虚拟机清单](docs/images/vms-dark.png) |

![命令行手册：owohostctl 的每条命令都能搜索和复制](docs/images/cli.png)

## 功能

| 页面 | 地址 | 内容 |
|---|---|---|
| 宿主机概览 | `/` | CPU、内存、每块硬盘的容量和读写速度、所选网卡的实时数字和 5 分钟趋势（选择记在浏览器里）；有异常时顶部出现“需要注意”；VMware 摘要；运行中的虚拟机可按 CPU、内存、硬盘读写、网络或占用空间排序；有独立显卡时显示显存占用、负载、温度和功耗；装有 Cockpit 时可一键打开它（没装时“设置”页给出安装命令或在后台安装）。点“编辑视图”可以自己安排组件，还能加上直接操作的组件：虚拟机电源、端口转发、网络唤醒、系统服务、灯光；也能放告警、接下来的计划、最近操作、WireGuard 和节点的状态；布局跟着账户保存。管理员可以[和已配对的面板同步](#和已配对的面板同步概览) |
| 设备 | `/devices` | USB 和 PCI/PCIe 设备，每 5 秒刷新，可搜索；缺名称和无权限的设备会标出。Linux 上还能挂载、卸载、安全弹出 U 盘和移动硬盘；任何页面都会弹出 USB 设备接入、移除的提示 |
| 系统健康 | `/health` | 硬盘健康和温度，每块硬盘的 SMART 属性和自检记录，最近的系统严重错误，没有正常关机的次数 |
| 系统日志 | `/logs` | 仅 Linux：SSH 登录（含失败最多的来源 IP）、sudo、登录会话、系统和内核日志（按级别、服务、关键字筛选）、软件包变更、开机记录 |
| 进程与服务 | `/processes` | 占用最高的进程；系统服务的状态，名单内的可以启停 |
| 虚拟机 | `/vms` | 清单、电源状态、搜索、筛选、排序、备注；每行一个常用电源按钮；“新建虚拟机”进入向导 `/vms/new`，也能自动安装不带 TPM 的 Windows 11 |
| 虚拟机详情 | `/vms/<id>` | 属性、电源操作、CPU 占用、网络、硬件配置、快照、备注、这台虚拟机的操作记录、删除；“编辑配置”进入 `/vms/<id>/edit` |
| 控制台 | `/vms/<id>/console` | 在浏览器里看到并操作运行中虚拟机的画面，可发送 Ctrl+Alt+Del、缩放、改分辨率、全屏 |
| 计划任务 | `/schedules` | 按每周几和时间自动开关虚拟机；按时间或立即发送网络唤醒包叫醒局域网里的其他机器。没装 VMware Workstation 时只用来唤醒 |
| 系统镜像 | `/images` | 统一目录里的安装 ISO：上传（同时最多 3 个）、查看、删除，新建和改配置时选用 |
| 虚拟网络 | `/networks` | VMware 的虚拟网络（VMnet）和 NAT 端口转发；Linux 上 vmrest 不能修改端口转发 |
| 告警 | `/alerts` | 当前告警、通知渠道状态、历史；给宿主机和每台虚拟机设性能阈值；可发送测试消息 |
| 操作记录 | `/operations` | 谁在什么时候做了什么：电源操作（包括被拦截的）、登录成败、设置改动、USB 接入和移除、更新，按时间倒序，写明账户和来源地址 |
| 软件更新 | `/update` | 检测 GitHub 上的新版本，查看更新说明，一键更新 |
| 主机账户 | `/accounts` | 仅 Linux：新建、删除用户和用户组，调整组成员；逐个用户设置能否 SSH 登录、用密钥还是密码 |
| SSH 证书 | `/ssh-certs` | 仅 Linux：建用户 CA，为用户签发证书，私钥必须设密码才导出；吊销 |
| WireGuard | `/wireguard` | 仅 Linux：安装 WireGuard，新建或接管接口，IPv4 加可选的 IPv6（可作局域网网关，IPv4 和 IPv6 都有防护），添加、停用、删除用户，随时下载客户端配置和二维码，启停、诊断和修复；作为客户端导入或手动填写到别处服务器的隧道，连接和断开 |
| 内网 DNS | `/dns` | 仅 Linux：给内网设备起域名，通过 WireGuard 连接的设备都能用，不用逐台改 hosts；可以只对一个域名生效或包含它的全部子域名，能从 hosts 导入，能分组管理，也能替换公网域名；其他域名转给路由器等上游服务器 |
| 防火墙 | `/firewall` | Linux 与 Windows：放行、拒绝规则，可选默认拒绝；每次修改先试用 90 秒，确认后才保留 |
| 端口转发 | `/forwards` | 把宿主机的 TCP 或 UDP 端口转到局域网里另一台设备；添加前检测两端，展开可看状态、流量、速率和每个连接 |
| 动态域名 | `/ddns` | 公网地址变化时自动更新 Cloudflare 上的 A 或 AAAA 记录 |
| 终端 | `/terminal` | 默认关闭，只给超级管理员：在浏览器里打开这台主机的 shell 或 SSH 连接 |
| 连接与密钥 | `/connections` | 随终端一起开启：保存 SSH 连接（可用 `~/.ssh` 里已有的私钥），管理 `authorized_keys` 和密钥对 |
| 命令行手册 | `/cli` | `owohostctl` 和 `owohost` 的全部命令，可搜索和复制 |
| 访问控制 | `/access` | 只给超级管理员：权限组，决定这台主机上的哪些用户、用户组能登录面板，能用哪些板块 |
| 灯光（实验性） | `/lighting` | 通过本机的 OpenRGB 管理内存、散热器和主板的 RGB 灯：预览、关灯、单色、灯效；设置在面板启动时自动再应用。设置方法见[灯光](#灯光实验性) |
| 存储清理 | `/cleanup` | 仅 Linux：软件包缓存、不再需要的软件包、旧系统日志、崩溃报告的大小，逐类确认后清理 |
| 节点 | `/peers` | 和局域网里的其他 OwO! Host 面板配对，互相查看主机、显卡、虚拟机和告警状态（只读），失联告警，管理员留言，两边概览保持一致 |
| 备份 | `/backups` | 仅 Linux：面板自己的部署前、更新、迁移备份和部署上传；可逐个删除，每次都要输入密码，当前回滚用的会保留 |
| 设置 | `/settings` | 分五类。面板：标题和终端；通知：告警渠道、邮件、USB 消息、蜂鸣器告警（实验性，仅 Linux，需要 `pcspkr` 模块和主板蜂鸣器）；虚拟机：存放位置；组件：各页面要用的程序；危险区域：登录入口、监听地址与端口、vmrest 账号 |

右上角的用户菜单里可以切换外观（浅色、深色、跟随系统）、界面（经典：平面，默认；玻璃：侧栏和顶栏半透明、浮在页面上）和语言，前两项记在浏览器里。侧栏的分组可以折叠；窄屏下导航移到顶部。

## 语言

- **网页界面**：跟随浏览器语言；除中文外默认显示英语，可在右上角菜单切换，选择按浏览器记住。
- **`owohostctl`**：跟随终端语言（`LANG`、`LC_ALL`）或 Windows 显示语言，也可设 `OWOHOST_LANG=en` 或 `zh-CN` 覆盖。
- **告警、邮件和通知**没有自己的读者：跟随服务所在系统的语言，或用 `owohostctl config set language en|zh-CN|auto` 固定。

## 开始之前：选你的系统

部署步骤按系统分开写，照着你那台宿主机的系统看一份就够了：

- **[Linux 部署指南](#linux-部署指南)**：Debian、Ubuntu 等 systemd 系统。面板装成系统服务，开机自启，宿主机关机前先把虚拟机正常关掉。
- **[Windows 部署指南](#windows-部署指南)**：Windows 10、11。面板装成登录后自动运行的计划任务，不需要管理员权限。

装好以后的用法两个系统一样，见[使用面板](#使用面板两个系统通用)。只想先试一下、不安装，见[不安装，先看看](#不安装先看看)。

---

## Linux 部署指南

适用于 Debian、Ubuntu 等使用 systemd 的 x64 系统。下文的命令都在宿主机的终端里运行。

### 1. 准备

- 可选，管理虚拟机才需要：VMware Workstation（自带 `vmrest`、`vmrun`）。没装时面板隐藏虚拟机相关页面，以后随时可以加上。面板不会替你安装，请到博通支持门户下载（[下载说明](https://knowledge.broadcom.com/external/article/344595/downloading-vmware-workstation-pro.html)），自己同意许可后安装，再（重新）运行 `sudo owohostctl install -vm-dir <虚拟机所在目录>`。
- 一个能用 `sudo` 的账户。
- 想好两件事：虚拟机归哪个用户所有（通常就是你自己的用户），以及虚拟机放在哪个目录。

### 2. 安装（二选一）

#### 方式 A：用发布包（推荐）

1. 从 [GitHub 发布页](https://github.com/OwOTeam/OwO-Host/releases)下载 `owo-host-<版本>-linux-x64.tar.gz` 和同一页的 `SHA256SUMS.txt`，校验并解压：

   ```sh
   sha256sum -c SHA256SUMS.txt --ignore-missing
   tar xzf owo-host-<版本>-linux-x64.tar.gz
   cd owo-host-<版本>-linux-x64
   ```

2. 安装：

   ```sh
   sudo ./owohostctl install -vm-user <虚拟机所属用户> -vm-dir <虚拟机所在目录>
   ```

   面板以 `-vm-user` 指定的用户运行。`-vm-dir` 可以写多次，没装 Workstation 就不写。装了 Workstation 时会问要保护的虚拟机（可直接回车）。最后启动面板并打印登录地址。装好后 `owohostctl` 在 `/usr/local/bin` 里，之后直接用 `sudo owohostctl …`。

#### 方式 B：从源码一键部署

需要 Go 1.26+、Node.js 22.12+、npm 和 git。在仓库目录里用普通用户运行，需要 root 的步骤脚本会自己调用 `sudo`：

```sh
scripts/deploy-linux.sh -vm-dir /srv/vms    # 第一次
scripts/deploy-linux.sh                     # 以后更新
```

它依次构建网页和两个程序（版本记为最近的发布加提交号），运行 `owohostctl install`，最后运行 `owohostctl doctor` 体检。可以反复运行：配置和数据都保留，重新安装沿用上次的用户、目录和自启设置，并重启正在运行的面板；OwO! VM 的旧安装会先迁移。脚本后面的参数原样交给 `install`。

### 3. 设置 vmrest 账号

面板通过 vmrest 读取和操作虚拟机，vmrest 需要一个账号：

```sh
sudo owohostctl vmrest-setup
```

它问一次账号和密码，以虚拟机所属用户写进 vmrest，同时交给面板，再重启两者。密码要 8 到 12 位，含大写字母、小写字母、数字和符号。也可以登录面板后在“设置”页里做。

### 4. 让面板列出虚拟机

- **要在面板里新建、克隆或登记虚拟机**，先告诉它虚拟机放在哪：

  ```sh
  sudo owohostctl config set vm-dir <虚拟机所在目录>
  ```

- **已有的虚拟机**要登记一次才会出现在清单里。有桌面时在 Workstation 里打开一次即可；没有桌面时在面板的“虚拟机”页点“登记已有虚拟机”，填 `.vmx` 的完整路径（必须在上面设置的目录里，文件和它所在的文件夹要属于虚拟机所属的用户；从别处拷来的先 `sudo chown -R <用户>: <虚拟机文件夹>`）。

### 5. 打开面板并体检

```sh
sudo owohostctl url       # 打印登录地址，带登录入口
sudo owohostctl doctor    # 体检，能自动修的会逐项询问
```

面板监听本机的局域网地址并使用 HTTPS（在[局域网访问](#局域网访问)里选择）。登录地址形如 `https://192.168.1.10:8780/k3f9x2ab`：最后一段是登录入口，不带它打开任何路径都是 404。证书是自签的，浏览器第一次会警告，确认即可。

用这台主机的账户登录，和 SSH 登录的用户名、密码相同：设了密码的 root，或 sudo（wheel）组的成员。其他用户要由他们在“访问控制”页加进权限组，见[登录与权限](#登录与权限)。

Linux 上面板的配置只有 root 能读，所以 `owohostctl` 的命令都要加 `sudo`。

### 日常管理（Linux）

```text
sudo owohostctl                     交互菜单，常用操作都能选
sudo owohostctl status              状态、地址、面板是否响应
sudo owohostctl start | stop | restart
sudo owohostctl logs [-n 100] [-f]  日志（来自 systemd 日志）
sudo owohostctl config              查看配置；config set <项> <值>；config protect add|rm <名称>；config host add|rm <域名>
sudo owohostctl entry [reset]       显示登录地址；reset 换一个随机入口
sudo owohostctl autostart on|off    开机自启
sudo owohostctl uninstall [-purge]  卸载；默认保留数据，-purge 连记录、备注一起删
```

不带 `-purge` 卸载时，`/var/lib/owohost-admin` 也会保留，里面有 SSH 证书颁发机构的密钥和面板的 WireGuard 记录；带 `-purge` 会永久删除它。两种情况都保留 `/etc/wireguard`，WireGuard、防火墙和内网 DNS 按现有设置继续运行。

完整的命令和参数见面板里的“命令行手册”页，或 `owohostctl help`。停止、重启、卸载面板**不影响运行中的虚拟机**。改完配置后重启面板才生效，`config set` 会问你要不要现在重启。

安装后有这些服务：

| 服务 | 作用 |
|---|---|
| `owohost` | 面板，以虚拟机所属用户运行 |
| `owohost-vmrest` | 以虚拟机所属用户运行 vmrest，只开 Unix 套接字 |
| `owohost-guests` | 宿主机关机时，对仍在运行的虚拟机同时正常关机；没有运行 VMware Tools 的改为挂起 |
| `owohost-update.path` | 安装面板下载并验证过的更新，见[更新与回退](#更新与回退linux) |
| `owohost-admin` | root 服务：核对登录密码，开启主机访问管理后还做那几页的操作，见下文 |

`uninstall` 不会停止 `owohost-guests`，因为它停止时会把所有运行中的虚拟机关机。

### 主机访问功能（Linux）

root 服务 `owohost-admin` 一直运行：面板以普通用户运行，读不到 `/etc/shadow`，登录密码由它用系统的 `unix_chkpwd` 核对。它没有运行时没有人能登录，`sudo owohostctl doctor` 会发现并修复。

主机账户、SSH 证书、WireGuard、内网 DNS、防火墙和 USB 存储这几项要另外开启：

```sh
sudo owohostctl admin on     # off 只关掉这几项，不影响登录
```

这个服务只接受面板用户的连接，只做这几页上的操作。每次修改都要再输一次自己的密码，并写入操作记录。防火墙使用面板自己的 nftables 表，面板换端口时新旧端口都会放行；默认拒绝时，节点发现用的 UDP 8781、WireGuard 接口的端口也会放行，内网 DNS 的 53 端口只在它的 WireGuard 接口上放行。“进程与服务”页能启停哪些系统服务，用 `sudo owohostctl services add|rm <服务>` 决定，默认一个都不能。端口转发和动态域名不需要开启。

### 更新与回退（Linux）

- **在网页里**：“软件更新”页点“下载并更新”。面板下载并验证，root 辅助服务（`owohost-update.path`）再次验证签名和版本后替换面板和 `owohostctl`，再重启面板，全程不用输 root 密码。关掉这个辅助服务用 `sudo owohostctl autoapply off`，此后页面只下载并验证，再给出 `sudo owohost apply-update -data /var/lib/owohost`，在终端里运行后，再运行 `sudo systemctl restart owohost-admin owohost`。
- **在终端里**：`sudo owohostctl update`，显示新版本和更新说明，确认后下载、验证、替换并重启。
- **从源码部署的**：拉取新代码后再运行一次 `scripts/deploy-linux.sh`。
- **回退**：`sudo owohostctl rollback` 把面板和 `owohostctl` 换回更新前的版本（`/usr/local/bin` 里的 `.previous`），并重启正在运行的服务；再运行一次又换回来。

更新的验证过程见[软件更新](#软件更新)。

### 从 OwO! VM 升级（Linux）

**从 v0.7 升级到 v0.8 或更新的版本**，要在宿主机上运行一次 `sudo owohostctl upgrade <新的 owohost>`（或 `install`）：它让负责核对密码的 root 服务换上新程序。只在网页里更新的，登录页会提示运行 `sudo owohostctl doctor` 修复。升级后用 `sudo owohostctl url` 查看带登录入口的新地址。

改名前的版本在网页里找不到新版本，需要手动升级一次：解开新版发布包，在包目录里运行 `sudo ./owohostctl migrate`（`install` 和 `upgrade` 也会先做这一步）。它把 `/etc/owovm`、`/var/lib/owovm` 和 `owovm*` 服务改成 `owohost` 开头，原来开着的服务照样开着，虚拟机不停。root 辅助服务启动时再迁移防火墙表和 sshd 配置片段：新的生效后才删旧的，sshd 不接受就保留旧的。迁移后浏览器要重新登录。旧命令 `owovm`、`owovmctl` 和 `OWOVM_*` 环境变量下个版本前仍可用。

### 文件位置（Linux）

| 内容 | 位置 |
|---|---|
| 程序 | `/usr/local/bin/owohost`、`/usr/local/bin/owohostctl` |
| 配置（vmrest 账号、监听地址、额外参数，仅 root 可读） | `/etc/owohost/env` |
| 数据（证书、登录入口、权限组、记录、备注等） | `/var/lib/owohost` |
| 日志 | systemd 日志：`sudo owohostctl logs` 或 `journalctl -u owohost` |

`/etc/owohost/env` 里 `OWOHOST_LISTEN` 是浏览器使用的地址，`OWOHOST_ARGS` 放 `-protect "名称"`、`-host 域名` 这类额外参数。一般用 `owohostctl config` 修改，不必手动编辑。

### 手动安装（不用 owohostctl）

`owohostctl install` 做的就是下面这些，只在需要自己控制每一步时才用：

1. 把 `owohost` 和发布包里的 `deploy/` 目录复制到宿主机，运行：

   ```sh
   sudo bash deploy/install.sh ./owohost <虚拟机所属用户> <虚拟机所在目录>
   ```

   可以列多个目录，没装 VMware Workstation 就不写。脚本可重复运行：保留已有的 `/etc/owohost/env` 和你关掉的项目（开机自启、免密更新），并重启正在运行的服务。
2. 设置 vmrest 账号（装了 Workstation 才需要），开启登录服务，再启动：

   ```sh
   sudo owohostctl admin off        # 写入并启动 owohost-admin，只做登录
   sudo -u <用户> -H vmrest -C
   sudo nano /etc/owohost/env       # 填 vmrest 账号、监听地址、-protect 等
   sudo systemctl start owohost-vmrest owohost
   ```

### Linux 常见问题

| 现象 | 原因与做法 |
|---|---|
| `owohostctl status` 没有地址，或提示没有权限 | 配置只有 root 能读，加 `sudo` |
| 面板显示 vmrest 未授权 | `sudo owohostctl vmrest-setup` |
| 面板显示无法连接 vmrest | `sudo systemctl status owohost-vmrest` 看原因；`sudo owohostctl doctor` 可以重启它 |
| 没装 VMware Workstation，装完面板登录不了、服务反复重启 | 旧版本的服务要求 vmrest 必须在运行。重新运行一次 `sudo owohostctl install` 换上新的服务文件：之后没有 Workstation 时 `owohost-vmrest` 被跳过，面板照常运行 |
| 虚拟机没出现在清单里 | 还没登记，见[第 4 步](#4-让面板列出虚拟机) |
| 登录页说登录服务没有运行 | `sudo owohostctl doctor`，它会重新安装并启动 `owohost-admin` |
| 部署脚本提示缺少 npm | 当前终端找不到 npm；装好 Node.js，或把 npm 所在目录加进 `PATH` |
| “内网 DNS”里的域名在设备上打不开 | 重新导入这台设备的 WireGuard 配置，或照“设置设备”里给出的 `DNS = …` 改一行。关掉浏览器的“安全 DNS”或安卓的“私人 DNS”。服务不在默认端口时，地址里要带端口：`http://git.home.arpa:3000` |
| “内网 DNS”提示 53 端口被占用 | 提示里有程序名。停用它，或让它只监听其他地址 |
| 宿主机关机后虚拟机是“已挂起” | 客户机里没有运行 VMware Tools，没法正常关机，所以挂起保住现场；装上 Tools 即可 |

---

## Windows 部署指南

适用于 Windows 10、11 x64。下文的命令都在 PowerShell 里运行。

### 1. 准备

- 可选，管理虚拟机时才需要：VMware Workstation Pro（自带 `vmrest.exe`、`vmrun.exe`）。没装时只隐藏虚拟机相关页面，其他功能照常使用；Workstation 要自己到博通支持门户下载并同意许可（[下载说明](https://knowledge.broadcom.com/external/article/344595/downloading-vmware-workstation-pro.html)）。
- 普通用户即可，不需要管理员权限。用你平时运行虚拟机的那个 Windows 账户安装。

### 2. 安装

1. 从 [GitHub 发布页](https://github.com/OwOTeam/OwO-Host/releases)下载 `owo-host-<版本>-windows-x64.zip` 和同一页的 `SHA256SUMS.txt`，核对哈希：

   ```powershell
   Get-FileHash .\owo-host-<版本>-windows-x64.zip -Algorithm SHA256
   ```

   输出的值应与 `SHA256SUMS.txt` 里对应的一行相同。然后解压。
2. 在解压后的目录里安装：

   ```powershell
   .\owohostctl.exe install -source vmware -manage-vmrest
   ```

   `-manage-vmrest` 让 owohostctl 顺带启动并守护 vmrest，推荐加上；不加的话 vmrest 要你自己运行（默认监听 `127.0.0.1:8697`）。安装过程中会问 vmrest 地址和要保护的虚拟机，直接回车用默认值即可。

它做了这些事：

- 把 `owohost.exe`、`owohostctl.exe` 复制到 `%LOCALAPPDATA%\OwOHost\bin`。
- 注册一个隐藏的计划任务 `OwOHost`：你**登录**后自动运行，运行在你的会话里（Workstation 的虚拟机也在这里）。没有人登录时不会运行；想开机就运行，请为这个账户设置 Windows 自动登录。
- 任务运行一个小守护程序：面板（以及加了 `-manage-vmrest` 时的 vmrest）崩溃后自动重启，间隔 2 秒起、最多 60 秒。
- vmrest 密码用 Windows 数据保护（DPAPI）加密保存，只有你这个账户能解开。

装好后用 `%LOCALAPPDATA%\OwOHost\bin\owohostctl.exe` 管理，也可以把这个目录加进 `PATH`。下文写作 `owohostctl`。

### 3. 设置 vmrest 账号

```powershell
owohostctl vmrest-setup
```

它问一次账号和密码，写进 vmrest，同时交给面板，再重启面板（加了 `-manage-vmrest` 时连同 vmrest；没加时它会提醒你手动重启 vmrest）。密码要 8 到 12 位，含大写字母、小写字母、数字和符号。也可以登录面板后在“设置”页里做。

### 4. 让面板列出虚拟机

- 在 Workstation 里打开过的虚拟机会自动登记，出现在清单里。
- 要在面板里新建、克隆或登记虚拟机，先设置虚拟机目录：

  ```powershell
  owohostctl config set vm-dir D:\VMs
  ```

### 5. 打开面板并体检

```powershell
owohostctl url       # 打印登录地址，带登录入口
owohostctl doctor    # 体检，能自动修的会逐项询问
```

面板监听本机的局域网地址并使用 HTTPS（在[局域网访问](#局域网访问)里选择）。登录地址形如 `https://192.168.1.20:8780/k3f9x2ab`：最后一段是登录入口，不带它打开任何路径都是 404。证书是自签的，浏览器第一次会警告，确认即可。

用这台电脑的本地账户登录，和登录 Windows 的用户名、密码相同（不能用 PIN）：Administrators 组的成员能管理全部，其他用户要由他们在“访问控制”页加进权限组，见[登录与权限](#登录与权限)。

### 日常管理（Windows）

```text
owohostctl                     交互菜单，常用操作都能选
owohostctl status              状态、地址、面板是否响应
owohostctl start | stop | restart
owohostctl logs [-n 100] [-f]  日志
owohostctl config              查看配置；config set <项> <值>；config protect add|rm <名称>；config host add|rm <域名>
owohostctl entry [reset]       显示登录地址；reset 换一个随机入口
owohostctl autostart on|off    登录后自启；off 只是禁用计划任务，不删除
owohostctl uninstall [-purge]  卸载；默认保留数据，-purge 连记录、备注一起删
```

卸载会一并删除防火墙服务。运行过 `owohostctl admin on` 的，要在“以管理员身份运行”的终端里卸载。在面板里设的防火墙规则继续生效，要改就到“Windows Defender 防火墙”里找名称以“OwO! Host”开头的规则。Windows 不能删除正在运行的程序，所以卸载用的 `owohostctl.exe` 会移到你的临时目录，位置见输出。

完整的命令和参数见面板里的“命令行手册”页，或 `owohostctl help`。停止、重启、卸载面板**不影响运行中的虚拟机**。改完配置后重启面板才生效，`config set` 会问你要不要现在重启。

### 主机访问功能（Windows）

Windows 上只有防火墙页面需要额外的服务，它使用 Windows 防火墙。在“以管理员身份运行”的 PowerShell 里开启：

```powershell
owohostctl admin on
```

这会安装 `OwOHostAdmin` 服务。面板升级后要再运行一次。主机账户、SSH 证书、WireGuard、内网 DNS 和 USB 存储只在 Linux 上提供。登录、端口转发和动态域名不需要这个服务。

### 更新与回退（Windows）

- **在网页里**：“软件更新”页点“下载并更新”，面板下载并验证，替换自己和 `owohostctl`，然后重启，页面自动刷新。
- **在终端里**：`owohostctl update`，显示新版本和更新说明，确认后下载、验证、替换并重启。
- **回退**：`owohostctl rollback` 把面板和 `owohostctl` 换回更新前的版本，并重启面板；再运行一次又换回来。

更新的验证过程见[软件更新](#软件更新)。

### 从 OwO! VM 升级（Windows）

从 v0.7 升级到 v0.8 或更新的版本后，用 `owohostctl url` 查看带登录入口的新地址，用 Windows 账户登录。

改名前的版本在网页里找不到新版本，需要手动升级一次：解开新版发布包，在包目录里运行 `.\owohostctl.exe migrate`（`install` 和 `upgrade` 也会先做这一步）。它把 `%LOCALAPPDATA%\OwOVM`、计划任务 `OwOVM` 和服务 `OwOVMAdmin` 改成 OwOHost 开头，防火墙规则组也随之改名，虚拟机不停。旧版装过防火墙服务时，要在“以管理员身份运行”的终端里执行。迁移后浏览器要重新登录。旧命令 `owovm`、`owovmctl` 和 `OWOVM_*` 环境变量下个版本前仍可用。

### 文件位置（Windows）

| 内容 | 位置 |
|---|---|
| 程序 | `%LOCALAPPDATA%\OwOHost\bin` |
| 配置（vmrest 密码和告警地址加密保存） | `%LOCALAPPDATA%\OwOHost\config.json` |
| 数据（证书、登录入口、权限组、记录、备注等） | `%LOCALAPPDATA%\OwOHost\data` |
| 日志 | `%LOCALAPPDATA%\OwOHost\logs\owohost.log`，或 `owohostctl logs` |

### Windows 常见问题

| 现象 | 原因与做法 |
|---|---|
| 重启电脑后面板没有运行 | 计划任务在**登录**后才运行；登录后用 `owohostctl status` 和 `owohostctl logs` 看原因 |
| 面板显示无法连接 vmrest | vmrest 没运行：`owohostctl config set manage-vmrest on` 让 owohostctl 守护它，或自己启动 `vmrest.exe` |
| 面板显示 vmrest 未授权 | `owohostctl vmrest-setup` |
| 局域网里别的电脑打不开 | 地址少了登录入口（`owohostctl url`），或 Windows 防火墙没有放行面板的端口 |
| `admin on` 失败 | 没有在“以管理员身份运行”的终端里执行 |
| `admin on` 提示文件夹不是管理员创建的 | 有人在 `%ProgramData%\OwOHost` 下先建了它。检查里面的内容，删除这个文件夹，再运行一次 |

---

## 不安装，先看看

只想试一下、不装成服务时，解开发布包直接运行面板，Ctrl+C 退出。下面都加了 `-listen 127.0.0.1`，只在本机打开。面板启动后先打开登录地址 `http://127.0.0.1:8780/<入口>`（入口的查法见下面的命令），再用这台电脑的账户登录。数据存在用户配置目录下的 `owohost`（Linux：`~/.config/owohost`，Windows：`%APPDATA%\owohost`），登录入口在其中的 `entry.json`。没有 VMware 时用包里的模拟器 `mock-vmrest` 看虚拟机页面：它列出三台虚拟机，`cycle` 场景下 Atlas Linux 每 10 秒切换一次电源状态。

**Linux：** 面板读不到 `/etc/shadow`，要先在另一个终端用 root 运行一个只做登录的辅助服务：

```sh
sudo ./owohost admin-agent -user "$USER" -access auth -socket /tmp/owohost-try.sock -state /tmp/owohost-try
```

```sh
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock                # 只看宿主机监控
./mock-vmrest -scenario cycle &                                              # 模拟 vmrest，不需要 VMware
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source mock   # 虚拟机页面用模拟数据
grep -o '"path":"[^"]*"' ~/.config/owohost/entry.json                        # 登录入口
```

接入真实的 vmrest：先用 `vmrest -C` 设好账号，再在另一个终端运行 `vmrest`（默认监听 `http://127.0.0.1:8697`）：

```sh
export OWOHOST_VMREST_USER=账号 OWOHOST_VMREST_PASSWORD=密码
./owohost -listen 127.0.0.1 -admin-socket /tmp/owohost-try.sock -source vmware -endpoint http://127.0.0.1:8697
```

**Windows：**

```powershell
.\owohost.exe -listen 127.0.0.1                  # 只看宿主机监控
.\mock-vmrest.exe -scenario cycle                # 模拟 vmrest（另开一个窗口），不需要 VMware
.\owohost.exe -listen 127.0.0.1 -source mock     # 虚拟机页面用模拟数据
Select-String '"path":"[^"]*"' "$env:APPDATA\owohost\entry.json"   # 登录入口
```

接入真实的 vmrest：先运行 `& "C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe" -C` 设好账号，再不带 `-C` 运行一次 `vmrest.exe` 让它保持运行：

```powershell
$env:OWOHOST_VMREST_USER = "账号"
$env:OWOHOST_VMREST_PASSWORD = "密码"
.\owohost.exe -listen 127.0.0.1 -source vmware -endpoint http://127.0.0.1:8697
```

模拟器的其他场景：`steady`（不变）、`empty`、`auth`（认证失败）、`timeout`、`missing`（虚拟机消失）。

---

## 使用面板（两个系统通用）

下面出现的 `owohostctl` 命令，Linux 上都要加 `sudo`。

### 登录与权限

用这台主机的账户登录，用户名和密码与 SSH 或桌面登录相同；面板自己不存密码。能登录的有：

- 设了密码的 root；sudo 或 wheel 组的成员；Windows 上 Administrators 组的成员。他们是超级管理员，可以使用全部功能。自己新建的普通 wheel 组不算。
- 超级管理员在“访问控制”页加进权限组的用户，或某个系统用户组的全部成员。

权限组按四个板块给权限，每个板块选“无、查看、操作、管理”之一：

| 板块 | 查看 | 操作 | 管理 |
|---|---|---|---|
| 监控 | 概览、设备、告警、系统健康、进程 | 挂载、弹出 USB 存储，启停名单里的服务 | — |
| 虚拟机 | 虚拟机、镜像、网络、操作记录 | 开关机、备注、分类 | 新建、修改、快照、删除 |
| 主机访问 | 账户、SSH 证书、WireGuard、内网 DNS、防火墙、转发、动态域名 | — | 修改它们 |
| 系统 | 设置、软件更新 | — | 修改设置、告警渠道、面板标题，安装更新 |

终端、SSH 连接和访问控制页只给超级管理员，更改虚拟机存放位置也是。终端默认关闭，用 `owohostctl config set terminal on` 开启，重启面板后生效。会话 12 小时有效，重启面板后要重新登录；账户被删除、锁定、移出权限组或改了密码后，15 秒内退出登录，改权限组时立即退出；开着的终端、控制台和实时页面几秒内断开。同一来源连续输错 5 次会被限速 1 分钟。改动主机的操作要再输一次自己的密码，5 分钟内不再询问。

在“主机账户”和“SSH 证书”页修改能取得 root 权限的账户（在 sudo，或 admin、docker、lxd、libvirt、disk 等组里），还要输入那个账户自己的当前密码；它没有密码时，请在宿主机上改，例如 `sudo passwd <用户名>`。这些组本身只能在宿主机上改。权限组里列出的系统用户组，只有超级管理员能往里加人；面板自己的运行用户和权限组里的其他人，也只有超级管理员能改他们的密码和公钥、签发证书。

改密码不影响已有的 SSH 证书和公钥。把账户加进这些组之前，先看一遍它的公钥和证书：以前签发的证书之后仍然能用，“SSH 证书”页会标出“待核对”，不认得的请吊销。

**有人离开时**：锁定他的账户或移出权限组（15 秒内退出登录），再看一遍这几处，它们不会自动失效：SSH 证书、各账户的公钥、WireGuard 用户、端口转发、计划任务和节点。

### 等级与新手引导

账户第一次登录时会打开新手引导：先选语言、外观和界面，再选等级，然后跟着动画认识重点功能，最后可以继续了解高级功能。可以随时跳过；导览开始前跳过时使用“标准”。v0.18.0 之前就在用的账户改为看到一次“界面全面更新了”，可以当场试两套界面。

| 等级 | 适合 | 显示 |
|---|---|---|
| 基础 | 第一次管理主机的人 | 概览、设备、告警、系统健康、虚拟机（开机、正常关机、重启、控制台）、操作记录、设置、软件更新 |
| 标准 | 日常维护 | 再加上虚拟机的新建、修改、快照、强制关机和删除，以及镜像、计划任务、进程与服务、系统日志、存储清理、备份、节点、灯光、命令行手册 |
| 完整 | 熟悉网络和 Linux 的人 | 全部功能，包括虚拟网络、账户、SSH 证书、WireGuard、内网 DNS、防火墙、端口转发、动态域名、终端、访问控制，以及设置里的“危险区域” |

等级只决定界面显示什么，不是权限：要限制别人能做什么，请用权限组。它跟着账户走，换浏览器也一样。切换等级或重新打开引导：点右上角的用户名。打开更高等级的页面时会先说明用途和风险，可以选“仅显示此页”。已经在用的计划任务、WireGuard、内网 DNS、防火墙、端口转发和动态域名在低等级也会显示，但只能查看。升级前登录过或在权限组里的账户默认是“完整”。

### 和其他面板配对

两台面板都要在局域网地址上监听。下面把要被添加的那台叫 A，另一台叫 B：

1. 在 A 的“节点”页点“生成配对码”，10 分钟内有效。
2. 在 B 的“节点”页，从列表里选 A 点“核对指纹”，或者填 A 的地址再点“下一步”。
3. B 显示一串证书指纹。和 A 的“节点”页“本面板”里的“证书指纹”逐组对照，全部相同才勾选，再填 A 的配对码。

有一组不同就不要继续：连到的可能不是 A。先检查地址；A 刚换过证书的，刷新它的页面再对一次。可以和旧版本的面板配对；从旧版本那边添加时，它不会让你核对指纹。

### 和已配对的面板同步概览

适用于两台主机上用户名相同的超级管理员，面板要先在“节点”页[配对](#和其他面板配对)。两台都要 v0.20.0 或更新的版本。

1. 在概览点“编辑视图”，再点“同步”。
2. 勾选对方面板的“自动同步”，只在一边勾就行。两边概览不一样时，选用哪一份。也可以用“从…复制”或“复制到…”只传一次。
3. 勾选“外观”和“常用唤醒设备”，它们也会一起同步。

| 看到的提示 | 意思 |
|---|---|
| 没有和你同名的管理员账户 | 什么都没有传。先在那台主机上建好账户并加入 sudo（Windows：Administrators），再试一次 |
| 面板版本太旧 | 先更新对方的面板 |
| 时间相差 10 分钟以上 | 什么都没有传。先校准两台主机的时间，再试一次 |
| 这台主机缺少服务 | 下面列出显示不了的组件和原因。它们的位置保留着，补上后会自动出现 |

布局或唤醒设备换错了，在同一个对话框里点“换回…”。离线的面板上线后会自动补上。

### 缺少的组件

面板自己检测几个页面要用的程序。缺了的，用到它的页面只显示安装方法，不显示其他操作；“设置 → 组件”列出全部：

| 组件 | 用于 | 没有时 |
|---|---|---|
| VMware Workstation（可选） | 虚拟机、系统镜像、虚拟网络 | 这几页从侧栏隐藏，概览给出提示；点提示里的“忽略”，当前账户就不再提醒，在“设置 → 组件”里点“恢复提醒”可以找回。这时计划任务只能唤醒设备，已有的虚拟机任务可以暂停或删除。面板不会替你安装：到博通支持门户下载，自己同意许可后安装，再运行一次 `owohostctl install` |
| WireGuard（wireguard-tools、iptables、qrencode） | WireGuard 页 | 页面显示“安装 WireGuard” |
| dnsmasq（dnsmasq-base） | 内网 DNS 页 | 页面显示“安装 dnsmasq” |
| nftables | 防火墙页（Linux） | 页面显示“安装 nftables” |
| smartmontools | 系统健康里的硬盘健康 | 硬盘卡片显示安装方法 |

后三个在 Linux 上开启主机访问功能（`admin on`）后才会检测。有 apt 时点“安装”，确认并再输一次自己的密码，特权服务在后台用 apt 安装（不装推荐包），写入操作记录；没有 apt 时复制页面上的命令自己运行，没法安装的页面也从侧栏隐藏。

### 登录入口

面板只在打开过登录入口的浏览器里出现：先打开 `https://地址:端口/<入口>`，之后直接访问其他页面；没打开过的浏览器访问任何路径（包括接口）都是普通的 404。入口在第一次启动时随机生成，在“设置”页或用 `owohostctl entry set <入口>` 更换，`owohostctl entry` 查看。更换后所有人从新地址重新登录。入口只防扫描，保护面板的仍是登录。

### 局域网访问

监听地址默认是 `auto`：这台主机的局域网 IPv4 地址，网卡优先于 VMware 等虚拟网络。地址变了（例如 DHCP 换了地址），面板约一分钟内跟着换，用新地址打开即可。可以在“设置”页最多勾选 4 个本机或局域网地址同时监听（IPv4，或 `fd00::` 这类局域网 IPv6；IPv6 不勾就不监听），也可以换端口（1024 到 65535）。公网地址不会列出，`-listen` 也拒绝公网地址：面板永远不对外网开放。面板重启到新地址，所有人重新登录；90 秒内要从新地址登录并点“保留”，证明它能访问到，否则自动换回。面板管理防火墙时，试用期间新旧端口都放行。也可以用 `owohostctl config set listen <IP>[,<IP>…]`、`config set port <端口>` 固定。选定的地址暂时没有时（例如开机时网络还没连上），面板会一直重试，期间先用能用的地址；“设置”页会写明在等哪个地址。

- 监听非本机地址时自动启用 HTTPS。
- 没给证书时自动生成自签证书，浏览器会警告一次；到期前 30 天自动更新。要用自己的证书，给面板加参数 `-tls-cert 证书文件 -tls-key 私钥文件`。
- 用域名访问时把域名加进允许列表：`owohostctl config host add <域名>`，否则会被当作未知主机拒绝。自签证书随后会带上新域名重新生成，密钥不变：浏览器会再警告一次，已配对的节点不受影响。
- 写请求有跨站保护，Cookie 带 HttpOnly 和 SameSite=Strict，经 HTTPS 访问时再带 Secure。浏览器会把 Cookie 发给这台主机的所有端口，包括用端口转发发布的虚拟机网页，所以会话只在登录时的地址上有效。你的电脑换了地址（换网络、开 VPN）后，重新登录即可。
- 面板最多接受 512 条连接，同一个地址 64 条；别的主机上的反向代理算一个地址。满了以后，没有登录的连接会让出一条，新来的人仍能打开面板，已经登录的不受影响。对方不再收发数据的连接会自动断开，实时数据、控制台、终端、上传和下载不限时长。
- 面板不能嵌进别的网页，页面只运行面板自己的脚本。

### 电源操作

| 操作 | 可用状态 | 说明 |
|---|---|---|
| 开机 | 已关机、已挂起 | 直接执行 |
| 正常关机 | 运行中 | 需要 VMware Tools 正在运行 |
| 重启 | 运行中 | 通过 `vmrun` 软重启，需要 VMware Tools 正在运行 |
| 挂起 | 运行中 | |
| 强制关机 | 运行中、已暂停 | 相当于断电，任何虚拟机都要二次确认 |

客户机里没有运行 VMware Tools（没装，或系统还没启动完）时，面板不执行正常关机和重启，因为 VMware 会把关机变成直接断电。页面给出三个办法：在控制台里从系统内关机或重启、安装 VMware Tools、强制关机。定时任务遇到这种情况记为失败。强制关机和挂起前，面板会打开该虚拟机 `.vmx` 里的 `tools.remindInstall`，否则开机超过 10 分钟的虚拟机会停在 VMware 的一个提示上，关不掉也挂不起；以后在 Workstation 窗口里开机时会看到“请安装 Tools”。

虚拟机卡在关机或挂起途中时（例如在别处发的关机），详情页会说明它在等哪个提示。提示没有办法代点。“释放”重启 vmrest，提示随之取消，虚拟机自己关完，其他虚拟机照常运行；仍然卡着时可以“结束虚拟机进程”（仅 Linux 宿主机）。释放需要面板管理 vmrest：Linux 服务安装即可，Windows 只在面板自己管理 vmrest 时可用。

列表每行只放一个常用按钮；重启、挂起、强制关机在详情页的“高风险操作”里。点击后状态点显示“正在关机”等，直到下一轮采集看到真实状态。同一台虚拟机同时只执行一个操作。

**受保护的虚拟机**用 `owohostctl config protect add "名称"` 添加。对它关机、重启、挂起、强制关机前，必须输入和页面显示一致的名称，由服务端核对，直接调用接口缺名称也会被拒绝。名称旁有锁形徽章。

### 虚拟机页面

- **搜索与筛选：** 搜索框匹配名称、路径和备注，空格分隔的词都要命中；可按状态筛选，按名称、状态或配置内存排序。
- **备注：** 在详情页给每台虚拟机写不超过 200 字的备注，列表里会显示。备注只存在面板的数据目录，不改虚拟机的文件。
- **CPU 占用：** 运行中的虚拟机显示环形图和 5 分钟趋势。这是**宿主机视角**：面板读取运行这台虚拟机的 `vmware-vmx` 进程用掉的 CPU 时间，按 vCPU 数折算成 0–100%，不是客户机内部的负载。
- **网络：** 展开后按需读取网卡类型、VMnet、MAC 和客户机 IP。客户机没有 VMware Tools 时读不到 IP，但网卡仍能看到。
- **控制台：** 先在“编辑配置”的高级选项里开启“网页控制台”（关机时改，下次开机生效），之后详情页和列表行的“更多操作”里有“控制台”。用的是 Workstation 自带的 VNC，只监听宿主机本机，由面板登录后转发，局域网里连不到 VNC 端口；需要“虚拟机”板块的“操作”权限。点一下画面再打字，Ctrl+Alt+Del 用工具栏按钮。“分辨率”改变客户机本身的分辨率：跟随窗口、常用尺寸或自定义；客户机要装 VMware Tools（Linux 桌面装 open-vm-tools-desktop）。开启控制台时会一并设置鼠标（没有 USB 控制器会加上）。以前开过的虚拟机如果提示缺少鼠标设置，关机后点“补上鼠标设置”。Win、Alt+Tab、Ctrl+W 这类被电脑或浏览器占用的按键用“发送按键”，Chrome、Edge 全屏后也能直接按（长按 Esc 退出）。“粘贴文字”把一段文字逐个打进虚拟机（英文、数字和符号，虚拟机里用美式布局）。剪贴板不同步。
- **安装 VMware Tools：** 虚拟机运行时，在详情页点“维护 → 安装 VMware Tools”，几秒内安装光盘就会放进光驱。再到客户机里打开光驱，运行 `setup.exe`；装完后原来的光盘会自动换回。这只适用于 Windows 客户机；Linux 客户机请在系统里安装 open-vm-tools，有桌面的再装 open-vm-tools-desktop。

### 安装 Windows 11

“新建虚拟机”向导可以自动装好 Windows 11，宿主机没有桌面也行。装出来的系统**没有 TPM**，因为虚拟 TPM 只能在 Workstation 自己的界面里添加。微软不支持这样的系统：每月更新通常能收到但不保证，每年的大版本升级可能被拦下，BitLocker 不能自动解锁，要求 TPM 的公司策略和部分游戏反作弊可能用不了。向导会列出这些影响，你确认后才继续。

1. 从微软下载 64 位 Windows 11 的 ISO，在“系统镜像”里上传。
2. 在向导里选 Windows 11，看完影响并勾选确认。至少需要 2 个 vCPU、4096 MiB 内存和 64 GiB 硬盘。
3. 选这个 ISO，再选“自动安装”，然后选版本、填用户名。系统语言与 ISO 相同。
4. 点“创建并开始安装”。开始安装即表示你接受微软的 Windows 许可条款。面板会开机并打开控制台，10 到 35 分钟后进入桌面，快慢取决于宿主机。

装好之后：

- **在 Windows 里设一个密码。** 新账户是没有密码的本地管理员，设好之前不能用它远程登录。
- 用自己的许可证激活 Windows，再安装 VMware Tools（见上文）；控制台的“分辨率”要用到它。
- 两张安装光盘会留在光驱里。再次从光盘启动不会清空系统：安装程序发现硬盘里已有 Windows 就会关机。要从镜像库删除这个 ISO，先关机，在“编辑配置”里清空光驱。

需要 TPM 时，请选“手动安装”，先到 Workstation 里添加 TPM 再装系统。加了 TPM 的虚拟机是加密的，面板可能无法开机或修改它。

### 告警

面板每 5 秒检查一次，**只在状态变化时**通知（出现一次、恢复一次），页面上随时能看到当前告警，顶栏有“N 个告警”的提示。

| 告警 | 条件 | 级别 |
|---|---|---|
| 虚拟机意外停止 | 在运行的虚拟机停了，而且 10 分钟内没有从本面板做过电源操作或恢复快照 | 受保护的虚拟机为严重，其他为警告 |
| 读不到虚拟机清单 | vmrest 离线、认证失败等，持续 2 分钟；没装 VMware Workstation 的主机不报 | 严重 |
| 磁盘将满 | 某个卷达到阈值，默认 90%（降到阈值以下 5 个百分点才算恢复） | 默认警告 |
| 性能指标超过阈值 | 宿主机或某台虚拟机的指标持续达到你设的阈值；默认关闭，见下文 | 自己设 |
| 硬盘可能损坏、有损坏迹象或过热 | SMART 预报故障、错误计数异常，或温度超过上限 | 预报故障为严重，其他为警告 |
| 节点失联 | 配对的面板约 90 秒没有应答 | 警告 |
| 节点证书变更 | 配对的面板出示了密钥不同的证书；到“节点”页接受新证书或取消配对 | 警告 |
| 内网 DNS 没有应答 | 已启用，且连续 2 分钟没有应答；只有上游服务器不通时为警告 | 严重 |
| 反复登录失败 | 10 分钟内输错密码 5 次以上 | 警告 |
| 有新版本 | 每个版本提示一次 | 提示 |

从 Workstation 里手动关掉虚拟机也会触发“意外停止”，因为面板只能分辨是不是自己做的。

**性能阈值：** 在“告警”页的“性能指标告警阈值”里，可以给宿主机（CPU、内存、任一挂载卷、最忙网卡的上行和下行）和每台虚拟机（CPU、内存、磁盘占用、每秒网络包数）设阈值。每项可设数值、要持续多久（最多 3600 秒）和级别。一开始只启用宿主机的磁盘阈值。修改要“系统”板块的管理权限。

**Webhook 通知：** 渠道写成 `格式=地址`，在宿主机上添加：

```text
owohostctl config alert add wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=...
owohostctl config alert add text=https://ntfy.sh/your-topic
owohostctl config alert list
owohostctl restart
```

| 格式 | 用于 |
|---|---|
| `wecom`、`dingtalk` | 企业微信、钉钉群机器人（钉钉机器人要求关键词时填 `OwO! Host`） |
| `feishu` | 飞书群机器人 |
| `slack`、`discord` | Slack、Discord 的 Incoming Webhook |
| `text` | 纯文本，例如 ntfy |
| `json`（省略格式时） | 通用 JSON，字段：`schemaVersion`、`event`（`firing` 或 `resolved`）、`key`、`severity`、`title`、`detail`、`time`、`host` |

重启后打开“告警”页，点**发送测试**确认能收到。机器人地址里带着密钥，不会出现在命令行、页面或日志里，页面上只显示格式和主机名。

**邮件通知：** 在“设置 → 通知”的“邮件通知（SMTP）”里配置。

1. 在“常用邮箱”里选你的邮箱（QQ、163、Gmail、Outlook、阿里企业邮箱），服务器、端口和加密方式会自动填好。
2. 填用户名和**密码或授权码**。QQ、163 要用邮箱设置里生成的“授权码”，Gmail 要用“应用专用密码”。
3. 填发件人（很多服务要求和登录账号一致）和收件人（每行一个，最多 10 个）。
4. 点**发送测试邮件**，成功后勾选“启用邮件通知”并保存。

`STARTTLS`（常用端口 587）和 `SSL/TLS`（常用端口 465）都校验服务器证书，服务器不支持 STARTTLS 时拒绝发送，不会退回明文。保存后的密码不再显示；改了服务器、端口、加密方式或用户名，要重新输入密码。

### 灯光（实验性）

面板不直接驱动硬件，而是连本机 OpenRGB 的服务端（`127.0.0.1:6742`，可用 `-openrgb` 改）。已实测的只有 Corsair Vengeance RGB Pro DDR4；其他 OpenRGB 支持的设备理论上可用，页面上标为“未实测”，完整列表见 [OpenRGB 设备列表](https://openrgb.org/devices.html)。

Linux（以 Debian 13 为例）：

1. 从 [OpenRGB 发布页](https://codeberg.org/OpenRGB/OpenRGB/releases) 下载 x86_64 AppImage，放到 `/opt/openrgb/OpenRGB.AppImage` 并加执行权限。Debian 13 源里的依赖太旧，`.deb` 装不上。无桌面的服务器还要 `sudo apt-get install libegl1 libglx0 libopengl0 libfontconfig1 libharfbuzz0b`。
2. 内存灯接在主板 SMBus 上：`echo i2c-dev | sudo tee /etc/modules-load.d/i2c-dev.conf`。如果 `sudo dmesg | grep -i smbus` 提示 ACPI 资源冲突（常见于 AMD 主板），在 `/etc/default/grub` 的 `GRUB_CMDLINE_LINUX_DEFAULT` 里加 `acpi_enforce_resources=lax`，执行 `sudo update-grub` 后重启。
3. 让 OpenRGB 服务端开机运行，只监听本机：

   ```ini
   # /etc/systemd/system/openrgb.service
   [Unit]
   Description=OpenRGB server
   After=systemd-modules-load.service
   [Service]
   Environment=QT_QPA_PLATFORM=offscreen
   ExecStart=/opt/openrgb/OpenRGB.AppImage --appimage-extract-and-run --server --server-host 127.0.0.1
   Restart=on-failure
   [Install]
   WantedBy=multi-user.target
   ```

   然后 `sudo systemctl enable --now openrgb.service`。以前自己写的开机关灯服务可以停用，改由面板保存设置。

“告警联动”可以在有告警时把所有灯设成指定颜色，告警恢复后自动换回。

写 SMBus 有极小的概率写坏内存的 SPD，第一次请在维护窗口里操作。修改灯光需要“主机”板块的管理权限并再次输入密码，并写入操作记录。

### 操作记录

“操作记录”页和各虚拟机详情页列出：电源操作（包括被名称确认拦截的）、登录成功 / 密码错误 / 被限速、设置和主机的改动、USB 设备接入和移除、软件更新。每条有时间、用户、来源地址、对象、动作和结果，不含密码、会话、登录入口和 vmrest 凭据。页面显示最近 500 条，重启后记录仍在。

### 软件更新

面板启动时和之后每 6 小时向 GitHub 发布页查询最新的稳定版，请求里没有本机信息。有新版本时顶栏出现“新版本 vX”，“软件更新”页显示版本和更新说明。

在页面里更新需要：“系统”板块的管理权限；这个发布带 ed25519 签名（`SHA256SUMS.txt.sig`），且你的面板编入了对应的公钥；不是开发版。点“下载并更新”后，面板下载发布包 → 验证校验清单的签名 → 核对压缩包哈希 → 只取出面板程序 → 运行新程序确认版本 → 换入 → 重启。任何一步不符都拒绝并保持原样。运行中的虚拟机不受影响，重启后要重新登录。

关闭检测：`owohostctl config set update-check off`，此后面板不联系 GitHub。各系统的更新和回退命令见 [Linux](#更新与回退linux)、[Windows](#更新与回退windows)。

### 数据目录里的文件

| 文件 | 内容 |
|---|---|
| `cert.pem`、`key.pem` | 自动生成的自签证书 |
| `entry.json` | 登录入口和签 Cookie 用的密钥 |
| `access.json` | 权限组 |
| `guide.json` | 每个账户的等级，以及是否看过新手引导和新界面说明 |
| `overview.json` | 每个账户的概览布局、常用唤醒设备，以及和哪些面板同步 |
| `notices.json` | 哪些通知也发到告警渠道（USB 接入和移除） |
| `listen.json` | “设置”页选的监听地址和端口 |
| `operations.jsonl` | 操作记录，超过 1 MiB 转存为 `operations.1.jsonl` |
| `notes.json`、`groups.json`、`places.json` | 虚拟机备注、分类、新虚拟机存放位置 |
| `title.json` | 面板标题 |
| `vmrest.json` | “设置”页填的 vmrest 账号（Windows 上加密） |
| `thresholds.json` | 性能告警阈值 |
| `forwards.json`、`forward-stats.json` | 端口转发及其计数 |
| `ddns.json` | Cloudflare 令牌和记录 |
| `connections.json`、`known_hosts`、`keys/` | 保存的 SSH 连接、已确认的主机密钥、密钥对 |
| `images/` | 系统镜像，没有另设目录时 |
| `rgb.json` | 灯光页保存的每台设备的设置和告警联动 |
| `buzzer.json` | 蜂鸣器告警的设置 |
| `schedules.json` | 计划任务 |
| `peers.json` | 配对的节点、令牌和留言 |
| `alerts.jsonl` | 告警历史，保留最近 200 条 |
| `email.json` | 邮件通知设置（密码在 Windows 上加密） |
| `update/pending/` | 已验证、等待安装的更新包 |

数据目录的位置见 [Linux](#文件位置linux)、[Windows](#文件位置windows) 的“文件位置”。里面有私钥和登录入口，权限应只给运行面板的用户。

### 面板程序的参数

装成服务时这些参数由 `owohostctl config` 管理，一般不用直接写。

```text
owohost [参数]
owohost version                            打印版本
owohost apply-update [-data 目录]          安装面板下载好的更新
owohost rollback                           换回更新前的程序
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-source` | `none` | `none`、`mock` 或 `vmware` |
| `-endpoint` | 空 | vmrest 地址；`mock` 时默认 `http://127.0.0.1:8698` |
| `-listen` | `auto` | `auto`，或最多 4 个本机、局域网地址（逗号分隔），不能是公网地址；非本机地址启用 HTTPS |
| `-port` | `8780` | 端口 |
| `-data` | 用户配置目录下的 `owohost` | 数据目录 |
| `-tls-cert`、`-tls-key` | 空 | 自己的证书和私钥，两者一起给 |
| `-protect` | 无 | 需要输入名称确认的虚拟机，可重复 |
| `-host` | 无 | 浏览器可以使用的额外主机名，可重复 |
| `-vmrun` | 系统默认路径 | `vmrun` 可执行文件；快照和重启用它 |
| `-vmrest` | 系统默认路径 | `vmrest` 可执行文件；在“设置”页设置 vmrest 账号时用它 |
| `-vdiskmanager` | 系统默认路径 | `vmware-vdiskmanager` 可执行文件；新建和扩容磁盘用它 |
| `-vm-dir` | 空 | 新建虚拟机存放的目录；不设置就不能新建 |
| `-images` | 数据目录下的 `images` | 系统镜像目录 |
| `-update-check` | `true` | 是否向 GitHub 检测新版本 |
| `-terminal` | `false` | 开启网页终端、SSH 连接和密钥管理 |
| `-openrgb` | `127.0.0.1:6742` | OpenRGB 服务端地址（灯光页，实验性）；`mock` 用替身设备 |
| `-admin-socket` | `/run/owohost-admin/agent.sock` | 特权服务的套接字（Linux 上也负责核对登录密码） |

环境变量：`OWOHOST_VMREST_USER`、`OWOHOST_VMREST_PASSWORD`（vmrest 账号）、`OWOHOST_ALERT_WEBHOOKS`（告警渠道，多个用空格分隔）、`OWOHOST_LANG`（告警和邮件的语言）。

### 常见问题（两个系统通用）

各系统特有的问题见 [Linux 常见问题](#linux-常见问题)、[Windows 常见问题](#windows-常见问题)。

| 现象 | 原因与做法 |
|---|---|
| 侧栏没有“虚拟机”“系统镜像”“虚拟网络” | 宿主机没装 VMware Workstation。“设置 → 组件”里有下载说明，装好后再运行一次 `owohostctl install` |
| WireGuard、内网 DNS、防火墙页面只显示“需要先安装” | 缺少对应的程序；有 apt 时点“安装”，确认并再输一次密码即可，否则复制页面上的命令到宿主机运行 |
| 页面“尚未配置 VMware 数据源” | 面板启动时没有用 `-source vmware`；装成服务的不会出现 |
| 页面“vmrest 的 HTTPS 证书不受信任” | 让系统信任该证书，或让 vmrest 改用 HTTP |
| 客户机 IP 显示“未报告” | 客户机里没有运行 VMware Tools |
| 关机、重启提示“VMware Tools 没在运行” | 打开控制台在系统里操作，或装上 VMware Tools，或强制关机 |
| 虚拟机卡在关机或挂起途中 | 打开它的详情页点“释放”，见[电源操作](#电源操作) |
| 关机、重启失败 | 详情见 `owohostctl logs` |
| 控制台提示客户机现在不能改分辨率 | 在客户机里安装 VMware Tools（Linux 桌面装 open-vm-tools-desktop）并重启。刚开机时稍等一会儿，页面会自动再试 |
| Windows 11 启动时卡在徽标 | v0.16.0 之前用面板新建的虚拟机少一项时钟设置。关机后在它的 `.vmx` 里加上 `hpet0.present = "TRUE"` |
| Windows 11 只能手动安装 | 这个镜像不是 64 位 Windows 11 安装镜像，例如是 Arm 版；请从微软下载 x64 的 ISO |
| 电源按钮灰了，写着“清单已过期” | 面板暂时读不到 vmrest，恢复后自动可用 |
| 另一台电脑打不开 | 主机地址可能变了，在主机上运行 `owohostctl url` 查看。检查监听地址、防火墙和端口；用域名访问时要先 `config host add` |
| 备注不能编辑、不能开关机，或看不到某些页面 | 账户的权限组没有这一板块的权限，请超级管理员在“访问控制”里调整 |
| 打开面板地址显示 404 | 地址少了登录入口；在宿主机上运行 `owohostctl url` 查看完整地址 |
| 登录时说“这个账户不能登录面板” | 账户不是超级管理员，也不在任何权限组里 |
| 手动关了虚拟机却收到“意外停止” | 面板分不出是谁关的；从面板操作就不会误报 |
| CPU 占用显示“没有找到这台虚拟机的运行进程” | 面板和 VMware 不在同一台机器上，或进程查找失败；模拟来源下也是这样 |
| 邮件测试失败 | 页面上会写原因；常见的是没用授权码、端口和加密方式不匹配、发件人和登录账号不一致 |
| “软件更新”页提示没有公钥或没有签名 | 只能看到新版本，不能在线安装；见[给发布者](#给发布者) |
| `owohostctl doctor` 显示失败 | 每一项都带“怎么办”；在终端里运行时，能自动修的会逐项询问 |
| 浏览器反复提示证书警告 | 自签证书不被信任；换成自己的证书，或在浏览器里信任它 |

---

## 开发与验证

从源码运行需要 Go 1.26+、Node.js 22.12+ 和 npm，Linux、Windows 都一样：

```sh
npm --prefix web ci
npm --prefix web run build
go run ./cmd/owohost
```

必须先构建网页，否则程序会提示 `build web assets first`。前端热更新：`npm --prefix web run dev`，API 转发到本地 8780。改完网页要重新构建，再启动或编译 Go 程序，因为网页是编进程序里的。

```sh
go test ./...
go vet ./...
npm --prefix web run build
```

浏览器测试用 Playwright。第一次在 web 目录执行 `npx playwright install chromium`，或用 `CHROMIUM_PATH` 指向本机的 Chrome。`OWOHOST_TEST_URL` 可改被测地址（默认 `http://127.0.0.1:8780`）。测试面板不需要 root：`web/tests/signin.mjs` 在 Unix 套接字上替代登录服务（用户 `admin` 在 sudo 组，`viewer` 不在），并关掉登录入口，还把两个账户设为“完整”等级、已看过引导；`devpanel.mjs` 的账户是 `admin` / `owohost-dev`。

| 测试 | 需要的服务 |
|---|---|
| `web/tests/overview.mjs` | `node web/tests/devpanel.mjs 8780 none` 启动的面板（没有 VMware 数据源） |
| `web/tests/browser.mjs`、`vm-network.mjs`、`devices.mjs`、`shell.mjs`、`update.mjs`、`cli.mjs`、`lighting.mjs`、`i18n.mjs` | `node web/tests/devpanel.mjs` 启动的面板（cycle 模拟器）在 8780 |
| `web/tests/power.mjs`、`ops.mjs`、`alerts.mjs`、`manage.mjs`、`console.mjs`、`layout.mjs`、`usage.mjs`、`health.mjs`、`reach.mjs`、`access.mjs`、`entry.mjs`、`usb.mjs` | 自己启动和停止面板和模拟器，需要先构建 `bin/owohost` 和 `bin/mock-vmrest` |
| `web/tests/ranking.mjs` | `devpanel.mjs` 启动的面板；清单和占用由页面内的替身代替 |
| `web/tests/schedules.mjs` | `devpanel.mjs` 启动的面板；接口由页面内的替身代替，不会开关虚拟机或发送唤醒包 |
| `web/tests/backups.mjs` | `devpanel.mjs` 启动的面板；特权服务和删除由页面内的替身代替，不会删除任何文件 |
| `web/tests/needs.mjs` | `devpanel.mjs` 启动的面板；组件检测和特权服务由页面内的替身代替，不会安装任何东西 |
| `web/tests/cockpit.mjs` | `devpanel.mjs` 启动的面板；检测和特权服务由页面内的替身代替，不会安装任何东西 |
| `web/tests/buzzer.mjs` | `devpanel.mjs` 启动的面板；接口由页面内的替身代替，本机不会发声 |
| `web/tests/peers.mjs` | `devpanel.mjs` 启动的面板；接口由页面内的替身代替，不会连接其他面板 |
| `web/tests/gpu.mjs` | `devpanel.mjs` 启动的面板；宿主机数据由页面内的替身代替 |
| `web/tests/appearance.mjs` | `devpanel.mjs` 启动的面板；检查两套界面在明暗外观下的样子。`node web/tests/layout.mjs glass` 检查玻璃界面的布局 |
| `web/tests/logs.mjs` | `devpanel.mjs` 启动的面板；特权服务由页面内的替身代替，不读本机日志 |
| `web/tests/cleanup.mjs` | `devpanel.mjs` 启动的面板；特权服务由页面内的替身代替，不改动本机 |
| `web/tests/terminal.mjs` | 自己用 `-terminal` 和临时主目录启动面板，不会改动本机的 `authorized_keys` |
| `web/tests/firewall.mjs`、`admin.mjs`、`wireguard.mjs`、`dns.mjs` | 只在 Linux 上运行（防火墙两个系统都行）；特权服务由页面内的替身代替，不改动本机 |
| `web/tests/guide.mjs` | 自己启动面板和模拟器，用没看过引导的新账户；导览期间如果有改动主机的请求就会失败 |
| `web/tests/arrange.mjs` | 自己启动面板和模拟器；会改动主机的操作和只看组件的数据由页面内的替身代替，不改动本机 |
| `web/tests/sync.mjs` | 在本机的局域网地址上启动两个面板和一个模拟器并互相配对；没有局域网地址时跳过。不改动本机 |
| `web/tests/settings.mjs` | 自己启动面板和模拟器，需要本机有局域网地址；用临时主目录 |
| `web/tests/markdown.mjs`、`css-scope.mjs` | 不需要浏览器和面板 |

```sh
go build -o bin/owohost ./cmd/owohost
go build -o bin/mock-vmrest ./cmd/mock-vmrest
node web/tests/ops.mjs
```

有些测试（`alerts.mjs`、`cli.mjs`）要求面板用中文输出，而面板跟随系统语言：系统不是中文时，例如经 SSH 运行，加上 `LANG=zh_CN.UTF-8`。

其他检查：

- 默认模式运行后，`python scripts/check_host.py http://127.0.0.1:8780` 核对采样和 SSE。
- Linux 上 `python3 scripts/check_devices_linux.py ./bin/owohost-linux` 在私有挂载命名空间里验证设备目录变化能传到 SSE。
- `owohostctl` 的命令、守护程序和配置有单元测试（`go test ./internal/ctl ./cmd/owohostctl`），用假的 systemd 和计划任务，不会改动本机。
- 想在真实虚拟机上试 CPU 读数：`OWOHOST_TEST_VMX=<运行中虚拟机的 .vmx 路径> go test ./internal/vmstats -run Windows -v`。

打包：`python scripts/package_release.py`，需要 Python 3.12+、Go 和 npm；在目标系统上用 `python scripts/check_release.py <压缩包路径>` 验收。结果见[验收记录](docs/PLAN.zh-CN.md)，真实 VMware 的覆盖范围见[真机验收清单](docs/WORKSTATION-VALIDATION.zh-CN.md)。

宣传视频：制作脚本在 `promo/`，步骤见 [promo/README.md](promo/README.md)。脚本在 `promo-video` 分支上修改，再合并到 `main`。

### 添加语言

1. **网页：** 把 `web/src/locales/en/` 复制成以语言标签命名的文件夹（例如 `de`），翻译 JSON 里的值，把 `index.ts` 改成 `zh-CN/index.ts` 的样子，再在 `web/src/locales/index.ts` 里加一行。缺键时类型检查会报错。
2. **Go（命令行、接口提示、告警）：** 新建 `internal/i18n/locales/<标签>.json`，写“英文原文 → 译文”。`go test ./internal/i18n` 会列出缺的条目，并检查格式占位符。
3. 新文字：代码里写英文（Go 用 `i18n.T`、`i18n.M`、`i18n.Errorf`，网页在 `locales/en` 加键），再补上译文。

### 给发布者

自更新的信任根是你的签名密钥。

```sh
go run ./cmd/release-sign keygen -out ~/owohost-release.key
```

- 把打印出的公钥行加进 `internal/update/verify.go` 的 `trustedKeys`，提交，再发布一个版本，这样新装的面板才信任它。
- 私钥自己保管，放在仓库外面；`.gitignore` 另外忽略 `*.key`、`*.pem` 和 `.env.*`，防止误提交。泄露后别人能让所有已安装的面板接受恶意版本，要立刻换钥并发新版本。
- 用 `git config owohost.signKeyFile ~/owohost-release.key` 告诉仓库私钥在哪里，或设置环境变量 `OWOHOST_SIGN_KEY_FILE`。发布脚本只在签名那一步使用它，npm、Go 构建和检查都拿不到这个变量。没有签名文件的发布，面板不会安装。
- 版本号取自 `docs/CHANGELOG.md` 里最新的 `## vX.Y.Z — 日期` 标题，必须和 GitHub 的标签一致。

发布时先提交改动，并在中英文更新记录的“未发布”下写好内容，然后：

```sh
python scripts/release.py status             # 会发布什么，下一个版本号是多少
python scripts/release.py check              # 构建、Go 检查、全部浏览器测试、漏洞检查
python scripts/release.py prepare v1.2.3     # 给更新记录写上版本和日期并提交
python scripts/release.py build              # 打包、签名并检查压缩包
python scripts/release.py publish --yes v1.2.3   # 推送 main 和标签，发布并核对
```

只有最后一步会改动 GitHub；中途停下时重新运行即可。它需要已登录的 `gh` 和 `openssl`。在 Claude Code 里用 `/owo-host-release` 会带你走完全程，发布前先问你。

## 许可

### 开源许可

Copyright © 2026 OwOTeam

OwO! Host 以 [GNU Affero 通用公共许可证第 3 版](LICENSE)（AGPL-3.0-only）发布。你可以使用、修改和分发它，条件是：

- 分发原版或修改版时，附上许可证全文，并以 AGPL-3.0 提供完整源代码。
- 修改后通过网络把面板提供给别人使用时，也要让这些用户能拿到你修改后的源代码。面板顶栏链接到本仓库；如果你改了代码，把它改成你自己的源码地址。
- 保留原有的版权和许可声明。

以 [LICENSE](LICENSE) 的英文原文为准，上面只是摘要。

### 使用许可与免责声明

- **按原样提供，不作任何担保。** 作者不对使用本软件造成的数据丢失、服务中断或其他损失负责，详见 LICENSE 第 15、16 条。
- **面板能直接改动宿主机。** 关机、重启、删除快照、防火墙、端口转发、系统账户和 SSH 设置都会立即生效。先在测试机上试用，给重要的虚拟机设置[受保护名单](#电源操作)，不要把面板暴露到公网。
- **VMware 不随本项目提供。** 管理虚拟机需要你自己安装 VMware Workstation（含 vmrest、vmrun），并遵守其许可条款、自备合法授权。
- **商标。** VMware 和 VMware Workstation 是 Broadcom Inc. 及其子公司的商标；Cloudflare、WireGuard 等名称和商标归各自的所有者。本项目与它们没有关联，也未获其认可。
- **第三方组件。** 发布包里的 `THIRD-PARTY.txt` 列出了所用 Go 模块、Go 标准库和前端依赖（React、xterm.js 等）的许可证全文。

[功能清单与设计](docs/DESIGN.zh-CN.md) · [开发计划](docs/PLAN.zh-CN.md) · [更新记录](docs/CHANGELOG.zh-CN.md) · [开发注意事项](CLAUDE.md)
