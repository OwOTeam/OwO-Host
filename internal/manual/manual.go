// Package manual is the command-line manual. `owohostctl help` and the panel's 命令行手册 page both
// print this table, so the two never disagree. Tests in cmd/owohostctl check it against the commands
// each program accepts.
package manual

// Command is one command line, with what it does.
type Command struct {
	Name      string   `json:"name"`  // the first word after the program, used to find it
	Usage     string   `json:"usage"` // the full syntax
	Summary   string   `json:"summary"`
	Details   string   `json:"details,omitempty"`
	Examples  []string `json:"examples,omitempty"`
	Platforms []string `json:"platforms,omitempty"` // "linux", "windows"; empty means both
	Admin     bool     `json:"admin,omitempty"`     // needs root on Linux
}

// Section groups commands by task.
type Section struct {
	Title    string    `json:"title"`
	Program  string    `json:"program"`
	Commands []Command `json:"commands"`
}

// Setting is a key of `owohostctl config set`.
type Setting struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	Example string `json:"example"`
}

var Sections = []Section{
	{Title: "安装与服务", Program: "owohostctl", Commands: []Command{
		{Name: "", Usage: "owohostctl", Summary: "打开交互菜单", Details: "在终端里不带参数运行时打开菜单，常用操作都能选；在脚本里运行时打印本帮助。"},
		{Name: "install", Usage: "owohostctl install [-source vmware] [-listen <IP>] [-port 8780] [-protect <名称>]…", Summary: "安装并启动面板，缺少的信息会逐项询问",
			Details:  "其他参数：-binary 要安装的程序，-endpoint vmrest 地址，-host 额外域名，-vm-user 与 -vm-dir（Linux），-manage-vmrest（Windows 由本工具启动 vmrest），-no-start 只安装，-autostart=false 不自启。可以重复运行。",
			Examples: []string{"sudo owohostctl install -source vmware -listen 192.168.1.10 -protect owo-vm-production", "owohostctl install -source vmware -manage-vmrest"}},
		{Name: "uninstall", Usage: "owohostctl uninstall [-purge] [-yes]", Summary: "卸载，默认保留数据", Details: "-purge 同时删除登录入口、权限组、记录、备注和配置，需要确认；脚本里加 -yes。Linux 上关机钩子只停用、不停止，运行中的虚拟机不受影响。", Admin: true},
		{Name: "start", Usage: "owohostctl start", Summary: "启动面板", Admin: true},
		{Name: "stop", Usage: "owohostctl stop", Summary: "停止面板，运行中的虚拟机不受影响", Admin: true},
		{Name: "restart", Usage: "owohostctl restart", Summary: "重启面板，改配置后用它生效", Admin: true},
		{Name: "autostart", Usage: "owohostctl autostart on|off|status", Summary: "开机自动启动面板", Details: "Windows 上是登录后启动；无人值守需要为该账户设置自动登录。", Admin: true},
		{Name: "status", Usage: "owohostctl status", Summary: "查看是否在运行、程序版本、地址和是否需要登录"},
		{Name: "logs", Usage: "owohostctl logs [-n 100] [-f]", Summary: "查看面板日志", Details: "-n 行数，-f 持续输出，Ctrl+C 结束。", Examples: []string{"owohostctl logs -n 300", "owohostctl logs -f"}},
		{Name: "url", Usage: "owohostctl url", Summary: "打印面板地址"},
		{Name: "doctor", Usage: "owohostctl doctor", Summary: "体检；在终端里能修的逐项询问", Details: "会真的登录 vmrest。能自动修的有：启动面板、开启自启、修复登录服务（Linux）、设置 vmrest 账号、重启 vmrest；每修一项再体检一次。在脚本里只报告。"},
		{Name: "version", Usage: "owohostctl version", Summary: "打印本工具的版本"},
		{Name: "help", Usage: "owohostctl help", Summary: "打印本帮助"},
	}},
	{Title: "配置", Program: "owohostctl", Commands: []Command{
		{Name: "config", Usage: "owohostctl config", Summary: "查看当前配置", Details: "密码只显示是否已设置；告警渠道只显示格式和主机名。"},
		{Name: "config", Usage: "owohostctl config set <项> <值>", Summary: "修改一项配置，可用的项见下表", Details: "改完会提示重启面板生效。vmrest-password 不带值时在终端里询问，避免留在命令历史里。",
			Examples: []string{"owohostctl config set vm-dir /srv/vms", "owohostctl config set listen 192.168.1.10", "owohostctl config set vmrest-password"}, Admin: true},
		{Name: "config", Usage: "owohostctl config protect add|rm <虚拟机名称>", Summary: "受保护的虚拟机：关机、重启、挂起、恢复或删除快照前要输入名称，也不能从面板删除", Examples: []string{"owohostctl config protect add owo-vm-production"}, Admin: true},
		{Name: "config", Usage: "owohostctl config host add|rm <域名>", Summary: "浏览器访问面板时可用的额外域名", Admin: true},
		{Name: "config", Usage: "owohostctl config alert list|add <格式>=<地址>|rm <序号>", Summary: "告警推送渠道",
			Details:  "格式：json、text、wecom、dingtalk、feishu、slack、discord。地址里带密钥，只存放在仅 root 可读的文件（Windows 上加密），页面上只显示主机名。",
			Examples: []string{"owohostctl config alert add wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…", "owohostctl config alert rm 1"}, Admin: true},
		{Name: "entry", Usage: "owohostctl entry [reset | set <入口>]", Summary: "查看或更换登录入口：浏览器要先打开 https://地址/<入口>，其他路径一律 404",
			Details: "不带参数时显示完整的登录地址。reset 随机换一个，set 指定一个（6 到 64 个字母、数字、- 或 _）。换了以后面板重启，所有人从新地址重新登录。Linux 上要用 sudo。", Examples: []string{"sudo owohostctl entry", "sudo owohostctl entry reset"}, Admin: true},
		{Name: "vmrest-setup", Usage: "owohostctl vmrest-setup", Summary: "设置 vmrest 的账号和密码，同时交给面板", Details: "以虚拟机所属用户写进 vmrest，保存到面板配置，再重启 vmrest 和面板。密码 8 到 12 位，含大写字母、小写字母、数字和符号。", Admin: true},
	}},
	{Title: "更新与回退", Program: "owohostctl", Commands: []Command{
		{Name: "update", Usage: "owohostctl update [-yes]", Summary: "从 GitHub 检测、下载、验签并更新面板", Details: "Linux 上程序属于 root 时要用 sudo，密码只在终端里输入。", Examples: []string{"sudo owohostctl update"}, Admin: true},
		{Name: "autoapply", Usage: "owohostctl autoapply on|off|status", Summary: "让面板里的“下载并更新”无需密码完成", Platforms: []string{"linux"}, Admin: true},
		{Name: "admin", Usage: "owohostctl admin on|off|status", Summary: "开启面板的主机访问管理：Linux 上是 WireGuard、用户与组、SSH、防火墙和 USB 存储，Windows 上是防火墙",
			Details: "特权服务只接受面板用户的连接，只做这几页上的操作。Linux 上它一直运行，负责核对登录密码；off 只关掉主机访问管理，不影响登录。Windows 上要在“以管理员身份运行”的终端里执行，面板升级后再运行一次。关闭不撤销已做的修改。", Admin: true},
		{Name: "services", Usage: "owohostctl services list|add <服务>|rm <服务>", Summary: "决定面板能启停哪些系统服务，默认一个都不能",
			Details: "名单只能在宿主机上改，网页里不能。面板自己的服务不能加入。先用 owohostctl admin on 开启主机访问管理。", Examples: []string{"sudo owohostctl services add nginx"}, Admin: true},
		{Name: "upgrade", Usage: "owohostctl upgrade <owohost 程序>", Summary: "用本地的程序文件替换面板", Admin: true},
		{Name: "migrate", Usage: "owohostctl migrate [owohost 程序]", Summary: "把改名前的 OwO! VM 安装迁移为 OwO! Host",
			Details:  "目录、配置、服务和计划任务改用新名字，原来开着的服务照样开着，虚拟机不停。install 和 upgrade 会先自动做这一步。Windows 上旧版装了防火墙服务时，要在“以管理员身份运行”的终端里执行。下个版本去掉。",
			Examples: []string{"sudo ./owohostctl migrate"}, Admin: true},
		{Name: "rollback", Usage: "owohostctl rollback", Summary: "换回升级前的程序；再运行一次换回来", Admin: true},
	}},
	{Title: "面板程序 owohost", Program: "owohost", Commands: []Command{
		{Name: "", Usage: "owohost [-source none|mock|vmware] [-listen 127.0.0.1] [-port 8780] [-data <目录>]", Summary: "启动面板",
			Details: "常用参数：-endpoint vmrest 地址，-protect 受保护的虚拟机（可重复），-host 额外域名，-tls-cert 与 -tls-key 证书，-vm-dir 新建虚拟机的目录，-images 镜像目录，-update-check=false 关闭更新检测，-terminal 开启网页终端，-admin-socket 特权服务的套接字。用这台主机的账户登录。通常由 owohostctl 安装的服务启动。"},
		{Name: "version", Usage: "owohost version", Summary: "打印面板版本"},
		{Name: "apply-update", Usage: "owohost apply-update [-data <目录>] [-auto]", Summary: "安装面板已下载并验证的更新", Details: "面板无权改写程序文件时，“软件更新”页会给出这条命令。", Examples: []string{"sudo owohost apply-update -data /var/lib/owohost"}, Admin: true},
		{Name: "rollback", Usage: "owohost rollback", Summary: "把程序和 owohost.previous 互换", Admin: true},
		{Name: "admin-agent", Usage: "owohost admin-agent -user <面板用户> [-access auth|full] [-panel-port 8780] [-socket <套接字>] [-state <目录>]", Summary: "特权服务：核对登录密码，开启主机访问管理后还做那几页上的操作；由 owohost-admin.service（Linux）或 OwOHostAdmin 服务（Windows）启动", Details: "auth 只核对密码，full 再加上主机访问管理。由 owohostctl 安装和 owohostctl admin on|off 设置，不需要手动运行。", Admin: true},
	}},
}

