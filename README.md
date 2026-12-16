# OwO! Host

装在宿主机上的管理面板（原名 OwO! VM）。用浏览器查看这台机器的 CPU、内存、磁盘、网卡和硬件，管理 VMware Workstation 虚拟机，管理主机访问（WireGuard、账户、SSH 证书、防火墙、端口转发和动态域名），记录谁做过什么操作，并能从 GitHub 更新自己。源代码：<https://github.com/OwOTeam/OwO-Host>，以 AGPL-3.0 开源，见[许可](#许可)。

- 运行在 Windows 或 Linux x64 上，单个程序，网页已内嵌，不需要另装 Node.js 或 Go。
- 没有 VMware 也能用：宿主机监控独立工作。
- 没设密码时只监听本机；设了密码后默认监听本机的局域网地址，强制使用 HTTPS。**不要暴露到公网。**
- 面板或 vmrest 停止、升级时，运行中的虚拟机不受影响。

当前状态：功能齐全，Windows 上已在真实 Workstation 上验证；Debian 宿主机上的整机重启、systemd 安装和局域网访问还没有验收，见[开发计划](docs/PLAN.md)。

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
| 宿主机概览 | `/` | CPU、内存、每块硬盘的容量和读写速度、网卡的实时数字和 5 分钟趋势；有异常时顶部出现“需要注意”；VMware 摘要 |
| 设备 | `/devices` | USB 和 PCI/PCIe 设备，每 5 秒刷新，可搜索；缺名称和无权限的设备会标出 |
| 系统健康 | `/health` | 硬盘健康和温度，最近的系统严重错误，没有正常关机的次数 |
| 进程与服务 | `/processes` | 占用最高的进程；系统服务的状态，名单内的可以启停 |
| 虚拟机 | `/vms` | 清单、电源状态、搜索、筛选、排序、备注；每行一个常用电源按钮；“新建虚拟机”进入向导 `/vms/new` |
| 虚拟机详情 | `/vms/<id>` | 属性、电源操作、CPU 占用、网络、硬件配置、快照、备注、这台虚拟机的操作记录、删除；“编辑配置”进入 `/vms/<id>/edit` |
| 系统镜像 | `/images` | 统一目录里的安装 ISO：上传、查看、删除，新建和改配置时选用 |
| 告警 | `/alerts` | 当前告警、通知渠道状态、历史；可发送测试消息 |
| 操作记录 | `/operations` | 电源操作（包括被拦截的）、登录成败、更新，按时间倒序 |
| 软件更新 | `/update` | 检测 GitHub 上的新版本，查看更新说明，一键更新 |
| 主机账户 | `/accounts` | Linux：新建、删除用户和用户组，调整组成员；逐个用户设置能否 SSH 登录、用密钥还是密码 |
| SSH 证书 | `/ssh-certs` | Linux：建用户 CA，为用户签发证书，私钥必须设密码才导出；吊销 |
| WireGuard | `/wireguard` | Linux：安装 WireGuard，新建或接管接口（可作局域网网关），添加、停用、删除用户，随时下载客户端配置和二维码，启停、诊断和修复 |
| 防火墙 | `/firewall` | Linux 与 Windows：放行、拒绝规则，可选默认拒绝；每次修改先试用 90 秒，确认后才保留 |
| 端口转发 | `/forwards` | 把宿主机的 TCP 或 UDP 端口转到局域网里另一台设备；添加前检测两端，展开可看状态、流量、速率和每个连接 |
| 动态域名 | `/ddns` | 公网地址变化时自动更新 Cloudflare 上的 A 或 AAAA 记录 |

“主机访问”里除端口转发和动态域名外，各页要先在宿主机上运行 `sudo owohostctl admin on`（Windows 上在“以管理员身份运行”的终端里运行 `owohostctl admin on`，只提供防火墙）：它启用一个只接受面板用户连接的特权服务。每次修改都要再输一次管理员密码，并写入操作记录。端口转发和动态域名不需要它，只要先设置管理员密码。

界面有浅色、深色、跟随系统三种外观，窄屏下导航移到顶部。

## 快速开始

先选一种用法：

