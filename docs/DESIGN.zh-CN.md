# OwO! Host 设计与功能清单

[English](DESIGN.md) · 简体中文

OwO! Host 运行在 Windows 或 Linux x64 宿主机上。用户通过浏览器管理这台机器。面板首先管理宿主机，装有 VMware Workstation 时也管理虚拟机；没有 Workstation 时，虚拟机页面以外的功能照常使用。

## 改名为 OwO! Host（FR-050）

功能早已不止虚拟机，2026-12 起改名 OwO! Host：程序 `owohost`、`owohostctl`，仓库 `OwOTeam/OwO-Host`，发布包 `owo-host-<版本>-<系统>-x64`。已装的机器一次迁移到新名字，不长期并存两套名字。

|对象|旧|新|
|---|---|---|
|Linux 配置、数据、辅助服务记录|`/etc/owovm`、`/var/lib/owovm`、`/var/lib/owovm-admin`|`/etc/owohost`、`/var/lib/owohost`、`/var/lib/owohost-admin`|
|systemd 单元|`owovm`、`owovm-vmrest`、`owovm-guests`、`owovm-update.path`、`owovm-admin`、`owovm-firewall`|`owohost…`|
|环境变量|`OWOVM_*`|`OWOHOST_*`|
|防火墙|nftables 表 `inet owovm`；Windows 规则组 “OwO! VM”|`inet owohost`；“OwO! Host”|
|SSH|`10-owovm.conf`、`owovm_user_ca.pub`、`owovm_revoked_keys`|`owohost` 开头|
|Windows|`%LOCALAPPDATA%\OwOVM`、计划任务 `OwOVM`、服务 `OwOVMAdmin`、`%ProgramFiles%`/`%ProgramData%\OwOVM`|`OwOHost`、`OwOHostAdmin`|

迁移分两处，都可以重跑，没有旧安装时什么也不做：

- `owohostctl migrate`（`install`、`upgrade` 先自动执行）：停面板、vmrest、自动更新和辅助服务，改目录名和环境变量名，装新程序，写新单元或计划任务，再按原来的状态启用和启动。旧的 `owovm-guests` 停止时会关掉所有虚拟机，所以先把它的停止命令换成空操作再停。新旧两套同时存在时拒绝，不猜保留哪套。Windows 旧版装了防火墙服务时要求管理员权限。
- root 辅助服务启动时：把已确认的规则载入新表并写好新单元，再停旧单元（它的停止命令删除旧表），两张表短暂同时生效、规则相同；新表载入失败就不动旧表。sshd 片段按新路径重写，`sshd -t` 和逐用户检查通过才删旧文件，否则放回旧片段。Windows 上发现旧规则组时按已确认的策略重写，重写会删掉旧组。

兼容一个版本，之后删除：读取 `OWOVM_*` 环境变量（终端同样不把它们传给 shell）；`/usr/local/bin/owovm`、`owovmctl` 链接到新程序；删除虚拟机时一并清理旧的 `.owovm.bak`。不做：旧版在网页里直接更新到新版（旧版只认 `owo-vm-*` 包名，目前只有自己的机器，手动迁移）；回退到改名前的程序。会话 Cookie 改名，迁移后要重新登录。

## 需求与验收追溯

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|001|独立 mock 提供 VM 清单、配置和电源状态；支持空、认证、超时、消失、状态变化|cmd/mock-vmrest|模拟器场景与浏览器冒烟|
|002|服务显式选择来源；默认未配置；真实请求使用厂商媒体类型；名称取配置路径末段，保留原始状态|internal/vmware|客户端契约测试|
|003|每 5 秒共享采样；单 VM 故障隔离；断线保留上次成功清单和时间；恢复自动更新|internal/inventory|快照测试、断线恢复冒烟|
|004|嵌入式网页显示来源、连接状态、VM 和电源状态，支持空、加载、过期、局部失败|web、cmd/owohost|双主题、窄屏、键盘与 axe 检查|
|005|主机身份（发行版与内核或版本号）、CPU、内存，2 秒采样和 5 分钟趋势|host、monitor|与操作系统工具交叉核对|
|006|本地卷容量与读写速度每 5 秒刷新；网卡地址、状态与收发速率每 2 秒刷新|host|磁盘、传输和计数重置测试|
|007|独立采集与 SSE 分发；多浏览器共享快照，重连补齐|monitor、httpapi|断线和多订阅测试|
|073|连接可以用宿主机上已有的密钥：列出面板运行用户 `~/.ssh` 里的私钥，连接时现读，不复制|sshkeys、httpapi、Connections、Terminal|解析与接口测试、浏览器测试|
|008|USB、PCI/PCIe 按系统报告枚举，约 5 秒刷新，标记缺失字段与权限|devices|两平台枚举与 USB 热插拔|
|051|面板标题：设置页填写，显示在浏览器标签页最前、顶栏品牌旁和宿主机概览标题，用来区分多台机器|paneltitle、httpapi、Settings、main、Overview|单元测试、登录与跨站测试、浏览器测试|
|050|改名为 OwO! Host，已装机器迁移到新名字；顶栏链接到 GitHub 仓库|ctl、admin-agent、firewall、web/main|迁移单元测试（Linux、Windows、防火墙、sshd）、浏览器测试；生产机迁移验收|
|049|设备页的硬件概况：主板与 BIOS、处理器型号与频率、显卡、内存容量与每条内存的类型和频率|devices、httpapi、admin-agent、Hardware|SMBIOS 解析单元测试、接口与浏览器测试；两平台与 `dmidecode` 核对|
|009|Windows/Linux 发布物与真机兼容记录|构建、发布|逐平台安装、冷启动、vmrest 契约核验|
|010|展开单台 VM 查看网卡、VMnet、MAC 和客户机 IP；各项可独立刷新结果|vmware、httpapi、VMNetwork|接口契约与浏览器测试|

## 运行时与边界

后台读取 VMware 清单，再逐台查询配置和电源状态。每轮结束后等 5 秒再采集。单台查询失败只影响该行；整个清单读取失败时保留上次结果；vmrest 第一次没有回应时连状态也保留，连续第二次才显示离线。虚拟机页面和概览中的 VMware 摘要每 2 秒读取同一份 VM 清单。

Linux 上 vmrest 在本机时，有 `vmware-vmx` 进程的虚拟机不向 vmrest 查询：处理器和内存读 `.vmx`，电源状态是开机，`vmware.log` 最后一条 `Pause: pause = ` 为 `TRUE` 时是暂停；任一文件读不到就照旧问 vmrest。原因：每次查询运行中的虚拟机，vmrest 都建一条连接，Workstation 26.0.0 几秒后释放它时偶尔段错误。也不能用 `--cnx-ttl` 保住连接：面板一直在查，缓存不会过期，vmrest 发现不了别处做的改动，没有 VMware Tools 的虚拟机从系统内关机时提示框也一直挂着。详情页的网络信息、电源操作和改配置仍经过 vmrest。

`GET /api/v1/inventory` 返回 schemaVersion、source、status、updatedAt 和 vms。updatedAt 是最近取得清单的 UTC 时间，首次取得前为 null。

服务入口负责读取配置、注册模块和关闭连接。采样模块只依赖读取接口；VMware 客户端负责处理厂商协议。发布程序内含网页，无需另装 Node 或 Go。服务只接受本机连接，凭据从环境变量读取，日志只记录来源、状态变化和 vmrest 请求失败原因。

## UI 与非功能约束

首页显示宿主机状态，侧栏可切换到虚拟机清单。窄屏使用顶部导航。桌面表格、手机自动换行；使用蓝白主题，深色跟随系统并保留蓝色强调；语义 token 管理表面、文字、边框、间距、状态和焦点。只读状态采用文字+颜色，更新不移动焦点。
NFR-01 可移植性以双平台构建和独立运行验收区分；NFR-02 可靠性通过限时请求、有限并发和故障恢复验证；NFR-03 易用性检查 320–1440px、长路径、明暗主题、键盘、WCAG AA；NFR-04 安全性验证回环绑定、凭据不进入网页及日志。


## 宿主机采样与推送

后台每 2 秒读取 CPU、内存和各网卡计数，每 5 秒单独读取本地卷和各盘读写计数。采集使用 gopsutil；网卡地址来自 Go 标准库。网速取两次计数之差除以实际间隔。首轮采样、网卡重连或计数下降时重新建立基线。内存占用按总量减去可用量计算。
 
主机身份在启动时读取一次：Linux 取 `/etc/os-release` 的 `PRETTY_NAME`（如 “Debian GNU/Linux 12 (bookworm)”）和内核版本；Windows 取注册表里的产品名和版本（如 “Microsoft Windows 11 Pro 23H2”）和版本号。概览在主机名后依次显示发行版、内核或版本号、架构；读不到发行版时退回 `linux` 或 `windows`。

首页先读取 `GET /api/v1/host`，再订阅 `GET /api/v1/host/events`。每次事件携带最新状态和最近 5 分钟的趋势。断线重连也能拿到完整窗口。所有标签页共享后台采样。服务重启后重新积累历史。

## 设备页

`/devices` 用顶部标签页在 USB 和 PCI 设备之间切换，标签上显示设备数，读取受限时加感叹号；支持左右方向键。Windows 通过 SetupAPI 读取当前在场的设备；Linux 读取 sysfs，优先使用设备提供的名称，也会查询系统现有的 pci.ids 和 usb.ids。系统提供 PCIe 链路信息时，页面标为 PCIe。
 
两个总线各自每 5 秒采集一次。单次读取超过 4 秒就显示超时；同一总线上会等本次系统调用结束再继续。所有页面共享采集结果。快照接口为 `GET /api/v1/devices`，实时接口为 `GET /api/v1/devices/events`。
 
设备缺名时仍显示实例或端口标识。单个属性受限时保留该行；整个总线读取失败时保留上次清单和时间。首次读取被拒绝、总线不可用、清单为空分别显示。

### 硬件概况（FR-049）

设备页顶部先显示硬件概况，再是总线清单。四张卡片：主板（型号、整机、BIOS 版本与日期）、处理器（型号、颗数、核心与线程、基准和最高频率）、显卡、内存（容量、插槽占用、类型、频率和每条内存的插槽、容量、厂商与型号）。同一行的卡片等高，且不留半空的行：按内容区宽度，主板、处理器、显卡三张一排；或主板和处理器一排、显卡独占一行；最窄时每张一行。内存卡总是占满一行。

|数据|来源|
|---|---|
|主板、整机、BIOS、内存条、处理器基准频率|SMBIOS 表。Windows 用 `GetSystemFirmwareTable`，不需要管理员；Linux 读 `/sys/firmware/dmi/tables/DMI`，只有 root 能读|
|Linux 上没有 root 时的主板、整机、BIOS|`/sys/class/dmi/id` 里所有用户可读的字段|
|处理器型号、核心、线程、最高频率|系统报告（gopsutil）。最高频率是内核的 `cpuinfo_max_freq` 或 Windows 的处理器电源信息；Linux 的 acpi-cpufreq 不报睿频，此时它等于基准频率。两个频率相同时只显示一个|
|显卡|PCI 清单里的显示控制器（Linux 类代码 `0x03`，Windows 设备类 `Display`），随总线清单刷新|
|内存容量|系统识别的总量；有内存条信息时同时显示已装容量|

Linux 上面板以普通用户运行，读不到整张表时向 root 辅助服务（`sudo owohostctl admin on`，见 v0.7）要。辅助服务只返回解析后的上述字段，序列号和 UUID 不出辅助服务。辅助服务没开时，主板和 BIOS 照常显示，内存卡说明需要 root 并给出命令。厂商留下的占位文字（如 “To Be Filled By O.E.M.”、“Default string”）当作没有。

`GET /api/v1/hardware` 返回 `schemaVersion, system, board, bios, cpu, memory`；`memory.status` 为 `ready`、`denied`（需要 root）或 `unavailable`（固件没有提供）。硬件概况只在打开页面时读一次。

## v0.2：在宿主机上管理虚拟机

状态：已确认并实现。Debian 宿主机上的验收未做，见[开发计划](PLAN.zh-CN.md)。

目标宿主机是无桌面的 Debian 13（Workstation 26）。在家里局域网或 VPN 里用浏览器打开面板，查看虚拟机并开关机。上面有一台生产虚拟机，误操作会让线上服务中断。

### 需求

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|011|登录后才能读数据和操作；连续输错会限速（单一管理员密码已由 FR-059 的系统账户登录取代）|auth、httpapi|接口测试、浏览器冒烟|
|012|可监听局域网地址（FR-076 起可同时多个），从不监听公网地址；仅限 HTTPS；没给证书时自动生成自签证书（缺密码时拒绝启动的规则已随 FR-059 取消）|cmd/owohost|启动参数测试、另一台电脑访问|
|013|开机、正常关机、重启、挂起、强制关机；结果以实际电源状态为准|vmware、power、web|模拟器测试、测试虚拟机实测|
|014|受保护的虚拟机在关机、重启、挂起前要输入名称；每次操作留记录|power、httpapi|接口测试、日志检查|
|015|Linux 系统服务开机自启；宿主机关机时虚拟机先正常关闭|deploy/linux|宿主机整机重启|

