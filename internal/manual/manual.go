// Package manual is the command-line manual. `owovmctl help` and the panel's 命令行手册 page both
// print this table, so the two never disagree. Tests in cmd/owovmctl check it against the commands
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

// Setting is a key of `owovmctl config set`.
type Setting struct {
	Key     string `json:"key"`
	Summary string `json:"summary"`
	Example string `json:"example"`
}

var Sections = []Section{
	{Title: "安装与服务", Program: "owovmctl", Commands: []Command{
		{Name: "", Usage: "owovmctl", Summary: "打开交互菜单", Details: "在终端里不带参数运行时打开菜单，常用操作都能选；在脚本里运行时打印本帮助。"},
		{Name: "install", Usage: "owovmctl install [-source vmware] [-listen <IP>] [-port 8780] [-protect <名称>]…", Summary: "安装并启动面板，缺少的信息会逐项询问",
			Details:  "其他参数：-binary 要安装的程序，-endpoint vmrest 地址，-host 额外域名，-vm-user 与 -vm-dir（Linux），-manage-vmrest（Windows 由本工具启动 vmrest），-no-start 只安装，-autostart=false 不自启。可以重复运行。",
			Examples: []string{"sudo owovmctl install -source vmware -listen 192.168.1.10 -protect owo-vm-production", "owovmctl install -source vmware -manage-vmrest"}},
		{Name: "uninstall", Usage: "owovmctl uninstall [-purge] [-yes]", Summary: "卸载，默认保留数据", Details: "-purge 同时删除密码、记录、备注和配置，需要确认；脚本里加 -yes。Linux 上关机钩子只停用、不停止，运行中的虚拟机不受影响。", Admin: true},
		{Name: "start", Usage: "owovmctl start", Summary: "启动面板", Admin: true},
		{Name: "stop", Usage: "owovmctl stop", Summary: "停止面板，运行中的虚拟机不受影响", Admin: true},
		{Name: "restart", Usage: "owovmctl restart", Summary: "重启面板，改配置后用它生效", Admin: true},
		{Name: "autostart", Usage: "owovmctl autostart on|off|status", Summary: "开机自动启动面板", Details: "Windows 上是登录后启动；无人值守需要为该账户设置自动登录。", Admin: true},
		{Name: "status", Usage: "owovmctl status", Summary: "查看是否在运行、程序版本、地址和是否需要登录"},
		{Name: "logs", Usage: "owovmctl logs [-n 100] [-f]", Summary: "查看面板日志", Details: "-n 行数，-f 持续输出，Ctrl+C 结束。", Examples: []string{"owovmctl logs -n 300", "owovmctl logs -f"}},
		{Name: "url", Usage: "owovmctl url", Summary: "打印面板地址"},
		{Name: "doctor", Usage: "owovmctl doctor", Summary: "体检并给出修复建议"},
		{Name: "version", Usage: "owovmctl version", Summary: "打印本工具的版本"},
		{Name: "help", Usage: "owovmctl help", Summary: "打印本帮助"},
	}},
	{Title: "配置", Program: "owovmctl", Commands: []Command{
		{Name: "config", Usage: "owovmctl config", Summary: "查看当前配置", Details: "密码只显示是否已设置；告警渠道只显示格式和主机名。"},
		{Name: "config", Usage: "owovmctl config set <项> <值>", Summary: "修改一项配置，可用的项见下表", Details: "改完会提示重启面板生效。vmrest-password 不带值时在终端里询问，避免留在命令历史里。",
			Examples: []string{"owovmctl config set vm-dir /srv/vms", "owovmctl config set listen 192.168.1.10", "owovmctl config set vmrest-password"}, Admin: true},
		{Name: "config", Usage: "owovmctl config protect add|rm <虚拟机名称>", Summary: "受保护的虚拟机：关机、重启、挂起、恢复或删除快照前要输入名称，也不能从面板删除", Examples: []string{"owovmctl config protect add owo-vm-production"}, Admin: true},
		{Name: "config", Usage: "owovmctl config host add|rm <域名>", Summary: "浏览器访问面板时可用的额外域名", Admin: true},
		{Name: "config", Usage: "owovmctl config alert list|add <格式>=<地址>|rm <序号>", Summary: "告警推送渠道",
			Details:  "格式：json、text、wecom、dingtalk、feishu、slack、discord。地址里带密钥，只存放在仅 root 可读的文件（Windows 上加密），页面上只显示主机名。",
			Examples: []string{"owovmctl config alert add wecom=https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…", "owovmctl config alert rm 1"}, Admin: true},
		{Name: "passwd", Usage: "owovmctl passwd", Summary: "设置管理员密码", Details: "第一次设置只能在宿主机上做；之后也可以在面板的“设置”页修改。", Admin: true},
		{Name: "vmrest-setup", Usage: "owovmctl vmrest-setup", Summary: "设置 vmrest 的账号和密码", Admin: true},
	}},
	{Title: "更新与回退", Program: "owovmctl", Commands: []Command{
		{Name: "update", Usage: "owovmctl update [-yes]", Summary: "从 GitHub 检测、下载、验签并更新面板", Details: "Linux 上程序属于 root 时要用 sudo，密码只在终端里输入。", Examples: []string{"sudo owovmctl update"}, Admin: true},
		{Name: "autoapply", Usage: "owovmctl autoapply on|off|status", Summary: "让面板里的“下载并更新”无需密码完成", Platforms: []string{"linux"}, Admin: true},
		{Name: "admin", Usage: "owovmctl admin on|off|status", Summary: "开启面板的主机访问管理：Linux 上是 WireGuard、用户与组、SSH 和防火墙，Windows 上是防火墙",
			Details: "开启后有一个特权服务只接受面板用户的连接，只做这几页上的操作。Windows 上要在“以管理员身份运行”的终端里执行，面板升级后再运行一次。关闭不撤销已做的修改。", Admin: true},
		{Name: "services", Usage: "owovmctl services list|add <服务>|rm <服务>", Summary: "决定面板能启停哪些系统服务，默认一个都不能",
			Details: "名单只能在宿主机上改，网页里不能。面板自己的服务不能加入。先用 owovmctl admin on 开启主机访问管理。", Examples: []string{"sudo owovmctl services add nginx"}, Admin: true},
		{Name: "upgrade", Usage: "owovmctl upgrade <owovm 程序>", Summary: "用本地的程序文件替换面板", Admin: true},
		{Name: "rollback", Usage: "owovmctl rollback", Summary: "换回升级前的程序；再运行一次换回来", Admin: true},
	}},
	{Title: "面板程序 owovm", Program: "owovm", Commands: []Command{
		{Name: "", Usage: "owovm [-source none|mock|vmware] [-listen 127.0.0.1] [-port 8780] [-data <目录>]", Summary: "启动面板",
			Details: "常用参数：-endpoint vmrest 地址，-protect 受保护的虚拟机（可重复），-host 额外域名，-tls-cert 与 -tls-key 证书，-vm-dir 新建虚拟机的目录，-images 镜像目录，-update-check=false 关闭更新检测，-terminal 开启网页终端，-admin-socket 主机访问管理服务的套接字。监听局域网地址前必须设置密码。通常由 owovmctl 安装的服务启动。"},
		{Name: "passwd", Usage: "owovm passwd [-data <目录>]", Summary: "直接写入管理员密码文件"},
		{Name: "version", Usage: "owovm version", Summary: "打印面板版本"},
		{Name: "apply-update", Usage: "owovm apply-update [-data <目录>] [-auto]", Summary: "安装面板已下载并验证的更新", Details: "面板无权改写程序文件时，“软件更新”页会给出这条命令。", Examples: []string{"sudo owovm apply-update -data /var/lib/owovm"}, Admin: true},
		{Name: "rollback", Usage: "owovm rollback", Summary: "把程序和 owovm.previous 互换", Admin: true},
		{Name: "admin-agent", Usage: "owovm admin-agent -user <面板用户> [-panel-port 8780] [-socket <套接字>] [-state <目录>]", Summary: "主机访问管理的特权服务，由 owovm-admin.service（Linux）或 OwOVMAdmin 服务（Windows）启动", Details: "用 owovmctl admin on 开启，不需要手动运行。", Admin: true},
	}},
}

