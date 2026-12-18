// Package alert watches the panel's own readings and tells an administrator when something needs
// attention: a VM stopped that nobody stopped, vmrest is gone, a disk is nearly full, someone is
// guessing the password, a new version exists. It speaks only when the situation changes.
package alert

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
)

type Severity string

const (
	Critical Severity = "critical"
	Warning  Severity = "warning"
	Info     Severity = "info"
)

var rank = map[Severity]int{Critical: 0, Warning: 1, Info: 2}

// Alert is one situation. Key identifies it, so a later reading can resolve it.
type Alert struct {
	Key      string    `json:"key"`
	Severity Severity  `json:"severity"`
	Title    string    `json:"title"`
	Detail   string    `json:"detail"`
	Since    time.Time `json:"since"`
}

// Event is a change: an alert started (firing) or ended (resolved).
type Event struct {
	Alert
	Kind string    `json:"kind"` // "firing" or "resolved"
	At   time.Time `json:"at"`
}

type Machine struct {
	ID, Name, Power string
	Protected       bool
}

type Volume struct {
	Path    string
	Percent float64
}

// Drive is what a physical drive says about itself.
type Drive struct {
	Device, Model string
	Failing       bool     // it predicts its own failure, or has no spare blocks left
	Troubles      []string // readable signs of trouble, without the temperature
	Temperature   *int     // nil while it sleeps or does not say
	TooHot        int
}

type LoginFailure struct {
	At     time.Time
	Client string
}

// Inputs is everything one evaluation looks at. The caller gathers it, so the rules stay pure.
type Inputs struct {
	Now             time.Time
	Machines        []Machine
	InventoryStatus string
	InventoryKnown  bool // a clean inventory has been read at least once
	Volumes         []Volume
	Drives          []Drive // nil while nothing could be read
	LoginFailures   []LoginFailure
	// PowerDone is when the panel last carried out a power action on each VM successfully.
	PowerDone map[string]time.Time
	// UpdateTag is the newer version that can be installed, or "".
	UpdateTag string
	// Peers are the paired panels; Online is false once one has stopped answering.
	Peers []Peer
}

type Peer struct {
	ID, Name string
	Online   bool
}

const (
	// A stop soon after a power action from this panel is the administrator's doing.
	expectedWindow = 10 * time.Minute
	// vmrest may be slow for a moment; only a lasting outage is worth a message.
	inventoryGrace = 2 * time.Minute
	diskFire       = 90.0
	diskResolve    = 85.0
	coolDown       = 5 // degrees below the limit before a hot drive counts as cool
	loginBurst     = 5
	loginWindow    = 10 * time.Minute
	loginQuiet     = 30 * time.Minute
)

// inventoryProblem lists the inventory states that mean the panel cannot see the VMs.
var inventoryProblem = map[string]string{
	"offline":       "无法连接 vmrest",
	"certificate":   "vmrest 的 HTTPS 证书不受信任",
	"unauthorized":  "vmrest 认证失败",
	"upstreamError": "vmrest 请求失败",
	"invalid":       "vmrest 返回的内容无法识别",
	"apiError":      "面板读不到虚拟机清单",
}

var powerNames = map[string]string{
	"poweredOff": "已关机", "suspended": "已挂起", "paused": "已暂停", "unknown": "状态未知",
}

type Engine struct {
	wasOn        map[string]bool
	primed       bool
	inventoryBad time.Time
	active       map[string]Alert
}

func NewEngine() *Engine {
	return &Engine{wasOn: map[string]bool{}, active: map[string]Alert{}}
}