NFR-05 安全性：局域网内未登录的人读不到数据、做不了操作；密码、会话和 vmrest 凭据不进日志。NFR-06 可靠性：面板或 vmrest 停止、升级时，运行中的虚拟机不受影响。NFR-09 root 与面板用户的文件夹：安装和 `owohostctl` 以 root 往里写东西时不跟随链接。要么以该用户的身份写（`runuser`），要么写进随机名字的新文件，用打开的文件设好属主，再改名换上。NFR-10 占用有上限：客户端开很多连接，或者不再收发数据，都占不满面板的内存和连接；还在传的数据不会被切断（见[连接上限](#连接上限nfr-10)）。

### 访问与登录

`-listen` 默认 `auto`：默认路由的局域网 IPv4 地址，找不到时监听 127.0.0.1，地址变了会跟着换（见 [v0.5 的监听地址与 vmrest 账号](#监听地址与-vmrest-账号)）。监听局域网地址时启用 HTTPS。证书用 `-tls-cert`、`-tls-key` 指定，没有时首次启动生成自签证书；自签证书到期前 30 天自动更新，密钥不变，名称里只有 `localhost` 和面板的地址。不对公网开放。

用这台主机的系统账户登录，见 [系统账户登录](#系统账户登录fr-059)（v0.7 之前是单一管理员密码）。会话放在内存，12 小时过期，重启服务后重新登录。Cookie 带 HttpOnly 和 SameSite=Strict，经 HTTPS 访问时再带 Secure。写请求用标准库跨站保护，并核对 Host。浏览器会把 Cookie 发给同一主机的所有端口，所以会话只在登录时的客户端地址上有效（见[会话](#系统账户登录fr-059)）。每个响应都带 `X-Frame-Options: DENY`、`X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 和只允许面板自己脚本的 Content-Security-Policy（内联样式保留，终端和控制台要用）。空闲连接 2 分钟后关闭；没有会话的请求要在 30 秒内发完正文。

### 连接上限（NFR-10）

|项目|规则|
|---|---|
|数量|一共 512 条连接，同一个地址 64 条，一个 IPv6 网段（`/64`）256 条，因为一台机器能用网段里任意多个地址。满了以后新来的仍能进来：没有人登录过的连接里，占得最多的那个地址让出最新的一条；自己占得不比别人少的，新连接马上关闭。登录过的连接不让出，所以换再多地址也踢不掉正在用的人；他再开一条时，这些连接也不算占得多。每个请求重新判断有没有登录，账户锁定或删除以后，它的连接不再占住位置。日志最多每分钟记一次。本机回环只计入 512 条。别的主机上的代理算一个地址。一条 HTTP/2 连接同时最多 100 个请求|
|回答|客户端 30 秒什么都不收就结束：HTTP/1.1 断开连接；HTTP/2 只结束停住的那个请求，整条连接都不收时才断开|
|请求正文|60 秒没有新数据就结束；没有会话的，整个正文限 30 秒|
|不限制|请求总共用多久。实时数据流、控制台和终端可以一直没有数据；上传和下载只要还在动，用多久都行|

由 `internal/connlimit` 在所有接口之前处理，全部监听地址合在一起算。服务没有设 `MemoryMax`：终端里的程序和虚拟机可能在同一个控制组里，会被一起结束。


### 电源操作

|操作|可用状态|通道|
|---|---|---|
|开机|已关机、已挂起|vmrest `PUT /api/vms/{id}/power`|
|正常关机|运行中，需 VMware Tools 在运行|同上|
|挂起|运行中|同上|
|强制关机|运行中、已暂停|同上|
|重启|运行中，需 VMware Tools 在运行|`vmrun reset <vmx> soft`|

接口是 `POST /api/v1/vms/{id}/power`，请求体 `{"action":"shutdown","confirm":"名称"}`。目标状态已经达到时直接返回成功。同一台虚拟机同时只执行一个操作，重复请求返回 409。错误沿用 `{"error":"代码"}`。

受保护的虚拟机用启动参数 `-protect <名称>` 指定，名称核对在服务端完成。强制关机对任何虚拟机都要二次确认。页面不预先改状态，等下一轮采集结果。

#### 没有 VMware Tools（FR-086）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|086|Tools 没在运行时不静默断电、不卡死；页面说明原因并给出办法；已经卡住的能从面板释放|vmware、vmrestaccount、httpapi、VMPower、VMStuck、deploy/linux|单元与接口测试、浏览器冒烟、临时虚拟机实测|

实测（2026-12-25，Workstation 26.0.0，Linux）：Tools 没在运行时，vmrest 的 `shutdown` 被 VMware 改成强制断电并返回成功。开机超过 10 分钟且 `.vmx` 里 `tools.remindInstall` 不是 `TRUE` 时，断电途中还会弹 `msg.tools.toolsImage` 提示；提示发给了正在等断电完成的那条 vmrest 连接，两边互相等，`shutdown`、`off` 和 `suspend` 都卡死。`vmrun reset soft`、`stop soft` 则一直等待；`vmrun suspend` 和回滚快照不卡。

- 判断 Tools 用 `vmrun checkToolsState`，只有 `running` 算在运行（`vmcli Tools Query` 会把开机时的固件当成在运行）。状态是 `unknown` 时它退出码非零，按打印的状态判断。
- 正常关机、重启：没在运行就返回 409 `noTools`，不向 VMware 发任何请求。页面弹窗给出：打开网页控制台、安装 VMware Tools（`manage` 权限）、强制关机（完整等级）。定时任务记 `noTools`。
- 强制关机、挂起：没在运行时先用 `vmcli <vmx> ConfigParams SetEntry tools.remindInstall TRUE`，运行中即生效并写入 `.vmx`。没有 `vmcli` 的旧版 Workstation 做不到，可能仍会卡住，走下面的释放。
- 识别卡住：`GET /api/v1/vms/{id}/prompt`（`view`）读 `vmware.log` 末尾，CPU 停止之后出现、还没有回答的 `MsgHint`/`MsgQuestion`，且 `vmrun list` 里还有它。详情页每 10 秒查一次。
- 释放：`POST /api/v1/vms/{id}/release`（`operate`），`{"action":"release"}` 结束 vmrest（SIGTERM，10 秒后 SIGKILL），systemd 再拉起，提示随连接断开而取消；30 秒内提示还在返回 `stillStuck`。`{"action":"end","confirm"}` 对这台虚拟机的 `vmware-vmx` 发 SIGTERM（仅 Linux；受保护的要输入名称）。没在等提示返回 `notStuck`，面板不管理 vmrest 返回 `vmrestUnmanaged`。两种操作都记日志。
- 不做：代点提示（VMware 没有接口）、`msg.autoAnswer`（会自动回答所有问题）。

### 系统服务

|服务|作用|
|---|---|
|owohost-vmrest|以虚拟机所有者身份运行 vmrest，只开 Unix 套接字。套接字在 `/tmp` 下，所以面板每次连接都用 `SO_PEERCRED` 核对它是自己的用户或 root 打开的；不是就什么也不发，显示 vmrest 离线，并在日志里写明是哪个用户。`owohostctl doctor` 不论由谁运行，都按面板的用户核对。TCP 地址没有这个信息，不受影响。`KillMode=process`，停止它不波及虚拟机。`ConditionFileIsExecutable=/usr/bin/vmrest`：没装 Workstation 时被跳过，不会反复重启（FR-075）。`RestartSec=1`、`StartLimitIntervalSec=0`：崩溃后在下一轮读取前回来，起不来时一直重试|
|owohost|面板。vmrest 凭据来自仅 root 可读的环境文件。对 owohost-vmrest 只用 `Wants=`，不用 `Requires=`：vmrest 起不来时面板照常运行|
|owohost-guests|宿主机关机时，对仍在运行的虚拟机同时执行正常关机，Tools 没在运行的改为挂起（FR-086），最多等 10 分钟|

宿主机上现有的 `owo-vm-production`、`owo-vm-test` 继续负责开机自启。它们显示 `active` 不代表虚拟机在运行，面板显示的是 vmrest 报告的实际状态。从面板开的虚拟机由 owohost-guests 在关机时兜底。

安装脚本可重复执行：重新安装会重启正在运行的服务，关掉的开机自启和免密更新仍然关着。以前填的虚拟机目录不在时只提示并保留，因为可能只是磁盘没挂载；新填的目录必须存在。更新、升级和回退都先重启 `owohost-admin`、再重启 `owohost`，各自只在原来运行时才重启，因为新面板可能要用旧辅助服务不认识的操作。虚拟机不受影响。

### 关键取舍

|决定|理由|
|---|---|
|用本地密码，不接 OwO SSO|SSO 运行在被管理的生产虚拟机里，它停机时正需要登录面板|
|面板自带 HTTPS|单机内网使用，不再引入反向代理|
|清单仍以 vmrest 为准|它只列出虚拟机库里登记的虚拟机。部署时登记一次；若无桌面 Linux 上无法登记，再用 `vmrun list` 补充|

### 暂不做

单台虚拟机除 CPU 以外的资源占用（见“虚拟机 CPU 占用”）、浏览器控制台（后来见[网页控制台](#虚拟机网页控制台fr-063)）、自启管理、多用户。快照、新建、删除和改配置见 [v0.4](#v04创建配置与快照)。

### 门禁

面板从本机只读变为局域网可写，流程仍按个人项目 A 档，另加：登录、确认和跨站防护必须有测试；发布前跑 `govulncheck` 和 `npm audit`；电源操作先在测试虚拟机验收。

### 真机探查结果

2026-12-11 在 Debian 13.8、Workstation 26.0.0、vmrest 1.3.1 上：

1. 能登记，但要先有 `~/.vmware/inventory.vmls`。无桌面时它不存在，登记返回错误码 146；建一个只含 `.encoding = "UTF-8"` 的文件后，`POST /api/vms/registration` 成功。那里还没有东西时，安装脚本以面板用户的身份建这个文件；建不成就提示一句，继续安装。
2. 经 vmrest 开机，虚拟机进程不依附于 vmrest，也不需要显示。有 Tools 时正常关机约 20 秒完成。没有 Tools 时的行为见[没有 VMware Tools](#没有-vmware-toolsfr-086)。
3. 终止 vmrest 进程后，由它启动的虚拟机和 vmrun 启动的虚拟机都继续运行。systemd 的 `KillMode=process` 尚未实测。

## 虚拟机 CPU 占用

状态：已实现。Windows 已在真机验证；Linux 路径有单元测试，Debian 上的验收未做。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|019|运行中的虚拟机在详情里显示 CPU 占用环形图和最近 5 分钟趋势；其他状态不显示|vmstats、httpapi、VMCpu|Go 单元测试、浏览器测试、本机真实虚拟机读数|

数据是宿主机视角：找到运行这台虚拟机的 `vmware-vmx` 进程，读它累计用掉的处理器时间，两次读数之差除以间隔再除以 vCPU 数，得到 0–100% 的占用。每 2 秒采样，只保留最近 5 分钟。虚拟机停止或重启后重新建立基线，不产生跳变。

|系统|找进程|读 CPU 时间|
|---|---|---|
|Windows|重启管理器查询谁占着虚拟机目录里的 `.nvram`、`.vmem`、`.vmdk`，再核对映像名是 `vmware-vmx.exe`|`GetProcessTimes`|
|Linux|扫描 `/proc`，找进程名为 `vmware-vmx` 且参数含配置文件路径的进程|`/proc/<pid>/stat` 的 utime 与 stime，按每秒 100 个时钟节拍换算|

接口并入 `GET /api/v1/vms/{id}/usage`。找不到进程、系统不支持、读取失败分别对应 `notRunning`、`unsupported`、`unavailable`；虚拟机不在清单里返回 404。

内存、磁盘、网络见 [v0.10](#v010运维诊断虚拟机资源与分类)。2026-12-11 在 Windows 上的探查：进程工作集约等于配置内存，不反映客户机用量；磁盘读写计数空闲时不变，未经加压验证；网络只能看 VMnet 虚拟网卡，同一个 VMnet 上的虚拟机共用。2026-12-11 在 Debian 13 生产宿主机上只读核对：`vmware-vmx` 的命令行含 `.vmx` 路径，同一用户可读 `/proc/<pid>/stat`（52 个字段），每秒时钟节拍为 100。负载上升时读数是否随之上升还没加压核对。

## v0.3：运维功能与自更新

参考 Proxmox VE 的任务面板、资源搜索和虚拟机详情，补上“谁做过什么、找得到、看得全”。不做集群、迁移、备份调度、多用户。FR 编号接 FR-019 之后。（后来加了只读的面板互联，见[节点](#节点面板互联fr-070)；仍然不做集群式的统一管理和迁移。）

状态：FR-020 至 024 已实现。Windows 上已用签名的正式版验收过更新和回退；Linux 上网页里的在线更新还没有在真机上验收，见 [PLAN.md](PLAN.zh-CN.md)。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|020|操作记录：每次电源操作（含被拦截的）和登录成败写入记录；页面按时间倒序列出，可按虚拟机查看|journal、httpapi、Operations|接口测试、浏览器测试、重启后记录仍在（单元测试）|
|021|虚拟机列表可搜索、按状态筛选、排序；每台虚拟机可写不超过 200 字的备注|notes、httpapi、Inventory|接口测试、浏览器测试|
|022|虚拟机详情页 `/vms/{id}`：属性、电源操作、CPU、网络、备注、本机的操作记录|web|浏览器测试、五种宽度、axe|
|023|更新检测：从 GitHub 发布页读取最新稳定版，与当前版本比较，显示更新说明|update、httpapi、web|接口测试、模拟发布页|
|024|一键更新：下载发布包，核对签名和哈希，替换面板和 owohostctl 并重启；保留旧版可回退|update、cmd/owohost|单元测试、测试机实测|

### 操作记录

记录项：时间、来源地址、账户、虚拟机名称、动作、结果。按计划运行的，账户显示“计划任务”；配对面板发来的，显示“配对的面板”。动作和结果的文字在 `web/src/operationLabels.ts` 和各页自己的错误提示里；`labels_test.go` 收集服务端会写入的全部代码，缺文字时测试失败。结果沿用电源接口的错误码，成功为 `ok`；被名称确认拦截的操作同样留下记录，这是看“有人试过关生产机”的唯一入口。登录记录成功、密码错误、被限速三种，每次锁定只记一条限速。每个字段最多 1000 个字符；页面也读上次轮换前的文件。不记录密码、会话和 vmrest 凭据。

记录追加写入数据目录的 `operations.jsonl`，内存里保留最近 500 条。文件超过 1 MiB 时改名为 `operations.1.jsonl`，只保留一份旧文件。没有数据目录可写时仍在内存里记录并打一条日志。接口 `GET /api/v1/operations?vm={id}&limit=100`，需要登录。

### 搜索、排序与备注

搜索匹配名称、路径和备注，不区分大小写，空格分隔的词都要命中。状态筛选为全部、运行中、已关机、挂起 / 暂停。排序为名称、状态、配置内存。汇总数字不随筛选变化。

备注存在数据目录的 `notes.json`，以虚拟机 ID 为键，不改虚拟机的配置文件。只有设置了密码才能写：`PUT /api/v1/vms/{id}/note`，请求体 `{"text":"…"}`，空文本即删除。清单接口多一个 `note` 字段。

### 详情页

列表里的名称旁加“详情”链接，行内展开保留为快速查看。详情页自上而下：身份条（名称、状态、受保护徽章、路径、常用电源按钮）、属性块（vCPU、配置内存、电源状态、数据来源）、CPU、高风险操作、网络、备注、本机的操作记录。找不到这台虚拟机时说明并给出返回链接。面包屑为“虚拟化 / 虚拟机 / 名称”。

### 更新检测与更新

状态：已实现并实测。2026-12-11 发布了签名的 v0.2.0，在 Windows 上用 v0.1.9 的面板通过真实的 GitHub 发布页完成检测、下载、验签、替换、重启，旧程序保留，回退和再前进各一次都正常；Linux 上的原地更新和 systemd 下的 `apply-update` 还没有实测。

威胁：面板能在局域网关闭生产虚拟机，更新通道被劫持就等于远程执行代码。所以更新必须是“显式点击、先验证、可回退”，不做自动更新。

|环节|规则|
|---|---|
|来源|仓库地址写死在程序里（`OwOTeam/OwO-Host`），不接受页面或配置传入；只读 `releases/latest`，预发布和草稿被忽略，不降级|
|检测|启动时和之后每 6 小时请求一次并带 ETag；页面“立即检查”15 秒内只发一次；`-update-check=false` 关闭。请求只带标准 HTTP 头，不含本机信息|
|版本|构建时用 `-ldflags "-X owohost/internal/update.Version=vX.Y.Z"` 写入；开发版（`dev`）不比较版本，不提示也不安装。按语义化版本比较，`v0.1.0-rc.1` 低于 `v0.1.0`|
|信任根|发布流程用 ed25519 对 `SHA256SUMS.txt` 签名，签名文件为 `SHA256SUMS.txt.sig`（base64）。公钥列表在 `internal/update/verify.go` 的 `trustedKeys`，可放多把以便换钥。列表为空时只检测不安装|
|下载|地址必须是 `github.com` 或它的发布资源域名（含重定向每一跳），且为 HTTPS。先验签名，再从校验清单取哈希，下载时边写盘边算哈希，不符即删除。归档最大 100 MiB|
|安装|只从归档的 `owo-host-<版本>-<系统>-x64/` 里取 `owohost(.exe)`，面板旁边装有 `owohostctl(.exe)` 时也取它，不按归档里的路径写盘。先对每个新程序运行 `version`，名字和版本都对才开始替换；中途失败就把已换的换回来，所以两个程序要么都更新，要么都不动。旧程序名字后加 `.previous` 保留。Windows 上守护程序就是运行中的 `owohostctl.exe`，只能改名不能覆盖：还在运行的 `.previous` 先挪成 `.previous.old-*`，以后更新时再删|
|权限|只有设置了密码才注册安装接口；点击需登录并确认；更新说明按 Markdown 渲染成页面元素（自带解析器，不引入第三方库，不用 `innerHTML`；只跟随 http、https、mailto 链接，原始 HTML 当作文字显示，图片不加载，只显示成链接，嵌套和输入长度都有上限）；只接受页面刚检测到的那个版本号|
|替换|程序文件所在目录可写时，面板直接换入，然后释放端口并重新启动自己（Linux 原地替换进程，Windows 启动新进程）；不可写时只下载并验证，页面给出命令|
|系统服务|systemd 服务的程序文件属于 root，面板用户无权改写，所以最后一步由一个 root 辅助服务完成，不需要任何密码（见下）。没有安装辅助服务时，面板只下载并验证，页面给出 `sudo owohost apply-update -data /var/lib/owohost`|
|回退|`owohost rollback` 把面板和 `.previous` 互换，再运行一次就换回来。`owohostctl` 的 `.previous` 和面板的版本相同时才一起换，因为它可能是单独安装的|
|范围|只换 `owohost` 和 `owohostctl`。执行替换的是已安装的旧程序，所以更新流程本身的改动要到下一次更新才生效。`deploy/` 下的服务文件有变化时，需要按发布说明手动重新安装，面板不改系统配置|
|影响|面板重启不影响运行中的虚拟机（NFR-06）。更新结果写入操作记录，对象为版本号|

发布者的工作：用 `go run ./cmd/release-sign keygen -out <私钥文件>` 生成密钥，把打印出的公钥行加进 `trustedKeys`，私钥自己保管；打包时设置环境变量 `OWOHOST_SIGN_KEY_FILE`，`scripts/package_release.py` 会生成 `SHA256SUMS.txt.sig` 并随发布包一起放进 GitHub 发布页。发布脚本一开始就把这个变量移出环境，只把路径交给签名那一步。没有签名的发布，面板会提示“没有签名文件”，不会安装。私钥一旦泄露，攻击者能让所有已安装的面板接受恶意版本，需要立刻发新版本并换钥。

### 无密码完成更新（Linux）

“需要 root 时让用户在网页里输入密码”被否决：密码会经过浏览器和面板进程，任何一个漏洞都能拿到它；`owohost.service` 也设置了 `NoNewPrivileges`，`sudo` 本来就用不了。换成下面这个办法，root 密码只在你自己的终端里出现：

1. 你在页面点“下载并更新”，面板（以虚拟机用户运行）下载并验证，放进 `/var/lib/owohost/update/pending/`，最后写入 `release.json`，页面显示“已交给系统服务安装”。
2. `owohost-update.path` 发现 `release.json` 出现，启动 root 的 `owohost-update.service`，它运行**已安装的、root 拥有的** `owohost apply-update -auto`。
3. 辅助程序**不信任暂存目录里的任何东西**：重新验证 ed25519 签名和压缩包哈希；压缩包名必须是 `owo-host-<版本>-<系统>-x64.<扩展名>`，版本只取自这个已签名的名字，不取 `release.json`；版本必须比已安装的高（带有效签名的旧版本不能用来回退）；暂存目录不能经由符号链接到达，读取的文件必须是普通文件（读取时再核对 inode）；只删除自己的几个文件，不删目录树。
4. 成功则替换两个程序、旧版留作 `.previous`，服务单元的 `ExecStartPost` 重启面板；失败则不重启，并清掉暂存文件，避免反复重试同一个坏包。
5. 结果写在 `/run/owohost-update/result.json`（只有 root 能写，面板用户只读），页面据此显示成功或失败原因；页面等待最长 2 分钟，超时给出排查提示。

单元自身也受限：`NoNewPrivileges`、`PrivateTmp`、`ProtectHome`、`ProtectSystem=full`，只开放写 `/usr/local/bin` 和 `/var/lib/owohost`。残余风险：能写 `/var/lib/owohost` 的人可以触发一次安装，但只有带你的签名、版本更高的发布才会被装上，所以最坏情况是你自己发布的新版本被提前装上。要完全手动就 `owohostctl autoapply off`。

另有 `owohostctl update`：在终端里检测、显示更新说明、确认、下载验证、替换、重启。需要 root 时（Linux）用 `sudo owohostctl update`，密码由 sudo 在终端里问，不经过网页；程序文件没有写权限时，它在下载**之前**就会提示。

页面：导航“系统 / 软件更新”。有新版本时顶栏出现“新版本 vX”，各页面都能看到。

## v0.4：创建、配置与快照

状态：已实现，Go 与浏览器测试通过（VMware 工具用替身）；真机验收未做，清单见[真机验收清单](WORKSTATION-VALIDATION.zh-CN.md)。

要补上的缺口：面板只能开关机，不能新建或删除虚拟机、改硬件、做快照，也没有放系统镜像的地方。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|027|新建虚拟机：向导依次选名称与系统、硬件、安装镜像，最后确认；删除已关机、未受保护的虚拟机|manage、vmx、httpapi、NewVM、VMDelete|Go 单元与接口测试、浏览器测试|
|028|系统镜像库：统一目录里的 `.iso` 文件，页面上传、列出、删除，新建和改配置时从中选择|images、httpapi、Images|Go 测试、浏览器上传与删除|
|029|改已有虚拟机配置：vCPU、内存、硬盘（新增、扩容、卸下）、光驱（新增、换镜像、卸下）、网卡（新增、改类型、卸下）；快照：创建、恢复、删除|manage、vmx、VMEdit、VMSnapshots|Go 测试、浏览器测试|

### 做法

vmrest 不能创建空白虚拟机，也没有快照接口，所以：

|功能|通道|
|---|---|
|新建|在虚拟机目录下建文件夹，用 `vmware-vdiskmanager` 建磁盘，面板自己写 `.vmx`，再经 vmrest `POST /api/vms/registration` 登记。任一步失败就删掉刚建的文件夹|
|删除|vmrest `DELETE /api/vms/{id}`|
|改配置|读写 `.vmx`；扩容用 `vmware-vdiskmanager -x`|
|快照|`vmrun listSnapshots / snapshot / revertToSnapshot / deleteSnapshot`，不用 shell|

虚拟机目录用 `-vm-dir`（`owohostctl config set vm-dir <路径>`）指定，没设置时不能新建，其余功能照常。镜像目录用 `-images`，默认是数据目录下的 `images`。`-vdiskmanager` 默认取 Workstation 安装目录里的程序。只在连接 VMware、已设置密码时启用；模拟来源下镜像库可用，其余操作返回“不支持”。

### 规则

|对象|规则|
|---|---|
|删除|只限已关机；受保护的虚拟机不能从面板删除；必须输入名称。还有链接克隆在用它的磁盘时拒绝，返回 `hasClones` 和克隆的名称，见[克隆与登记](#克隆与登记)|
|改配置|只限已关机，一次提交的所有更改要么全部生效要么都不生效；受保护的虚拟机要输入名称；写入前把原文件留为 `.vmx.owohost.bak`。按文件里 `.encoding` 一行写明的编码读写；不认识的编码，或该编码写不出的内容，返回 `vmxEncoding` 并拒绝修改|
|硬盘|卸下只是从虚拟机上拿掉，磁盘文件留在宿主机；扩容只增不减，客户机里的分区要自己扩；有快照的磁盘不能扩容，面板会先提示。扩容和其他磁盘操作一样在后台执行，见[维护](#虚拟网络与维护)；同一次提交的其他更改在扩容结束后写入|
|快照|运行或已关机时才能创建和恢复；名称不能为空、不超过 60 字、不以 `-` 开头、不含 `/` 和 `\`、不重名；已有的快照若含这两个符号，操作会被拒绝（`snapshotPath`），因为 `vmrun` 把名称当成路径，可能动到别的快照；链接克隆还要用的快照不能删除（`hasClones`）；恢复和删除时受保护的虚拟机要输入名称；创建、恢复、删除在后台执行：接口核对后返回 202，页面轮询进度，结果写入操作记录；运行中的快照要写内存，实测 8 GiB 用了约 12 分钟，单次上限 1 小时；删除期间列表保留该快照直到合并结束；面板重启后进度不保留|
|镜像|只收 `.iso`，名称不能含路径符号，不覆盖同名文件，上限 20 GiB；先写临时文件再改名，中断不留残片，面板停止时断掉的上传在下次启动时清掉；有虚拟机正在挂载时不能删除|
|并发|与电源操作共用“每台虚拟机同时只做一件事”，重复请求返回 409|
|记录|创建、删除、改配置、快照、镜像上传与删除都写入操作记录，记录项多了“详情”（快照或镜像名、更改类型）|

Windows 11 有单独的流程，见[Windows 11 自动安装](#windows-11-自动安装fr-080)。其他系统的固件可选 BIOS 或 UEFI。

### 接口

都需要登录，写请求受跨站保护。错误沿用 `{"error":"代码"}`。

|接口|作用|
|---|---|
|`GET /api/v1/manage`|是否可管理、虚拟机目录、镜像目录、可选系统和数值上限|
|`POST /api/v1/vms`|新建，请求体 `name, guest, firmware, cpu, memoryMiB, diskGiB, network, image`，返回 `id`|
|`DELETE /api/v1/vms/{id}`|删除，请求体 `{"confirm":"名称"}`。还有链接克隆依赖它时返回 409 `{"error":"hasClones","clones":[名称]}`；删除快照也一样|
|`GET`、`POST /api/v1/vms/{id}/config`|读取硬件；提交 `{"confirm","changes":[{op,…}]}`；含磁盘扩容时返回 202，进度见 `…/maintenance`|
|`GET`、`POST /api/v1/vms/{id}/snapshots`、`…/snapshots/revert`、`…/snapshots/delete`|快照列表（带层级和最近一次任务）、创建、恢复、删除；后三个返回 202|
|`GET /api/v1/images`、`PUT`、`DELETE /api/v1/images/{名称}`|镜像库，列表带所在磁盘容量；`PUT` 直接以文件内容作为请求体。同时最多 3 个上传（429 `tooManyUploads`）；磁盘放不下这个文件和正在上传的其余部分时，一开始就拒绝（507 `noSpace`）；60 秒没有新数据就结束，并删掉没传完的文件（400 `stalled`）|

### 页面

“虚拟化”下新增“系统镜像”。虚拟机清单右上角是“新建虚拟机”，进入 `/vms/new`；详情页加“硬件配置”（附“编辑配置”，进入 `/vms/{id}/edit`）、“快照”和页底的“删除虚拟机”。编辑页先在页面上暂存更改，底部显示待应用数量，点“应用更改”后列出全部更改让你确认。

### 限制与待验

- Windows 上已验证（见真机验收文件）：`vmrest DELETE` 会删虚拟机文件，但留下 `.vmxf` 和面板的 `.vmx` 备份，所以面板在删除后清理这两类文件，文件夹空了才删；`showTree` 用制表符缩进；vmrest 立即读到改过的配置。Linux 上尚未验证。
- 恢复到“运行中创建的快照”后，虚拟机是已挂起状态。
- Workstation 图形界面里打开着某台虚拟机时，从面板改它的配置可能被界面覆盖；无桌面的 Linux 宿主机没有这个问题。
- 面板用户需要对虚拟机目录和镜像目录有读写权限。

## v0.5：设置、终端与扩展管理

状态：FR-030 至 FR-039 已实现（FR-036 不含“移出清单”，见下），Go 与浏览器测试通过。2026-12-13 在 Windows 开发机的测试虚拟机上做了真机验收，结果见[清单](WORKSTATION-VALIDATION.zh-CN.md#v05-终端密钥与扩展管理)；Debian 上也验收过终端、SSH、克隆和虚拟网络（见清单）；Linux 上 vmrest 不能改端口转发。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|030|设置页：通知渠道和邮件设置从告警页移入（改管理员密码已随 FR-059 删除）|auth、httpapi、Settings|接口测试（限速、撤销会话、原子写入）、浏览器测试|
|031|更新页：“立即检查”显示进行中和结果，限频时说明还要等几秒；装好后先提示并倒计时，再重启、要求重新登录|update、httpapi、Update|Go 测试、`update.mjs`|
|032|命令行手册：`owohostctl` 与 `owohost` 的全部命令、示例、平台与权限；`help` 和页面读同一份命令表|ctl、httpapi、CLIGuide|命令表覆盖测试、浏览器测试|
|033|宿主机终端：Linux PTY、Windows ConPTY，网页按 ANSI 显示颜色，可改尺寸、最多 4 个标签|pty、terminal、httpapi、Terminal|两平台 PTY 测试、浏览器测试|
|034|连接：本机其他 shell 或自定义程序；SSH 到任意主机，首次连接核对主机指纹|sshconn、terminal|进程内 SSH 服务器测试|
|035|SSH 密钥：查看、添加、删除本机 `authorized_keys`；生成密钥对，私钥加密保存供连接使用|sshkeys、httpapi|解析与写回测试、浏览器测试|
|036|克隆（完整、链接）、改显示名、登记已有 `.vmx`、暂停与继续|manage、vmware、power|替身测试、测试虚拟机实测|
|037|更多硬件与高级选项：USB、声卡、显示、嵌套虚拟化、IOMMU、安全启动、启动选项、磁盘控制器与类型、网卡型号、自定义 VMnet、静态 MAC、共享文件夹|vmx、manage、VMEdit|白名单测试、浏览器测试|
|038|客户机系统表扩充到 Windows 11 与 Server 2022/2025 等；上传的 ISO 自动识别系统并预选|manage、images、NewVM|构造 ISO 测试|
|039|虚拟网络（VMnet、NAT 端口转发、MAC 查 IP）与维护（升级兼容性、安装 Tools、整理和压缩磁盘）|vmware、manage、Networks|模拟器测试、测试虚拟机实测|

### 威胁模型变化

终端让面板从“能关机”变成“能在局域网执行任意命令”。所以：

|规则|做法|
|---|---|
|默认关闭|用 `-terminal` 启动（`owohostctl config set terminal on`）才注册终端、连接和密钥接口；否则接口不存在，导航不显示|
|再次输入密码|打开终端、存 SSH 连接、改 `authorized_keys`、生成或下载私钥前要再输一次自己的密码，5 分钟内有效；输错计入登录限速|
|会话回收|退出登录、会话失效或不再是超级管理员时，几秒内关闭该会话的全部终端；每个会话最多 4 个终端，30 分钟无输入断开。浏览器断线时终端马上结束，程序不读输入、或有后台程序还占着终端时也一样（那个后台程序和以前一样继续运行）。最多有 1 MiB 输入排队等程序读取；排满后 30 秒一点都没读，终端结束（`inputFull`）。几个终端一起关闭，最多等 5 秒，其中一个不回应时不耽误别的；SSH 终端先断开连接，再结束远端的 shell|
|记录|打开、关闭、连到哪、时长、结果写入操作记录；不记录终端内容、密码和私钥|
|跨站|WebSocket 升级是 GET 请求，标准库跨站保护不管它，所以服务端单独核对 Origin|
|权限|终端以面板的运行用户执行。Linux 服务带 `NoNewPrivileges`，终端里用不了 `sudo`，这是有意的|
|进程|`KillMode=process` 下面板退出不会结束子进程，所以每个终端是独立进程组，结束时先发 SIGHUP，再强制结束|

发布前照旧跑 `govulncheck` 和 `npm audit`，另加上表每一条的测试。

### 依赖取舍

|用途|选择|理由|
|---|---|---|
|WebSocket|`github.com/coder/websocket`|无其他依赖；只在终端适配器内使用|
|SSH|`golang.org/x/crypto/ssh`|Go 官方扩展库；只在 sshconn、sshkeys 内使用|
|PTY|已有的 `golang.org/x/sys`|两平台都只需几个系统调用，不再加库|
|终端渲染|`@xterm/xterm`、`@xterm/addon-fit`|完整的 ANSI、光标和全屏程序支持，自己写不划算|

### 更新后的重启

装好后面板不再立即重启，而是 10 秒后重启，页面在这段时间显示提示和倒计时，可点“立即重启”（`POST /api/v1/update/restart`）。会话只在内存里，重启后需要重新登录；页面在检测到新版本后说明这一点，再进入登录页。由系统服务安装时，重启时间由服务决定，页面提示相同。

“立即检查”在 15 秒内重复点击时返回 `throttled` 和剩余秒数，页面据此倒计时。

### 接口

都需要登录；写请求受跨站保护。终端、连接和密钥的接口只在开启终端时存在，写操作和打开终端要先 `POST /api/v1/elevate`。

|接口|作用|
|---|---|
|`GET /api/v1/settings`|是否开启终端|
|`POST /api/v1/elevate`|`{"password"}`，之后 5 分钟内敏感操作不再询问|
|`GET /api/v1/cli`|命令行手册|
|`GET /api/v1/terminal/targets`|本机检测到的 shell 和已保存的连接|
|`POST /api/v1/terminal/sessions`|`{"target","cols","rows","password?","passphrase?","trust?"}`，返回 `id`；首次连接的主机返回 409 `unknownHost` 和指纹，确认后带 `trust` 重发|
|`GET /api/v1/terminal/sessions/{id}/io`|WebSocket；二进制帧是终端数据，文本帧 `{"type":"resize","cols","rows"}`；关闭原因为 `exited`、`idle`、`signedOut`、`closed`、`inputFull`|
|`POST`、`PUT`、`DELETE /api/v1/connections[/{id}]`|已保存的连接|
|`GET`、`POST /api/v1/keys`、`DELETE /api/v1/keys/{id}`|密钥对；生成时可要求加入 authorized_keys 和下载一次私钥|
|`POST /api/v1/keys/authorized`、`…/authorized/remove`|`{"version","line"}`、`{"version","fingerprint"}`；`version` 不符说明文件被别处改过，返回 409|

### 主机上的密钥（FR-073）

`GET /api/v1/keys` 另返回 `hostKeyDir` 和 `hostKeys`（`id`、`name`、`type`、`fingerprint`、`publicKey`、`encrypted`）。

|项目|做法|
|---|---|
|来源|面板运行用户的 `~/.ssh`（`authorized_keys` 所在目录）。能解析的私钥文件都列出，不看文件名；超过 64 KiB 的不读|
|引用|连接的 `keyId` 记 `host:<文件名>`，连接时现读，文件换了或删了随之变化。只接受目录内的文件名|
|只读|面板不复制、不修改、不删除这些文件；接口只返回公钥和指纹|
|口令|加密的私钥在连接时输一次：请求带 `passphrase`，缺少时返回 `passphraseRequired`，不对时返回 `badPassphrase`。只用来解锁，不保存、不记录，不发给对方主机|
|旧格式|旧 PEM 格式的加密私钥旁边没有 `.pub` 时，类型和指纹为空，仍可使用|

取舍：不导入副本，避免多出一份私钥和两边不一致。能用网页终端的人本来就能读这些文件、直接运行 `ssh`，所以没有新增权限。不读 `ssh-agent`、PuTTY 的 `.ppk` 和 `~/.ssh/config`。
|`POST`、`GET /api/v1/vms/{id}/clone`|`{"name","linked","snapshot"}` 返回 202；`GET` 返回最近一次克隆的进度|
|`POST /api/v1/vms/register`|`{"path"}`|
|`POST /api/v1/vms/{id}/config`|新增更改 `rename`（`name`）、`option`（`slot` 为选项、`type` 为值）、`nicModel`、`nicVMnet`、`nicMAC`；`addDisk` 可带 `type` 总线。`GET` 多返回 `options`、`optionTable`、`buses`、`nicModels`|
|`POST`、`GET /api/v1/vms/{id}/maintenance`|`{"action":"upgrade"\|"installTools"\|"defragment"\|"shrink","confirm"}`，后两个返回 202。`GET` 返回最近一次磁盘操作 `{"task":{"action","running","error"}}`，`action` 为 `defragment`、`shrink` 或 `growDisk`；没有时为 `null`|
|`GET /api/v1/networks`、`PUT`、`DELETE /api/v1/networks/{vmnet}/forwards/{tcp\|udp}/{port}`|虚拟网络与端口转发；`PUT` 请求体 `{"guestIp","guestPort","desc","replace"}`；该端口已有转发而没有带 `replace` 时返回 409 `exists`|

### 监听地址与 vmrest 账号

两项都在“设置”页，要“系统”板块的管理权限，修改前要再输一次自己的密码。

监听地址：可同时选 1 到 4 个本机或私有局域网地址（RFC 1918、IPv6 ULA，FR-076）；公网地址和“全部地址”在任何地方都不接受，包括命令行。改之前先试着绑定新地址；选择写入数据目录的 `listen.json`，并记下当时的 `-listen` 值，命令行的值一变它就作废（`owohostctl config set listen|port` 先接过正在使用的地址和端口，只改指定的那一项，再删掉它；试用期内则拒绝，并说明到什么时候）。面板重启到新地址后处于试用期：90 秒内在新地址上登录并点“保留”才生效，否则换回原来的地址再重启。打不开的选定地址每 5 秒重试一次；一个都打不开时先用 `-listen`，能打开后自动换回。自签证书缺少新地址时重新生成，密钥不变。

vmrest 账号：可以“创建新账号”或“使用已有账号”。创建时面板在伪终端里运行 `vmrest -C` 并回答提问；`vmrest -C` 总是改写运行者自己的 `vmrest.cfg`（Linux 为 `~/.vmrestCfg`）且不询问，所以已有账号时页面先确认。账号保存到数据目录的 `vmrest.json`（Windows 用 DPAPI 加密，Linux 为 0600），命令行或环境变量里的账号一变它就作废；`owohostctl vmrest-setup` 和 `config set vmrest-user|vmrest-password` 会删掉它，以最后设置的账号为准。创建后重启 vmrest 才生效：Linux 上只结束 `owohost-vmrest.service` 里的进程，由 systemd 拉起；Windows 上只在 vmrest 由 `owohostctl` 管理时结束它；其他情况提示手动重启。

取舍：网页设置的密码只能放在面板数据目录里，不像 `/etc/owohost/env` 那样只有 root 能读；开启网页终端时从终端里也能读到。运行面板的用户本来就能直接控制这些虚拟机。面板自己不存登录密码，登录用这台主机的账户（FR-059）。

接口：`GET`、`POST /api/v1/settings/listen`，`POST …/listen/confirm`、`…/listen/revert`；`GET`、`POST /api/v1/settings/vmrest`（`{"action":"create"|"use","username","password","overwrite"}`，密码从不返回）。

### 虚拟机名称与保护

改名只改 `.vmx` 的 `displayName`，与 Workstation 的“重命名”一样，文件夹和文件名不变。所以清单名称改为优先取 `displayName`，读不到时仍取配置文件名（修订 FR-002）。受保护的虚拟机按名称指定，因此显示名和文件名任一匹配就算受保护：改了显示名的生产机仍受保护。受保护的虚拟机不能改名，任何虚拟机也不能改成受保护的名称。确认框要求输入的是显示名。

### 克隆与登记

缺少 `~/.vmware/inventory.vmls` 时，vmrest 不能登记虚拟机，例如 Linux 宿主机上从没打开过 Workstation 界面。这时面板写入一个空清单再试一次；已有的清单从不改动。

|操作|规则|
|---|---|
|克隆|只从已关机的虚拟机克隆；`vmrun clone` 到虚拟机目录下的新文件夹，链接克隆必须指定快照；后台执行，没有时限，页面轮询结果；同一个名称同时只能有一次新建或克隆；失败时删掉新文件夹；固定 MAC 改回自动生成（vmrun 会原样复制，两台同时开机会冲突）；成功后登记|
|登记|只接受虚拟机目录里已存在的 `.vmx`，已在清单里的返回 `exists`|

链接克隆一直在用源虚拟机的磁盘，所以删除源虚拟机或快照前会先找它们。依据有两处：源虚拟机的 `.vmsd` 在每个快照下记着的克隆（`snapshotN.cloneM`），以及其他已登记虚拟机的磁盘，沿 `parentFileNameHint` 一层层找到上级磁盘。已经不存在的克隆不阻止删除；记着但读不到文件的会阻止。从较晚的快照做的克隆，也需要它之前的各个快照。既没登记、`.vmsd` 里也没有的克隆找不到。键名取自 Workstation 17 自己的程序库，还没有用真实的链接克隆验证过。

“移出清单（保留文件）”没有做：vmrest 只有连文件一起删除的接口。试过改写 Workstation 的 `inventory.vmls`，真机上 vmrest 重启后仍列出被移出的链接克隆（源虚拟机 `.vmsd` 里记着它），所以这一版去掉，需要时在 Workstation 界面里移除。

### 高级选项

编辑页的“高级选项”来自 `internal/vmx/options.go` 的声明式表：每个选项列出允许的值和每个值写入的 `.vmx` 键，接口只接受表里的选项和值。现有：固件、安全启动（只限 UEFI）、USB 控制器、声卡、嵌套虚拟化、性能计数器、虚拟 IOMMU、3D 加速、图形内存、开机画面停留、下次开机进入固件设置。网卡可改型号（e1000e、vmxnet3、e1000）、连到指定 VMnet、固定 MAC（只限 VMware 段 00:50:56:00–3F）；新硬盘可选 SCSI、SATA 或 NVMe。所有更改仍走原来的“只限关机、一次全部生效、留 `.owohost.bak`”。

### 虚拟网络与维护

“虚拟化 / 虚拟网络”读 vmrest 的 `/api/vmnet`，NAT 网络还读取并增删端口转发（宿主机端口 1–65535、客户机 IPv4、说明不超过 60 字），每次改动写入操作记录。端口已有转发时，先问过才替换。创建或删除 VMnet 仍在 Workstation 的虚拟网络编辑器里做。

详情页“维护”：升级硬件兼容性（关机，不可降回，先留 `.vmx` 备份）、安装 VMware Tools（运行中；安装光盘一进光驱就返回，因为 `vmrun installTools` 本身会一直等到有人在客户机里装完。装完后 VMware 会把原来的光盘换回）、整理磁盘碎片（关机）、压缩磁盘（关机且无快照）。不可逆的两项先确认，受保护的虚拟机还要输入名称。

磁盘很大时，整理、压缩、扩容和克隆可能要几小时。它们在后台执行，没有时限，期间占住这台虚拟机，结果写入操作记录。面板停止时，Linux 上工具会继续做完（`KillMode=process`，输出写到文件而不是面板）；Windows 上只重启面板时也会继续，守护程序退出时则一起结束，与快照相同。新启动的面板不知道这项操作：页面上看不到，也不再占住虚拟机（VMware 自己的磁盘锁仍然有效），后续步骤也不会做，即扩容之后的其他更改，以及登记已完成的克隆；这时请手动登记。

### 客户机系统与镜像识别

向导的系统表在 `internal/manage/guests.go`，取值已在 Workstation 17.6 的程序里核对。选系统时带出它常用的固件。镜像库读取 ISO 9660 卷标（第 16 扇区起的主卷描述符），再结合文件名猜系统；微软的 Windows 镜像卷标（如 `CCCOMA_X64FRE…`）不区分版本，只能看出是 Windows。Windows 11 见 [FR-080](#windows-11-自动安装fr-080)。

## 硬盘监控与选盘创建

状态：已实现，Go 与浏览器测试通过（Windows 开发机）；Linux 上未在真机验收。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|040|概览列出每块已挂载的本地硬盘：设备、文件系统、容量、读写速度；满 90% 照旧告警|host、monitor、Overview|速率计算单元测试、浏览器截图|
|041|新建和克隆时选择放在哪块硬盘；设置页可改每块盘的虚拟机文件夹|places、manage、httpapi、NewVM、Settings|places 与 manage 单元测试、浏览器测试|

硬盘每 5 秒采样。同一设备挂载多处只列一次；Linux 的回环盘（snap 等）和 squashfs 不算硬盘。读写速度是两次采样间系统计数器之差。网络盘不算本地硬盘；`-vm-dir` 所在的网络盘除外，它单独列为一块盘，能写入时就是默认位置。

每块盘一个虚拟机文件夹，依次取：设置页指定的、`-vm-dir`（在这块盘上时）、这块盘上已登记虚拟机最常用的父目录、`<盘>/OwOHost`（首次新建时创建）。面板用户不能在其中建文件夹的盘标为不可写。浏览器只传盘符或挂载点，不传路径；只有设置页的指定（只许超级管理员，要再输一次密码，且必须在该盘上）能加入新路径；其他账户只能看，保存在数据目录的 `places.json`。默认选 `-vm-dir` 所在盘，否则第一块可写的盘；克隆默认放在源虚拟机所在的盘。登记已有 `.vmx` 时，任一盘的文件夹内都可以；Linux 上这个文件必须属于运行面板的用户，它所在的文件夹属于该用户或 root，否则回 409 `notOwned`。所以不设 `-vm-dir` 也能新建（修订 v0.4 的“没设置时不能新建”）。

接口：`GET /api/v1/places`；`PUT /api/v1/places`（`{"volume","dir"}`，`dir` 为空恢复默认）；`POST /api/v1/vms` 和 `…/clone` 多一个可选的 `location`。

## v0.7：主机访问（WireGuard、账户与 SSH）

状态：已实现，Go 与浏览器测试通过（系统命令用替身，页面用模拟接口）；Debian 真机验收未做，清单见[开发计划](PLAN.zh-CN.md#v07-开发计划)。只支持 Linux（systemd、OpenSSH、apt）。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|042|WireGuard：安装 `wireguard-tools`；新建、删除接口；添加、停用、启用、删除、轮换用户（对端），随时下载客户端配置和二维码；接口的启动、停止、重启、开机自启；改对外地址和端口；显示握手、在线和流量|hostadmin、agent、httpapi、WireGuard|渲染与解析单元测试、替身命令测试、浏览器测试|
|043|主机账户：新建、删除用户；为任一普通用户（含面板用户）设置密码、管理登录公钥；新建、删除用户组，在组里加入、移出用户；逐个用户设置能否 SSH 登录和登录方式|hostadmin、agent、httpapi、Accounts|替身命令测试、`sshd -t` 失败回滚测试、浏览器测试|
|044|SSH 证书：建用户 CA；为用户签发证书，私钥必须设密码后才导出；列出、吊销|agent、httpapi、SSHCerts|证书用 CA 验证、无密码打不开私钥、吊销文件测试|
|045|接管手工配置的接口（含旧脚本 `wireguard-manager.sh` 的文件布局）和局域网网关模式：NAT 转发、IP 转发、SSH/RDP 防护；诊断、日志、修复；改动前自动备份|hostadmin、agent、WireGuard|解析与等价比较单元测试、替身命令测试、浏览器测试、生产机接管|

### 权限：root 辅助服务

面板以虚拟机用户运行，带 `NoNewPrivileges`，改不了 `/etc`。改为新增一个 root 服务 `owohost-admin`（`owohost admin-agent`），**默认不启用**，用 `sudo owohostctl admin on` 打开。

|规则|做法|
|---|---|
|通道|只监听 Unix 套接字 `/run/owohost-admin/agent.sock`，属于面板用户、权限 0600；每个连接再按 `SO_PEERCRED` 核对对方是面板用户或 root，否则直接断开|
|白名单|只有下面列出的操作，全部用固定参数调用系统程序，不经过 shell，不接受任意命令或路径；输入只在辅助服务里校验一次（它才是信任边界）|
|账户范围|只管 UID、GID 在 1000–59999 之间的普通用户和组；root、系统用户和 `sudo` 等系统组不能改，名字等同 root 的用户和组，不论编号，也不能新建或管理：`sudo`、`wheel`、`admin`、`docker`、`lxd`、`incus`、`incus-admin`、`libvirt`、`libvirtd`、`microk8s`、`disk`、`shadow`、`kmem`、`staff`（辅助服务里的 `rootGroups`）。其中只有 `sudo` 和 `wheel` 让成员成为超级管理员（FR-059）。面板自己的运行用户只能改密码和公钥，不能删除或改 SSH 登录方式，免得面板把自己锁在外面|
|面板一侧|接口都要登录并有相应权限（FR-060），写操作还要再次输入自己的密码（5 分钟内有效）；每次写操作记入操作记录，不含密码和私钥|
|等同 root 的账户|上面这些组的成员（主组或附加组都算）。设置密码、公钥、SSH 登录方式，签发证书和删除，都要在 `current` 里带上该账户的当前密码，由辅助服务自己用 `unix_chkpwd` 核对，因为能以这个账户登录就等于 root。拒绝时返回：`sudoPassword`（没带）、`sudoWrongPassword`、`sudoNoPassword`（账户没有密码，只能在宿主机上改）、`sudoLocked`（429：同一账户输错 5 次锁定 1 分钟）。查看公钥不受限。改密码不影响已有的 SSH 证书和公钥。证书签发时账户还不在这些组里、后来才加入的，“SSH 证书”页标为“待核对”，并提示吊销；旧版本签发的没有记录，也一样标出|
|串行|辅助服务同一时间只执行一个写操作。软件包任务（安装组件和 Cockpit、清理软件包）另算：彼此之间一次一个，其他修改不用等它们（FR-075）|
|限制|程序超时时连同子进程一起结束；输出最多读 64 MiB。停止时不再接新请求，等正在执行的修改做完，最多 80 秒（`KillMode=mixed`、`TimeoutStopSec=90`）|

威胁变化：面板被攻破时，攻击者能借这些操作建一个能 SSH 登录的用户，但拿不到 root（不能动系统组、root 和等同 root 的组，没有密码也动不了这些组里的账户）。这比网页终端（已是面板用户权限）多出的就是“新建用户”和“改 sshd”。所以它和终端一样默认关闭。

### WireGuard

只用 `wg`、`wg-quick` 和 systemd 的 `wg-quick@<接口>`。面板新建的接口，状态（含服务端私钥和预共享密钥）存在辅助服务的数据目录 `/var/lib/owohost-admin/wireguard/<接口>.json`（0600），`/etc/wireguard/<接口>.conf` 每次由它重新生成，所以停用的用户只留在状态里、不写进配置。手工写的接口只列出状态，可以启停，不能改用户。

|操作|规则|
|---|---|
|安装|走组件安装（FR-075）：有 `apt-get` 时安装 `wireguard-tools iptables qrencode`（不装推荐包）；没有 apt 时提示手动安装|
|新建接口|名称 1–15 位字母、数字和 `_.-`（wg-quick 也接受 `+` 和 `=`，但 systemd 会转义它们，`wg-quick@` 启动不了；已有的这类接口仍可管理）；服务端地址是 IPv4 主机地址带前缀（如 `10.8.0.1/24`，前缀 16–30），可再加一个 IPv6 地址（FR-076）；端口 1–65535，不和其他接口重复；对外地址写进客户端配置，从识别出的地址里选或自己填（FR-076）；客户端路由默认是本接口的网段，可填 `0.0.0.0/0` 走全部流量；可选 DNS。网段和这台主机其他网卡已连着的网段重叠时拒绝，返回 `networkTaken` 并写出是哪个网段（已经重叠的接口仍可启停、修改、删除）。建好后 `systemctl enable --now wg-quick@<接口>`|
|添加用户|名称不超过 40 字且不重名；地址自动取网段里下一个空闲地址，也可指定；可粘贴客户端自己生成的公钥，否则由服务端生成密钥对；服务端生成的私钥存在辅助服务的状态里（root 0600），之后可再次下载配置或显示二维码，每次都要再输自己的密码并留记录；新用户各有一把预共享密钥|
|停用、启用、删除用户|改状态后重新生成配置；接口在运行时用 `wg syncconf` 套用 `wg-quick strip` 的结果，已连接的其他用户不断线。这份结果临时写在 `/etc/wireguard` 里、用完即删：Ubuntu 26.04 起 AppArmor 只允许 `wg` 读这个目录。wg 不接受修改时，记录和文件都换回原样（`syncFailed`）|
|删除接口|先 `disable --now`，再删配置和状态|
|运行状态|`wg show <接口> dump`，只返回公钥、地址、最近握手和收发字节，私钥和预共享密钥不出辅助服务|

|轮换|换一对新密钥，地址不变，旧配置立即失效|
|改设置|对外地址、DNS、客户端路由只影响之后下载的客户端配置；改端口会重启接口并同步防护规则，路由器的端口转发要自己改。改 IPv6 网段也会重启接口，因为 `wg syncconf` 不设置地址；启动不了就换回原来的设置（`restartFailed`）|
|文件内容|各项输入先检查：密钥必须和 wg 输出的 base64 完全一致，DNS 和对外地址不能带 `%网卡`。生成文件时最后再查一次，任何一项带换行就不生成（`lineBreak`），否则多出的一行可能是以 root 运行的 `PostUp`|

暂不做：只有 IPv6 的接口、在网页里恢复备份（备份文件在 `/var/lib/owohost-admin/backups`，需要时在宿主机上手工恢复）。

### 局域网网关与接管（FR-045）

取代原来手工运行的 `wireguard-manager.sh`。新建接口时可选“局域网网关”，接管时自动识别：

|功能|做法|
|---|---|
|NAT 转发|`PostUp`/`PostDown` 用 iptables 放行 `FORWARD` 并对隧道网段做 `MASQUERADE` 到局域网网卡；网卡用 `ip route get <局域网网关>` 识别|
|IP 转发|写 `/etc/sysctl.d/99-wireguard.conf` 并 `sysctl -w net.ipv4.ip_forward=1`；有 IPv6 网段时先给局域网网卡设 `accept_ra=2`，再开启 IPv6 转发（FR-076）|
|SSH/RDP 防护|systemd 单元 `wg-home-firewall.service` 运行 `/usr/local/sbin/wg-home-firewall.sh`：链 `WG-HOME-GUARD` 只允许局域网和隧道网段访问 SSH、RDP 端口，并放行 WireGuard 的 UDP 端口。沿用旧脚本的名称，接管时不中断；之后由面板改写|
|诊断|IP 转发、UDP 端口放行规则、防护链、端口是否在监听、对外地址能否解析；附 `journalctl -u wg-quick@<接口>` 最近 80 行|
|修复|重新开启 IP 转发、写防护规则、`enable` 并重启接口|
|备份|每次改写配置前把原文件复制到 `/var/lib/owohost-admin/backups/`，每个接口保留最近 20 份；接管时另打一个完整的 tar 包|

接管手工配置的接口：

1. 预览（只读）：解析 `/etc/wireguard/<接口>.conf`。`Address`、`ListenPort`、`PrivateKey` 之外的接口设置（`PostUp`、`PostDown`、`MTU`、`DNS` 等）原样保留，`#` 后面的注释不算，wg-quick 也不读。用户名取 `# client:名称` 注释。有 `SaveConfig = true`、多于一个 IPv4 或 IPv6 地址、用户的 `AllowedIPs` 不是一个 IPv4 主机加最多一个 IPv6 主机、用户的公钥不对时拒绝接管并说明原因。
2. 旧脚本的文件：读 `/etc/wireguard/home-manager.env`（局域网网段、网关、SSH/RDP 端口、对外地址）和 `/root/wireguard-clients/`：`<名称>.conf` 里的客户端私钥、DNS 和路由导入后可以再次下载；`<名称>.disabled.peer` 导入为停用的用户。
3. 页面预填对外地址、DNS、客户端路由，确认后接管。
4. 写入前比较新旧配置的实际效果（接口设置和每个用户的公钥、预共享密钥、地址），不完全相同就不写。相同时只换文件并 `wg syncconf`，已连接的客户端不断线。
5. 接管后旧脚本不再需要；面板记下自己写入的内容，文件被别处改过时停止修改并要求重新接管。重新接管同样先预览再确认：以文件里的设置和用户为准，仍在文件里的用户保留面板记录的名称、私钥和状态；停用的用户也保留，除非地址已分给别人（预览会列出）；动手前先打包备份面板的记录和 `/etc/wireguard`。`/root/wireguard-clients/` 和 `home-manager.env` 留在原处作为备份，不再读取。

### 账户与 SSH 登录

|操作|通道与规则|
|---|---|
|新建用户|`useradd --create-home --user-group --shell /bin/bash [--groups …]`；名称 `^[a-z_][a-z0-9_-]{0,31}$`；可选密码 10–128 字，经 `chpasswd` 的标准输入传入；可同时设 SSH 登录方式。`/home` 里已有同名文件夹时先拒绝（409 `homeExists`），带上 `keepHome` 才接着用：以前那个用户留在里面的公钥能登录成新用户|
|删除用户|输入名称确认；`userdel`，可选一并删除主目录；同时吊销此用户的全部证书并移除 SSH 设置（否则以后同名的新用户会继承）|
|设置密码|10–128 字，经 `chpasswd` 的标准输入传入；SSH 连接不断开，面板里的会话 15 秒内结束（FR-085）|
|登录公钥|整体替换 `<主目录>/.ssh/authorized_keys`。每个非空、非 `#` 的行必须是一把公钥（可带选项），最多 100 把；不合格时指出行号，什么也不写。读写都用 `runuser -u <用户> --` 以该用户身份执行（`dd` 读取，最多 64 KiB，也不会卡在管道上，否则返回 `keysTooLarge`；`test -d` 主目录，没有时说明“没有主目录”；`mkdir -p -m 700`、`rm -f` 后用 `dd conv=excl` 写旁边的临时文件、`chmod 600`、`mv -f` 换上），用户在主目录里放的链接因此碰不到别人的文件|
|用户组|`groupadd`、`groupdel`、`gpasswd -a/-d`；有用户把它当主组时 `groupdel` 会拒绝，原样提示|

每个用户的 SSH 登录方式：沿用系统设置、禁止 SSH、只用密钥、只用密码、密钥或密码、密钥加密码（两步都要）。证书登录算“密钥”。

做法：辅助服务把设置写成 `/etc/ssh/sshd_config.d/10-owohost.conf`：禁止的用户放进一行 `DenyUsers`，其他用户各一段 `Match User`（`PasswordAuthentication`、`KbdInteractiveAuthentication`、`PubkeyAuthentication`、`AuthenticationMethods`），文件末尾 `Match all` 结束，免得 sshd 把主配置后面的行也算进最后一段。主配置没有 `Include /etc/ssh/sshd_config.d/*.conf` 时拒绝修改并说明。每次修改：

1. 写新文件，运行 `sshd -t`；不通过就换回原文件，返回 sshd 的原话。
2. 对每个设置过的用户运行 `sshd -T -C user=…`，核对实际生效的方式；主配置里更早的 `Match` 抢先时同样换回并说明。
3. `systemctl reload ssh`（没有 `ssh` 单元时用 `sshd`）。reload 不断开已建立的连接。

用户只有在设了密码时“只用密码”才有意义，页面在没有密码的用户上提示。面板不阻止禁止你自己正在用的账户：确认框里写明后果。

### SSH 证书

|项|规则|
|---|---|
|CA|Ed25519，私钥在 `/var/lib/owohost-admin/user_ca`（root 0600），永不离开辅助服务；公钥写到 `/etc/ssh/owohost_user_ca.pub`，sshd 设置里加 `TrustedUserCAKeys` 和 `RevokedKeys /etc/ssh/owohost_revoked_keys`（文件总是先建好：它不存在时 sshd 会拒绝所有公钥登录）|
|签发|只给普通用户签；用户名就是唯一的 principal；有效期 1–365 天，生效时间提前 5 分钟以容忍时钟误差；带常用的 pty、转发权限；KeyId 为 `owohost:<用户>:<序号>`|
|导出|每次签发新生成 Ed25519 密钥对，私钥**必须**用 10–128 字的密码加密（OpenSSH 格式）后才返回；私钥、公钥和证书只在这一次返回，辅助服务不保留私钥（与 WireGuard 不同：SSH 私钥能直接登录宿主机）|
|吊销|吊销后把该证书的公钥写进 `RevokedKeys`，sshd 每次认证都读这个文件，不需要重启；删除用户时吊销其全部证书|
|记录|序号、用户、指纹、有效期、是否吊销存于 `/var/lib/owohost-admin/certs.json`|

### 接口

都需要登录，写请求受跨站保护并要再次输入密码。面板把 `/api/v1/admin/…` 转给辅助服务的 `/v1/…`；辅助服务没启用时返回 503 `agentOff`。错误沿用 `{"error":"代码"}`，系统程序失败时多一个 `detail`（程序输出的最后几行，不含输入的密码）。

|接口|作用|
|---|---|
|`GET /api/v1/admin`|平台是否支持、辅助服务是否在运行|
|辅助服务 `GET /v1/smbios`|面板自己读不到固件表时调用，只读；返回解析后的主板、BIOS、处理器和内存条，不经 `/api/v1/admin` 转发|
|`GET /api/v1/admin/wireguard`|是否安装、版本、接口、用户和运行状态|
|`POST /api/v1/admin/components/wireguard/install`|安装（FR-075 的组件安装，动作 `componentInstall`）|
|`POST …/wireguard/interfaces`、`DELETE …/interfaces/{接口}`|`{"name","address","listenPort","endpoint","dns","routes","gateway"}`；`gateway` 为 `{"lanCidr","lanGateway","guardPorts"}`，可省略|
|`POST …/interfaces/{接口}/service`|`{"action":"start"\|"stop"\|"restart"\|"enable"\|"disable"}`|
|`POST …/interfaces/{接口}/peers`|`{"name","address?","publicKey?"}`，返回用户和一次性的 `config`|
|`PUT`、`DELETE …/interfaces/{接口}/peers/{id}`|`{"disabled"}`；删除|
|`POST …/peers/{id}/config`、`…/peers/{id}/rotate`|下载配置（附二维码 SVG）；轮换密钥。都算修改，要再次输入密码并记录|
|`PUT …/interfaces/{接口}`|`{"endpoint","listenPort","dns","routes"}`|
|`GET`、`POST …/interfaces/{接口}/adopt`|接管预览；接管 `{"endpoint","dns","routes"}`|
|`GET …/interfaces/{接口}/diagnose`、`POST …/repair`|诊断与日志；修复|
|`GET /api/v1/admin/accounts`|用户（UID、主目录、组、是否有密码、公钥数、SSH 方式、`sudo`、`privileged`：在等同 root 的组里）、组、sshd 状态|
|`POST …/accounts/users`、`DELETE …/users/{名称}`|`{"name","password?","groups","ssh","keepHome?"}`；`{"removeHome","current?"}`|
|`PUT …/users/{名称}/ssh`|`{"mode":"system"\|"deny"\|"key"\|"password"\|"any"\|"both","current?"}`|
|`PUT …/users/{名称}/password`|`{"password","current?"}`|
|`GET`、`PUT …/users/{名称}/keys`|公钥文件原文、版本号 `revision` 和每把公钥的类型、指纹、备注；`{"keys":"文件全文","current?","revision?"}`，文件已被别人改过时 409 `changed`|
|`POST …/accounts/groups`、`DELETE …/groups/{名称}`、`POST …/groups/{名称}/members`|`{"name"}`；`{"user","member":true\|false}`|
|`GET`、`POST /api/v1/admin/certs`|CA 与证书列表（`promoted`：证书仍有效，账户现在等同 root，而签发时还不是，或者没有记录）；签发 `{"user","days","passphrase","current?"}`，返回一次性的 `privateKey`、`publicKey`、`certificate`|
|`POST …/certs/ca`、`POST …/certs/{序号}/revoke`|建 CA；吊销。先写 sshd 读的吊销文件，成功后才记下，所以写失败时页面仍显示有效，可以再吊销一次；助手启动时再写一次，补上旧版本没写成的，没有证书记录时不动它|

### 页面

侧栏页面（FR-082 起分在“网络”和“账户与安全”两组）：主机账户（`/accounts`）、SSH 证书（`/ssh-certs`）、WireGuard（`/wireguard`）。只在 Linux 上、对有“主机访问”权限的账户出现；辅助服务没启用时页面给出 `sudo owohostctl admin on`。SSH 证书的私钥和 WireGuard 配置显示在结果卡片里，有下载和复制按钮；证书私钥关闭后不能再取，卡片上写明这一点。删除用户、删除接口、禁止 SSH 要确认；删除用户和接口要输入名称。主机账户的用户表在宽屏上每项一列，密码和公钥的修改按钮紧挨着各自的状态；区块窄于 70rem 时每个用户变成一张卡片。设置密码和管理公钥在对话框里完成。等同 root 的账户，这几个对话框和签发证书的表单里多一栏“当前密码”，其他账户没有。

## v0.8：防火墙

状态：已实现，Go 与浏览器测试通过（系统命令用替身）；Linux 和 Windows 上都没有真机验收。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|046|入站防火墙：放行、拒绝规则（协议、端口或范围、来源网段、备注、启用）；可选“默认拒绝”；每次修改先试用 90 秒，在面板上确认才保留，否则自动恢复；Linux 用面板自己的 nftables 表，Windows 用 Windows 防火墙|firewall、agent、httpapi、Firewall|渲染与校验单元测试、试用与回退测试、浏览器测试|

### 做法

|系统|通道|
|---|---|
|Linux|只管自己的表 `inet owohost`（入站链，优先级 `filter - 10`），一次 `nft -f` 整体替换，不碰 iptables、Docker、WireGuard 的规则。确认后的规则存为 `/var/lib/owohost-admin/firewall.nft`，由 `owohost-firewall.service` 开机加载，排在发行版的 `nftables.service` 之后，因为它的默认配置会清空全部规则。确认过规则、表却不见了时，`status.missing` 为真，页面给出重新加载的命令。检测到 ufw 或 firewalld 在运行时提示：它们的拒绝规则面板的放行改不了|
|Windows|Windows 防火墙里组名为 `OwO! Host` 的入站规则，每次删掉整组再按顺序重建（PowerShell `New-NetFirewallRule`）；“默认拒绝”对应三个配置文件的 `DefaultInboundAction`。规则由 Windows 自己保存。脚本以一行 ASCII 交给 PowerShell（UTF-8 脚本的 Base64），控制台代码页改不了备注，出错就停。防火墙被关闭的配置文件列在 `status.off`，页面会写出来|

规则语义两边一致：**拒绝优先于放行**（Windows 本来如此，nftables 里先写拒绝再写放行）；都不匹配时按默认策略。只管入站，虚拟机的桥接和 NAT 流量不经过这条链。

### 防止把自己锁在外面

|措施|做法|
|---|---|
|试用期|修改立即生效，但 90 秒内要在面板上点“保留”；能点到说明面板还能访问。超时、辅助服务重启或主动点“恢复”，都换回上一次确认的规则。试用期间不接受新的修改。防火墙有自己的锁，安装软件包等耗时操作不会推迟恢复；恢复失败时保留试用记录，每 15 秒再试一次。从磁盘读回的规则和请求一样要检查，试用记录损坏时换回已确认的规则|
|保留入口|默认拒绝时总是放行：已建立的连接、本机回环、ICMP（IPv6 邻居发现需要）、面板端口；Linux 另放行 sshd 的端口（`port` 和 `listenaddress` 里的端口）、面板管理的 WireGuard 端口和 DHCP、DHCPv6 客户端；Windows 另放行远程桌面 3389。页面列出这些保留规则，不能删除|
|拒绝规则|拒绝规则会盖过保留入口，所以拒绝面板端口或 SSH 端口且来源为任意时，页面先确认|

### Windows 管理员服务

面板在 Windows 上按用户安装、不需要管理员，改防火墙需要。`owohostctl admin on`（以管理员运行）把程序复制到 `%ProgramFiles%\OwOHost\owohost-admin.exe`（普通用户不能改写，避免借它提权），注册自动启动的系统服务 `OwOHostAdmin`，运行 `owohost-admin.exe admin-agent`。它在 Windows 上只提供防火墙。

通道仍是 Unix 套接字（Windows 10 1803 起支持），放在 `%ProgramData%\OwOHost\admin\` 下；目录的访问控制只给 SYSTEM、Administrators 和安装时的面板用户。Windows 没有对端凭据，靠这份访问控制。任何用户都能在 `%ProgramData%` 里建文件夹，所以辅助服务和 `owohostctl` 创建 `OwOHost`、`admin`、`admin-state` 时就带上访问控制；已有的只在它是真正的文件夹、所有者是 SYSTEM 或 Administrators 时才使用，否则停下并说明要检查和删除哪个文件夹。面板升级不会更新服务程序，需要再运行一次 `owohostctl admin on`。

### 接口

都需要登录和“主机访问”权限；修改、确认、恢复要再输自己的密码并记录。

|接口|作用|
|---|---|
|`GET /api/v1/admin/firewall`|后端、是否可用、其他防火墙、已确认的规则和它的版本号 `revision`、试用中的规则和剩余秒数、保留规则|
|`PUT /api/v1/admin/firewall`|`{"defaultInbound":"accept"\|"drop","rules":[{"id","action":"allow"\|"deny","protocol":"tcp"\|"udp"\|"any","ports","source","comment","enabled"}]}`，返回试用秒数；带上 `revision` 时，规则已被别人改过就回 409 `changed`|
|`POST …/firewall/confirm`、`…/firewall/revert`|保留；恢复|

`GET /api/v1/admin` 多返回 `features`：Linux 为 WireGuard、账户、证书、防火墙，Windows 只有防火墙。侧栏按它显示页面，新增“防火墙”（`/firewall`）。

## v0.9：端口转发与动态域名

状态：已实现，Go 与浏览器测试通过；Linux 上在三个网络命名空间之间做过真实转发。Windows、Debian 生产机和真实 Cloudflare 域名上还没有验收。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|047|端口转发：把宿主机的一个 TCP 或 UDP 端口转到局域网里另一台设备的端口。添加前检测两端；列表显示监听状态、转发状态和当前连接数，展开后显示累计流量、实时速率和每个连接|forward、httpapi、Forwards|真实套接字的单元测试、接口测试、浏览器测试、网络命名空间实测|
|048|动态域名：宿主机的公网地址变化时，自动更新 Cloudflare 上的 A 或 AAAA 记录|ddns、cloudflare、httpapi、DDNS|模拟 Cloudflare 的单元测试、接口测试、浏览器测试|

两页都在“网络”分组，Windows 和 Linux 都可用，不需要 `owohost-admin`。修改前要再输一次自己的密码，并写入操作记录。

### 端口转发

面板自己监听端口并中转数据，不写 iptables、nftables 或 netsh 规则。理由：不需要 root，两个系统行为一致，能直接得到每个连接的来源和流量。代价：

- 面板重启或升级时，经过它的连接会断开，客户端要重连；
- 目标设备看到的来源是宿主机，不是真正的访问者；
- Linux 上面板以普通用户运行，默认不能监听 1024 以下的端口。

它和“虚拟网络”里的 NAT 转发不同：那里由 VMware 转给 NAT 网络内的客户机，这里转给局域网里的任何设备（含桥接的虚拟机）。

|项|规则|
|---|---|
|监听地址|宿主机的回环、私有地址，或所有 IPv4 地址；默认是局域网地址。选“所有地址”时页面提示宿主机有公网地址就会对公网开放|
|目标地址|只接受私有地址（RFC 1918、IPv6 ULA）。拒绝宿主机自己的地址（否则可绕过只限来源的防护，或形成回环）、所在网段的网络地址和广播地址。每次连接前都重新检查：宿主机后来拿到了目标的地址，或规则文件被改过时，不再转发，状态写明原因，地址换走后自动恢复|
|检测监听端口|实际绑定一次再释放；另查系统的监听表，指出占用它的程序（面板看得到时）。和已有转发重叠也算占用。不通过就不能添加|
|检测目标端口|TCP 连接一次，最多 3 秒：能连上、被拒绝（没有服务在监听）、没有回应。后两种要确认“仍然添加”，因为目标可能只是还没开机。UDP 没有握手，只能发现明确的拒绝，其余标为“无法确认”|
|监听状态|监听中、失败（附原因，每 10 秒重试）、已停用|
|转发状态|取最近一次连接目标的结果。正常时不主动探测，免得在目标的日志里留下噪声；TCP 不通时每分钟重试，也可手动“重新检测”|
|流量|上行为访问者发往目标，下行为目标发回。累计值每分钟和退出时存入 `forward-stats.json`，重启后接着算，异常退出最多少算一分钟|
|上限|50 条转发；每条同时 512 个连接，其中同一个客户端地址最多 256 个，超出的直接关闭并计数。TCP 连接的一侧结束后，另一侧有数据就继续，2 分钟没有数据才断开；两侧都开着的连接可以一直不说话。UDP 按来源地址和端口算会话：2 分钟没有数据就结束；只发过一个包、已经得到回答的，15 秒后结束，因为很多程序每问一次就换一个端口。新的 UDP 客户端总能进来：名额满了，结束最久没有数据的那个；同一地址到了 256 个，结束它自己最久没有数据的那个|

规则存在数据目录的 `forwards.json`。宿主机防火墙和路由器仍要另外放行，页面上写明。

### 动态域名

参考自己的桌面程序 OwO! WinDeployer 的 Cloudflare DDNS，做了四处改动：

|环节|WinDeployer|本面板|理由|
|---|---|---|---|
|判断是否更新|和本地记下的上次地址比较|每次读 Cloudflare 上的实际值|别处改过的记录也能发现|
|接管已有记录|从记录列表里选|填名称，已有记录时显示现值并要求确认|避免误改正在用的网站|
|多条同名记录|更新选中的一条|拒绝|无法判断该改哪条|
|凭据|API 令牌或全局密钥|只收 API 令牌|全局密钥能控制整个账号|

公网地址依次从 `www.cloudflare.com/cdn-cgi/trace` 和 `api64.ipify.org` 读取，用固定的 IPv4 或 IPv6 连接，只接受公网单播地址。两处都读不到时不改记录。AAAA 用宿主机对外连接时的 IPv6 地址，它可能是系统的临时地址。

|项|规则|
|---|---|
|间隔|1、5、10、30、60 分钟，默认 5 分钟；可“立即检查”|
|更新|记录不存在就新建；存在时只改地址，不动代理开关、TTL 和备注。新建时仅 DNS 的 TTL 为 60 秒，经代理的为自动|
|停用、移除|只是不再更新，Cloudflare 上的记录保留。已有域名解析列表与已纳管记录表均按“域名、类型、记录地址、代理状态”分列对齐展示（带 Cloudflare 橙云/灰云图标，未开启代理但同 IP 存在其他已代理记录时标出“公网 IP 已暴露”警告），并支持多选批量接管、启用、停用和移除|
|失败|显示原因和 Cloudflare 的原话，5 分钟后（间隔更短时按间隔）再试；只在状态变化时写操作记录，不重复刷屏|
|令牌|权限为 Zone 的 Zone:Read 和 DNS:Edit，建议只授权用到的域名。保存前先读一次域名列表验证。存于 `ddns.json`（0600），Windows 上用 DPAPI 加密，Linux 上只靠文件权限；接口和日志从不返回它|

服务商通过 `ddns.Provider` 接口接入，以后加别家只写新的适配器。

### 接口

都需要登录；标 * 的还要再次输入密码。错误为 `{"error":"代码"}`，Cloudflare 的原话放在 `detail`。

|接口|作用|
|---|---|
|`GET /api/v1/forwards`|可选监听地址、全部转发及状态、流量、最近 100 个连接|
|`POST /api/v1/forwards/check` *|检测，不保存；返回 `{"listen","process","target"}`|
|`POST /api/v1/forwards` *|`{"name","protocol","listenIp","listenPort","targetIp","targetPort","force"}`；目标不通且没带 `force` 时返回 409|
|`PUT`、`DELETE /api/v1/forwards/{id}` *|`{"enabled"}`；删除|
|`POST /api/v1/forwards/{id}/probe`|重新检测目标|
|`GET /api/v1/ddns`|是否有令牌、间隔、公网地址、检查时间、全部记录|
|`PUT`、`DELETE /api/v1/ddns/token` *|`{"token"}`；移除令牌|
|`PUT /api/v1/ddns/interval` *|`{"minutes"}`|
| `GET /api/v1/ddns/zones` | 令牌能管理的域名 |
| `GET /api/v1/ddns/zones/{id}/records` | 所选域名下已有的 A 和 AAAA 记录 |
| `POST /api/v1/ddns/records` * | `{"zoneId","name","type","proxied","overwrite"}`；已有记录且没带 `overwrite` 时返回 409 和现值 |
|`PUT`、`DELETE /api/v1/ddns/records/{id}` *|`{"enabled"}`；移除|
|`POST /api/v1/ddns/check`|立即检查|

## v0.10：运维诊断、虚拟机资源与分类

状态：已实现，Go 与浏览器测试通过。2026-12-15 在本机（Ubuntu、Workstation 26）用临时虚拟机核对过内存、CPU 和占用空间，并读取过真实的系统日志和服务列表。硬盘健康、每台虚拟机的硬盘读写和网络包数需要 root 或运行中的虚拟网络，没有真机验收；Windows 全部没有验收。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|050|虚拟机资源：CPU、内存、硬盘读写、网络的当前值和 5 分钟趋势，以及占用空间按用途的构成；概览并排列出运行中的虚拟机，可按 CPU、内存、硬盘读写、网络或占用空间从高到低排序（没有采样的排最后）|vmstats、agent、VMUsage|单元测试、浏览器测试、本机真实虚拟机|
|051|硬盘健康（SMART）和温度，接入告警|diskhealth、agent、alert、Health|三类硬盘的样本测试、告警规则测试、浏览器测试|
|052|进程占用排行，只读|host、Processes|单元测试、浏览器测试|
|053|最近 7 天的系统严重错误，30 天内没有正常关机的次数|sysevents、agent、Health|单元测试、本机真实日志|
|054|系统服务的状态；名单内的服务可启动、停止、重启、看日志|services、agent、owohostctl、Processes|替身命令测试、浏览器测试|
|055|操作结果在右上角以气泡显示，自动消失|web/toast|六种屏幕尺寸的位置测试|
|056|虚拟机分类：新建、改名、删除，拖拽或菜单移动；列表行的“更多操作”菜单|groups、httpapi、VMMenu|单元测试、浏览器测试（鼠标与键盘）|
|057|硬盘详情：固件、接口、通电次数、读写量等全部计数，ATA 硬盘的完整 SMART 属性表，最近 10 次自检结果|diskhealth、agent、Health|ATA 与 NVMe 样本测试、浏览器测试（390 与 1280 宽度、axe）|

051 至 054 和 057 要“监控”板块的权限。除进程排行外都由特权服务读取，它的旧版本会返回 `agentOld`，页面提示再运行一次 `owohostctl admin on`。

### 虚拟机资源

都是宿主机视角，每 2 秒采样，保留 5 分钟。它取代原来只有 CPU 的 `/cpu` 接口（FR-019）。

|项|Linux|Windows|
|---|---|---|
|内存|`/proc/<pid>/statm` 的常驻内存|进程工作集|
|硬盘读写|`/proc/<pid>/io`。`vmware-vmx` 是 setuid 程序，只有 root 能读，所以经特权服务|`GetProcessIoCounters`，含非硬盘的读写|
|网络|vmnet 模块的 `/proc/vmnet/userif*`，按网卡 MAC 对应虚拟机。只有包数，没有字节数|没有按虚拟机的统计|
|占用空间|虚拟机文件夹内文件的实际占用，每分钟一次，分为虚拟硬盘、快照、内存文件和其他|同左，按文件大小|

虚拟机用过的内存不会自动还给宿主机，所以内存和空间的占比再高也不标红，只有 CPU 标。

宿主机和虚拟机的监控用三种方式区分：标签写明“宿主机”或“虚拟机 · 名称”，图标不同，虚拟机的曲线和进度条用紫色（`--vm`），宿主机保持品牌蓝。

### 硬盘健康

`smartctl -j` 只读要显示的部分（`-H -i -A -l selftest -l devstat`），不用 `-a`：有些 USB 硬盘盒读错误日志要一分钟。自检记录只有一页，读得快；只读取，不发起自检。休眠的硬盘不唤醒，沿用上次的值。每块最多等 15 秒，每 5 分钟一次。Windows 只用 `%ProgramFiles%\smartmontools\bin\smartctl.exe`，因为普通用户改不了那里。

|情况|告警|恢复|
|---|---|---|
|硬盘预报故障，或 NVMe 备用块低于下限|严重|不再预报|
|有读不出或无法修复的扇区、数据错误、写入量超过寿命|警告|全部消失|
|温度达到上限：机械 55 ℃，固态 70 ℃，NVMe 75 ℃|警告|低于上限 5 ℃|

已替换的扇区只在页面上说明，不告警。

卡片只放判断用的几个数；“详情”窗口列出硬盘报告的全部计数、ATA 硬盘的完整属性表（达到阈值的行标红，会预报故障的属性标“关键”）和最近 10 次自检。原始值用 smartctl 的读法，例如温度属性的 `36 (Min/Max 19/45)`。没有自检记录时，给出在宿主机上运行短自检的命令。特权服务比面板旧时没有这些字段，窗口只显示已有的部分。

### 系统错误

Linux 读 journald：严重级别、内核错误和全部错误分三次查询，免得一个反复失败的服务挤掉其他错误；同一来源、只有数字不同的消息合并成一条并计数。没有正常关机的判断依据是 journald 启动时“uncleanly shut down”的记录，按启动次数去重。Windows 读系统和应用程序日志的严重与错误级别，以及事件 6008。

### 系统服务

面板能看全部服务，但只能控制名单里的。名单存在特权服务的目录，只能在宿主机上用 `sudo owohostctl services add <服务>` 修改：面板被攻破时，攻击者不能自己扩大范围。`owohost` 开头的服务不能加入，其中 `owohost-guests` 一停就会关闭所有虚拟机。停止和重启要确认，每次操作写入操作记录。

### 消息气泡

成功的结果只显示在气泡里，5 秒后消失；失败显示 10 秒，同时留在出错的表单旁。进行中的状态留在原处。指针在气泡上移动或键盘聚焦时不消失。气泡跨页面保留，并显示在对话框之上。

位置按实际测量：在顶栏下方、可见区域右上角，跟随顶栏高度、页面缩放和屏幕键盘变化；窄于 650px 时占满宽度，避开刘海区域。最多同时 4 条。

### 虚拟机分类

分类只影响面板里的排列，不改虚拟机文件和 Workstation 的库，存在数据目录的 `groups.json`。一台虚拟机属于一个分类或“未分类”，最多 50 个分类。删除分类后里面的虚拟机回到未分类。触屏上没有拖拽，用“更多操作”里的“移动到分类”。

### 接口

都需要登录。

|接口|作用|
|---|---|
|`GET /api/v1/vms/usage`、`GET /api/v1/vms/{id}/usage`|全部虚拟机的最新值；一台的 5 分钟趋势|
|`GET /api/v1/host/drives`、`GET /api/v1/host/processes`|硬盘健康；CPU 和内存最高的进程|
|`GET /api/v1/admin/events`、`GET /api/v1/admin/services`|系统错误；服务列表|
|`POST /api/v1/admin/services/{名称}`、`GET …/logs`|`{"action":"start"\|"stop"\|"restart"}`，要再次输入密码；最近 100 行日志|
|`POST /api/v1/groups`、`PUT`、`DELETE /api/v1/groups/{id}`|`{"name"}`|
|`PUT /api/v1/vms/{id}/group`|`{"group":"分类 ID"}`，空为未分类|

## USB 设备与系统账户登录

计划见 [PLAN.md](PLAN.zh-CN.md#usb-设备与系统账户登录)。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|058|USB 设备接入、移除时在所有页面弹提示并写操作记录，可选推送到告警渠道；设备页列出 USB 存储，可挂载、卸载、安全弹出|devices、alert、admin-agent、httpapi、UsbStorage|单元测试（变化判断、盘的范围、挂载参数、占用进程）、浏览器测试；测试机上用 USB 存储验收|
|059|用宿主机的系统账户登录面板，删除单管理员密码|auth、admin-agent、httpapi、Login|登录、锁定、跨站、会话失效测试|
|060|权限组与放行名单：按板块授权，成员是系统用户或用户组|auth、httpapi、Access|接口权限覆盖测试、越权测试、浏览器测试|
|061|登录入口：入口路径以外一律 404|httpapi、ctl、Settings|入口与会话测试、升级测试|
|085|猜密码很慢，也猜不出别的：每个账户一次只核对一个密码，错 5 次以后每次输错都要 2 秒，不锁定任何人。密码不对时，面板至少过 1 秒才回答，不论账户是否存在。改了密码，这个账户以前的会话就结束|auth、sysauth、admin-agent、turns|两处的 `auth_test.go`：时间、不存在的名字、同时发来的多次猜测、密码标记|
|062|自定义监听端口，试用期内在新端口登录并保留才生效|httpapi、admin-agent、Listen|端口试用、超时退回与防火墙放行测试|

### USB 接入与移除（FR-058）

面板每 5 秒扫描一次 USB 总线（FR-008），和上一次能读到的清单比较。端口号加厂商、产品编号相同算同一个设备，所以同一个口换了另一个 U 盘也算一次移除加一次接入。面板启动后的第一份清单只记住、不提示；读不到清单的那一轮不算变化。

每个变化有一个编号，从面板启动时的毫秒数接着往上数，重启后不会和旧编号重叠。面板最多留最近 50 条。所有页面每 5 秒问一次 `GET /api/v1/devices/usb-changes?after=<编号>`：刚打开时 `after=0`，只拿最新编号，不提旧事；换页时接着上一页的编号，换页期间的变化也不会漏。一次拿到一条时说设备名，多条时只说接入几个、移除几个。

每次变化都写进操作记录（类别 `device`，来源显示“主机”）。设置页的告警渠道卡片里可以勾选“USB 设备接入或移除时，也发到告警渠道”，默认关闭，存在数据目录的 `notices.json`。这类消息没有“恢复”，渠道里标题是“OwO! Host 通知”，邮件主题带“通知”，告警历史里状态显示“通知”。

### USB 存储（FR-058）

只在 Linux 上提供，由特权服务完成。只认挂在 USB 端口上的盘：`/sys/block/<盘>` 的路径里要有 USB 设备（如 `2-1.4`），内置硬盘和 NVMe 不列出。文件系统类型和卷标取自 udev 的记录（`/run/udev/data`），挂载情况取自宿主机 PID 1 的挂载表，按设备号或来源设备对应（btrfs 用自己的设备号），因为特权服务自己在单独的挂载命名空间里（`PrivateTmp`）。

|操作|做法|
|---|---|
|挂载|`systemd-mount --no-ask-password --collect -o nosuid,nodev[,ro] /dev/<分区> /media/owohost/<卷标>`。由 systemd 挂载，挂载才会出现在宿主机上，而不是只在特权服务里。FAT、exFAT、NTFS 没有文件属主，挂载成面板用户所有（`uid`、`gid`、`umask=022`），虚拟机可以直接用。文件夹按卷标命名，非字母数字换成 `_`；已有内容时加 `-2`、`-3`|
|卸载|`systemd-umount` 每个挂载点，再删掉面板建的空文件夹。卸载失败时扫描 `/proc` 里打开的文件和工作目录，告诉用户是哪些程序在用（最多 5 个）|
|弹出|卸载全部分区，`sync`，向 `/sys/block/<盘>/device/delete` 写 1 断开设备，再向 `/sys/bus/usb/devices/<端口>/remove` 写 1 让端口断电。之后要重新插拔才能再用|

规则：

- 盘上任何一个挂载点不在 `/media/`、`/mnt/`、`/run/media/` 下（例如挂在 `/srv/vms` 的 USB 硬盘），整块盘标“系统在用”，所有操作都拒绝（`systemDisk`）。分区正被加密、LVM、RAID（`holders`）、交换空间，或跨多个设备且已挂载的 btrfs 使用时也一样；已导入的 ZFS 存储池识别不了。
- 只挂载 vfat、exfat、ntfs、ext2/3/4、xfs、btrfs、f2fs、iso9660、udf、hfsplus；加密分区和 LVM 成员只列出。
- 桌面已经自动挂载的分区照样显示，也能卸载。
- 三个操作都改动主机，和其他特权操作一样要再次输入密码，并写进操作记录。

Windows 上暂时只有接入、移除提醒；Windows 会自己挂载 U 盘，安全弹出要另写一套（`CM_Request_Device_Eject`），留待有 Windows 测试机时再做。

### 系统账户登录（FR-059）

单管理员密码整体删除：`owohost passwd`、`owohostctl passwd`、设置页的“修改密码”和“没有密码时只读”都没有了，升级后面板删掉旧的密码文件。`-listen auto` 总是监听默认路由所在的局域网地址。

能登录的账户（Linux）：

- 设了密码的 root；
- sudo 或 wheel 组的成员（主组或附加组都算），且这个组是系统组（GID 小于 1000）：Debian、Ubuntu 上后来自建的 wheel 组不算；
- 面板“访问控制”里放行的用户（FR-060）。

前两类是超级管理员，拥有面板全部权限，面板里不能降级：他们在宿主机上本来就能做任何事。密码已锁定（`!`、`*`）、为空、账户已过期、密码超过最长使用天数和宽限天数的，以及 UID 不是 0 也不在 1000–59999 之间的系统账户，都不能登录。Windows 上能登录的是 Administrators 组的成员和放行的用户，账户停用或锁定时不能登录。

**核对方式（M50 结论）。** Linux 上面板以普通用户运行，又开了 `NoNewPrivileges`，读不到 `/etc/shadow`，只能交给 root 辅助服务。比较过两种做法：

|做法|结论|
|---|---|
|辅助服务调用 `unix_chkpwd <用户> nonull`，密码以 NUL 结尾从标准输入传入|采用。这是 pam_unix 自己用的程序，系统支持的哈希（yescrypt、SHA-512 crypt）都能核对，不需要第三方依赖。以 root 运行时可以核对任何用户|
|Go 直接读 shadow 核对哈希|不采用。标准库没有 yescrypt（Debian 11、Ubuntu 22.04 起的默认），要引入第三方实现，还要自己跟上哈希算法的变化|

两种做法都只看本地账户，不经过其他 PAM 模块（如 LDAP、faillock）；锁定、过期由辅助服务读 shadow 判断，面板按来源地址限制失败次数，辅助服务按账户放慢（FR-085）。Windows 上任何进程都能用 `LogonUserW`（网络登录类型）核对本机账户，所以面板直接调用，不需要辅助服务；是否管理员看 `NetUserGetInfo` 的权限级别，用户组来自 `NetUserGetLocalGroups`。微软账户和 Windows Hello PIN 还没有在 Windows 机器上验证。

**辅助服务分两档。** Linux 上 `owohost-admin` 现在一直运行：`-access auth` 只提供登录相关的三个操作；`owohostctl admin on` 改为 `-access full`，再加上主机访问管理的各页。`admin off` 不再停掉服务，只退回 `auth`。安装、`owohostctl upgrade` 和面板里的在线更新都会让它换上新程序。它没有运行时，登录页提示在宿主机上运行 `sudo owohostctl doctor`，体检会发现并修复。

|接口（辅助服务）|用途|
|---|---|
|`POST /v1/auth/verify {"user","password"}`|核对密码，返回账户名、用户组和是否超级管理员；任何拒绝都是 401 `wrongPassword`，不透露用户是否存在。同一个名字一次只核对一个，按先后来；错 5 次以后（最后一次过去一分钟，或输对一次，就重新计），每次输错都要 2 秒，对方中途断开也一样。知道密码的人轮到就能进，别的账户不用等。没有对应账户的名字同样放慢（最多记 4096 个，真实账户总会记）|
|`GET /v1/auth/users/{name}`|不带密码地读一个账户，账户不在或已锁定时 404。它和 `verify` 都多返回一个 `mark`：由带盐的密码散列再算 SHA-256，取 16 位十六进制，改密码后就不同|
|`GET /v1/auth/directory`|能登录的用户和他们所在的组，供访问控制页选择，不带标记|

面板把标记和会话存在一起，每次复查时比对；标记不会送到浏览器，也不进日志。旧版辅助服务不带标记，会话照旧。Windows 上的标记是设置密码的时刻，由 `NetUserGetInfo` 给出的密码年龄算出（允许 2 秒取整误差，年龄为 0 当作不知道），还没有在 Windows 机器上验证。

面板连辅助服务的套接字时也核对对方：只信任 root（或面板自己的用户，测试时如此），别人冒充的“登录服务”连不上。

**会话。** 登录要填用户名和密码。会话记住账户，12 小时过期；每 15 秒重新读一次已登录的账户，被删除、锁定、移出 sudo 组或不再放行的，会话立即结束，改过密码的也一样；辅助服务暂时连不上时保持现状。会话只属于登录时的客户端地址（本机回环地址算同一个）：从别的地址带同一个 Cookie 来，按未登录处理，原会话不受影响。打开着的终端、控制台和事件流每 5 秒核对一次账户还能不能用。再次验证（5 分钟有效）要输入本人的密码。同一来源地址 1 分钟内输错 5 次就锁定 1 分钟；每个地址一次只核对一个密码，拒绝至少过 1 秒才回答（FR-085），从快慢看不出账户是否存在；登录成功只清除同一账户的失败次数，不能用自己的账户给别人的清零；未知用户、空密码和超过 512 字节的密码都算输错，而辅助服务连不上不算。操作记录多了“用户”一栏：登录失败时记下尝试的用户名（最多 32 个字符），从不记密码。请求的正文到达期间也会核对：账户在这中间不能再做这件事了，请求就中断（401 `loginRequired`），所以事先发了一半的请求不会在权限收回后生效；本人改密码时，或者登录满 12 小时，正在上传的文件也会中断。要不要超级管理员，按正文读完之后的账户判断。没登录的人造成的失败登录，操作记录里先记 20 条，之后每分钟一条，中间只记一次“失败太多”，不会把别的记录挤掉；服务日志里仍逐条都有。没有把 IPv6 按网段合并限速：局域网里一个网段就是所有人，合并后一台机器能让大家都登录不了。

接口：`POST /api/v1/login {"user","password"}`，失败为 401 `wrongPassword`、403 `notAllowed`、429 `locked`、503 `authUnavailable`；`GET /api/v1/session` 返回 `authenticated` 和 `user`（`name`、`groups`、`super`）。

### 权限组（FR-060）

超级管理员（见 FR-059）在“访问控制”页 `/access` 管理权限组，存在数据目录的 `access.json`。一个组有名称、四个板块的级别和成员；成员是用户名或系统用户组名，组里的人都算，以后加进系统组的人也算。账户在多个组里时，每个板块取最高的级别。把账户加进这里列出的系统组，或新建名称或所属组已列在这里的账户，只有超级管理员能做（403 `superOnly`），否则能管理“主机访问”的人可以给自己加权限。同理，别人的账户在权限组里，或者是面板自己的系统用户（数据目录归它所有）时，改密码、改公钥和签发 SSH 证书都只有超级管理员能做；三个动作用 `httpapi/admin.go` 里的同一处判断。至少在一个组里的账户才能登录。`GET /api/v1/access` 返回 `revision`，保存时带回来；别人已经改过就回 409 `changed`，免得旧页面把刚移出的人加回来。不带它的脚本照旧整份覆盖。

|板块|查看|操作|管理|
|---|---|---|---|
|监控 `monitor`|概览、设备、告警、系统健康、进程与服务|挂载、弹出 USB 存储，启停名单里的服务|—|
|虚拟机 `vms`|虚拟机、镜像、网络、操作记录|开关机、备注、分类|新建、修改配置、快照、维护、删除、镜像、虚拟网络|
|主机访问 `access`|主机账户、SSH 证书、WireGuard、防火墙、端口转发、动态域名|—|修改它们|
|系统 `system`|设置、软件更新|—|修改设置、告警渠道和邮件、面板标题、登录入口、监听地址，检测和安装更新|

终端、SSH 连接与密钥、访问控制页只给超级管理员，更改虚拟机文件夹（`PUT /api/v1/places`）也是。

**执行。** `httpapi/permissions.go` 用一张“路由模式 → 板块与级别”的表，按 `http.ServeMux` 的规则找到最具体的模式；表里没有的接口只给超级管理员，以后新增的接口漏登记也不会被误开放。中间件在会话检查之后、交给处理函数之前判断，不够时回 403 `forbidden`。`permissions_test.go` 逐条核对每个接口要的权限。页面上，会话接口返回各板块的级别，导航只显示能“查看”的页面；直接打开没有权限的地址时显示说明。需要管理权限的按钮（新建和登记虚拟机、修改、快照、克隆、删除、镜像、计划任务）只给有权限的账户显示。修改被拒绝时分清没有权限、登录已失效和连不上面板（`failure.ts`）；vmrest 拒绝时是 `vmrestForbidden`，不是 `forbidden`。告警渠道随告警一起读取，所以“设置”里只给能查看监控的账户显示。虚拟机清单的 `canOperate`、`canNote`，主机访问各页的 `features` 也按账户计算。

**变更。** 保存权限组要再次输入密码，写入操作记录（只记组数），并立即重新检查所有会话：被移出的人马上退出。名称 1–40 个字符、不重复，最多 50 个组、每组 200 个成员；成员名不能含控制字符和 `:/\,`。账户列表来自特权服务的 `/v1/auth/directory`（Linux）；读不到时（如 Windows）只能手动输入名称。

### 登录入口（FR-061）

入口是一段 6–64 个字符（字母、数字、`-`、`_`）的路径，存在数据目录的 `entry.json`，第一次启动时随机生成 10 个字符。`owohostctl` 按 NFR-09 替换这个文件。中间件在核对 Host 之后先看入口：

- 打开 `/<入口>`：发一个 `owohost_entry` Cookie（值是用 `entry.json` 里的密钥对入口做的 HMAC，HttpOnly、SameSite=Lax、30 天），再跳到 `/`。
- 没有有效 Cookie 的其他请求，页面、静态文件、接口和登录一律回 Go 默认的 `404 page not found`，和不存在的路径一样。`Host` 不认识的请求也是这样，只有打开入口本身时才说明原因（421）。
- 入口不能是面板自己用的第一段路径（`api`、`assets`、各页面路径）。

在设置页修改（系统·管理，要再次输入密码）或用 `owohostctl entry reset|set` 修改：换上新入口和新密钥，旧 Cookie 失效，所有会话结束；设置页随后直接跳到新地址。操作记录只写“改了入口”，日志和记录里都不出现入口本身。`owohostctl url`、`status`、`install`、`upgrade` 打印带入口的地址；体检把 404 也当作面板有回应。入口 `""` 表示关闭，只给开发和测试用，页面上不提供。

入口只是不让扫描发现面板，保护面板的仍是登录。

### 监听端口（FR-062）

“设置”页的监听卡片除了地址还能改端口（1024–65535：面板以普通用户运行，又开了 `NoNewPrivileges`，打不开更低的端口）。沿用地址的试用期：先在新地址和端口上试着绑定，绑不上就回 `unavailable`；`listen.json` 记下新的地址和端口、当时的 `-listen` 与 `-port`，以及要换回的那一组；面板重启到新地址，会话都没有了；90 秒内要从新地址登录并点“保留”（这一步证明新地址能访问到），否则换回原来的并重启。命令行的 `-listen` 或 `-port` 一变，页面上的选择作废。旧版 `listen.json` 没有端口，照样有效。确认只在面板已经监听新地址、并且没有退回旧地址时才算数，否则回 409 `notYet`；没有在试用时，“换回原地址”什么都不做，也不重启。

面板管理防火墙时（Linux nftables 或 Windows 防火墙，`admin on`），特权服务原来只放行单元里写的 `-panel-port`。现在面板通过 `PUT /v1/firewall/panel-ports` 告诉它要放行哪些端口：开始试用时是新旧两个，保留后是新的那个，面板每次启动时在后台再同步一次，辅助服务忙时不耽误启动。特权服务记在 `panel-ports.json`，已有规则时立即重新加载。

跳转到新地址的链接带上登录入口：Cookie 只认主机名，换了 IP 的浏览器要从入口进来。

## 虚拟机网页控制台（FR-063）

计划见 [PLAN.md](PLAN.zh-CN.md#虚拟机网页控制台)。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|063|在浏览器里看到并操作运行中虚拟机的画面：键盘、鼠标、发送 Ctrl+Alt+Del、缩放、全屏；编辑页高级选项里开关|vmx、manage、vnc、httpapi、VMConsole|VNC 握手与转发测试、权限与跨站测试、浏览器测试（替身 VNC）；测试虚拟机实测|

Workstation 自带 VNC 服务（26.0.0 上核对过）。面板不自己取画面，只转发：

浏览器（noVNC）⇄ WebSocket（面板的 HTTPS 与登录）⇄ 面板 ⇄ `127.0.0.1:59xx` ⇄ `vmware-vmx`

### 开启

编辑页“高级选项”里的“网页控制台”。和其他选项一样只在关机时改，下次开机生效。

|项|规则|
|---|---|
|写入|开启写 `RemoteDisplay.vnc.enabled`、`ip = 127.0.0.1`、端口和密码；关闭删掉这几项和 VMware 生成的 `key`|
|端口|5901–5999 中第一个没被其他虚拟机的 `.vmx` 占用、本机也没在监听的端口。已有端口不冲突就不变|
|密码|随机 8 位（VNC 密码认证最多用 8 位），写在 `.vmx`，VMware 开机时另存一份加密的 `key`。由面板完成认证，密码不发给浏览器|
|只听本机|局域网连不到 VNC 端口。VMware 自带的 WebSocket 端口不开，它不经过面板登录|
|克隆|新虚拟机不带控制台设置，免得端口和密码与原机相同|

### 转发

面板先连 VNC 并用密码完成认证，再告诉浏览器“不需要认证”，之后原样转发。连不上时在升级成 WebSocket 之前就回错误，并写入操作记录。

|规则|做法|
|---|---|
|权限|“虚拟机”板块的“操作”权限，与电源操作相同。受保护的虚拟机不另外确认：控制台不改虚拟机本身，客户机自己的登录照样生效|
|跨站|WebSocket 升级是 GET 请求，服务端核对 Origin（同终端）|
|会话|退出登录、会话失效或失去权限后 5 秒内断开|
|记录|打开、关闭和时长写入操作记录（类别 `vm`，动作 `console`）；不记录画面和按键|

|接口|作用|
|---|---|
|`GET /api/v1/vms/{id}/console`|`{"enabled","running","pointer"}`，页面据此说明为什么打不开|
|`GET /api/v1/vms/{id}/console/ws`|WebSocket，二进制帧是 VNC 数据。打不开时回 409 `consoleOff`、`notRunning`，或 502 `unreachable`、`authFailed`|

### 鼠标

VMware 的 VNC 只在下面两条都满足时才传鼠标，键盘不受影响（Workstation 26.0.0 实测，见 [WORKSTATION-VALIDATION.md](WORKSTATION-VALIDATION.zh-CN.md#控制台鼠标2026-12-25)）。

|项目|规则|
|---|---|
|页面声明|页面声明 QEMU 的“指针类型”伪编码（-257），noVNC 自己不声明；真收到这条消息时跳过（`consoleClient.ts`）|
|鼠标设备|USB 控制器、`mouse.vusb.enable = "TRUE"`、`mouse.vusb.useBasicMouse = "FALSE"`。控制台第一次设置时写入（编辑页或 Windows 11 向导），没有控制器就加 USB 2.0；之后的编辑不再改它们|
|缺设置的虚拟机|控制台页会说明，关机的虚拟机在详情页也会说明；两处都能“补上鼠标设置”（`POST /api/v1/vms/{id}/config` 的 `consolePointer` 改动：要关机、“管理”权限，受保护的虚拟机要输名称）|
|指针图案|客户机不给图案时 VMware 发来全透明的指针，页面改为显示 7 × 7 的圆点|

### 页面

`/vms/<id>/console`：一行工具栏（返回、状态、分辨率、Ctrl+Alt+Del、发送按键、粘贴文字、适应窗口或原始大小、全屏、重新连接），画面占满其余空间。入口是详情页的“控制台”按钮和列表行的“更多操作”，只在运行中且有操作权限时出现。没开启时说明去编辑页开启。

画面获得焦点后按键都发给虚拟机。浏览器和系统自己占用的按键见下面的“按键与文字”。

### 按键与文字（FR-087）

|编号|需求|模块|验证|
|---|---|---|---|
|087|在控制台里按下被电脑或浏览器占用的按键，并把一段文字打进虚拟机，都不需要 VMware Tools|VMConsole、ConsoleKeys、keymap|浏览器测试；临时虚拟机实测|

VMware 的 VNC 传给客户机的是按了哪个键，不是什么字符：没有按住 Shift 时，大写和符号会变成小写和数字（Workstation 26.0.0 实测）。

|项目|规则|
|---|---|
|发送按键|菜单里的组合键依次按下、反序松开：Win、Win+R、Win+E、Alt+Tab、Alt+F4、Ctrl+Shift+Esc、Ctrl+W、Ctrl+Alt+F3、PrintScreen。Ctrl+Alt+Del 仍是单独的按钮|
|粘贴文字|最多 2000 个字符，按美式键盘逐个按键，需要时按住 Shift，换行按 Enter。键盘上打不出的字符（如中文）列出来，不发送。客户机要用美式布局并关掉大写锁定。内容只在对话框里，关掉拼写检查|
|全屏接管键盘|浏览器支持 Keyboard Lock（Chrome、Edge）时，全屏后系统按键也进虚拟机，长按 Esc 退出；不支持或被拒绝时照常全屏。Ctrl+Alt+Del 等仍由系统处理|

### 分辨率（FR-081）

|编号|需求|模块|验证|
|---|---|---|---|
|081|在控制台页选择客户机的分辨率：不改变、跟随窗口、常用尺寸或自定义|vmware、httpapi、VMConsole、consoleSize|Go 测试（`vmcli` 用替身）、权限与跨站测试、浏览器测试；Windows 11 客户机实测|

“适应窗口”只缩放画面；“分辨率”改的是客户机本身，所以跟随窗口时画面不缩放，逐像素显示。

|事项|规则|
|---|---|
|做法|`vmcli <vmx> MKS SetGuestResolution`，经 VMware Tools 生效。VMware 的 VNC 服务器不提供改尺寸，硬发请求会断开连接。`vmcli` 在 `vmrun` 旁边找|
|跟随窗口|取画面区域的大小并取偶数，停止变化 0.4 秒后才发；全屏也算。最小 640 × 480，窗口更小时改为缩放。同时只有一个请求，排队的只留最新尺寸|
|范围|320–7680 × 200–4320，由服务端检查|
|记住选择|按虚拟机保存在浏览器里，下次连接时再请求一次。“不改变”什么也不发。两个浏览器各自跟随窗口时，以最后一次变化为准|
|客户机没准备好|没有 VMware Tools 时说明要装什么。Tools 比控制台启动得晚，所以每 15 秒再试一次，最多五分钟|
|权限|“操作”，与控制台相同。不写操作记录：跟随窗口时请求很多，也不留下长久的改动|

`PUT /api/v1/vms/{id}/console/size` 接收 `{"width","height"}`；400 `invalidSize`，409 `noTools`／`notRunning`，501 `unsupported`（没有 `vmcli`），502 `screenFailed`。

### 依赖取舍

|用途|选择|理由|
|---|---|---|
|VNC 客户端|`@novnc/novnc`（MPL-2.0，无其他依赖）|完整的画面解码和键盘映射，自己写不划算；只在控制台页按需加载|
|VNC 认证|Go 标准库 `crypto/des`|只需要 VNC 密码认证这一种|

### 限制

不能共享剪贴板：VMware 的 VNC 不传递它，装了 VMware Tools 也一样（2026-12-25 实测）；要往里贴用“粘贴文字”。键盘布局按 VMware 默认的 `us`。

## RGB 灯光（实验性，FR-064）

计划见 [PLAN.md](PLAN.zh-CN.md#rgb-灯光实验性)。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|064|列出本机 RGB 设备并预览当前颜色；逐台设为关灯、单色或设备自带灯效；记住设置，面板启动时再应用|openrgb、rgb、httpapi、Lighting|协议解析与替身服务测试、登录与跨站测试、浏览器测试（替身 OpenRGB）；生产宿主机内存条实测|

起因：海盗船 RGB 内存断电后回到默认彩虹灯效，需要每次开机重新设置。面板本来就随宿主机开机启动，由它统一管理最自然。

### 取舍

|决定|理由|
|---|---|
|设备驱动全部交给 OpenRGB，面板只通过它的 SDK 协议（TCP，本机 6742）通信|内存、散热器、主板的灯控协议各不相同（SMBus、USB HID、私有协议），自己支持划不来，写错 SMBus 还可能损坏内存的 SPD|
|OpenRGB 由用户另装并以 root 运行，面板不提权|访问 SMBus 和 HID 需要 root；面板只连本机端口|
|协议用版本 3，不依赖第三方库|0.7 以来的 OpenRGB 都支持；解析在 `internal/openrgb` 适配器里|
|单色优先用 Static，没有再用 Direct；关灯优先用设备的 Off 灯效，没有就设成黑色|Static 由设备自己保持；海盗船内存没有 Off，设成黑色在真机上验证过|
|设置按“设备名称 + 位置”保存|OpenRGB 的设备序号会随检测顺序变化|

### 规则

|项|规则|
|---|---|
|权限|查看是“监控”板块的“查看”；修改是“主机”板块的“管理”，并要求再次输入密码|
|记录|每次修改写入操作记录（类别 `rgb`，动作 `set`，内容是关灯、颜色或灯效名）|
|开机|面板启动后每 30 秒尝试一次，最多 10 分钟，直到保存过的设备都已应用|
|预览|显示 OpenRGB 记录的每颗灯的颜色，按灯区排列，矩阵灯区按行列排；彩虹等硬件灯效的动画不显示|
|告警联动|开启后，有达到所选级别（只有严重，或警告及以上）的告警时，所有灯设成同一颜色；告警全部恢复后，保存过设置的设备按设置恢复，其余换回告警前的灯效和颜色。告警引擎每次有告警开始或结束时通知灯光模块|
|数据|`rgb.json`（数据目录，0600）：每台设备的设置和告警联动|

|接口|作用|
|---|---|
|`GET /api/v1/rgb`|`{"available","error","devices","tested"}`；OpenRGB 不在时 `available` 为 false|
|`PUT /api/v1/rgb/alert`|`{"enabled","color","level"}`，`level` 是 `critical` 或 `warning`；回答带 `showing`（现在是否显示告警颜色）|
|`PUT /api/v1/rgb/{id}`|`{"action":"off"}`、`{"action":"color","color":"#rrggbb"}` 或 `{"action":"mode","mode":"名称"}`。错误：400 `invalid`、404 `notFound`、503 `rgbUnavailable`、409 `rgbUnsupported`、502 `rgbFailed`|

面板参数 `-openrgb`（默认 `127.0.0.1:6742`）；`mock` 用进程内的替身设备，供开发和测试。

### 支持范围

|类别|情况|
|---|---|
|已实测|Corsair Vengeance RGB Pro DDR4（Gigabyte X570 I AORUS PRO WIFI，Debian 13）：关灯、开机自动关灯|
|内存（未实测）|Corsair、G.Skill、Kingston Fury、TeamGroup、ADATA XPG 等 OpenRGB 支持的型号|
|散热器（未实测）|Corsair iCUE 水冷与风扇控制器、NZXT Kraken、Cooler Master、Thermaltake、Lian Li 等|
|主板（未实测）|Gigabyte RGB Fusion 2、ASUS Aura、MSI Mystic Light、ASRock Polychrome|

页面上每台设备标“已实测”或“未实测”。实测名单在 `internal/rgb` 的 `Tested`，新设备在真机上验证后再加入。

### 限制

内存灯接在主板 SMBus 上：Linux 要加载 `i2c-dev`；部分 AMD 主板因 ACPI 占用 SMBus 端口，还要在内核参数里加 `acpi_enforce_resources=lax`（会放开 BIOS 对这段端口的独占，读传感器时两边可能冲突）。不做自定义动画、跟随温度或音乐、多台主机同步。Windows 宿主机没有验收。

## 存储清理（FR-065）

计划见 [PLAN.md](PLAN.zh-CN.md#存储清理)。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|065|列出宿主机上可以安全删除的几类文件及大小，逐类确认后由特权服务清理|agent（cleanup）、httpapi（admin 转发）、Cleanup|特权服务测试（替身程序）、浏览器测试（页面内替身）|

只做在运行中的宿主机上删了也不会出问题的几类，每类都是固定命令，不接受路径：

|类别|大小怎么算|清理|
|---|---|---|
|软件包缓存|`/var/cache/apt/archives` 下的 `.deb`|`apt-get clean`|
|不再需要的软件包|`apt-get --simulate --purge autoremove` 列出的包，`dpkg-query` 取安装大小|`apt-get autoremove --yes --purge`（不会删正在运行的内核）|
|旧系统日志|`/var/log/journal` 里已归档、且修改时间早于 14 天的文件，不含正在写的（只算清理真正会删掉的，清过之后显示为 0、按钮禁用）|`journalctl --vacuum-time=14d`|
|崩溃报告|`/var/crash` 下的文件|逐个删除|

不做：虚拟机目录、系统镜像（在“系统镜像”页删）、用户目录、`/tmp`；“释放内存”（Linux 把空闲内存当缓存，强制清空只会变慢）。只在 Linux 上提供。查看需要“主机访问”的查看权限，清理需要管理权限并再次输入密码，写入操作记录（动作 `cleanup`）。

|接口|作用|
|---|---|
|`GET /api/v1/admin/cleanup`|`{"items":[{"id","bytes","count","names"}]}`，`names` 最多 20 个|
|`POST /api/v1/admin/cleanup/{id}`|清理一类，回答清理后剩下的；失败 502 `cleanupFailed`，`detail` 是命令的最后一行输出|

## 蜂鸣器告警（实验性，FR-066）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|066|有新的告警时让主板蜂鸣器按选定旋律响一次；预设旋律或自定义，可试听|buzzer、agent（beep）、httpapi、Buzzer（设置页）|特权服务测试（写入临时文件核对事件）、登录与跨站测试、浏览器测试（页面内替身）|

|项|规则|
|---|---|
|发声|特权服务向内核 pcspkr 的输入设备（`/dev/input/by-path/platform-pcspkr-event-spkr`）写 `EV_SND`/`SND_TONE` 事件，结束时总是写 0 停声。没有这个设备时回 409 `noSpeaker`。主板上有没有蜂鸣器决定能否听到|
|旋律|预设：三声短鸣、一声长鸣、上升音、SOS；自定义写成“频率:毫秒”。频率 100–5000 Hz（0 为停顿），每段 20–3000 毫秒，最多 32 段、共 10 秒；特权服务再查一遍|
|触发|告警引擎每次有告警开始或结束时通知；对达到所选级别、之前没响过的告警响一次，不会一直响|
|权限|“系统”板块：查看能看，修改和试听要管理权限并再次输入密码，写入操作记录（类别 `buzzer`）|
|数据|`buzzer.json`（数据目录，0600）。文件损坏时改名为 `.damaged` 留存，面板照常启动；`rgb.json` 和 `schedules.json` 也一样|

|接口|作用|
|---|---|
|`GET /api/v1/buzzer`|`{"present","error","settings","presets"}`；特权服务不在时 `error` 是 `agentOff`|
|`PUT /api/v1/buzzer`|`{"enabled","level","pattern","notes"}`|
|`POST /api/v1/buzzer/test`|`{"notes":[{"hz","ms"}]}`，试听|

只在 Linux 上提供。

## 计划任务与网络唤醒（FR-067）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|067|按每周几和时间自动开机、关机、挂起、重启虚拟机；按时间或立即向局域网发送 Wake-on-LAN 魔术包|schedule、httpapi、Schedules|调度与魔术包单元测试、登录与跨站测试、浏览器测试（页面内替身）；测试虚拟机上验收定时开关机|

|项|规则|
|---|---|
|时间|宿主机时区，“HH:MM”加每周几。每 20 秒检查一次，查看上次检查以来的每一分钟，所以检查晚了也不会漏。间隔超过 5 分钟（宿主机睡眠或时钟跳变）或面板没运行时错过的不补做。同一个本地日期和时间只运行一次：时钟往回拨、同一时间出现两次时只在第一次运行；往前拨、该时间被跳过时，在下一个有效的分钟运行|
|没有 VMware|页面保留，只提供网络唤醒；已有的虚拟机任务照常列出，可以暂停或删除，不能修改或恢复|
|虚拟机|走与电源按钮相同的 `power.Service`（同一台一次一个操作、状态检查）。受保护的虚拟机：开机不用确认；按计划中断它，要在设置任务时输入名称确认，运行时沿用。各任务分开执行，同一台虚拟机的任务依次执行。到点时还没读到过虚拟机清单的，最多等一分钟|
|网络唤醒|魔术包（6 个 0xFF 加 16 遍 MAC）广播到 `255.255.255.255:9`，不需要 root。不跨网段|
|权限|“虚拟机”板块：查看能看，增删改和立即唤醒要管理权限并再次输入密码，没有管理权限时不显示这些按钮。唤醒设备也归这个板块，没有 VMware 时一样|
|记录|增删改写入操作记录（类别 `schedule`）；每次运行以用户 `schedule` 记一条（虚拟机是 `power`，唤醒是 `wol`），任务上也记下上次运行的时间和结果|
|数据|`schedules.json`（数据目录，0600）|

|接口|作用|
|---|---|
|`GET /api/v1/schedules`|`{"tasks":[…],"now","next":{"<任务 ID>":"<时间>"}}`；`next` 是下次开始的时间，暂停的任务没有。`now` 和 `next` 带宿主机的时区，因为任务按宿主机的时钟运行|
|`POST /api/v1/schedules`、`PUT /api/v1/schedules/{id}`|任务：`name`、`kind`（`vm` 或 `wol`）、`vmId` 与 `action`，或 `mac`；`at`、`days`、`enabled`；受保护时带 `confirm`|
|`DELETE /api/v1/schedules/{id}`|删除|
|`POST /api/v1/schedules/wake`|`{"mac"}`，立即唤醒|

## 系统日志（FR-068）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|068|在面板上查看宿主机自己的日志：SSH 登录（成功、失败、失败最多的来源）、sudo、登录会话、系统日志（级别、服务、关键字筛选）、内核、软件包变更、开机记录|syslog、agent（logs）、httpapi（admin 转发）、Logs|解析测试（真实格式样例）、特权服务测试（固定参数与筛选校验）、浏览器测试（页面内替身）；宿主机上核对真实日志|

面板以普通用户运行，读不到全部日志，所以由特权服务以 root 调用 `journalctl --output=json` 并解析，只读。

|类别|来源|
|---|---|
|SSH 登录|`--identifier=sshd --identifier=sshd-session`（Debian 13 起是 `sshd-session`）：登录成功和断开按来源 IP 与端口配成一次连接；密码或密钥错误、不存在的用户是失败的尝试（“Invalid user”和紧随其后一分钟内的失败算一次）；未完成认证的不列。用户名由客户端随意填写，所以地址从行尾 sshd 写的位置读取。按来源 IP 统计失败次数，列出前 10 个；连接用和登录会话相同的按天时间轴显示，失败是一个红点|
|sudo|`--identifier=sudo`：谁以什么身份执行了什么命令，以及被拒绝和认证失败。PAM 的“authentication failure”不记命令，所以取同一用户 2 分钟内 sudo 自己的下一条记录里的命令，并标明是“输错后执行成功”还是“输错 N 次已放弃”；sudo 自己的放弃记录不重复列出|
|登录会话|`--identifier=systemd-logind` 的会话开始和结束，包括控制台和 SSH，配成一段段会话。按天分组，每天一条 00–24 时的刻度，像航班时刻表：用户、会话号、开始、结束、时长和一条按当天时刻放置的条，一小时总是一天宽度的 1/24，与所选时间范围无关。跨过午夜的延伸到 24 时并标“+N 天”；在时间段之前开始的从 0 时起、标“在此之前”；仍在进行的渐隐。在更早一次开机里开始、没有结束记录的，是被关机或重启切断的：结束时间取那次开机的最后一条日志，标“关机时断开”（SSH 连接同样处理）。默认显示最近 100 个，各列宽度固定以便对齐；窄屏只留用户和时间条|
|系统日志、内核|整个 journal 或 `--dmesg`；可选级别（`--priority=0..N`）、服务（`--unit`，只允许单元名字符）、关键字（转义后作为 `--grep`，不区分大小写，最长 100 字符）|
|软件包变更|`/var/log/apt/history.log`：命令、执行者、安装、升级、删除|
|开机记录|`journalctl --list-boots`：每次开机的时间、运行到哪里、运行时长（本次算到现在，其他算到最后一条日志；断电没有关机记录），并用条形比较各次长短|

时间范围：1 小时、24 小时、7 天、30 天；每次最多 1000 条，新的在前。没有匹配的记录时回空列表（不是 null）。查看需要“主机访问”板块的查看权限（日志里有用户名、来源地址和命令）。只在 Linux 上提供。

|接口|作用|
|---|---|
|`GET /api/v1/admin/logs/{kind}`|`kind` 是 `ssh`、`sudo`、`sessions`、`system`、`kernel`、`packages`、`boots`；查询参数 `range`、`priority`、`unit`、`q`。面板把查询参数原样转给特权服务|

暂不做：防火墙丢弃记录（nftables 表目前不记日志）、导出、实时滚动、轮转后的旧 apt 记录。

## 独立显卡显存（FR-069）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|069|有独立显卡时，概览显示每张卡的显存占用，以及驱动提供的负载、温度、功耗，并给出 5 分钟趋势；显存用到 90% 以上时列入“需要注意”|host（gpu）、Overview|解析测试、本机 RTX 5070 Ti 实读、生产宿主机（只有核显）确认不显示、浏览器测试|

|来源|做法|
|---|---|
|NVIDIA|`nvidia-smi --query-gpu=uuid,name,memory.used,memory.total,utilization.gpu,temperature.gpu,power.draw --format=csv,noheader,nounits`，Linux 和 Windows 都用；`[N/A]` 的项不显示。找不到 `nvidia-smi` 时只查一次|
|AMD（仅 Linux）|amdgpu 驱动的 sysfs：`mem_info_vram_total`、`mem_info_vram_used`、`gpu_busy_percent`、hwmon 的温度和功耗。只有带 `mem_info_vram_vendor` 的才算独立显卡；APU 核显（如 5700G）从内存里划出的显存不显示|

和 CPU、内存一起每 2 秒采样一次，放在宿主机快照的 `history[].gpus` 里，不需要特权服务。Intel 显卡和 Windows 上的 AMD 显卡暂不支持。

## 节点：面板互联（FR-070）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|070|局域网里的 OwO! Host 面板用一次性配对码互相配对，之后每 30 秒互相读取只读状态（CPU、内存、磁盘、显卡显存、虚拟机及电源状态、当前告警），失联时告警；管理员之间可以留言；配对中的面板在局域网里广播自己，方便发现|peer、httpapi（peers、Secure）、alert、agent（防火墙）、Peers|两个 TLS 测试面板的配对、核对指纹、旧版本的请求、读取、留言、取消配对、陌生人与错误配对码测试；发现列表的来源和上限测试；Linux 上的特权服务测试；浏览器测试（页面内替身）；两台真机配对实测|

决定：只读（对方不能操作本机，要操作就“打开面板”用那台主机的账户登录），唯一的例外是同名管理员的概览（FR-084）；自动发现加手动添加；状态问询和留言都做；与同机的其他协调服务无关。

### 信任与通信

|项|做法|
|---|---|
|前提|面板监听局域网地址并启用 HTTPS（自签证书）；只听本机时互联关闭|
|配对码|A 的管理员（再次输入密码）生成 8 位配对码，10 分钟有效、只能用一次，被拒绝 5 次（配对码不对或请求不完整都算）就作废；网页发来的请求不理会，也不计数；B 的管理员先核对 A 的证书指纹（下一行），再输入配对码。每次配对请求都写入操作记录|
|核对指纹|配对分两步。第一步 B 只连接 A 的地址读取证书，什么都不发送；页面显示完整指纹，写明在 A 的“节点”页“本面板”里对照，以及对不上时怎么办，管理员勾选“两边每一组都相同”后才能继续。第二步带上核对过的指纹发送配对码，由服务端固定这张证书：出示别的证书时握手就失败，配对码不会发出，回 409 `certChanged`。从发现列表选的，证书和它广播的指纹不同时第一步就停止，回 409 `certMismatch` 并写入操作记录。面板之间的配对协议不变，可以和旧版本互相配对；旧版本在自己那边不核对|
|证书|B 记下核对过的 A 的证书指纹（SHA-256），A 从请求里记下 B 自报的指纹。第一次调用成功后再记下对方公钥的哈希（`publicKey`），之后核对的是公钥。监听地址或 `-host` 域名增加时，自签证书用原来的 `key.pem` 重新生成，配对不受影响。以前的配对在第一次调用成功时补记公钥；配对协议不变。“本面板”卡片显示完整指纹，供人工核对|
|证书变更|密钥不同的证书不受信任：不向它发送令牌，节点立即显示“证书已变更”而不是“失联”，并触发警告级告警 `peer:<id>:cert`。卡片上可选“接受新证书”或“取消配对”。接受时显示完整的新旧指纹，每次都要输入密码（不适用 5 分钟免密），只接受页面上显示过的那个指纹，接受后立即读取一次状态。双方各自接受|
|令牌|双方各发一个 32 字节随机令牌给对方，只存对方令牌的哈希；对方调用时带 `Authorization: Bearer`|
|对外请求|不跟随跳转。状态里的名称和配对时一样检查（1–64 个字符，不含控制字符）。粘贴带登录入口的地址也能配对，只保留和记录协议、主机和端口|
|路径|对方面板只走 `/peer/v1/…`：跳过浏览器的登录入口和会话，但只有这几个路由；其他 `/peer/` 路径、`/peer//v1` 这类不规范的路径和没有有效令牌的请求一律 404，和没开入口的面板一样什么都看不到|
|发现|生成配对码后的 10 分钟里，每 5 秒向 `255.255.255.255:8781`（UDP）广播名称、地址和证书指纹；平时不广播。所有面板都监听这个端口，列出最近 1 分钟听到的、还没配对的面板，只显示，不自动信任。只收私有地址发来的公告，公告里的地址也必须是私有 IP；最多记 64 个，同一来源最多 4 个，满了去掉最久没听到的；几个公告声称同一地址而指纹不同时都列出来。防火墙默认拒绝时，特权服务把 UDP 8781 列为始终放行|
|状态|只读摘要，见上，另带本机 Cockpit 的地址（有的话）；不含令牌、账户、日志或配置。节点卡片宽时分两栏：左边资源，右边虚拟机和告警，操作按钮在标题行|
|失联|连续 3 次（约 90 秒）读不到状态即“失联”，触发警告级告警 `peer:<id>`，恢复或取消配对后解除|
|取消配对|任一方取消，两边都删除对方。对方失联或证书未受信任时也能取消，这时只删除本机的记录，对话框会提示到对方面板上也取消一次。重新配对会替换地址或证书相同的旧记录|
|留言|最长 1000 字，双方各保留最近 200 条；收到的未读条数显示在页面上，打开页面即标为已读|
|数据|`peers.json`（数据目录，0600）：对方的名称、地址、指纹、公钥哈希、我方调用用的令牌、对方令牌的哈希、留言|

|对方面板调用的接口|作用|
|---|---|
|`POST /peer/v1/pair`|`{"code","name","url","fingerprint","token"}` → `{"name","token"}`；配对码错误 403；没有等待中的配对码时 404，和别的路径一样不暴露面板|
|`GET /peer/v1/status`|只读摘要|
|`POST /peer/v1/messages`|`{"from","text"}`；每个面板可连发 30 条，之后每 20 秒 1 条，超出回 429 `tooFast`|
|`DELETE /peer/v1/pair`|对方取消了配对|
|`POST /peer/v1/overview`|读取或交换某个管理员的概览（FR-084）|

|页面接口|作用|
|---|---|
|`GET /api/v1/peers`|本面板、已配对节点及状态、留言、未读数、发现的面板、配对码是否有效（“系统”板块查看权限）|
|`POST /api/v1/peers/code`|生成配对码（管理权限并再次输入密码）|
|`POST /api/v1/peers/check`|`{"url","fingerprint"}` → `{"url","fingerprint"}`，读取那个地址的证书指纹（同上）；请求里的 `fingerprint` 可省略，是对方广播的指纹，不同时回 409 `certMismatch`|
|`POST /api/v1/peers`|`{"url","fingerprint","code"}`，与对方配对（同上）；`fingerprint` 是核对过的，必填，对方出示别的证书时回 409 `certChanged`|
|`DELETE /api/v1/peers/{id}`|取消配对（同上）|
|`POST /api/v1/peers/{id}/certificate`|`{"fingerprint","password"}`，信任列表里 `newFingerprint` 所指的新证书（管理权限，每次都要密码）；不是正在等待确认的证书时返回 409 `certChanged`|
|`POST /api/v1/peers/{id}/messages`、`POST /api/v1/peers/read`|留言、标为已读（管理权限）|

暂不做：远程操作对方的虚拟机、跨网段自动发现（手动填地址可以跨网段或走 VPN）、在本机面板里直接嵌入对方的完整页面。

## Cockpit 快捷入口（FR-071）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|071|宿主机装有 Cockpit 时，概览标题行和配对节点的卡片上出现“打开 Cockpit”，在新窗口打开它|host（cockpit）、httpapi、Overview、Peers|单元测试、浏览器测试；T200 上实测|

没检测到时，设置页的 Cockpit 卡片给出安装命令；特权服务开着时可以“在后台安装”（管理权限并再次输入密码，写入操作记录，动作 `cockpitInstall`）：`apt-get update`，`apt-get install -y --no-install-recommends cockpit cockpit-packagekit cockpit-storaged`，`systemctl enable --now cockpit.socket`。不装推荐包，因为推荐的 cockpit-networkmanager 会装入 NetworkManager，可能接管宿主机的网络配置；软件包更新靠 cockpit-packagekit。已装时只确保 socket 启用。接口：`GET /api/v1/admin/cockpit` → `{"installed","apt"}`，`POST /api/v1/admin/cockpit/install`。检测结果最多缓存 15 秒，装好后很快出现链接。

软件包更新、存储和网络配置交给 Cockpit，面板不重复实现：它们都要 root，重写一遍只会多一份以 root 运行的代码。面板每 15 秒最多检查一次本机地址的 9090 端口能否连上，连上就给出 `https://<面板地址>:9090/`；不读 Cockpit 的配置，也不转发它的登录。`GET /api/v1/cockpit` 回 `{"url"}`（“监控”板块的查看权限）。

## 备份管理（FR-072）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|072|列出面板自己的备份和上传文件，管理员可逐个删除；每次删除都要输入一次密码，不沿用 5 分钟免密|agent（backups）、auth（Confirm）、httpapi（backups）、Backups|特权服务测试（列出、保留、按 ID 删除、拒绝未列出的路径）、登录与跨站和“每次都要密码”测试、浏览器测试|

|类型|位置|
|---|---|
|部署前备份|`/var/backups/owohost-<日期>-<时间>`|
|更新备份|`/var/backups/owohost/<时间>`（owohostctl 安装和更新时留的）|
|迁移备份|`/var/backups/owohost-migrate/<时间>`、`/var/backups/owovm/<时间>`（改名迁移时留的）|
|部署上传|面板用户家目录下的 `owohost-deploy/<版本>`|

|项|规则|
|---|---|
|保留|最新的部署前备份（当前版本的回滚靠它）和正在运行的版本对应的上传目录不能删，页面上标“保留”|
|删除|浏览器只发备份的 ID（类型/名称），特权服务重新列一遍，按 ID 找到才删；名称里不能有路径分隔符或 `..`，未列出的一律 404。部署上传以面板用户的身份列出和删除（`runuser`），家目录里的链接因此不会把 root 引到别处|
|密码|`POST /api/v1/backups/delete` 带 `{"id","password"}`，面板用 `Gate.Confirm` 核对这一次，不开启也不使用 5 分钟的再次验证；输错和登录失败一样计入锁定，写入操作记录（`login`/`confirm`）。删除写入操作记录（`admin`/`backupDelete`），不记密码|
|权限|“系统”板块：查看能列出，管理才能删|

|接口|作用|
|---|---|
|`GET /api/v1/admin/backups`|`{"backups":[{"id","kind","path","bytes","modified","kept"}]}`，新的在前|
|`POST /api/v1/backups/delete`|`{"id","password"}`；密码错 403 `wrongPassword`，要保留 409 `kept`，不存在 404 `notFound`|

只在 Linux 上提供。

## 多语言支持（FR-074）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|074|英语为默认语言，并提供简体中文；前端、命令行、接口提示、告警、邮件与文档统一使用模块化翻译包，新增语言只需增加目录或译文文件并注册|internal/i18n、httpapi（lang）、ctl、manual、alert、web/locales、web/i18n|Go 译文全量与占位符一致性测试、TypeScript 键集对齐、多语言冒烟测试|

语言包结构：

- **前端（`web/src/locales/`）**：按功能拆分为多个 JSON 模块，英语放在 `locales/en/`，每种语言一个同名目录（如 `locales/zh-CN/`），在 `locales/index.ts` 注册。`locales/types.ts` 以英语键集作为类型约束，缺键在编译期直接报错；运行时由 `web/src/i18n.ts` 通过 `i18next` 加载，带变量的句子使用 `fmt` 的 `{name}` 占位符，不拼接字符串。标点也放进语言包：列举用 `t.listSeparator`（`, ` / `、`），带括号的补充说明用 `withNote()`（`a (b)` / `a（b）`），“标签：值”用 `t.labelValue`；代码里不写中文标点。
- **Go 端（`internal/i18n/`）**：英文原文写在代码里并兼作键，`locales/*.json`（当前为 `zh-CN.json`，构建时嵌入）存放“英文原文 → 译文”映射；支持嵌套 `i18n.Message`、`i18n.List` 列表连接与 `%w` 错误包装。单测检查每种语言都译全了代码中的文本且格式占位符一致。
- **文档**：主路径（`README.md`、`docs/*.md`）为英文，简体中文保留为 `*.zh-CN.md`，并在各自顶部互链；发布包内同时附带 `README.md` 和 `README.zh-CN.md`。

语言选择规则：

|入口|选择顺序|说明|
|---|---|---|
|网页界面|浏览器 `localStorage`（`owo-lang`）→ `navigator.languages` 匹配 → `en`|右上角用户菜单可切换语言；切换时写入 `localStorage` 与 `owo-lang` Cookie 并刷新页面，数字/日期格式随浏览器对应地区标签（如 `en-GB`）|
|HTTP 接口|`owo-lang` Cookie → `Accept-Language` → 面板默认语言 `i18n.Default()`|错误提示、操作记录说明与告警列表按读者当前语言返回；告警和邮件同时保存多语言文本，历史条目兼容旧格式|
|`owohostctl` / `owohost`|`OWOHOST_LANG` → `LC_ALL` / `LC_MESSAGES` / `LANG` → 系统显示语言（Windows `GetUserDefaultUILanguage`）→ `en`|未识别的地区值（如 `C`、`fr_FR`）回退到英语|
|告警、邮件与后台日志|`owohostctl config set language en\|zh-CN\|auto`（写入 Linux `OWOHOST_LANG` 或 Windows `config.json`）|`auto` 时跟随服务所在系统的语言；用于没有浏览器读者的通知场景|

性能阈值表在一行放得下时每项指标一行；卡片宽度（不是窗口宽度）小于 50rem 时，和其他表格（`.row-cards`）一样每项指标变成一张小卡片：名称在上，字段并排，标签在控件上方。

## 组件检测与安装（FR-075）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|075|面板检测页面要用的程序。缺了的，页面只显示安装方法；能用 apt 装的经确认和再次输入密码后由特权服务安装。VMware Workstation 只检测不安装（需在博通支持门户自行同意许可）；没有它时 Linux 服务不再反复重启，面板照常运行|agent（components）、httpapi（components、admin）、ctl（doctor）、deploy/linux、Needs、main、Overview、Settings|特权服务测试、接口与登录、跨站、再次验证测试、doctor 和服务文件测试、浏览器测试 `needs.mjs`；没有 Workstation 的 Debian 上装机验收|

|组件|检测|用于|安装|
|---|---|---|---|
|`vmware`|面板查找 `-vmrest` 指定的程序（Linux `vmrest`，Windows 默认安装路径），每次请求都重查，装好后不用重启面板。只在 `-source vmware` 时报告|虚拟机、系统镜像、虚拟网络|从不。给出博通的下载说明，装好后再运行一次 `owohostctl install`|
|`wireguard`|`wg`、`wg-quick`|WireGuard 页|`wireguard-tools iptables qrencode`|
|`nftables`|`nft`|防火墙页（Linux）|`nftables`|
|`smartmontools`|`smartctl`|硬盘健康|`smartmontools`|

|项|规则|
|---|---|
|页面|缺组件的页面只显示标题和安装卡片，不显示其他控件；卡片先说明缺什么，再用字段列表（与 WireGuard 页的接口信息同一样式）写出“用于”和“软件包”；VMware 写成编号步骤，命令用共用的命令样式并附复制按钮；直接打开地址（含虚拟机子页）也一样。能在面板里安装的仍留在侧栏；VMware 和没有 apt 的组件从侧栏隐藏。缺 VMware 时概览隐藏 VMware 摘要；设置页隐藏 vmrest 账号和虚拟机目录卡片，“组件”卡片列出全部|
|VMware 提醒|VMware 是可选的，“组件”里的“未安装”用中性样式。概览的提示有“忽略”按钮，按账户保存（FR-078）；忽略后“组件”里写明，并可恢复提醒。安装步骤的最后是 `owohostctl install`（虚拟机目录、保护）和 `owohostctl doctor`（vmrest 账号）。检测到 Workstation 已装好时清除所有账户的忽略，以后再卸载会重新提醒|
|安装|先确认（列出要装的软件包），再次输入密码（5 分钟），特权服务运行 `apt-get update` 和 `apt-get install -y --no-install-recommends <软件包>`；已装好时不做任何事。Cockpit 的安装用同一个函数。同一时间只有一个软件包任务，再来的返回 409 `packagesBusy`。每条 `apt-get` 都用 `systemd-run` 放进自己的 systemd 单元（`owohost-apt-<命令>`）运行，不限时间，重启或更新辅助服务都不会打断 dpkg；等满 15 分钟或辅助服务要停止时，请求返回 `packagesBusy`，任务继续做完。没有 `systemd-run` 时直接运行。按钮只给“主机访问”板块有管理权限的账户，其他人看到命令|
|Linux 服务|owohost-vmrest 带 `ConditionFileIsExecutable=/usr/bin/vmrest`，owohost 只 `Wants=` 它；`stop-guests.sh` 找不到 vmrun 时直接退出。服务文件只在 `owohostctl install` 时写入，已装好的机器重新安装一次才换上|
|安装|Workstation 是可选的。没有它时 `owohostctl install` 不问虚拟机目录和要保护的虚拟机，`owohost-guests` 里不写 `RequiresMountsFor`；装上后再运行一次 `install` 会补问|
|体检|没有 Workstation 时 `owohostctl doctor` 把它列为可选组件，只作提示并说明怎么加上，不检查 vmrest 和虚拟机保护，也不影响总结果|

|接口|作用|
|---|---|
|`GET /api/v1/components`|`{"components":[{"id","installed","canInstall","packages"}]}`；任何登录账户可读（侧栏据此显示页面）。特权服务没开、太旧或在 Windows 上时只有 `vmware`|
|`POST /api/v1/admin/components/{id}/install`|“主机访问”管理权限与再次验证；写入操作记录（`admin`/`componentInstall`，详情为组件 ID）。未知组件 404 `notFound`，没有 apt 501 `noApt`，失败 502 `installFailed`|
|特权服务 `GET /v1/components`、`POST /v1/components/{id}/install`|只在 Linux 的 `full` 档提供；组件和软件包只写在特权服务里|

## IPv6：监听地址与 WireGuard（FR-076）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|076|面板可同时监听 1 到 4 个局域网地址，从不监听公网地址；`auto` 是局域网 IPv4 地址。WireGuard 的对外地址从本机的公网 IPv4/IPv6、局域网地址和路由器的公网 IPv4 里选，默认选公网 IPv4。WireGuard 接口可在 IPv4 之外再加一个 IPv6 网段；局域网网关同样转发、伪装并保护 IPv6|netcfg、ctl、cmd/owohost、httpapi（system、forwards、endpoints）、Listen、hostadmin、agent（wireguard、gateway）、WireGuard、WireGuardEndpoint|netcfg、ctl、设置和对外地址接口测试；双栈模型、接管与网关的特权服务测试；`settings.mjs`、`wireguard.mjs`；开发机上启动时拒绝公网地址|

监听地址（面板只给局域网用，永远不能从外网访问）：

|项|规则|
|---|---|
|取值|`-listen`（以及 `owohostctl config set listen`）是 `auto`，或 1 到 4 个本机或私有局域网地址（RFC 1918、IPv6 ULA），用逗号分隔。公网地址、“全部地址”（`0.0.0.0`、`::`）、组播和链路本地地址在启动时、`owohostctl` 和设置页都会拒绝；`listen.json` 里有这样的地址也不认。第一个地址用于面板的链接和 URL；每个地址各开一个监听并写进证书，打不开的地址每 5 秒重试一次。设置页选的地址一个都打不开时，先用命令行的地址；命令行的地址这台主机都没有时，先用 `127.0.0.1`。启动时端口被占用仍然报错|
|`auto`|先选网卡（或建在网卡上的网桥、绑定、VLAN）的局域网 IPv4 地址，其次是 VMware、Docker 这类主机内部网络的，最后 `127.0.0.1`；同一类里默认路由使用的优先。每 5 秒检查一次：局域网地址第一次出现时立即换过去，之后要新地址稳定一分钟才换，不会从局域网退回虚拟网络或 `127.0.0.1`。监听、允许的主机名和证书直接更换，已有连接不断。IPv6 从不自动选：局域网 IPv6 地址只有勾选了才监听|
|设置页|列出本机回环和已启用网卡上的局域网地址（会变的 IPv6 地址，如隐私地址，不列出），放在一个带细线分隔的列表里：每行地址在上、网卡名在下（灰色小字），整行可点，已选的行带底色；图例写出已选几个、最多几个；最多勾选 4 个。试用、保留、换回对整组地址照旧。还在等待的地址写在列表上方（`GET /api/v1/settings/listen` 的 `waiting`）|
|节点|对外宣告第一个局域网地址。发现本身走 IPv4 广播|

v0.11.0 一度允许公网地址，并让 `auto` 优先公网地址；v0.11.1 已收回。

WireGuard 对外地址（`GET /api/v1/wireguard/endpoints`，“主机访问”查看权限）：

|项|规则|
|---|---|
|候选|本机网卡上的公网 IPv4；没有时向动态域名用的服务（`www.cloudflare.com/cdn-cgi/trace`、`api64.ipify.org`，只走 IPv4）查询路由器的公网 IPv4，结果保留 10 分钟，没查到时 30 秒后可再查；网卡上的公网 IPv6（只列稳定地址）；局域网 IPv4；以及自己填的“域名或其他地址”。返回 `{"choices":[{"address","public","interface","router"}],"default"}`|
|默认|公网 IPv4（网卡上的优先于路由器的），没有时默认路由的局域网 IPv4。公网 IPv6 会列出，但从不默认选中。新建接口和接管时填一次；修改设置时保留已存的对外地址，不在候选里的显示为自填|
|提示|路由器的地址提示要在路由器上把 UDP 端口映射到本机；公网 IPv6 提示客户端要有 IPv6；局域网地址提示只有局域网能连|

WireGuard IPv6（双栈，IPv4 仍必填）：

|项|规则|
|---|---|
|接口|可选 `address6`：/48 到 /120 网段里的主机地址，不能是链路本地或组播，例如 `fd42:8::1/64`。服务端文件写 `Address = <v4>, <v6>`；默认客户端路由加上 IPv6 网段（网关还加局域网 IPv6 网段）|
|用户|每个用户再分一个最小的空闲 IPv6 地址；手动指定的 `address6` 必须在网段内且未被占用。服务端写 `AllowedIPs = <v4>/32, <v6>/128`，客户端写 `Address = <v4>/32, <v6>/128`|
|修改|设置里可以添加、更换或清空 IPv6 网段，运行中的接口会重启：换新网段时用户重新编号（需要重新下载配置），网关里面板写的转发行随之改写，手写的行保留|
|网关|可选 `lanCidr6`。有 IPv6 网段时 `PostUp`/`PostDown` 增加 `ip6tables` 转发和伪装；`99-wireguard.conf` 在 `net.ipv6.conf.all.forwarding=1` 之前写 `net/ipv6/conf/<局域网网卡>/accept_ra=2`（用斜杠，因为 `enp3s0.100` 这样的 VLAN 网卡名里有点），否则开启 IPv6 转发的主机会忽略路由通告，丢掉自己的 IPv6 地址和路由|
|防护|只要装了 `ip6tables`，防护脚本就用它重复一遍规则，只有 IPv4 的接口也一样（以前宿主机有公网 IPv6 时 SSH/远程桌面在 IPv6 上没有防护）。IPv6 允许的来源：`fe80::/10`、`fc00::/7`、隧道的 IPv6 网段和局域网 IPv6 网段|
|接管|有一个 IPv4 和最多一个 IPv6 地址的文件、用户有一个 /32 和最多一个 /128 的，按原样接管|
|诊断|接口有 IPv6 网段时多检查 IPv6 转发|

## WireGuard 客户端隧道（FR-077）

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|077|WireGuard 页分“服务端”和“客户端”两个页签。客户端一侧让这台主机连到别处的 WireGuard 服务器：导入客户端配置（选文件或粘贴）或手动填写，连接、断开、开机自启、修改、诊断、删除；接管手工写的客户端配置。只接受标准字段，配置文件不能借此以 root 运行命令。全局隧道 20 秒内没有握手就自动断开|hostadmin（wgclient）、agent（wgclient、wireguard）、httpapi（admin）、WireGuard、WireGuardClient、wgParts|解析与设置测试；用替身命令的特权服务测试（导入、拒绝、全局隧道检查、修改后重连、接管、删除）；操作记录与提权测试；`wireguard.mjs`|

|主题|规则|
|---|---|
|记录|`/var/lib/owohost-admin/wireguard-clients/<名称>.json`（`0600`，root）保存隧道，含私钥；据此写 `/etc/wireguard/<名称>.conf`（`0600`），旧文件留在备份里。和服务端接口一样以 `wg-quick@<名称>` 运行。私钥不出特权服务；列表给出本机公钥，交给服务器管理员。|
|接受的字段|`[Interface]`：`PrivateKey`、`Address`（1 到 4 个，单个地址视为一台主机）、`DNS`（地址或搜索域，最多 8 个）、`MTU`（576 到 9000）、`ListenPort`。恰好一个 `[Peer]`：`PublicKey`、`PresharedKey`、`Endpoint`（`主机:端口`、`[v6]:端口`）、`AllowedIPs`（1 到 64 个，取网段）、`PersistentKeepalive`。其他字段一律拒绝，包括 `PostUp`、`PreUp`、`PostDown`、`PreDown`、`SaveConfig`、`Table` 和 `FwMark`，返回 `configKey` 和字段名：这些行会以 root 运行。文件总是按解析出的设置重写，不原样复制。|
|名称|和服务端接口一样（1 到 15 个 `[A-Za-z0-9_.-]`），`/etc/wireguard` 里不能已有同名文件。选文件时用文件名填入。|
|路由|地址或 `AllowedIPs` 等于这台主机其他网卡已连着的网段，或落在其中时拒绝，返回 `networkTaken`：否则局域网会断。更宽的路由（包括 `0.0.0.0/0` 和它的两半）可以用，因为局域网自己的路由更具体。隧道原来就有的路由和接管的文件不查|
|手动填写|没填私钥时由特权服务生成，并在窗口里给出一次公钥。修改时私钥和预共享密钥留空即保持不变；换了服务器公钥会清除预共享密钥。已连接的隧道保存后重新连接。|
|连接|`systemctl start`。全局隧道（`AllowedIPs` 含 `0.0.0.0/0` 或 `::/0`）先确认：外网流量都走隧道（局域网访问面板不受影响，wg-quick 保留主路由表的局域网路由），外网连进来的连接（本机的 WireGuard 服务端、端口转发）回程也进隧道，动态域名会报告隧道出口地址。随后最多等 20 秒握手（`wg show <名称> latest-handshakes`），没有配置保活时临时发保活包；等不到就停掉隧道并返回 `noHandshake`；停不掉时返回 `noHandshakeStillUp`，并给出要在主机上运行的命令。分流隧道直接连接，不确认也不等待。全局隧道设为开机自启前也要确认。|
|手工配置|没有 `ListenPort`、只有一个 `[Peer]` 且带 `Endpoint` 的文件列在客户端一侧，不当作服务端接口。可以连接、断开和设置开机自启；接管时按导入的规则解析，所以带脚本行的文件不能接管，列表会说明原因。|
|状态|已连接（3 分钟内握过手）、等待握手、未连接；最近握手和从本机看的流量。诊断：在运行、服务器地址能解析、最近握过手、设了 DNS 时有 `resolvconf`；附最近 80 行日志。隧道设了 DNS 而没有 `resolvconf`（wg-quick 需要它）时页面提示。|
|接口|`POST …/wireguard/clients`（设置）和 `…/clients/import` `{"name","config"}` 返回 `{"name","publicKey"}`；`PUT`、`DELETE …/clients/{name}`；`POST …/clients/{name}/service` `{"action":"start"\|"stop"\|"enable"\|"disable"}`；`POST …/clients/{name}/adopt`；`GET …/clients/{name}/diagnose`。`GET /api/v1/admin/wireguard` 增加 `clients` 和 `resolvconf`。写操作要提权，操作记录只记名称。|
|页面|卡片上方是两个带数量的页签。客户端页签最上面是默认折叠的“添加客户端隧道”卡片：“导入配置文件”在标题下展开表单（选文件或粘贴），“手动填写”打开窗口。每条隧道一张卡片，和服务端接口一样：名称、状态和开机自启；连接或断开；服务器、隧道地址、走隧道的网段（全局隧道标“全部流量”）、DNS、最近握手、流量、本机公钥；然后是修改设置、诊断、开机自启和删除（要输入名称）。每个页签只有一个实心按钮，就是添加用的那个：服务端是“新建并启动”，客户端是“导入”（展开时出现）。卡片上的“启动”“连接”“添加用户”“接管这个接口”都是描边按钮；弹窗里保留各自的实心按钮。|

不包括：一个客户端配置里多个 `[Peer]`、`Table`/`FwMark` 策略路由、全局隧道连着时保持外网入站连接可用。

## 等级与新手引导（FR-078）

|FR|内容与验收|模块|验证|
|---|---|---|---|
|078|账户第一次登录时打开新手引导：选界面的样子，选等级，看动画导览，检查状态，再选择是否了解高级功能，每一步都能跳过。等级分基础、标准、完整，决定界面显示哪些页面和操作，不改变权限；按账户保存，可在用户菜单切换。升级前就在用的账户保持完整显示|guide、httpapi（guide、permissions）、cmd/owohost（guide）、tiers、Guide、Tour、main、Settings、VMDetail、VMPower、Inventory|存储、接口、登录与跨站测试；浏览器测试 `guide.mjs`；请没用过面板的人在真机上走一遍|

代码里用 `tier`（`basic`、`standard`、`full`），避免和权限级别 `Level` 混淆；界面上叫“等级”。

|主题|规则|
|---|---|
|不是权限|等级只在前端隐藏内容，服务端仍只按权限组判断。界面上要写明这一点，不能把等级当作保护措施|
|页面|每个页面在 `main.tsx` 登记 `tier`。基础：概览、设备、告警、系统健康、虚拟机、操作记录、设置、软件更新；标准加上进程与服务、系统日志、镜像、计划任务、节点、灯光、存储清理、命令行手册、备份；其余是完整。新建和编辑虚拟机从标准开始|
|操作|基础等级对虚拟机只有开机、正常关机、恢复运行、重启和控制台。设置里的登录入口、监听地址与端口、vmrest 账号属于“危险区域”，只在完整等级显示|
|选样子|第一步可选语言、外观和两套界面（FR-082），界面各配一张小图，点一下马上生效。从菜单再次打开引导时不列语言，因为换语言会重新加载页面|
|更新以后|在有两套界面之前就看过引导的账户，会看到一次“界面全面更新了”（`LookNews`）：哪些地方变了、当场试两套界面、以后在哪里切换。关掉它或看完引导就记下 `lookSeen`；它属于账户，换浏览器不会重复|
|选等级|每个等级都列出能用的功能和不能做的事，不用演示账户。没有权限或这台主机没有的功能不列；没有新增内容的等级也不列|
|更高等级的页面|直接打开时先说明用途、用错的后果和恢复方法，再选“仅显示此页”（只在这次打开期间有效）或切换等级。侧栏底部写明还有几个功能没显示|
|已在使用的功能|计划任务、WireGuard、防火墙、端口转发、动态域名已有内容时，低等级也显示，标“使用中”，只能查看，避免有人不知道它们正在生效|
|导览|高亮框和指针移动到真实界面的对应位置，说明卡跟在旁边。导览只翻页，不点击、不提交；只介绍账户有权限、这台主机有的功能；没有 VMware 时文字只讲宿主机。可用方向键翻步，Esc 跳过；系统设置为减少动态效果时直接跳到位置|
|看完以后|检查虚拟机连接、告警渠道、重要虚拟机的保护和更新，再问是否继续了解高级功能。高级导览期间临时显示全部页面，账户的等级不变|
|何时打开|`done` 为假时每次登录最多自动打开一次；监听地址正在试用时不打开。跳过前两步时用标准并记为看过；跳过导览也记为看过|
|存储|数据目录的 `guide.json`（0600）：`{"schemaVersion":1,"accounts":{"<用户>":{"tier","done","ignoreVmware","lookSeen"}}}`；`ignoreVmware`（FR-075）和 `lookSeen` 为假时不写。第一次创建时，操作记录里登录成功过的账户和权限组里的用户记为完整、已看过；之后的新账户是标准、没看过|
|接口|`GET`、`PUT /api/v1/guide`，`{"schemaVersion":1,"tier","done","ignoreVmware","lookSeen"}`，`PUT` 只改请求里带的字段；只读写当前登录账户自己的；登录即可用，受跨站保护，不需要再次输入密码，不写操作记录。错误码 `invalid`、`saveFailed`|

## 内网 DNS（FR-079）

状态：2026-12-22 已实现；真机和真实客户端验收未做。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|079|在面板里登记域名，所有连到本机 WireGuard 服务端的设备都能解析，不用再逐台改 hosts：添加、修改、停用、删除、导入记录，可以只对一个域名生效，也可以包含它的全部子域名；其他域名转给上游。只在选定的 WireGuard 接口上应答，从不监听公网或局域网地址。改动失败时恢复原配置，停止应答时告警。仅 Linux|hostadmin（dns）、agent（dns、firewall、components）、firewall、httpapi（admin）、alert、DNS 页、WireGuard、tiers|模型与渲染测试；用替身命令的特权服务测试（应用、恢复、端口被占、刷新防火墙）；操作记录、登录、跨站与提权测试；浏览器测试 `dns.mjs`；在测试机上用真实客户端验收|

DNS 只把域名变成地址，不管端口：`git.home.arpa` 可以指向 `192.168.0.20`，但 3000 端口上的服务仍要用 `git.home.arpa:3000` 打开。想省掉端口需要反向代理，以后单独立项。

### 取舍

|决定|理由|
|---|---|
|用 dnsmasq，由特权服务管理|直接沿用现有的组件安装和特权服务。在面板里自己做解析，需要 53 端口的权限，而面板用户没有；面板每次重启解析也会中断。AdGuard Home、Pi-hole 自带网页和账户体系|
|装 `dnsmasq-base`，不装 `dnsmasq`|前者只有程序本身；后者还会启动一个全局服务来抢 53 端口|
|独立服务 `owohost-dns`，独立配置文件|不碰 `/etc/dnsmasq.conf`、`/etc/dnsmasq.d`，也不影响 libvirt 等程序自己的 dnsmasq|
|只监听 WireGuard 接口|符合用途，也不会变成对外开放的解析器。给局域网用还得改路由器的 DHCP，暂不做|
|默认后缀 `home.arpa`|为家庭网络保留（RFC 8375）。`.local` 归 mDNS 使用，不接受|

### 规则

|项|规则|
|---|---|
|接口|一个或多个由面板管理（新建或接管）的服务端接口。手工写的接口要先接管；客户端隧道不列出。删除接口时一并从 DNS 设置里去掉，一个不剩时停止服务|
|后缀|一个，默认 `home.arpa`。后缀下没有登记的域名直接回答“不存在”，查询不会离开本机。用自己的域名时请用它的一部分，如 `home.example.com`：连着隧道时，后缀下的公网域名就访问不到了。改后缀会同时改掉它下面的记录|
|上游|1–4 个 IP 地址。预填接口现在的客户端 DNS（网关接口就是路由器），其他域名的解析结果和以前一样；没有时用宿主机自己的 DNS。拒绝回环、未指定、组播和本机地址，否则会形成循环|
|记录|最多 300 条。完整域名（ASCII，不重复；不带点的自动补后缀），IPv4、IPv6 地址至少一个，“包含所有子域名”，备注不超过 60 字，启用。拒绝回环、未指定、组播和链路本地地址。精确域名的记录优先于上级域名的记录|
|后缀以外的域名|和 hosts 一样允许，页面标“替换公网域名”。没填的那种地址回答为空，不返回公网地址，否则设备会经 IPv6 连到公网服务器。没选“包含所有子域名”时，子域名照常问上游|
|分组|记录上的一个名称，最多 30 字：有记录的分组才存在，一条记录最多属于一个分组。分组只用来整理页面，不影响解析。改动后 `dns.conf` 不变的（分组、备注），只保存，不重启服务|
|导入|粘贴 hosts 内容。页面先列出要添加的，略过回环行、注释和已有的域名。要么全部加入，要么都不加|
|能否访问|记录的地址不在接口的客户端路由里时，标“连不到”；接口没有启用局域网网关时，除本机外的局域网地址也这样标|
|面板自己的域名|面板拒绝不认识的域名，所以指向本机的记录会给出 `sudo owohostctl config host add <域名>`|
|宿主机|自己的域名解析不变|
|查询日志|不保留|

### 客户端

设置里每个接口有一项“写进客户端配置”，添加接口时默认勾选。它把接口的客户端 DNS 设为服务端的 IPv4 隧道地址；客户端路由没有覆盖这个地址时，再加一条 `/32`。是否勾选直接从接口读出，在 WireGuard 页手工填的也算。取消勾选时改回上游地址。

- 设备上已有的配置不会自己变。页面列出接口的用户，可打开各自的配置和二维码；面板没有私钥的用户，给出要改的那一行（`DNS = 10.8.0.1`）。
- 不写第二个 DNS：设备会随意问其中一个，域名就会时好时坏。
- 停用 DNS 或去掉某个接口前先确认：仍在用它的设备连着隧道时解析不了任何域名，要改过配置才恢复。
- 浏览器的安全 DNS 指定了服务商，或安卓的私人 DNS 填了主机名时，会绕过这里，页面上写明。`use-application-dns.net` 回答“不存在”，Firefox 据此不默认开启自己的安全 DNS。

### 应用改动

设置和记录存在 `/var/lib/owohost-admin/dns.json`（0600），同目录的 `dns.conf` 由它生成。服务是 `owohost-dns.service`，运行 `/usr/sbin/dnsmasq --keep-in-foreground --conf-file=/var/lib/owohost-admin/dns.conf --pid-file=`；`/*.域名/` 写法要求 dnsmasq 2.86 或更新。dnsmasq 以 root 打开 53 端口，随后切换到自己的用户。

1. 检查是否有其他程序占用了所有地址或隧道地址的 53 端口；有就返回 `dnsPortTaken` 和程序名。
2. 把新配置写在旧文件旁边，用 `dnsmasq --test` 检查。
3. 替换文件，重启服务，查询其中一条记录（没有记录时，查后缀下一个编造的域名，应回答“不存在”）。
4. 任何一步失败，放回旧文件并重启，返回 `dnsFailed` 和 dnsmasq 的原话。
5. 刷新防火墙的保留入口。

接口停着不算错误：dnsmasq 会等着，接口启动后就应答。重启只会清掉缓存。卸载面板后 DNS 和 WireGuard、防火墙一样继续运行，已连接的设备不受影响。

|设置|`dns.conf` 里的内容|
|---|---|
|固定|`no-resolv`、`no-hosts`、`bind-dynamic`、`except-interface=lo`、`address=/use-application-dns.net/`|
|接口、上游、后缀|`interface=wg0`、`server=192.168.0.1`、`local=/home.arpa/`|
|单个域名|`host-record=git.home.arpa,192.168.0.21`、`local=/git.home.arpa/`|
|域名及其全部子域名|`address=/nas.home.arpa/192.168.0.20`、`local=/nas.home.arpa/`|
|后缀以外的单个域名|另加 `server=/*.www.example.com/#`，子域名仍问上游|
|上级域名已包含子域名时，其下的单个域名|另加 `address=/*.x.nas.home.arpa/192.168.0.20`、`local=/*.x.nas.home.arpa/`，它的子域名仍用上级记录的地址|

### 防火墙

保留入口增加可选的“接口”。DNS 启用时，只在它的 WireGuard 接口上保留 UDP 和 TCP 53（`iifname "wg0" udp dport 53 accept`）；不限定接口就会在每块网卡上放行。拒绝 53 端口的规则仍然优先，检查时会指出，ufw 和 firewalld 也一样。

第 5 步的刷新是共用的：面板换端口，新建、接管、删除 WireGuard 接口或改它的端口时也会调用。防火墙规则试用期间，试用中的和已确认的规则都会更新保留入口。

### 检查与告警

检查内容：服务在运行、每个接口上有应答、每个上游能应答、客户端 DNS 和路由、防火墙，并附服务最近 80 行日志。可以输入一个域名，看客户端会得到什么、来自记录还是上游。检查从本机发起，不能证明客户端一定连得通。

DNS 启用时，面板每分钟问一次特权服务。连续 2 分钟没有应答，发严重告警“内网 DNS 没有应答”（`dns:service`）；只有上游不通时发警告（`dns:upstream`）。恢复后自动解除。

### 接口

需要“主机访问”权限；写操作要再次输入密码并留记录。

|接口|作用|
|---|---|
|`GET /api/v1/admin/dns`|`{"installed","enabled","active","interfaces":[{"name","address","clientDns"}],"suffix","upstreams","records","health"}`|
|`PUT …/dns`|`{"enabled","interfaces":[{"name","clientDns"}],"suffix","upstreams"}`|
|`POST …/dns/records`|`{"records":[{"name","address","address6","below","comment","group","enabled"}]}`，添加一条或导入多条|
|`PUT`、`DELETE …/dns/records/{name}`|修改、删除一条记录，以完整域名标识|
|`POST …/dns/groups`|`{"name","names"}`：用这些记录新建分组|
|`PUT`、`DELETE …/dns/groups/{name}`|修改：`name` 改名，`names` 列出组内的全部记录，`enabled` 整组启用或停用；没写的不变。删除即解散，记录保留|
|`GET …/dns/diagnose`|`{"checks":[{"id","ok","detail"}],"logs"}`；带 `?name=` 时只返回 `{"lookup":{"name","addresses","source","record"}}`，来源为 `record`、`suffix`、`upstream` 或空|

停用只需 `{"enabled":false}`，设置会保留。错误代码：`notInstalled`、`dnsPortTaken`、`suffix`、`upstream`、`interface`、`name`、`address`、`comment`、`duplicate`、`tooMany`、`notFound`、`group`、`groupExists`、`groupEmpty`、`groupGone`、`dnsFailed`。操作记录：`dnsSettings`、`dnsRecordAdd`、`dnsRecordChange`、`dnsRecordDelete`、`dnsGroupAdd`、`dnsGroupChange`、`dnsGroupDelete`，详情为域名。特权服务在 Linux 的 `full` 档返回功能 `dns`。

### 页面

“内网 DNS”（`/dns`）放在“网络”分组，排在 WireGuard 后面；属于完整等级，启用后低等级也显示并标“使用中”。没有 dnsmasq 时显示安装卡片（组件 `dnsmasq`，软件包 `dnsmasq-base`）；没有面板管理的 WireGuard 接口时，给出 WireGuard 页的链接。

顶部卡片显示状态、接口及其 DNS 地址、后缀和上游，带“设置”“设置设备”（需要更新配置的用户）“诊断与日志”“停用”，以及查询域名的输入框。下面是记录表：域名、地址、范围、状态、说明、操作；有搜索、“导入 hosts”和页面唯一的实心按钮“添加记录”（停用时是“启用内网 DNS”）。添加、修改、导入和设置在对话框里完成，删除先确认。窄屏上每条记录变成一张卡片。

有记录设了分组后，表格按分组排列，按名称排序，“未分组”在最后；没有分组时保持平铺。组头和虚拟机列表的一样：可以折叠（浏览器会记住，搜索时自动展开），带“编辑”（名称和成员）“全部启用”“全部停用”和要先确认的“解散”。“新建分组”从已有记录里挑选。

### 已验证

2026-12-22，在 Linux 开发机的隔离网络命名空间里，用替身网卡试了 dnsmasq 2.92：上表的每种配置、精确域名优先于上级域名、没填的地址类型回答为空、UDP 和 TCP、不在其他网卡的地址上应答、接口还不存在时先启动、接口删除重建后继续应答、53 端口被占用（所有地址）时拒绝启动。同一天，特权服务本身也在那里用真实的 dnsmasq、`ss` 和 nftables（默认拒绝）跑过，从链路另一端查询：单个域名、子域名、替换的公网域名、上游域名（UDP 和 TCP），局域网一侧 53 端口不通，端口被占时返回 `dnsPortTaken`，300 条记录，改动失败后恢复原来的记录。还没试：带用户切换的 systemd 服务、Debian 里较旧的 dnsmasq、真实的 WireGuard 客户端。

暂不做：内网服务的反向代理和证书、给局域网提供解析、按用户返回不同结果、广告拦截、其他记录类型（CNAME、MX、TXT、SRV）、DNSSEC 校验、加密上游、Windows 主机。

## 概览自定义（FR-083）

每个账户可以自己安排概览。没改过的账户看到的和以前一样。

|编号|需求|模块|验证|
|---|---|---|---|
|FR-083|概览的组件可以添加、移走、换位置、改宽度并恢复默认，按账户保存；五个组件能直接操作：虚拟机电源、端口转发、网络唤醒、系统服务、灯光；另外五个只显示状态：告警、接下来的计划、最近操作、WireGuard、节点|overview、httpapi（overview、permissions）、Overview、OverviewCards、OverviewEdit、QuickCards、ViewCards、overviewLayout、schedule|Go 单元与接口测试；`arrange.mjs`：鼠标、触屏、键盘、选择器、移走确认、按账户保存、五个组件的操作、只看组件的内容和空状态、宽度和 axe；`access.mjs`：普通账户只看到能用的组件|

|方面|规则|
|---|---|
|组件|关键数字、最近 5 分钟、网络、存储、虚拟机概况、运行中的虚拟机占用、虚拟机、网络唤醒、端口转发、系统服务、灯光、告警、接下来的计划、最近操作、WireGuard、节点，登记在 `overviewLayout.ts` 的 `kinds`，每种最多放一个。“需要注意”始终在最上面，不能移走|
|列出哪些|账户没有权限、等级里没有那一页、宿主机没有对应功能的，不显示也不列出；已保存的位置留着，恢复权限后还在原处。需要的权限：虚拟机为操作；网络唤醒为虚拟机管理；端口转发和灯光为主机访问管理；系统服务为监控操作，且启用了主机访问。只看的组件跟着对应页面：能打开那一页就能放；WireGuard 还要已经安装|
|只看的组件|数据来自对应页面的接口，标题右边是去那一页的链接。告警列出当前的，没有时写最近一次；计划按下次开始的时间排，用宿主机的日期写“今天”“明天”，没有 VMware 时只列唤醒其他设备的；最近操作列 8 条，只标出没成功的；读不到新数据时保留上次内容并说明|
|宽度|窄、半行、整行，网格分 6 列（2、3、6）。一行放不满时由这一行最后一个补齐。内容区不到 66rem 时窄和半行都占一半，图表占整行；不到 44rem 只有一列，不显示宽度按钮|
|编辑|“编辑视图”进入，组件里的控件暂停使用。点一下拿起、再点放下，或按住拖过去。对准组件是交换（新加的则占它的位置，后面的顺延），边缘和组件之间的缝隙是插入：同一行里插到两个中间，两行之间插到下一行上面，用一条线标出位置；插回原处不算改动。拿着的和将被交换的都抖动；底部的条用文字说明放下后会怎样。键盘：“拿起”后用方向键选、Enter 放下、Esc 放回，另有前移和后移按钮。拿着组件时点右键和 Esc 一样：新加的丢弃，已在页面上的回到原处；触屏长按不算|
|选择器|整页淡入模糊遮罩，灯光照在选中的组件上，周围压暗。按侧栏的分组跳转，可输入筛选、左右拖动、用方向键和 Enter。已在页面上的用虚线框标明“已在概览”，看得到但不能选；打开、筛选和跳转分组时，灯光先落在还能添加的组件上|
|保存|“完成”时才提交，“取消”全部作废，保存失败则留在编辑状态。移走先确认。和默认一样时存为没有自定义，以后默认有变化会跟着变。读取布局失败时显示默认布局，不能编辑|
|操作|确认、密码和受保护虚拟机的规则与原页面相同，走同样的接口；后端照样检查权限|
|动效|减少动效时不抖动、不移动，描边和文字不变。减少透明度或关闭玻璃时遮罩不模糊|

存储：数据目录的 `overview.json`（0600），`{"schemaVersion":1,"accounts":{"<用户>":{"widgets":[{"id","size"}],"devices":[{"name","mac"}]}}}`。`size` 为 `narrow`、`half`、`full`；最多 40 个组件、50 台设备。文件损坏时改名保留，从默认开始。

|接口|内容|
|---|---|
|`GET /api/v1/overview`|`{"schemaVersion":1,"widgets":null 或 […],"devices":[…]}`，`null` 表示默认布局|
|`PUT /api/v1/overview/layout`|`{"widgets":null 或 […]}`，空列表是空页面|
|`PUT /api/v1/overview/devices`|`{"devices":[…]}`，MAC 地址统一成小写加冒号|

只读写当前登录账户自己的，登录即可用，受跨站保护，不需要再次输入密码，不写操作记录。错误码 `invalid`、`saveFailed`。

## 同步概览（FR-084）

|编号|需求|模块|验证|
|---|---|---|---|
|FR-084|管理员让已配对面板（FR-070）上的概览保持一致，可以自动同步，也可以只复制一次；外观和常用唤醒设备可选；这台主机显示不了的组件连同缺少的服务一起列出|overview（sync）、peer、httpapi（overview、peers、permissions）、OverviewSync、lookSync、Overview|`sync_test.go`：后改的为准、时钟不准、可选内容、换回、同步结束；`overview_sync_test.go`：两个 TLS 面板、拒绝、陌生人、无效内容、旧版面板；`sync.mjs`：浏览器里的两台真实面板|

|方面|规则|
|---|---|
|谁能用|只有超级管理员。对方主机上名称完全相同的账户视为同一个人。每次请求都检查它是否存在、是不是管理员；不是就不传输，并说明原因。因此已配对的面板能读写这类账户的概览，除此以外什么都不能改|
|入口|“编辑视图 → 同步”；有已配对的面板才出现|
|自动同步|在一边打开，两边都生效；任意一边关闭，两边都保留现有布局。改动立即发出，另外每 30 秒和打开概览时各比较一次。离线的面板上线后补上|
|复制一次|“从…复制”和“复制到…”只传当前内容，不建立同步|
|内容|布局必选。外观（深浅色、界面风格、语言、选中的网卡）默认勾选，常用唤醒设备默认不勾，各有复选框|
|第一次|布局或外观不同时，先问用哪一份，并显示各自上次改动的时间。唤醒设备在开始同步和复制时按 MAC 地址合并|
|冲突|每部分各记上次改动的时间，后改的为准。新改动的时间总比它替换的那次晚，所以某台主机时钟偏快也不会让页面改不动。对方给的时间比本机超前 10 分钟以上时整个请求都拒绝（`clockAhead`），页面提示校准时间；已经存下的这类时间，读取时改成当前时间并存回|
|换回|上一次被别的面板替换掉的布局和唤醒设备各保留一份，可以换回来，同步的面板跟着变。同时被替换的一起换回；不同时的先换回最近的，再点一次换回更早的|
|外观|平时只属于浏览器。同步期间，这个账户的所有浏览器都跟着变：`owo-look-at` 记录浏览器现有外观的时间。别处选的网卡，只有这台主机有同名网卡时才采用|
|缺少的服务|布局正在同步或来自别的面板时，概览按原因列出显示不了的组件：没有安装 VMware Workstation 或 WireGuard、没有开启主机访问管理、当前等级不包含、账户没有权限。点“知道了”后收起，名单变化时再出现；位置保留|

`overview.json` 里每个账户另有 `look`、`changed`（`widgets`、`devices`、`look`）、`links`（`{"<节点 id>":{"look","devices"}}`）、`previous`、`previousDevices` 和 `from`。已取消配对的面板，对应的同步会清掉。

|接口|内容|
|---|---|
|`GET /api/v1/overview`|另有 `look`、`lookAt`、`from`；管理员有已配对的面板时还有 `nodes`（`id`、`name`、`online`、`auto`、`look`、`devices`、`problem`、`at`）和 `previous`（`from`、`at`，以及换回时包含哪些：`layout`、`devices`）|
|`PUT /api/v1/overview/look`|`{"theme","style","lang","adapter"}`，登录即可用，只改自己的|
|`POST /api/v1/overview/sync`|立即交换，最多等 4 秒|
|`PUT /api/v1/overview/sync/{id}`|`{"look","devices","use":"" 或 "mine" 或 "theirs"}`；两边不同而没写 `use` 时返回 409 `differs`，带 `mineAt`、`theirsAt`|
|`DELETE /api/v1/overview/sync/{id}`|两边都停止；对方离线时，它下次交换时得知|
|`POST /api/v1/overview/sync/{id}`|`{"look","devices","to"}`：复制一次，`to` 为真时复制到对方|
|`POST /api/v1/overview/undo`|换回最近一次被替换的布局、唤醒设备，或两者|
|`POST /peer/v1/overview`|`{"op","account","link","parts"}`，`op` 为 `read`、`link`、`exchange`、`copy`、`unlink`；返回概览的各部分。每个面板可连发 60 次，之后每秒 2 次；其中写操作记录的 `link`、`copy`、`unlink` 另限连发 30 次，之后每 20 秒 1 次；超出回 429 `tooFast`|

错误码：`noAccount`、`notLinked`、`outdated`（对方返回 404）、`unreached`、`notFound`、`syncInvalid`、`clockAhead`、`tooFast`、`differs`、`saveFailed`。打开、关闭和复制写进两边的操作记录，定时交换不写。不改动主机，所以不要求再次输入密码。

## Windows 11 自动安装（FR-080）

Windows 11 的安装程序要求 TPM 2.0。Workstation 只能在界面里、并且只给加密的虚拟机添加虚拟 TPM，没有桌面的宿主机做不到。所以面板改为安装不带 TPM 的 Windows 11，并先让用户看清影响。

|编号|需求|模块|验证|
|---|---|---|---|
|FR-080|新建 Windows 11 虚拟机并自动安装，不带 TPM；向导先列出受影响的功能，用户确认后才能继续|winsetup、manage、vmx、vnc、NewVM、Windows11|Go 测试（用 Windows 生成的镜像，含模糊测试）、浏览器测试、临时虚拟机；测试虚拟机上完整安装一次|

### 流程

1. **基本信息**：选 Windows 11 后列出影响（安全更新、大版本升级、BitLocker、Windows Hello、管理策略与反作弊），勾选确认才能继续。固件只能用 UEFI。
2. **硬件**：至少 2 个 vCPU、4096 MiB 内存、64 GiB 磁盘，这是安装程序的要求。
3. **安装镜像**：面板读出 ISO 里有哪些版本。用户选自动或手动安装；自动安装再选版本、填用户名。
4. **确认**：显示所选方式，并说明开始安装即接受微软的许可条款。按钮为“创建并开始安装”。
5. 面板创建虚拟机、开机、通过“按任意键从光盘启动”，然后打开控制台页。

手动安装只创建虚拟机，适合要先到 Workstation 里添加 TPM 的用户。

### 规则

|事项|设计|
|---|---|
|读取镜像|在 ISO 的 UDF 文件系统里找 `sources/install.wim` 或 `install.esd`，只读其中的 XML 说明。要求 x64、客户端版、内部版本 22000 以上。镜像是上传的文件，所以每个长度都检查，并做模糊测试|
|应答文件|`autounattend.xml` 放在虚拟机目录里的小光盘 `owohost-setup.iso` 上，作为第二个光驱挂载，安装程序会自己找到。语言取自镜像|
|跳过的检查|只跳过 TPM（`LabConfig\BypassTPMCheck`）。安全启动不需要 TPM，保持开启|
|防止误清空|光盘装完后仍挂着。它的第一条命令发现磁盘里已有 Windows 就关机，所以再次从光盘启动不会清空系统。万一关机失败，它会一直等待，不会继续安装|
|账户|一个没有密码的本地管理员，因此光盘里没有机密。设密码之前，Windows 不允许它远程登录|
|版本|按镜像里的序号选择。应答文件里的密钥留空，安装程序就不会询问；装好后由用户自己激活|
|“按任意键”|开机后面板登录虚拟机的控制台（127.0.0.1 上的 VNC），每秒按一次字母 x，共 25 次。不用回车：在很快的宿主机上，回车可能点到安装程序的“取消”|
|时钟|所有新建的虚拟机都带 `hpet0.present`，与 Workstation 相同。缺少它时，Windows 11 在开着 Hyper-V 的宿主机上常卡在启动画面|
|磁盘|新建的 Windows 11 虚拟机用 NVMe 磁盘，与 Workstation 相同，Windows 自带驱动|
|克隆与删除|克隆出的虚拟机不带应答光盘；删除虚拟机时一并删除|

服务端按同样的规则检查：没有确认影响返回 `limitsNotAccepted`，镜像不对返回 `notWindows11`，其余返回 `invalidSpec`。

|接口|用途|
|---|---|
|`GET /api/v1/images/{name}/windows`|`editions`（`index`、`name`、`id`）、`language`、`build`；不是 Windows 11 时返回 422 `notWindows11`。需要虚拟机的“管理”权限|
|`POST /api/v1/vms`|新增 `acknowledged`（Windows 11 必填）和 `windows`（`edition`、`user`，表示自动安装）；虚拟机已创建但没能开机时，回应里有 `startError`|

没有做：保存加密虚拟机的密码。`vmrun -vp` 会让密码出现在进程列表里，vmrest 又不能传密码，而且 TPM 仍要到界面里添加。


## 部署与管理工具 owohostctl

状态：已实现。Windows 在开发机上从安装到卸载完整实测过；Linux 部分有单元测试，Debian 上未验收。2026-12-11 已把程序上传到生产宿主机并用 `DRY_RUN` 演练了部署脚本，安装需要 root，尚未执行。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|025|`owohostctl`：安装、启动、停止、重启、查看状态和日志、改配置、设密码、升级、回退、体检、卸载；无参数时进入菜单。Linux 和 Windows 各一个程序|cmd/owohostctl、internal/ctl|单元测试；Windows 真机从安装到卸载|

选择：命令行工具而不是网页。面板停下时才最需要管理它，网页做不到。

|系统|做法|
|---|---|
|Windows|按用户安装在 `%LOCALAPPDATA%\OwOHost`（`bin`、`data`、`logs`、`config.json`），**不需要管理员权限**。一个隐藏的计划任务在该用户登录时运行 `owohostctl run-panel`，它是个很小的守护程序：启动并盯着 `owohost`（和可选的 `vmrest`），崩溃后按 2、4、8…最多 60 秒的间隔重启，输出写入 `logs\owohost.log`（5 MiB 轮转一份）。子进程放进作业对象，守护程序无论怎么结束，子进程都跟着结束，不会留下占着端口的孤儿|
|Linux|沿用 `deploy/linux` 的 systemd 服务。`install` 把内嵌的 `install.sh` 和服务文件释放到临时目录运行，再写 `/etc/owohost/env`，面板原来在运行就重启它；启停走 `systemctl`，日志走 `journalctl`；需要 root|
|配置|Windows 存 `config.json`，vmrest 密码用 DPAPI 加密（只有同一 Windows 用户能解）另存为 `config.secret`；Linux 改 `/etc/owohost/env`，只动自己管的键，注释和其他键原样保留，文件权限 0600。值按需加引号，systemd 和 `owohostctl` 读回的内容完全一样；同一个键出现多次时都取最后一个|
|计划任务|用 XML 定义登录触发器，当前用户创建不需要提升权限；任务带 `-root`，不依赖环境变量。优先级为 5：默认的 7 会让面板和 vmrest 低于正常优先级|
|开机自启|`owohostctl autostart on\|off\|status`，安装时默认开启（`-autostart=false` 关闭）；重新安装沿用原来的选择，除非写了 `-autostart`。Linux 对 `owohost` 和它依赖的 `owohost-vmrest` 做 `systemctl enable\|disable`，从不碰 `owohost-guests`（关机时关闭虚拟机的钩子与自启开关无关）；Windows 启用或禁用登录任务，没有管理员权限就没有开机触发器，所以“开机”实际是“登录后”，要无人值守需为账户设置自动登录。状态读自 systemd 和任务定义里的 `<Enabled>`|
|状态|Windows 以守护程序的 pid 文件加进程映像名判断是否在运行，不解析本地化的 schtasks 输出；`status` 还会请求面板，说明是否需要登录|
|更新|`owohost` 在守护程序下自更新后以状态 75 退出，守护程序按最短间隔（2 秒）重启它，不再自己拉起新进程（环境变量 `OWOHOST_SUPERVISED=1`）|

安全约束：

- Linux 的 `owohost-guests` 服务停止时会关闭所有运行中的虚拟机，所以 `uninstall` 只 `disable` 它，从不 `stop`；停止或重启面板也只动 `owohost`。测试里有这一条。
- vmrest 密码不放命令行：从环境变量或交互输入读取，`config` 不显示它。
- 监听局域网地址、数据来源和端口在写入前先校验；非法值不会写进配置。
- `uninstall` 默认保留数据；`-purge` 才删密码、记录和备注，并要求确认（脚本里要加 `-yes`）。
- Linux 上 `-purge` 还删除 `/var/lib/owohost-admin`（SSH 证书颁发机构的密钥、WireGuard 记录），询问前先说明；不带时说明这个目录保留。装着 `owohost-firewall`、`owohost-dns` 时保留其中的 `firewall.nft`、`dns.conf`，因为这两个服务开机要读。`/etc/wireguard` 从不删除。
- Windows 上 `uninstall` 一并删除 `OwOHostAdmin` 服务和它的程序，带 `-purge` 时连记录一起删。这需要管理员权限；没有时在删除任何东西之前就拒绝。防火墙规则和 Linux 一样保留。正在运行的 `owohostctl.exe` 删不掉，所以先移到临时目录。
- `install` 会启动新装的面板；在终端里先询问。在脚本里重新安装时，原本停着的面板仍然停着。

未做：Windows 系统服务（需要管理员，且服务账户看不到用户会话里的虚拟机）、开机未登录时自启（登录触发器要求有人登录）、从 GitHub 下载并升级 `owohostctl` 自己。

## 告警

状态：已实现。Windows 开发机上从假虚拟机的意外停止到 webhook 送达、恢复、测试消息完整验过；Debian 生产机上还没配置渠道。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|026|状态变化时才通知：虚拟机意外停止、读不到清单、磁盘将满、反复登录失败、有新版本；通过 webhook 推送，页面显示当前告警、渠道状态和历史|alert、httpapi、Alerts|单元测试、浏览器端到端（本地接收端）|

规则每 5 秒评估一次（和清单读取同频），只在“出现”和“恢复”两个时刻发消息，状态没变不重复发。

|规则|条件|级别|恢复|
|---|---|---|---|
|虚拟机意外停止|上一轮在运行，这一轮不在运行，且 10 分钟内面板没做过能解释它的事：电源操作（包括面板没等到结束的）或恢复快照。读不到电源状态不算停止；面板正在操作这台虚拟机时，等操作结束再判断|受保护的虚拟机为严重，其他为警告|回到运行中，或已不在清单里|
|读不到清单|vmrest 离线、证书、认证、请求失败、响应无法识别，持续满 2 分钟|严重|清单恢复读取，或 Workstation 已卸载|
|磁盘将满|卷已用达到阈值，默认 90%|自己设，默认警告|降到阈值以下 5 个百分点（避免来回报），或不再挂载|
|性能阈值|指标持续达到阈值满所设时间，见下文|自己设|百分比降到阈值以下 5 个百分点，其他降到阈值的 90% 以下；规则关闭或虚拟机停止时也解除|
|反复登录失败|10 分钟内输错或被限速 ≥ 5 次，列出来源地址|警告|30 分钟内没有新的失败|
|有新版本|检测到可安装的新版本，每个版本只提示一次|提示|已更新|

细节：

- 面板刚启动或清单还没读到时，只记住当前状态，不报警，所以重启面板不会对已经关着的虚拟机发消息。
- 在 Workstation 里手动关机也算“意外”：面板分不出是谁做的，只知道不是它做的。要避免误报，请从面板操作，或接受这条消息。
- 宿主机没装 VMware Workstation 是正常情况：找不到 `vmrest` 程序，而 vmrest 本应在这台主机上时，不报“读不到清单”。装了但连不上仍然报警。
- 在清单断线期间不判断虚拟机状态，避免把断线当成停止。
- 比评估间隔更短的停止（5 秒内关了又开）看不到。

渠道是 webhook，一个或多个，格式写成 `格式=地址`（省略格式时为 `json`）：`json`（通用）、`text`（纯文本，如 ntfy）、`wecom` 和 `dingtalk`（同一种 `msgtype: text`）、`feishu`、`slack`、`discord`。消息首行是 `OwO! Host 告警`，钉钉机器人要求关键词时填 `OwO! Host`。消息先进队列（最多 100 条），由单独的协程发送，所以渠道不通时既不耽误规则评估，也不耽误灯光和蜂鸣器，它们最先得到通知；队列放不下的算失败。历史里立即出现这条记录，渠道试完之前显示“正在发送”。每个渠道失败时重试 3 次，间隔 1、3、5 秒；企业微信、飞书等在 HTTP 200 里用错误码报告失败的，也算失败。

安全：机器人地址里带密钥，所以

- 只通过环境变量 `OWOHOST_ALERT_WEBHOOKS`（空白分隔）传给面板，不用命令行参数（本机所有用户都能看到进程参数）；
- Linux 存在 `/etc/owohost/env`（仅 root 可读），Windows 与 vmrest 密码一起用 DPAPI 加密存放；
- 页面、日志和错误信息只显示格式和主机名，从不显示完整地址或路径；
- “发送测试”只在设置了密码后提供，因为它会让服务器向外发请求；
- 邮件见下一节：webhook 的地址在环境里，邮件的账号在页面里设置，两者的存放方式不同。

### 性能阈值

在“告警”页的卡片里，每项指标一条规则：是否启用、数值、持续时间（0–3600 秒）、级别。默认只启用宿主机的磁盘规则，所以升级后不会多出告警。

|范围|指标|
|---|---|
|宿主机|CPU、内存、任一挂载卷（百分比）；最忙网卡的上行、下行（MiB/s）|
|每台虚拟机|CPU、内存（百分比）；文件占用（GiB）；上行、下行（每秒包数，VMware 只提供这个单位）|

`GET`、`PUT /api/v1/alerts/thresholds` 读取和整体替换（`{"schemaVersion","host","vms"}`，每条规则 `{"enabled","value","duration","severity"}`），保存在 `thresholds.json`。读取要“系统”板块的查看权限，修改要管理权限，并写入操作记录。

### 邮件（SMTP）

在“设置”页的“邮件通知（SMTP）”里设置，不需要改文件或环境变量：

|项|说明|
|---|---|
|设置|服务器、端口、加密方式、用户名、密码或授权码、发件人、收件人（最多 10 个）、是否启用；内置 QQ、163、Gmail、Outlook / Microsoft 365、阿里企业邮箱的预设（填好服务器、端口、加密方式，并提示“授权码”或“应用专用密码”）|
|试发|“发送测试邮件”**用页面上填的值**发送，不必先保存；服务器、端口、加密方式和用户名都没改时，密码框留空表示用已保存的密码。每 3 秒最多一次。对方在一次发信里最多能发来 1 MiB，超出就断开，提示不像邮件服务器|
|存放|数据目录的 `email.json`（0600）；密码 Windows 上用 DPAPI 加密，Linux 上只靠文件权限。**密码只进不出**：接口只返回“是否已设置”，留空保存表示不改，有单独的“清除”选项。已保存的密码只属于当时的服务器、端口、加密方式和用户名：改了其中任何一项，保存和试发都要重新输入（`passwordNeeded`），页面在密码框下说明原因|
|权限|修改和试发要“系统”板块的管理权限，因为它们会让服务器连接你填的地址。修改和试发写入操作记录，写明服务器和端口，不含密码|
|加密|`STARTTLS`：服务器不支持就**拒绝发送**，绝不退回明文；`SSL/TLS`：连接一开始就加密；`不加密`：只允许不带登录的发送，或登录本机的中继（回环地址）。证书总是校验，主机名要和证书对上|
|登录方式|PLAIN、LOGIN、CRAM-MD5，按服务器提供的顺序选|
|邮件内容|UTF-8，正文 base64，标题和发件人显示名按 RFC 2047 编码；标题 `[OwO! Host 严重]`、`[OwO! Host 告警]` 或 `[OwO! Host 恢复]` 加事件名；头部字段里的换行一律去掉，收件人和发件人必须是合法地址，不能夹带头部|
|失败提示|把常见原因说成人话并保留服务器的原话：登录失败（提示用授权码）、发件人与账号不符或收件人被拒、连接被拒或超时、找不到主机、证书不被信任或域名对不上、端口和加密方式不匹配；错误里从不出现密码|
|发送|和 webhook 一样每次最多试 3 次，结果记在渠道状态里；一个渠道失败不影响另一个|

用 `owohostctl config alert list|add|rm` 管理渠道，添加时先校验格式和地址。历史保存在数据目录的 `alerts.jsonl`（保留最近 200 条，超过 1 MiB 转存一份），重启后仍在。顶栏在有告警时显示“N 个告警”，有严重告警时标红。

## 前端界面

状态：已实现。浏览器测试和 axe 检查在明、暗主题下通过。参考 aaPanel 的左侧导航与数字卡片、Proxmox VE 的紧凑列表与状态点；外观按企业控制台的做法：侧栏贴边，表面全部实色，只靠细线和底色分层，颜色留给操作和异常。这是“经典”界面；“玻璃”（FR-082）只换变量的值和外框，不换页面。保持现有页面、接口和操作流程不变。

|FR|交付物与验收|模块|验证|
|---|---|---|---|
|016|共用外框：顶栏（品牌、子页面的面包屑、提示、用户菜单）、贴边且可收起的分组侧栏、内容区；所有页面和登录页使用同一套。站内链接在已加载的面板里切换页面，不整页刷新；前进、后退照常，新标签页打开不受影响|web/main、nav、style|五种宽度无横向溢出，键盘可达，导航不遮挡标题；`layout.mjs` 检查各页面的几何关系、手机导航的高度和当前项位置，以及切换页面不刷新|
|017|明、暗、跟随系统共用一套语义 token；系统主题变化时实时跟随|web/style|双主题 axe 检查|
|018|概览先显示需要注意，再显示宿主机（数字、趋势图与网络卡片并排、存储），最后是虚拟机状态和排行，这是默认布局，账户可以改（FR-083）；虚拟机列表用状态点和带数量的筛选标签，名称链接到详情页，行首箭头在行下展开，电源按钮在上、网络信息在下|Overview、Inventory|浏览器测试沿用并补充|
|082|两套界面：经典（默认）和玻璃，在用户菜单里切换，不刷新，登录页也能切；页面、功能和地址完全相同。侧栏分组可折叠；设置分类显示|appearance、glass.css、theme.js、main、Settings、settings.css|`appearance.mjs`：切换、首次绘制前生效、退成不透明、折叠、两套界面在明暗主题下的宽度和 axe；`layout.mjs` 与 `layout.mjs glass`|

NFR-07 可访问性：正文对比度不低于 4.5:1，状态不只靠颜色；触屏（粗指针）上按钮、输入框和导航项不小于 44px；鼠标下按钮和输入框 36px，侧栏和表格行内按钮 32px，更小的图标按钮用伪元素补足命中区域；焦点可见且不被吸顶栏遮住；支持 200% 字号和 320px 宽；系统要求减少透明度、增强对比度或减少动态效果时照办。

### 布局

|宽度|导航|
|---|---|
|1024px 以上|左侧 216px，贴边、与顶栏相接，含分组标题和文字，每项 32px；底部按钮可收起成 56px 图标栏，选择会记住|
|650–1023px|左侧 56px，只显示图标；悬停或聚焦时在右侧显示名称，分组之间用分隔线。窗口太矮时图标栏可滚动（1024px 以上收起时也一样，展开按钮固定在底部），名称显示在栏外，不被裁切|
|650px 以下|品牌在顶栏，导航紧接其下一行，可横向滚动，高度不随页面长短变化；当前页的导航项自动排到最前，行尾几项至少完整显示；面包屑隐藏|

概览的指标卡和趋势图按内容自动排行：一张指标卡至少约 240px、一张趋势图至少约 384px，一行放得下几张就放几张，最后一行的几张平分整行宽度，不留空白格（指标数量会随显卡等变化）。

分组：最上面是概览和告警，没有标题；下面是宿主机、虚拟化、网络、账户与安全、系统（`main.tsx` 的 `groups` 和 `pages`）。1024px 以上点标题可折叠（记在浏览器的 `owo-nav-folded`，默认全部展开）；当前页始终显示，图标栏和手机导航总是列出全部页面。顶栏、侧栏和内容区都跟随主题：浅色主题用浅色侧栏，深色主题用深蓝侧栏，不单独设置。顶栏高 56px，吸顶，依次为品牌（Logo `web/src/logo.svg` 与名称，同一图标也用作网页图标）、面包屑、告警与更新提示、GitHub 仓库链接和用户菜单。仓库链接显示 GitHub 标志和 `OwOTeam/OwO-Host`，在新标签页打开；650px 以下只显示标志，名称留给读屏。

### 面板标题（FR-051）

管理多台宿主机时，浏览器里开着好几个面板，标签页都叫 “OwO! Host”。设置页最上面的“面板标题”给这一台起个名字（最多 40 个字符，不能换行，留空即不用）：

|位置|显示|
|---|---|
|浏览器标签页|标题放在最前：`生产机 · 设备 · OwO! Host`，标签页变窄时先截掉后面|
|顶栏|代替品牌旁的“宿主机面板”，过长时截断，悬停显示全文；650px 以下不显示|
|宿主机概览|作为页面标题，代替“宿主机概览”；主机名、发行版仍在下一行|

标题存在数据目录的 `title.json`。`GET /api/v1/title` 不需要登录，登录页也能显示是哪台机器，所以设置页提示不要写入机密；`PUT /api/v1/title`（`{"title"}`）要登录、受跨站保护，写入操作记录，不需要再次输入密码：它只是显示用的名字。其他已打开的标签页在下次检查登录状态（15 秒内）时跟着更新。面包屑只在子页面（新建、详情、编辑）出现，一级页面由侧栏表明位置。用户菜单里是外观、语言、等级、新手引导（FR-078）和退出；选了外观就关上，Esc 或点别处也关上。内容最大宽度 1600px。

概览的四个指标合在一张卡里，用细线分开，按内容区宽度（不是窗口宽度）自动换行，每张不窄于约 240px；内容区达到 66rem 时约 192px，五个正好一行。这时 5 分钟趋势和网络卡片左右并排、高度一致。存储和其他指标一样显示已用百分比。

网络指标分两行显示接收（向下箭头，主色）和发送（向上箭头，`--sent`），下方网络卡片的曲线用同样的颜色，读屏会读出文字。网络指标和下方的网络卡片显示同一块网卡，在网络卡片里选择。选择记在浏览器里（`owo-overview-interface`）；这块网卡暂时不在时先显示默认的（已连接且有地址的物理网卡，没有时才用其他网卡），回来后继续显示它。`GET /api/v1/host` 的网卡带 `virtual`，标出 VMware、Docker、网桥和 VPN 的网卡（`netcfg.Virtual`），列表里单独成组。

设置分五类：面板、通知、虚拟机、组件、危险区域。`/settings?part=notices` 直接打开一类；没显示的类仍保留在页面里，填到一半的内容不丢。不带参数时打开“面板”。

间距归属：页面外框（`main`）负责内边距、居中和区块之间的 20px 间距，区块本身不带外边距；标题下的说明行和连接状态离标题 8px；连接状态和电源状态紧跟在标题右侧。所有样式最终合进一个文件，所以页面样式表里的规则要以本页或本组件独有的类名开头，共用的类（按钮、字段、结果行、卡片）只在 `style.css` 定义一次。

### 虚拟机操作

|位置|内容|
|---|---|
|列表行|状态点、受保护标记、一个常用按钮（描边样式，实心按钮只留给“新建虚拟机”）：已关机或挂起为“开机”，运行中为“正常关机”，已暂停为“继续运行”|
|详情“高风险操作”|运行中的重启、暂停、挂起、强制关机，已暂停时的强制关机，单独一张卡放在右栏，与常用按钮分开，只有“强制关机”用红色|
|确认框|受保护的虚拟机先显示后果，再要求输入名称|

提交成功后状态点显示“正在开机 / 关机 / 重启 / 挂起 / 断电”，到下一轮采集变化或超时（重启 15 秒，其余 60 秒）后恢复。清单过期时按钮禁用并说明原因；无权操作时不显示操作列。客户机 IP 需要逐台查询，不放进列表。

### 其他界面规则

- 页面出错时，页面区域显示标题、简短说明和“重新加载”（`Boundary.tsx`），导航和其他页面照常使用。
- 虚拟机清单的数量写在筛选标签上（全部、运行中、已关机、挂起 / 暂停），不另设统计卡。
- 虚拟机详情在宽屏分两栏：左边是资源占用和网络，右边是配置、高风险操作和备注；窄屏排成一列，配置在最前。
- 概览顶部的“需要注意”只在有异常时出现：CPU 或内存不低于 90%、卷已用不低于 90%、没有已连接网卡、VMware 数据异常。
- 趋势图显示当前值和峰值，悬停读出该时刻的值。占用 75% 起标“偏高”，90% 起标“接近满载”。
- 设备页的搜索框按名称、厂商、标识过滤当前列表；标签上的数量不随搜索变化。
- 首屏由 `index.html` 里的内联脚本先应用已保存的主题，避免深色闪白。
- 按钮、链接和导航项都有悬停、按下、聚焦和禁用状态；按下时轻微缩小，减少动态效果时取消。键盘聚焦的元素滚动时留出顶栏高度。
- 界面文字按模块化语言包组织（`web/src/locales/{en,zh-CN}/`），带变量的句子用 `fmt` 占位符，不拼接。
- 列表排序用工具栏的下拉框，不做表头点击排序：手机上表头隐藏，两处做同一件事反而多余。

### 主题

沿用项目蓝白，不新增品牌色。颜色只通过变量使用，用 `light-dark()` 在同一处写明、暗两个值，不再复制整块暗色变量。变量：`--surface-2`（表头、详情底）、`--on-primary`、`--danger`、`--hover`、`--side-bg` 和 `--side-text`（侧栏）、`--track`（进度条底）、`--line-button`（按钮边线；输入框用更深的 `--line-strong`，对比度不低于 3:1）。状态色：运行绿、已关机灰、挂起和暂停琥珀、危险红，并配文字。

排版：字号只有五档，`--fs-s` 12px、`--fs` 14px（正文）、`--fs-m` 16px（分节标题）、`--fs-l` 22px（页面标题）、`--fs-xl` 28px（统计数字）；卡片标题用 14px 加粗。数字一律用等宽数字（`tabular-nums`），数值列右对齐；等宽字体只用于路径、MAC、ID 和命令。内存和容量按大小换算单位（8192 MiB 显示为 8 GiB）。

卡片：只有一种样式，标题行（标题，右侧放操作或采集时间）加内容，标题不加装饰。统计数字用正文颜色，表示状态的数字用状态色；主色只留给链接、主按钮和选中项。

颜色用量：选中项和未启用的状态用中性色（`--pick`、`--muted`），正常状态是绿点（`--live`）配普通文字，每页一个蓝色实底按钮（`--action`），需要注意用橙色，出错和删除用红色。

两套界面（FR-082）：`<html>` 上的 `data-interface` 为 `classic` 或 `glass`，记在浏览器的 `owo-interface`，由 `public/theme.js` 在首次绘制前设好。`style.css` 是经典；`glass.css` 只给同一批变量换值，并让外框浮起来，每条规则都以 `:root[data-interface="glass"]` 开头。页面样式只用变量，新页面在两套界面里都能用。玻璃只用于侧栏、顶栏、用户菜单和提示；卡片、表格、图表和对话框不透明。系统要求减少透明度、使用强制配色，或滚动掉帧（`appearance.ts` 设 `data-glass="off"`）时变成不透明。

玻璃界面的顶栏和侧栏在 650px 以上都固定在窗口上（`fixed`）。只让其中一个用 `sticky`，页面滚到头回弹时两者会脱开。

滚动条：主页面 12px，页面里的区域 8px，滑块更细、圆角，颜色取自 `--thumb`，没有箭头和底槽。标准属性 `scrollbar-color`、`scrollbar-width` 会让这套样式失效，只给不支持 `::-webkit-scrollbar` 的浏览器用；触屏沿用系统的。侧栏的滚动条平时透明，`useQuietScrollbar` 在滚动、指针移动和键盘聚焦时显示它，停下 1 秒后淡出；两侧始终留出位置，内容不移动。系统要求增强对比度时一直显示。

图标栏里的按钮按下时不缩小：`transform` 会让旁边的 `fixed` 名称改为相对按钮定位，撑出滚动条，按钮从指针下移开，点击丢失。

经典界面的表面：顶栏、侧栏、卡片和对话框都是实色，不用毛玻璃、渐变和光晕。卡片只有 1px 边线，没有阴影；阴影只用于浮在页面上方的菜单、对话框、提示和改配置的底部应用栏。系统要求增强对比度时加深所有边线。圆角：控件 6px，卡片 8px，对话框 12px。

状态：带圆点的状态用普通文字，只有圆点上色；关机是空心圆点，所以不看颜色也能区分。没有圆点的标签（如告警级别）保留底色。

数字与占用：大数字加 4px 进度条（`Meter`、`Bar`，在 `charts.tsx`），概览、虚拟机占用和镜像页共用。偏高用橙色，接近满载用红色。

### 保持不变

路由、接口、请求体、轮询间隔和确认流程。现有浏览器测试的选择器（`.pill`、`.vm-network`、`.meters`、`.panel`）继续有效；进入详情页的链接从“详情”改为虚拟机名称。

### 可用性目标

NFR-08 可用性按 ISO 9241-11 的有效性和效率衡量。每个大版本前请 3–5 位没参与开发的使用者，在测试虚拟机上完成下列任务，记录成功率、用时和出错次数：

|任务|目标|
|---|---|
|从概览发现需要注意的问题，并打开对应页面|全部完成，30 秒内|
|找到指定虚拟机并正常关机|全部完成，20 秒内，不误点其他虚拟机|
|查到一台虚拟机的客户机 IP 并复制|全部完成，15 秒内|
|配置邮件告警并发送测试邮件|全部完成，3 分钟内|
|恢复受保护虚拟机的一个快照|全部完成，不恢复错快照|

状态：还没有做过第一次走查。