// Settings are the keys `owovmctl config set` accepts, in the order it lists them.
var Settings = []Setting{
	{"source", "数据来源：none、mock 或 vmware", "vmware"},
	{"endpoint", "vmrest 地址，Linux 上可用 unix:/// 套接字", "http://127.0.0.1:8697"},
	{"listen", "监听的 IP，或 auto：设了密码后用局域网地址，否则仅本机；局域网地址改用 HTTPS", "auto"},
	{"port", "端口", "8780"},
	{"update-check", "是否每 6 小时检测新版本", "true"},
	{"vmrun", "vmrun 程序路径", "/usr/bin/vmrun"},
	{"vm-dir", "新建虚拟机的目录；不设置就不能新建", "/srv/vms"},
	{"images", "系统镜像目录，默认在数据目录下", "/srv/iso"},
	{"vmrest-user", "vmrest 用户名", "owovm"},
	{"vmrest-password", "vmrest 密码，不带值时在终端里询问", ""},
	{"manage-vmrest", "Windows：由本工具一并启动 vmrest", "true"},
	{"vmrest-path", "Windows：vmrest 程序路径", `C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe`},
	{"terminal", "网页终端、SSH 连接和密钥管理；需要管理员密码，默认关闭", "on"},
}

// SettingKeys lists the keys of Settings.
func SettingKeys() []string {
	keys := make([]string, len(Settings))
	for i, s := range Settings {
		keys[i] = s.Key
	}
	return keys
}