// Evaluate looks at the inputs and returns what changed since the last call.
func (e *Engine) Evaluate(in Inputs) []Event {
	var out []Event
	fire := func(key string, sev Severity, title, detail string) {
		if _, on := e.active[key]; on {
			return
		}
		a := Alert{Key: key, Severity: sev, Title: title, Detail: detail, Since: in.Now}
		e.active[key] = a
		out = append(out, Event{Alert: a, Kind: "firing", At: in.Now})
	}
	resolve := func(key, detail string) {
		a, on := e.active[key]
		if !on {
			return
		}
		delete(e.active, key)
		a.Detail = detail
		out = append(out, Event{Alert: a, Kind: "resolved", At: in.Now})
	}

	e.vms(in, fire, resolve)
	e.inventory(in, fire, resolve)
	e.disks(in, fire, resolve)
	e.drives(in, fire, resolve)
	e.logins(in, fire, resolve)
	e.update(in, fire, resolve)
	e.peers(in, fire, resolve)
	return out
}

type fireFunc func(key string, sev Severity, title, detail string)
type resolveFunc func(key, detail string)

func (e *Engine) vms(in Inputs, fire fireFunc, resolve resolveFunc) {
	if !in.InventoryKnown {
		return
	}
	seen := map[string]bool{}
	for _, m := range in.Machines {
		seen[m.ID] = true
		key := "vm:" + m.ID
		switch on := m.Power == "poweredOn"; {
		case on:
			resolve(key, m.Name+" 已恢复运行")
			e.wasOn[m.ID] = true
		case e.wasOn[m.ID] && e.primed:
			e.wasOn[m.ID] = false
			if done, ok := in.PowerDone[m.ID]; ok && in.Now.Sub(done) <= expectedWindow && !done.After(in.Now) {
				continue // the administrator did it from this panel
			}
			sev := Warning
			if m.Protected {
				sev = Critical
			}
			state := powerNames[m.Power]
			if state == "" {
				state = m.Power
			}
			fire(key, sev, "虚拟机 "+m.Name+" 意外停止",
				"当前状态："+state+"。不是通过本面板操作的，请确认是否有人在 Workstation 里关了它，或客户机自己关机。")
		case !e.wasOn[m.ID]:
			e.wasOn[m.ID] = false
		}
	}
	for id := range e.wasOn {
		if !seen[id] {
			delete(e.wasOn, id)
			delete(e.active, "vm:"+id)
		}
	}
	e.primed = true
}

func (e *Engine) inventory(in Inputs, fire fireFunc, resolve resolveFunc) {
	reason, bad := inventoryProblem[in.InventoryStatus]
	if !bad {
		e.inventoryBad = time.Time{}
		if in.InventoryStatus == "connected" || in.InventoryStatus == "partial" {
			resolve("inventory", "已恢复读取虚拟机清单")
		}
		return
	}
	if e.inventoryBad.IsZero() {
		e.inventoryBad = in.Now
	}
	if in.Now.Sub(e.inventoryBad) >= inventoryGrace {
		fire("inventory", Critical, "读不到虚拟机清单",
			reason+"。面板显示的是上次读到的清单，虚拟机的实际状态可能已经变化。")
	}
}

func (e *Engine) disks(in Inputs, fire fireFunc, resolve resolveFunc) {
	present := map[string]bool{}
	for _, v := range in.Volumes {
		key := "disk:" + v.Path
		present[key] = true
		switch {
		case v.Percent >= diskFire:
			fire(key, Warning, "磁盘 "+v.Path+" 快满了", fmt.Sprintf("已用 %.1f%%。", v.Percent))
		case v.Percent < diskResolve:
			resolve(key, fmt.Sprintf("已降到 %.1f%%", v.Percent))
		}
	}
	for key := range e.active {
		if strings.HasPrefix(key, "disk:") && !present[key] {
			delete(e.active, key)
		}
	}
}

