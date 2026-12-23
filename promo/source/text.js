// Every word the video and covers show, per language. `cues` are seconds into a segment, matched to the voice:
// browser = the cards give way to the browser button (02), tags = the three pills (03), checks = the checklist (14).
// `tap` is the centre of the power button in the phone screenshot. A segment may also override the camera `keys` or highlights `hl` set in comp.html, for layouts that differ by language.
const githubMark = '<path d="M12 .5a11.5 11.5 0 0 0-3.6 22.4c.6.1.8-.3.8-.6v-2c-3.2.7-3.9-1.5-3.9-1.5-.5-1.3-1.3-1.7-1.3-1.7-1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.7-1.6-2.6-.3-5.3-1.3-5.3-5.7 0-1.3.5-2.3 1.2-3.1-.1-.3-.5-1.5.1-3.1 0 0 1-.3 3.2 1.2a11 11 0 0 1 5.8 0c2.2-1.5 3.2-1.2 3.2-1.2.6 1.6.2 2.8.1 3.1.8.8 1.2 1.9 1.2 3.1 0 4.4-2.7 5.4-5.3 5.7.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6A11.5 11.5 0 0 0 12 .5z"/>';
window.TEXT = {
  zh: {
    cues: { browser: 3.0, tags: [1.75, 2.9, 3.6], checks: [0.4, 2.5, 4.5, 6.4] },
    tap: [279.5, 773], badge: "✓ 已开机", pain: ["远程桌面", "走去书房", "按电源键"], browser: "打开浏览器就行",
    about: "装在宿主机上的管理面板", tags: ["开源免费", "单个程序", "Linux / Windows"], linuxOnly: "仅 Linux",
    checks: ["只在局域网监听，不碰公网", "全程 HTTPS", "用这台主机的账户登录", "每一步操作都有记录"],
    termNote: "# 装成系统服务，开机自启", panelUrl: "https://192.168.1.10:8780",
    search: "GitHub 搜 OwO-Host", searchIcon: githubMark, where: "github.com/OwOTeam/OwO-Host", star: "Star", meta: "AGPL-3.0 开源 · 中文 / English 界面",
    cover: { badge: "开源 · 免费", title: "躺床上，<br>管好<em>家里的虚拟机</em>", sub: "一个浏览器标签，管宿主机和 VMware 虚拟机" },
    segs: {
      "01": { head: "躺床上，<br>给书房的<em>虚拟机</em>开个机", sub: "躺在床上，给书房电脑里的虚拟机开个机。" },
      "02": { head: "不用远程桌面<br><em>不用走过去</em>", sub: "不用远程桌面，也不用走过去，打开浏览器就行。" },
      "03": { sub: "它叫 OwO! Host，开源免费，一个程序就能装好。" },
      "04": { chip: "01 看得见", head: "整台机器<br><em>一眼看清</em><span class='sm'>CPU · 内存 · 硬盘 · 网卡 · 显卡</span>", sub: "CPU、内存、硬盘、网卡、显卡，实时数字加五分钟趋势，一屏看完。" },
      "05": { chip: "01 看得见", head: "硬盘健康<br>和<em>温度</em>", sub: "硬盘的健康状况和温度，也都看得到。" },
      "06": { chip: "02 管得动", head: "开关机<br><em>网页里点一下</em>", sub: "虚拟机的开关机、快照、改配置，都在网页里点一下就行。" },
      "07": { chip: "02 管得动", head: "每台虚拟机<br>占用多少<em>看得见</em>", sub: "每台虚拟机占了多少 CPU、内存和硬盘，一目了然。" },
      "08": { chip: "02 管得动", head: "虚拟机画面<br><em>直接在浏览器里</em>", sub: "虚拟机的画面，直接在浏览器里操作。" },
      "09": { chip: "02 管得动", head: "<em>定时开关</em><br>远程唤醒", sub: "还能按时间自动开关，或者唤醒局域网里的其他电脑。" },
      "10": { chip: "03 连得回", head: "人在外面？<br><em>扫码连回家</em>", sub: "人在外面？面板帮你装好 WireGuard。" },
      "11": { chip: "03 连得回", head: "人在外面？<br><em>扫码连回家</em>", sub: "扫个二维码，就能连回家。" },
      "12": { chip: "03 连得回", head: "防火墙改错了？<br><em>90 秒自动恢复</em>", sub: "防火墙每次修改先试用 90 秒，改错了会自动恢复。" },
      "13": { chip: "03 连得回", head: "端口转发<br><em>动态域名</em>", sub: "端口转发和动态域名，也都在这里。" },
      "14": { chip: "04 放得心", head: "安全是<br><em>默认设置</em>", sub: "面板只在局域网监听，全程 HTTPS，用这台主机自己的账户登录。" },
      "15": { chip: "04 放得心", head: "谁做过什么<br><em>都有记录</em>", sub: "谁在什么时候做了什么，都有记录。" },
      "16": { chip: "04 放得心", head: "面板停了<br><em>虚拟机照常跑</em>", sub: "就算面板停了，虚拟机也照常运行。" },
      "17": { chip: "05 装得快", head: "<em>一条命令</em>安装", sub: "Linux 和 Windows 都能装，一条命令就能装好。" },
      "18": { chip: "05 装得快", head: "网页里<br><em>一键更新</em>", sub: "以后有新版本，在网页里一键更新。" },
      "19": { sub: "GitHub 搜 OwO-Host，觉得有用，就点个 Star 吧。" },
    },
  },
  en: {
    cues: { browser: 2.8, tags: [2.3, 3.0, 4.5], checks: [0.9, 3.0, 5.1, 6.8] },
    tap: [263.5, 772.5], badge: "✓ Powered on", pain: ["Remote desktop", "Walk to the PC", "Press the button"], browser: "Open a browser",
    about: "A web panel for the host and its VMs", tags: ["Free", "Open source", "Linux / Windows"], linuxOnly: "Linux only",
    checks: ["Listens on the LAN only", "HTTPS all the way", "Sign in with a host account", "Every action is logged"],
    termNote: "# runs as a service, starts at boot", panelUrl: "https://192.168.1.10:8780",
    search: "OwO-Host on GitHub", searchIcon: githubMark, where: "github.com/OwOTeam/OwO-Host", star: "Star", meta: "AGPL-3.0 · English / 中文",
    cover: { badge: "Free · Open source", title: "Run your VMs<br><em>from your bed</em>", sub: "Your host and VMs, in one browser tab" },
    segs: {
      "01": { head: "Start a <em>VM</em><br>from your bed", sub: "Start a virtual machine on the PC in your study, without leaving your bed." },
      "02": { head: "No remote desktop<br><em>No walking over</em>", sub: "No remote desktop, no walking over. Just open a browser." },
      "03": { sub: "Meet OwO! Host. It's free, open source, and just one program to install." },
      "04": { chip: "01 See", head: "The whole machine<br><em>at a glance</em><span class='sm'>CPU · memory · disks · network · GPU</span>", sub: "CPU, memory, disks, network and graphics, live, with five-minute trends, all on one page." },
      "05": { chip: "01 See", head: "Drive health<br>and <em>temperature</em>", sub: "Drive health and temperature are here too." },
      "06": { chip: "02 Control", head: "Power on and off<br><em>with one click</em>", sub: "Power on, shut down, take snapshots, change settings. It's all a click away.", hl: [[1272, 336, 123, 40, 0.72, 1]] },
      "07": { chip: "02 Control", head: "See what<br><em>each VM uses</em>", sub: "See how much CPU, memory and disk space each virtual machine is using." },
      "08": { chip: "02 Control", head: "The VM's screen<br><em>in your browser</em>", sub: "Use a virtual machine's screen right in the browser." },
      "09": { chip: "02 Control", head: "<em>Power schedules</em><br>and Wake-on-LAN", sub: "Turn machines on and off on a schedule, or wake other computers on your network.", hl: [[252, 402, 806, 50, 0.55, 1]] },
      "10": { chip: "03 Connect", head: "Away from home?<br><em>Scan to connect</em>", sub: "Away from home? The panel sets up WireGuard for you." },
      "11": { chip: "03 Connect", head: "Away from home?<br><em>Scan to connect</em>", sub: "Scan a QR code, and you're connected." },
      "12": { chip: "03 Connect", head: "Firewall mistake?<br><em>Undone in 90 s</em>", sub: "Every firewall change gets a 90-second trial. If it goes wrong, it rolls back by itself.", hl: [[246, 280, 772, 116, 0.3, 1]] },
      "13": { chip: "03 Connect", head: "Port forwarding<br><em>Dynamic DNS</em>", sub: "Port forwarding and dynamic DNS are here as well." },
      "14": { chip: "04 Trust", head: "Secure<br><em>by default</em>", sub: "The panel listens on your local network only, always uses HTTPS, and you sign in with an account on the host." },
      "15": { chip: "04 Trust", head: "Who did what<br><em>is on record</em>", sub: "Who did what, and when, is all on record." },
      "16": { chip: "04 Trust", head: "Panel stopped?<br><em>VMs keep running</em>", sub: "Even if the panel stops, your virtual machines keep running." },
      "17": { chip: "05 Install", head: "Installs with<br><em>one command</em>", sub: "It runs on Linux and Windows, and installs with one command." },
      "18": { chip: "05 Install", head: "Updates in<br><em>one click</em>", sub: "When there's a new version, update with one click on the web page.", hl: [[259, 547, 179, 48, 0.4, 1]] },
      "19": { sub: "Search for OwO-Host on GitHub. If you find it useful, give it a star." },
    },
  },
};
// Xiaohongshu: the Chinese version without anything that leads off the site. No panelUrl: the address bar shows the name only.
TEXT.xhs = {
  ...TEXT.zh, panelUrl: "", search: "有问题，评论区见", where: "免费 · Linux / Windows", star: "收藏",
  searchIcon: '<path d="M4 3h16a2.5 2.5 0 0 1 2.5 2.5v9A2.5 2.5 0 0 1 20 17h-8l-5.5 4.5V17H4a2.5 2.5 0 0 1-2.5-2.5v-9A2.5 2.5 0 0 1 4 3z"/>',
  segs: { ...TEXT.zh.segs, "19": { sub: "记住这个名字：OwO! Host。觉得有用，就点个收藏吧。" } },
};
/** The page's language (?lang=), its words, and the elements that take their text or screenshot from it. */
window.LANG = new URLSearchParams(location.search).get("lang") || "zh";
window.T = TEXT[LANG];
window.fillPage = () => {
  document.documentElement.lang = LANG === "en" ? "en" : "zh-CN";
  for (const el of document.querySelectorAll("[data-t]")) el.innerHTML = el.dataset.t.split(".").reduce((o, k) => o[k], T);
  for (const el of document.querySelectorAll("img[data-shot]")) el.src = `shots/${LANG}/${el.dataset.shot}`;
};