// Settings are the keys `owohostctl config set` accepts, in the order it lists them.
var Settings = []Setting{
	{"source", "数据来源：none、mock 或 vmware", "vmware"},
	{"endpoint", "vmrest 地址，Linux 上可用 unix:/// 套接字", "http://127.0.0.1:8697"},
	{"listen", "监听的 IP，或 auto：默认路由所在的局域网地址；局域网地址改用 HTTPS", "auto"},
	{"port", "端口", "8780"},
	{"update-check", "是否每 6 小时检测新版本", "true"},
	{"vmrun", "vmrun 程序路径", "/usr/bin/vmrun"},
	{"vm-dir", "新建虚拟机的目录；不设置就不能新建", "/srv/vms"},
	{"images", "系统镜像目录，默认在数据目录下", "/srv/iso"},
	{"vmrest-user", "vmrest 用户名", "owohost"},
	{"vmrest-password", "vmrest 密码，不带值时在终端里询问", ""},
	{"manage-vmrest", "Windows：由本工具一并启动 vmrest", "true"},
	{"vmrest-path", "Windows：vmrest 程序路径", `C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe`},
	{"terminal", "网页终端、SSH 连接和密钥管理，只给超级管理员；默认关闭", "on"},
}

// SettingKeys lists the keys of Settings.
func SettingKeys() []string {
	keys := make([]string, len(Settings))
	for i, s := range Settings {
		keys[i] = s.Key
	}
	return keys
}