- **只想看看**：下载发布包直接运行（见下文），或[用模拟虚拟机试一试](#先用模拟虚拟机试一试)，不需要 VMware。
- **长期使用**：用 `owohostctl` 把面板装成后台服务，开机自启，见[用 owohostctl 安装并管理](#用-owohostctl-安装并管理推荐)。
- **Linux 上从源码部署**：在仓库目录运行 `scripts/deploy-linux.sh`，构建、安装、体检一步完成，见[从源码一键部署](#从源码一键部署linux)。

装好后用浏览器打开面板，先设置管理员密码：没有密码时面板只读，只能从本机访问。

### 用发布包

1. 从 GitHub 发布页下载 Windows x64 的 ZIP 或 Linux x64 的 tar.gz，以及同一页的 `SHA256SUMS.txt`。
2. 校验哈希：

   ```powershell
   Get-FileHash .\owo-host-<版本>-windows-x64.zip -Algorithm SHA256
   ```

   ```sh
   sha256sum -c SHA256SUMS.txt --ignore-missing
   ```

3. 解压，在目录里运行：

   ```powershell
   .\owohost.exe
   ```

   ```sh
   ./owohost
   ```

4. 浏览器打开 <http://127.0.0.1:8780>。Ctrl+C 退出。

包内的 `README.md` 有同样的命令，Linux 包还带 `deploy/`（系统服务）。包里的 `mock-vmrest` 是模拟 vmrest 的小程序，用来在没有 VMware 的机器上看虚拟机页面。

### 从源码运行

需要 Go 1.26+、Node.js 22.12+ 和 npm。

```sh
npm --prefix web ci
npm --prefix web run build
go run ./cmd/owohost
```

必须先构建网页，否则程序会提示 `build web assets first`。在 WSL 里运行时看到的是该 Linux 环境的资源。

### 先用模拟虚拟机试一试

打开两个终端：

```sh
go run ./cmd/mock-vmrest -scenario cycle
```

```sh
go run ./cmd/owohost -source mock
```

打开 <http://127.0.0.1:8780/vms>，页面标明“模拟 vmrest”，列出三台虚拟机，Atlas Linux 每 10 秒切换一次电源状态。停掉模拟器可以看到断线提示，重启后自动恢复。其他场景：`steady`（不变）、`empty`、`auth`（认证失败）、`timeout`、`missing`（虚拟机消失）。

## 接入真实的 VMware

面板通过 vmrest（Workstation Pro 自带的 REST 服务）读取虚拟机。重启通过 `vmrun` 完成。

1. 给 vmrest 设置账号，只需做一次：

   ```powershell
   & "C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe" -C
   ```

   ```sh
   vmrest -C
   ```

也可以跳过这一步和第 3 步：先启动面板并设密码，再到“设置”页创建或填写 vmrest 账号（8 到 12 位，含大小写字母、数字和符号）。

2. 启动 vmrest，默认监听 `127.0.0.1:8697`。
3. 把账号放进环境变量，再启动面板：

   ```powershell
   $env:OWOHOST_VMREST_USER = "账号"
   $env:OWOHOST_VMREST_PASSWORD = "密码"
   .\owohost.exe -source vmware -endpoint http://127.0.0.1:8697
   ```

   ```sh
   export OWOHOST_VMREST_USER=账号 OWOHOST_VMREST_PASSWORD=密码
   ./owohost -source vmware -endpoint http://127.0.0.1:8697
   ```

凭据只通过环境变量传入，不会出现在页面和日志里。

- **清单只包含登记过的虚拟机。** vmrest 只列出 Workstation 虚拟机库里的虚拟机，用 `vmrun` 启动但没登记的不会出现。在 Workstation 里打开一次就会登记；无桌面的 Linux 上见下文“安装为 Linux 服务”。
- vmrest 配了 HTTPS 时改用 `https://`，证书必须被系统信任，否则页面会单独提示“证书不受信任”。
- Linux 上可以用 Unix 套接字：`-endpoint unix:///tmp/vmware-<用户>/vmrest.sock`，路径以实际监听地址为准。
- 面板找不到 `vmrun` 时用 `-vmrun <路径>` 指定。默认值：Windows 为 `C:\Program Files (x86)\VMware\VMware Workstation\vmrun.exe`，Linux 为 `vmrun`。

## 用 owohostctl 安装并管理（推荐）

`owohostctl` 是随发布包提供的部署和管理工具，Windows 和 Linux 各一个程序。它把面板装成后台服务、负责启停和排障；面板停下时也能用，所以不做成网页。

```text
owohostctl                      交互菜单
owohostctl install              安装并启动，缺的信息逐项询问
owohostctl status               状态、地址、面板是否响应
owohostctl start | stop | restart
owohostctl autostart on|off|status   开机自启的开关（Windows 为登录后自启）
owohostctl update               从 GitHub 更新面板（Linux 用 sudo 运行）
owohostctl autoapply on|off|status   Linux：让网页里的“下载并更新”无需密码完成
owohostctl logs [-n 100] [-f]   日志，-f 持续输出
owohostctl config               查看配置；config set <项> <值>；config protect add|rm <名称>；config host add|rm <域名>
owohostctl config alert list|add <格式>=<地址>|rm <序号>   告警推送渠道
owohostctl passwd               设置管理员密码
owohostctl vmrest-setup         设置 vmrest 账号，同时交给面板
owohostctl doctor               体检；在终端里逐项询问要不要修复
owohostctl upgrade <owohost>      换上新的 owohost 程序，旧的留作 .previous
owohostctl rollback             换回升级前的程序
owohostctl uninstall [-purge]   卸载；默认保留数据，-purge 连密码、记录、备注一起删
owohostctl url                  打印面板地址
```

停止、重启、卸载面板**不影响运行中的虚拟机**。安装时默认开启开机自启，不想要就加 `-autostart=false`，之后随时可用 `owohostctl autostart on|off` 改；`owohostctl status` 的“自启”一行显示当前状态。配置项：`source`、`endpoint`、`listen`、`port`、`update-check`、`vmrun`、`vm-dir`、`images`、`vmrest-user`、`vmrest-password`、`manage-vmrest`、`vmrest-path`。改完配置后重启生效，面板在运行时会问你要不要现在重启。

### Windows

不需要管理员权限。在解压后的目录里：

```powershell
.\owohostctl.exe install
```

按提示选数据来源（`vmware` 连接 Workstation，`mock` 模拟，`none` 只看宿主机）、vmrest 地址和要保护的虚拟机，再设置管理员密码。非交互时用参数，例如：

```powershell
$env:OWOHOST_VMREST_USER = "账号"; $env:OWOHOST_VMREST_PASSWORD = "密码"
.\owohostctl.exe install -source vmware -endpoint http://127.0.0.1:8697 -protect "Production VM" -manage-vmrest
```

它做了这些事：

- 把 `owohost.exe`、`owohostctl.exe` 复制到 `%LOCALAPPDATA%\OwOHost\bin`，数据在 `data`，日志在 `logs\owohost.log`，配置在 `config.json`。
- 注册一个隐藏的计划任务 `OwOHost`：你**登录**后自动运行，运行在你的会话里（VMware Workstation 的虚拟机也在这里）。没有人登录时不会运行；想让它开机就运行，请为这个账户设置 Windows 自动登录。`autostart off` 只是禁用这个任务，不删除。
- 任务运行的是 `owohostctl run-panel`，一个很小的守护程序：盯着 `owohost`，崩溃后自动重启（间隔 2 秒起、最多 60 秒），自己结束时子进程一起结束。加了 `-manage-vmrest` 时同样守护 `vmrest.exe`。
- vmrest 密码用 Windows 数据保护（DPAPI）加密保存，只有你这个 Windows 用户能解开，不会明文放在文件里。
- 面板的软件更新照常可用，更新后守护程序自动重启它。

### Linux（Debian 等 systemd 系统）

需要 root。把解压后的 `owohost` 和 `owohostctl` 放在同一目录：

```sh
sudo ./owohostctl install -vm-user <虚拟机所属用户> -vm-dir <虚拟机所在目录> -protect "Production VM"
```

`-vm-dir` 可重复。它运行内置的安装脚本（装三个 systemd 服务，见下文“安装为 Linux 服务”），再写好 `/etc/owohost/env`，并询问管理员密码。重新安装时沿用上次的用户和目录。之后：

```sh
sudo owohostctl vmrest-setup   # 设置 vmrest 账号：以虚拟机所属用户写进 vmrest，同时交给面板，再重启两者
sudo owohostctl doctor         # 体检，能修的逐项询问
```

vmrest 的密码要 8 到 12 位，含大写字母、小写字母、数字和符号。只想改面板里的账号时用 `owohostctl config set vmrest-user <账号>`，它会接着问密码；账号和密码必须一起设置。

### 从源码一键部署（Linux）

在仓库目录里用普通用户运行，需要 root 的步骤会调用 sudo：

```sh
scripts/deploy-linux.sh -vm-dir /srv/vms    # 第一次
scripts/deploy-linux.sh                     # 以后更新
```

它构建网页和两个程序（版本记为最近的发布加提交号），运行 `owohostctl install`，最后运行 `owohostctl doctor`。可以反复运行：配置、密码和数据都保留，OwO! VM 的旧安装会先迁移。后面的参数原样交给 `install`。需要 Go、Node.js、npm 和已安装的 VMware Workstation。

`uninstall` 不会停止 `owohost-guests`，因为它停止时会把所有运行中的虚拟机正常关机。Debian 宿主机上还没有验收，第一次用请先在测试机上试。

## 登录、局域网访问和电源操作

没有设置密码时，面板只能从本机访问，并且**只读**：不能开关虚拟机，不能写备注，不能更新。

### 设置密码

```sh
go run ./cmd/owohost passwd
```

发布包里是 `.\owohost.exe passwd` 或 `./owohost passwd`。密码至少 10 个字符，用 PBKDF2-SHA256 加盐保存在数据目录里。设置后所有接口都要登录，会话 12 小时有效，重启面板后需要重新登录，连续输错会被限速约 1 分钟。只有一个管理员账号。

### 让局域网里的电脑访问

`-listen` 默认是 `auto`：设过密码后监听默认路由所在的局域网地址，否则只监听本机。也可以指定地址，或在面板的“设置”页里改：可选的只有本机和网卡上的局域网地址，改完 90 秒内要用新地址登录并点“保留”，否则自动换回。`-listen` 的值一变，网页里的选择就作废。

用 `-listen` 指定本机的一个局域网地址：

```sh
./owohost -source vmware -endpoint http://127.0.0.1:8697 -listen 192.168.1.10 -protect "Production VM"
```

- 监听非本机地址必须已设置密码，并且自动启用 HTTPS；缺密码时拒绝启动。
- 没给证书时，首次启动在数据目录里生成自签证书，浏览器会警告一次，确认即可。要用自己的证书：`-tls-cert 证书文件 -tls-key 私钥文件`。
- 用域名访问时加 `-host 域名`（可重复），否则会被当作未知主机拒绝。
- 写请求有跨站保护，Cookie 带 HttpOnly、Secure、SameSite=Strict。

### 电源操作

| 操作 | 可用状态 | 说明 |
|---|---|---|
| 开机 | 已关机、已挂起 | 直接执行 |
| 正常关机 | 运行中 | 需要 VMware Tools |
| 重启 | 运行中 | 通过 `vmrun` 软重启，需要 VMware Tools |
| 挂起 | 运行中 | |
| 强制关机 | 运行中、已暂停 | 相当于断电，任何虚拟机都要二次确认 |

列表每行只放一个常用按钮；重启、挂起、强制关机在详情页的“高风险操作”里。点击后状态点显示“正在关机”等，直到下一轮采集看到真实状态。

**受保护的虚拟机**用 `-protect "名称"` 指定（可重复）。对它关机、重启、挂起、强制关机前，必须输入和页面显示一致的名称，由服务端核对，直接调用接口缺名称也会被拒绝。名称旁有锁形徽章。

同一台虚拟机同时只执行一个操作，重复请求返回 409。目标状态已经达到时直接算成功。

## 虚拟机页面

- **搜索与筛选：** 搜索框匹配名称、路径和备注，空格分隔的词都要命中；可按状态筛选（全部、运行中、已关机、挂起 / 暂停），按名称、状态或配置内存排序。
- **备注：** 在详情页给每台虚拟机写不超过 200 字的备注，列表里会显示。备注保存在面板数据目录的 `notes.json`，不会改虚拟机的任何文件。只有设置了密码才能编辑。
- **详情页：** 点名称旁的“详情”，或在列表里点名称展开快速查看。
- **CPU 占用：** 运行中的虚拟机显示环形图和 5 分钟趋势。这是**宿主机视角**：面板读取运行这台虚拟机的 `vmware-vmx` 进程用掉的 CPU 时间，按 vCPU 数折算成 0–100%，不是客户机内部的负载。读不到时页面说明原因。内存、磁盘、网络的占用没有可靠的数据来源，暂不提供。
- **网络：** 展开后按需读取网卡类型、VMnet、MAC 和客户机 IP，可单独刷新、复制。客户机没有 VMware Tools 时读不到 IP，但网卡仍能看到。

## 告警

面板每 5 秒检查一次，**只在状态变化时**通知（出现一次、恢复一次），页面上随时能看到当前告警，顶栏有“N 个告警”的提示。

| 告警 | 条件 | 级别 |
|---|---|---|
| 虚拟机意外停止 | 在运行的虚拟机停了，而且 10 分钟内没有从本面板做过电源操作 | 受保护的虚拟机为严重，其他为警告 |
| 读不到虚拟机清单 | vmrest 离线、认证失败等，持续 2 分钟 | 严重 |
| 磁盘将满 | 某个卷已用 90% 以上（降到 85% 以下才算恢复） | 警告 |
| 反复登录失败 | 10 分钟内输错密码 5 次以上 | 警告 |
| 有新版本 | 每个版本提示一次 | 提示 |

从 Workstation 里手动关掉虚拟机也会触发“意外停止”，因为面板只能分辨是不是自己做的。

### 配置通知渠道

渠道是 webhook，格式写成 `格式=地址`。在宿主机上：

```sh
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
| `json`（省略格式时） | 通用 JSON，字段见下 |

JSON 字段：`schemaVersion`、`event`（`firing` 或 `resolved`）、`key`、`severity`（`critical`、`warning`、`info`）、`title`、`detail`、`time`、`host`。

重启后打开“告警”页，点**发送测试**，确认对应的应用里收到消息。失败的渠道会显示原因；每次发送最多重试 3 次。

### 邮件通知（SMTP）

不想用 webhook，或想多一个渠道，可以直接在页面里配邮件：打开**“告警”页，下拉到“邮件通知（SMTP）”**。

1. 在“常用邮箱”里选你的邮箱（QQ、163、Gmail、Outlook、阿里企业邮箱），服务器、端口和加密方式会自动填好；其他邮箱手动填。
2. 填用户名（通常是邮箱地址）和**密码或授权码**。QQ、163 要用邮箱设置里生成的“授权码”，Gmail 要用“应用专用密码”，不是登录密码。
3. 填发件人（很多服务要求和登录账号一致）和收件人（每行一个，最多 10 个）。
4. 点**发送测试邮件**。它用你**现在填的值**发送，不必先保存；成功会写明发到了哪几个邮箱，失败会用大白话说明原因（登录失败、端口不对、证书不被信任……）。
5. 测试通过后勾选“启用邮件通知”，点**保存设置**。

加密方式：`STARTTLS`（常用端口 587）和 `SSL/TLS`（常用端口 465）都校验服务器证书。选 STARTTLS 而服务器不支持时，面板**拒绝发送**，不会退回明文。“不加密”只能用于不需要登录的中继，或登录本机（127.0.0.1）的中继。

密码只进不出：保存后页面不再显示，只提示“已设置”；密码框留空保存表示不改，要删就勾“清除已保存的密码”。Windows 上用你的账户加密保存，Linux 上存在数据目录的 `email.json`（只有运行面板的用户可读）。修改和发送测试需要先设置管理员密码，并会写入操作记录（不含密码）。

邮件标题形如 `[OwO! Host 严重] 虚拟机 prod 意外停止`，恢复时是 `[OwO! Host 恢复] …`。

机器人地址里带着密钥，所以它**不会出现在命令行、页面或日志里**：Linux 存在仅 root 可读的 `/etc/owohost/env`，Windows 用你的账户加密保存，页面上只显示格式和主机名。要直接指定，也可以给面板设环境变量 `OWOHOST_ALERT_WEBHOOKS`（多个用空格分隔）。没有配置渠道时，告警仍会显示在页面上。

历史保存在数据目录的 `alerts.jsonl`，保留最近 200 条；邮件设置保存在 `email.json`。

## 操作记录

“操作记录”页和各虚拟机详情页列出：电源操作（包括被名称确认拦截的）、登录成功 / 密码错误 / 被限速、软件更新。每条有时间、来源地址、对象、动作和结果。记录里不含密码、会话和 vmrest 凭据。

记录追加写入数据目录的 `operations.jsonl`，页面显示最近 500 条，文件超过 1 MiB 时转存为 `operations.1.jsonl`。重启后记录仍在。

## 数据目录

用 `-data` 指定，默认是系统的用户配置目录下的 `owohost`（Windows：`%APPDATA%\owohost`，Linux：`~/.config/owohost`）。Linux 系统服务用 `/var/lib/owohost`。

| 文件 | 内容 |
|---|---|
| `password` | 管理员密码的哈希 |
| `cert.pem`、`key.pem` | 自动生成的自签证书（局域网访问时） |
| `operations.jsonl` | 操作记录 |
| `notes.json` | 虚拟机备注 |
| `alerts.jsonl` | 告警历史 |
| `email.json` | 邮件通知设置（密码在 Windows 上加密） |
| `update/pending/` | 已验证、等待安装的更新包 |

数据目录里有密码哈希和私钥，权限应只给运行面板的用户。

## 安装为 Linux 服务

下面是不用 `owohostctl` 的手动方式，`owohostctl install` 做的就是同样的事。

适合无桌面的 Debian 宿主机：开机自启，宿主机关机时先把运行中的虚拟机正常关闭（需要 VMware Tools）。

1. 在本机构建网页和 Linux 程序（或使用发布包），把程序和 `deploy/linux/` 复制到宿主机。
2. 在宿主机上运行：

   ```sh
   sudo bash install.sh ./owohost <虚拟机所属用户> <虚拟机所在目录>
   ```

   可以列多个目录。脚本可重复运行，已有的 `/etc/owohost/env` 和密码会保留。

3. 脚本结束时会列出剩下的步骤：

   ```sh
   sudo -u <用户> -H vmrest -C                              # 设置 vmrest 账号
   sudo -u <用户> /usr/local/bin/owohost passwd -data /var/lib/owohost
   sudo nano /etc/owohost/env                                 # 填 vmrest 账号、监听地址、-protect 等
   sudo systemctl start owohost-vmrest owohost
   ```

4. 把每台虚拟机向 vmrest 登记一次，面板才会列出它。无桌面的机器上没有虚拟机库文件，安装脚本会先建一个空的（否则登记返回错误码 146）。登记请求是对 vmrest 套接字的 `POST /api/vms/registration`，请求体 `{"name":"…","path":"….vmx"}`，用虚拟机所属用户发送。

安装后有三个服务：

| 服务 | 作用 |
|---|---|
| `owohost-vmrest` | 以虚拟机所有者身份运行 vmrest，只开 Unix 套接字 |
| `owohost` | 面板。vmrest 凭据来自仅 root 可读的 `/etc/owohost/env` |
| `owohost-guests` | 宿主机关机时，对仍在运行的虚拟机逐台正常关机 |

`/etc/owohost/env` 里的 `OWOHOST_LISTEN` 是浏览器使用的局域网地址，`OWOHOST_ARGS` 放 `-protect "名称"`、`-host 域名` 这类额外参数。改完后 `sudo systemctl restart owohost`。

`owo-vm-production`、`owo-vm-test` 这类原有的自启服务显示 `active` 不代表虚拟机在运行，面板显示的是 vmrest 报告的实际状态。

## 软件更新

面板启动时和之后每 6 小时，会向 GitHub 的发布页请求最新的稳定版，请求里没有本机信息。有新版本时顶栏出现“新版本 vX”，“软件更新”页显示版本、发布时间和更新说明（按 Markdown 渲染：标题、列表、代码、表格、链接等；链接只跟随 http、https 和 mailto，原始 HTML 只当文字显示）。

要在页面里一键更新，需要同时满足：

- 已设置密码并登录；
- 这个发布带有 ed25519 签名（`SHA256SUMS.txt.sig`），并且你的面板程序里编入了对应的公钥；
- 面板运行的系统是 Windows 或 Linux x64，不是开发版。

满足时，点“下载并更新”，面板会：下载发布包 → 用公钥验证校验清单的签名 → 核对压缩包哈希 → 只取出 `owohost` 一个文件 → 运行新程序确认版本 → 换入 → 重启自己。运行中的虚拟机不受影响，重启后需要重新登录。任何一步不符，都会拒绝并保持原样。不满足时，页面会写明原因（没有公钥、没有签名、没设密码……），仍然可以看到新版本。

**Linux 系统服务（程序在 root 的 `/usr/local/bin`）**：面板自己改不了程序文件，也**不会在网页里向你要 root 密码**。`owohostctl install` 默认装了一个 root 辅助服务：你点“下载并更新”，面板下载并验证，辅助服务**重新验证签名和版本**后安装并重启面板，页面自动刷新，全程不用密码。失败时页面会写明原因（签名不符、不是更新的版本……）。想关掉它：`sudo owohostctl autoapply off`；老的安装用 `sudo owohostctl autoapply on` 补装。

**在终端里更新**：`sudo owohostctl update` 会显示新版本和更新说明，确认后下载、验证、替换并重启面板；密码由 `sudo` 在你的终端里问，不经过网页。

没有辅助服务时（或关闭了它），页面只下载并验证，然后给出命令，在宿主机上运行再重启服务：

```sh
sudo owohost apply-update -data /var/lib/owohost
sudo systemctl restart owohost
```

**回退：** 更新会把旧程序留作 `owohost.previous`。运行 `owohost rollback` 把两者互换，再重启面板；再运行一次又换回来。

**关闭检测：** 启动参数 `-update-check=false`。此时面板不会联系 GitHub。

### 从 OwO! VM 升级

改名前的版本在网页里找不到新版本（发布包改叫 `owo-host-*`），需要在宿主机上手动升级一次。解开新版发布包，在包目录里运行：

```sh
sudo ./owohostctl migrate        # Linux
.\owohostctl.exe migrate         # Windows；旧版装过防火墙服务时，在“以管理员身份运行”的终端里执行
```

`install` 和 `upgrade` 也会先做这一步。迁移把 `/etc/owovm`、`/var/lib/owovm` 和服务 `owovm*` 改成 `owohost` 开头（Windows 是 `%LOCALAPPDATA%\OwOVM`、计划任务 `OwOVM` 和服务 `OwOVMAdmin`），原来开着的服务照样开着，虚拟机不停。root 辅助服务启动时再把防火墙表和 sshd 配置片段改名：新的生效后才删旧的，sshd 不接受就保留旧的。迁移后浏览器需要重新登录。旧命令 `owovm`、`owovmctl` 和 `OWOVM_*` 环境变量下个版本前仍可用。改名前的程序不能作为回退目标。

### 给发布者

自更新的信任根是你的签名密钥。

```sh
go run ./cmd/release-sign keygen -out release.key
```

- 把打印出的公钥行加进 `internal/update/verify.go` 的 `trustedKeys`，提交，再发布一个版本，这样新装的面板才信任它。
- 私钥 `release.key` 自己保管，不要进仓库。泄露后别人能让所有已安装的面板接受恶意版本，要立刻换钥并发新版本。
- 打包时设置环境变量，脚本会生成 `SHA256SUMS.txt.sig`：

  ```sh
  OWOHOST_SIGN_KEY_FILE=release.key python scripts/package_release.py
  ```

- 把压缩包、`SHA256SUMS.txt` 和 `SHA256SUMS.txt.sig` 一起传到 GitHub 发布页。没有签名文件的发布，面板不会安装。
- 版本号取自 `docs/CHANGELOG.md` 里最新的 `## vX.Y.Z — 日期` 标题，必须和 GitHub 的标签一致。

## 启动参数

```text
owohost [参数]
owohost passwd [-data 目录]                设置管理员密码
owohost version                            打印版本
owohost apply-update [-data 目录]          安装面板下载好的更新
owohost rollback                           换回更新前的程序
owohost admin-agent -user <面板用户>       主机访问管理的 root 服务（由 owohostctl admin on 启用）
```

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-source` | `none` | `none`、`mock` 或 `vmware` |
| `-endpoint` | 空 | vmrest 地址；`mock` 时默认 `http://127.0.0.1:8698` |
| `-listen` | `127.0.0.1` | 监听的 IP，只能是一个具体地址；非本机地址需要密码并启用 HTTPS |
| `-port` | `8780` | 端口 |
| `-data` | 用户配置目录下的 `owohost` | 密码、证书、记录、备注的目录 |
| `-tls-cert`、`-tls-key` | 空 | 自己的证书和私钥，两者一起给 |
| `-protect` | 无 | 需要输入名称确认的虚拟机，可重复 |
| `-host` | 无 | 浏览器可以使用的额外主机名，可重复 |
| `-vmrun` | 系统默认路径 | `vmrun` 可执行文件；快照和重启用它 |
| `-vdiskmanager` | 系统默认路径 | `vmware-vdiskmanager` 可执行文件；新建和扩容磁盘用它 |
| `-vm-dir` | 空 | 新建虚拟机存放的目录；不设置就不能新建 |
| `-images` | 数据目录下的 `images` | 系统镜像目录 |
| `-update-check` | `true` | 是否向 GitHub 检测新版本 |
| `-admin-socket` | `/run/owohost-admin/agent.sock` | 主机访问管理服务的套接字 |

环境变量：`OWOHOST_VMREST_USER`、`OWOHOST_VMREST_PASSWORD`（vmrest 账号，`-source vmware` 时读取）。

## 常见问题

| 现象 | 原因与做法 |
|---|---|
| 启动提示 `build web assets first` | 从源码运行前先 `npm --prefix web ci` 再 `npm --prefix web run build` |
| 启动提示 `set a password first` | 用了 `-listen` 的非本机地址，先 `owohost passwd` |
| 页面“尚未配置 VMware 数据源” | 启动时没有 `-source`，见“接入真实的 VMware” |
| 页面“vmrest 认证失败” | `OWOHOST_VMREST_USER` 和 `OWOHOST_VMREST_PASSWORD` 与 `vmrest -C` 设置的不符 |
| 页面“无法连接 vmrest” | vmrest 没运行，或 `-endpoint` 地址不对。面板会保留上次的清单并标明已过期 |
| 页面“vmrest 的 HTTPS 证书不受信任” | 让系统信任该证书，或让 vmrest 改用 HTTP |
| 虚拟机没有出现在清单里 | 没有登记到 Workstation 虚拟机库 |
| 客户机 IP 显示“未报告” | 客户机里没有运行 VMware Tools |
| 关机、重启失败 | 需要 VMware Tools；详情见服务日志 |
| 电源按钮灰了，写着“清单已过期” | 面板暂时读不到 vmrest，恢复后自动可用 |
| Windows 上重启后面板没有自动运行 | 计划任务在**登录**后才运行；用 `owohostctl status` 和 `owohostctl logs` 看原因 |
| 另一台电脑打不开 | 检查 `-listen` 的地址、防火墙、端口，用域名访问时加了 `-host` |
| 备注不能编辑 | 没有设置密码 |
| 邮件测试失败 | 页面上会写原因。常见的：QQ/163 没有用授权码、端口和加密方式不匹配（465 用 SSL/TLS，587 用 STARTTLS）、发件人和登录账号不一致 |
| 告警页“发送测试”没反应或失败 | 没设管理员密码时不提供；失败时表格里有原因，常见的是地址不对或对方限流 |
| 手动关了虚拟机却收到“意外停止” | 面板分不出是谁关的，只知道不是它关的；从面板操作就不会误报 |
| CPU 占用显示“没有找到这台虚拟机的运行进程” | 面板和 VMware 不在同一台机器上，或进程查找失败。模拟来源下也是这样 |
| “软件更新”页提示没有公钥或没有签名 | 见“给发布者”，在此之前只能看到新版本，不能在线安装 |
| `owohostctl doctor` 显示失败 | 每一项都带“怎么办”；在终端里运行时，能自动修的会逐项询问 |
| 面板显示 vmrest 未授权 | 运行 `sudo owohostctl vmrest-setup`，账号会同时写进 vmrest 和面板 |
| `owohostctl status` 没有地址，或提示没有权限 | Linux 上配置只有 root 能读，用 `sudo` 运行 |
| 浏览器反复提示证书警告 | 自签证书不被信任；换成自己的证书，或在浏览器里信任它 |

## 开发与验证

前端热更新：`npm --prefix web run dev`，API 转发到本地 8780。改完网页要重新 `npm --prefix web run build`，再启动或编译 Go 程序，因为网页是编进程序里的。

```sh
go test ./...
go vet ./...
npm --prefix web run build
```

浏览器测试用 Playwright。第一次在 web 目录执行 `npx playwright install chromium`，或用 `CHROMIUM_PATH` 指向本机的 Chrome。`OWOHOST_TEST_URL` 可改被测地址（默认 `http://127.0.0.1:8780`）。

| 测试 | 需要的服务 |
|---|---|
| `web/tests/overview.mjs` | 默认模式的面板（不加 `-source`）在 8780 |
| `web/tests/browser.mjs`、`vm-network.mjs`、`devices.mjs`、`shell.mjs` | cycle 模拟器和 `-source mock` 的面板在 8780 |
| `web/tests/update.mjs`、`cli.mjs` | 同上，建议加 `-update-check=false` |
| `web/tests/power.mjs`、`ops.mjs`、`alerts.mjs`、`manage.mjs`、`layout.mjs` | 自己启动和停止面板和模拟器，需要先构建 `bin/owohost` 和 `bin/mock-vmrest` |
| `web/tests/terminal.mjs` | 自己用 `-terminal` 和临时主目录启动面板，不会改动本机的 `authorized_keys` |
| `web/tests/firewall.mjs` | 自己启动带密码的面板，特权服务由页面内的替身代替，不改动本机防火墙 |
| `web/tests/admin.mjs` | 只在 Linux 上运行；自己启动带密码的面板，root 服务由页面内的替身代替，不改动本机账户、sshd 和 WireGuard |
| `web/tests/usage.mjs`、`health.mjs`、`reach.mjs` | 自己启动和停止面板，需要先构建 `bin/owohost` 和 `bin/mock-vmrest` |
| `web/tests/settings.mjs` | 自己启动面板和模拟器，需要本机有局域网地址；用临时主目录 |
| `web/tests/markdown.mjs`、`css-scope.mjs` | 不需要浏览器和面板 |

```sh
go build -o bin/owohost ./cmd/owohost
go build -o bin/mock-vmrest ./cmd/mock-vmrest
node web/tests/ops.mjs
```

其他检查：

- 默认模式运行后，`python scripts/check_host.py http://127.0.0.1:8780` 核对采样和 SSE。
- Linux 上 `python3 scripts/check_devices_linux.py ./bin/owohost-linux` 在私有挂载命名空间里验证设备目录变化能传到 SSE。
- `owohostctl` 的命令、守护程序和配置有单元测试（`go test ./internal/ctl ./cmd/owohostctl`），用假的 systemd 和计划任务，不会改动本机。
- 想在真实虚拟机上试 CPU 读数：`OWOHOST_TEST_VMX=<运行中虚拟机的 .vmx 路径> go test ./internal/vmstats -run Windows -v`。

打包：`python scripts/package_release.py`，需要 Python 3.12+、Go 和 npm；在目标系统上用 `python scripts/check_release.py <压缩包路径>` 验收。结果见[验收记录](docs/PLAN.md)，真实 VMware 的覆盖范围见[真机验收清单](docs/WORKSTATION-VALIDATION.md)。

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

[功能清单与设计](docs/DESIGN.md) · [开发计划](docs/PLAN.md) · [更新记录](docs/CHANGELOG.md) · [开发注意事项](CLAUDE.md)