func (e *Engine) drives(in Inputs, fire fireFunc, resolve resolveFunc) {
	if in.Drives == nil {
		return
	}
	present := map[string]bool{}
	for _, d := range in.Drives {
		name := strings.TrimSpace(d.Device + " " + d.Model)
		failing, trouble, hot := "smart-failing:"+d.Device, "smart-trouble:"+d.Device, "smart-hot:"+d.Device
		present[failing], present[trouble], present[hot] = true, true, true
		switch {
		case d.Failing:
			delete(e.active, trouble) // the worse message replaces it
			fire(failing, Critical, "硬盘 "+d.Device+" 可能很快损坏", name+"："+strings.Join(d.Troubles, "，")+"。请尽快备份上面的数据并更换。")
		case len(d.Troubles) > 0:
			resolve(failing, name+" 不再预报故障")
			fire(trouble, Warning, "硬盘 "+d.Device+" 有损坏迹象", name+"："+strings.Join(d.Troubles, "，")+"。请确认备份，并留意数字是否继续增加。")
		default:
			resolve(failing, name+" 不再预报故障")
			resolve(trouble, name+" 已恢复正常")
		}
		if d.Temperature == nil {
			continue
		}
		switch t := *d.Temperature; {
		case t >= d.TooHot:
			fire(hot, Warning, "硬盘 "+d.Device+" 温度过高", fmt.Sprintf("%s：%d ℃，建议低于 %d ℃。请检查风扇和通风。", name, t, d.TooHot))
		case t <= d.TooHot-coolDown:
			resolve(hot, fmt.Sprintf("%s 已降到 %d ℃", name, t))
		}
	}
	for key := range e.active {
		if strings.HasPrefix(key, "smart-") && !present[key] {
			delete(e.active, key) // the drive was taken out
		}
	}
}

func (e *Engine) logins(in Inputs, fire fireFunc, resolve resolveFunc) {
	recent, quiet := 0, true
	clients := map[string]bool{}
	for _, f := range in.LoginFailures {
		age := in.Now.Sub(f.At)
		if age < loginQuiet {
			quiet = false
		}
		if age <= loginWindow {
			recent++
			clients[f.Client] = true
		}
	}
	if recent >= loginBurst {
		names := make([]string, 0, len(clients))
		for c := range clients {
			names = append(names, c)
		}
		sort.Strings(names)
		fire("login", Warning, "有人在反复尝试登录",
			fmt.Sprintf("%d 分钟内输错密码 %d 次，来源：%s。", int(loginWindow.Minutes()), recent, strings.Join(names, "、")))
	}
	if quiet {
		resolve("login", "30 分钟内没有再出现失败的登录")
	}
}

func (e *Engine) update(in Inputs, fire fireFunc, resolve resolveFunc) {
	for key := range e.active {
		if tag, ok := strings.CutPrefix(key, "update:"); ok && tag != in.UpdateTag {
			resolve(key, "已更新或已不再提示")
		}
	}
	if in.UpdateTag != "" {
		fire("update:"+in.UpdateTag, Info, "有新版本 "+in.UpdateTag, "在“软件更新”页查看更新说明并安装。")
	}
}

// peers warns while a paired panel does not answer; an unpaired one is forgotten.
func (e *Engine) peers(in Inputs, fire fireFunc, resolve resolveFunc) {
	known := map[string]bool{}
	for _, p := range in.Peers {
		key := "peer:" + p.ID
		known[key] = true
		if p.Online {
			resolve(key, "又能连上了。")
		} else {
			fire(key, Warning, "节点 "+p.Name+" 失联", "配对的 OwO! Host 面板没有回应。请检查那台主机是否开机、网络是否通畅。")
		}
	}
	for key := range e.active {
		if strings.HasPrefix(key, "peer:") && !known[key] {
			resolve(key, "已取消配对。")
		}
	}
}

// Active returns the alerts that are firing now, most severe first.
func (e *Engine) Active() []Alert {
	out := make([]Alert, 0, len(e.active))
	for _, a := range e.active {
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b Alert) int {
		if r := rank[a.Severity] - rank[b.Severity]; r != 0 {
			return r
		}
		return a.Since.Compare(b.Since)
	})
	return out
}
