// Package alert watches the panel's own readings and tells an administrator when something needs
// attention: a VM stopped that nobody stopped, vmrest is gone, a disk is nearly full, someone is
// guessing the password, a new version exists. It speaks only when the situation changes.
package alert

import (
	"owohost/internal/i18n"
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
	// Texts holds the title and detail in every language, so each reader gets their own. Title and
	// Detail are the default language; history written before languages existed has only those.
	Texts map[i18n.Lang]Text `json:"texts,omitempty"`
}

// Text is the wording of an alert in one language.
type Text struct {
	Title  string `json:"title"`
	Detail string `json:"detail"`
}

// NewAlert words an alert in every language.
func NewAlert(key string, sev Severity, title, detail i18n.Message, since time.Time) Alert {
	a := Alert{Key: key, Severity: sev, Since: since, Texts: map[i18n.Lang]Text{}}
	for _, l := range i18n.Languages() {
		a.Texts[l] = Text{title.In(l), detail.In(l)}
	}
	a.Title, a.Detail = a.Texts[i18n.Default()].Title, a.Texts[i18n.Default()].Detail
	return a
}

// In is the alert worded in l, without the other languages.
func (a Alert) In(l i18n.Lang) Alert {
	if t, ok := a.Texts[l]; ok {
		a.Title, a.Detail = t.Title, t.Detail
	}
	a.Texts = nil
	return a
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
	"offline":       "Cannot reach vmrest",
	"certificate":   "The vmrest HTTPS certificate is not trusted",
	"unauthorized":  "vmrest authentication failed",
	"upstreamError": "The vmrest request failed",
	"invalid":       "vmrest returned something unrecognized",
	"apiError":      "The panel cannot read the VM inventory",
}

var powerNames = map[string]string{
	"poweredOff": "powered off", "suspended": "suspended", "paused": "paused", "unknown": "unknown",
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
	fire := func(key string, sev Severity, title, detail i18n.Message) {
		if _, on := e.active[key]; on {
			return
		}
		alert := NewAlert(key, sev, title, detail, in.Now)
		e.active[key] = alert
		out = append(out, Event{Alert: alert, Kind: "firing", At: in.Now})
	}
	resolve := func(key string, detail i18n.Message) {
		alert, on := e.active[key]
		if !on {
			return
		}
		delete(e.active, key)
		texts := map[i18n.Lang]Text{}
		for l, text := range alert.Texts {
			texts[l] = Text{text.Title, detail.In(l)}
		}
		alert.Texts, alert.Detail = texts, detail.In(i18n.Default())
		out = append(out, Event{Alert: alert, Kind: "resolved", At: in.Now})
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

type fireFunc func(key string, sev Severity, title, detail i18n.Message)
type resolveFunc func(key string, detail i18n.Message)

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
			resolve(key, i18n.M("%s is running again", m.Name))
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
			fire(key, sev, i18n.M("VM %s stopped unexpectedly", m.Name),
				i18n.M("Current state: %s. This was not done from this panel; check whether someone shut it down in Workstation or the guest powered itself off.", i18n.M(state)))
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
			resolve("inventory", i18n.M("The VM inventory can be read again"))
		}
		return
	}
	if e.inventoryBad.IsZero() {
		e.inventoryBad = in.Now
	}
	if in.Now.Sub(e.inventoryBad) >= inventoryGrace {
		fire("inventory", Critical, i18n.M("Cannot read the VM inventory"),
			i18n.M("%s. The panel shows the inventory read last; the VMs' actual state may have changed.", i18n.M(reason)))
	}
}

func (e *Engine) disks(in Inputs, fire fireFunc, resolve resolveFunc) {
	present := map[string]bool{}
	for _, v := range in.Volumes {
		key := "disk:" + v.Path
		present[key] = true
		switch {
		case v.Percent >= diskFire:
			fire(key, Warning, i18n.M("Disk %s is almost full", v.Path), i18n.M("%.1f%% used.", v.Percent))
		case v.Percent < diskResolve:
			resolve(key, i18n.M("Down to %.1f%%", v.Percent))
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
		troubles := i18n.List{}
		for _, t := range d.Troubles {
			troubles = append(troubles, i18n.M(t))
		}
		failing, trouble, hot := "smart-failing:"+d.Device, "smart-trouble:"+d.Device, "smart-hot:"+d.Device
		present[failing], present[trouble], present[hot] = true, true, true
		switch {
		case d.Failing:
			delete(e.active, trouble) // the worse message replaces it
			fire(failing, Critical, i18n.M("Drive %s may fail soon", d.Device), i18n.M("%s: %s. Back up its data soon and replace it.", name, troubles))
		case len(d.Troubles) > 0:
			resolve(failing, i18n.M("%s no longer predicts failure", name))
			fire(trouble, Warning, i18n.M("Drive %s shows signs of damage", d.Device), i18n.M("%s: %s. Check your backups and watch whether the numbers keep growing.", name, troubles))
		default:
			resolve(failing, i18n.M("%s no longer predicts failure", name))
			resolve(trouble, i18n.M("%s is back to normal", name))
		}
		if d.Temperature == nil {
			continue
		}
		switch t := *d.Temperature; {
		case t >= d.TooHot:
			fire(hot, Warning, i18n.M("Drive %s is too hot", d.Device), i18n.M("%s: %d ℃, should stay below %d ℃. Check fans and airflow.", name, t, d.TooHot))
		case t <= d.TooHot-coolDown:
			resolve(hot, i18n.M("%s is down to %d ℃", name, t))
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
		sources := i18n.List{}
		for _, n := range names {
			sources = append(sources, n)
		}
		fire("login", Warning, i18n.M("Repeated sign-in attempts"),
			i18n.M("%[2]d wrong passwords within %[1]d minutes, from: %[3]s.", int(loginWindow.Minutes()), recent, sources))
	}
	if quiet {
		resolve("login", i18n.M("No failed sign-in for 30 minutes"))
	}
}

func (e *Engine) update(in Inputs, fire fireFunc, resolve resolveFunc) {
	for key := range e.active {
		if tag, ok := strings.CutPrefix(key, "update:"); ok && tag != in.UpdateTag {
			resolve(key, i18n.M("Updated, or no longer announced"))
		}
	}
	if in.UpdateTag != "" {
		fire("update:"+in.UpdateTag, Info, i18n.M("New version %s available", in.UpdateTag), i18n.M("See the release notes and install it on the \"Software update\" page."))
	}
}

// peers warns while a paired panel does not answer; an unpaired one is forgotten.
func (e *Engine) peers(in Inputs, fire fireFunc, resolve resolveFunc) {
	known := map[string]bool{}
	for _, p := range in.Peers {
		key := "peer:" + p.ID
		known[key] = true
		if p.Online {
			resolve(key, i18n.M("Reachable again."))
		} else {
			fire(key, Warning, i18n.M("Node %s is unreachable", p.Name), i18n.M("The paired OwO! Host panel does not answer. Check that the host is on and the network works."))
		}
	}
	for key := range e.active {
		if strings.HasPrefix(key, "peer:") && !known[key] {
			resolve(key, i18n.M("Unpaired."))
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
