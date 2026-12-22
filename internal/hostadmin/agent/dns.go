package agent

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"owohost/internal/firewall"
	"owohost/internal/hostadmin"
)

const (
	dnsFile = "dns.json"
	dnsUnit = "owohost-dns.service"
	// dnsProbe is a name that never exists, for a DNS without records; dnsOutside is one every
	// server on the internet knows (RFC 2606).
	dnsProbe   = "owohost-check"
	dnsOutside = "example.com"
)

func (a *Agent) dnsConf() string { return filepath.Join(a.Paths.State, "dns.conf") }

func (a *Agent) loadDNS() (hostadmin.DNS, error) {
	d := hostadmin.DNS{Suffix: hostadmin.DefaultDNSSuffix, Interfaces: []string{}, Upstreams: []netip.Addr{}, Records: []hostadmin.DNSRecord{}}
	return d, a.loadJSON(dnsFile, &d)
}

// ownAddresses are this host's addresses, without the network's length.
func ownAddresses() []netip.Addr {
	var out []netip.Addr
	addrs, _ := net.InterfaceAddrs()
	for _, one := range addrs {
		if p, err := netip.ParsePrefix(one.String()); err == nil {
			out = append(out, p.Addr().Unmap())
		}
	}
	return out
}

// dnsInterfaces are the managed interfaces DNS answers on.
func (a *Agent) dnsInterfaces(d hostadmin.DNS) ([]hostadmin.Interface, error) {
	managed, err := a.managed()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(managed, func(i hostadmin.Interface) bool { return !slices.Contains(d.Interfaces, i.Name) }), nil
}

type dnsInterfaceView struct {
	Name      string `json:"name"`
	Address   string `json:"address"`
	ClientDNS bool   `json:"clientDns"` // its client configurations name this server
}

type dnsRecordView struct {
	hostadmin.DNSRecord
	Public      bool `json:"public"`      // replaces a public name
	Unreachable bool `json:"unreachable"` // clients cannot get to one of its addresses
	ThisHost    bool `json:"thisHost"`
}

// dnsHealth is how DNS does right now; nil while it is off.
type dnsHealth struct {
	Answers  bool `json:"answers"`
	Upstream bool `json:"upstream"` // at least one upstream server answers
}

func (a *Agent) dnsView(r *http.Request) (any, error) {
	d, err := a.loadDNS()
	if err != nil {
		return nil, err
	}
	managed, err := a.managed()
	if err != nil {
		return nil, err
	}
	own := ownAddresses()
	used := []hostadmin.Interface{}
	interfaces := []dnsInterfaceView{}
	for _, i := range managed {
		if slices.Contains(d.Interfaces, i.Name) {
			used = append(used, i)
			interfaces = append(interfaces, dnsInterfaceView{i.Name, i.Address.Addr().String(), i.UsesDNS()})
		}
	}
	records := make([]dnsRecordView, len(d.Records))
	for n, rec := range d.Records {
		v := dnsRecordView{DNSRecord: rec, Public: d.Public(rec.Name)}
		for _, addr := range rec.Addresses() {
			v.ThisHost = v.ThisHost || slices.Contains(own, addr)
			v.Unreachable = v.Unreachable || slices.ContainsFunc(used, func(i hostadmin.Interface) bool { return !i.Reaches(addr, own) })
		}
		records[n] = v
	}
	upstreams := d.Upstreams
	if len(upstreams) == 0 {
		upstreams = a.suggestUpstreams(managed, own)
	}
	view := map[string]any{
		"schemaVersion": 1, "installed": a.Run.Has("dnsmasq"), "enabled": d.Enabled, "active": false, "interfaces": interfaces,
		"suffix": d.Suffix, "upstreams": strs(upstreams), "records": records, "health": nil,
	}
	if d.Enabled {
		active := a.systemctl(r.Context(), "is-active", dnsUnit) == "active"
		view["active"] = active
		view["health"] = a.dnsHealth(r.Context(), d, used, active)
	}
	return view, nil
}

// suggestUpstreams is what clients ask today: the interfaces' DNS, else the host's own servers.
func (a *Agent) suggestUpstreams(managed []hostadmin.Interface, own []netip.Addr) []netip.Addr {
	var texts []string
	for _, i := range managed {
		texts = append(texts, strs(i.DNS)...)
	}
	for _, file := range a.Paths.Resolv {
		data, _ := os.ReadFile(file)
		for _, line := range strings.Split(string(data), "\n") {
			if f := strings.Fields(line); len(f) == 2 && f[0] == "nameserver" {
				texts = append(texts, f[1])
			}
		}
	}
	for _, text := range texts {
		if one, err := hostadmin.ParseDNSUpstreams([]string{text}, own); err == nil {
			return one
		}
	}
	return []netip.Addr{}
}

// dnsHealth asks the service and every upstream server at the same time. An interface that is
// stopped cannot be asked and is no fault of the service.
func (a *Agent) dnsHealth(ctx context.Context, d hostadmin.DNS, used []hostadmin.Interface, active bool) dnsHealth {
	var wait sync.WaitGroup
	answers := make([]bool, len(used))
	for n, i := range used {
		wait.Go(func() {
			answers[n] = a.systemctl(ctx, "is-active", unit(i.Name)) != "active" || a.dnsAnswers(ctx, d, i) == nil
		})
	}
	upstream := make([]bool, len(d.Upstreams))
	for n, server := range d.Upstreams {
		wait.Go(func() { upstream[n] = a.upstreamAnswers(ctx, server) })
	}
	wait.Wait()
	return dnsHealth{Answers: active && !slices.Contains(answers, false), Upstream: slices.Contains(upstream, true)}
}

func (a *Agent) upstreamAnswers(ctx context.Context, server netip.Addr) bool {
	answer, err := a.ask(ctx, server, dnsOutside, typeA)
	return err == nil && answer.Code == dnsOK
}

// dnsAnswers asks the service on one interface for a record it must know.
func (a *Agent) dnsAnswers(ctx context.Context, d hostadmin.DNS, i hostadmin.Interface) error {
	server := i.Address.Addr()
	if n := slices.IndexFunc(d.Records, func(r hostadmin.DNSRecord) bool { return r.Enabled }); n >= 0 {
		want := d.Records[n].Addresses()[0]
		kind := uint16(typeA)
		if want.Is6() {
			kind = typeAAAA
		}
		answer, err := a.ask(ctx, server, d.Records[n].Name, kind)
		if err == nil && !slices.Contains(answer.Addrs, want) {
			err = fmt.Errorf("%s: %s does not lead to %s", server, d.Records[n].Name, want)
		}
		return err
	}
	answer, err := a.ask(ctx, server, dnsProbe+"."+d.Suffix, typeA)
	if err == nil && answer.Code != dnsNotFound {
		err = fmt.Errorf("%s: unexpected answer code %d", server, answer.Code)
	}
	return err
}

func (a *Agent) setDNS(r *http.Request) (any, error) {
	var body struct {
		Enabled    bool
		Interfaces []struct {
			Name      string
			ClientDNS bool
		}
		Suffix    string
		Upstreams []string
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	ctx := r.Context()
	d, err := a.loadDNS()
	if err != nil {
		return nil, err
	}
	previous, next := d, d
	if !body.Enabled { // keeps the settings for the next time
		next.Enabled = false
		if err := a.applyDNS(ctx, previous, next); err != nil {
			return nil, err
		}
		return map[string]string{"result": "ok"}, a.pointClients(ctx, previous, next, nil)
	}
	suffix, err := hostadmin.ParseDNSSuffix(body.Suffix)
	if err != nil {
		return nil, err
	}
	if err := next.SetSuffix(suffix); err != nil {
		return nil, err
	}
	if next.Upstreams, err = hostadmin.ParseDNSUpstreams(body.Upstreams, ownAddresses()); err != nil {
		return nil, err
	}
	next.Enabled, next.Interfaces = true, []string{}
	clients := map[string]bool{}
	for _, i := range body.Interfaces {
		if _, err := a.loadInterface(i.Name); err != nil {
			return nil, &hostadmin.Error{Status: http.StatusBadRequest, Code: "interface", Detail: i.Name}
		}
		if !slices.Contains(next.Interfaces, i.Name) {
			next.Interfaces = append(next.Interfaces, i.Name)
		}
		clients[i.Name] = i.ClientDNS
	}
	if len(next.Interfaces) == 0 {
		return nil, hostadmin.Fail(http.StatusBadRequest, "interface")
	}
	if err := a.applyDNS(ctx, previous, next); err != nil {
		return nil, err
	}
	return map[string]string{"result": "ok"}, a.pointClients(ctx, previous, next, clients)
}

// pointClients makes the client configurations of the interfaces in clients name this server. Those
// of the other interfaces DNS serves, or served until now, go back to the upstream servers; an
// interface it has nothing to do with keeps what is set there.
func (a *Agent) pointClients(ctx context.Context, previous, next hostadmin.DNS, clients map[string]bool) error {
	if !previous.Enabled && !next.Enabled {
		return nil
	}
	managed, err := a.managed()
	if err != nil {
		return err
	}
	for _, i := range managed {
		if !slices.Contains(next.Interfaces, i.Name) && !(previous.Enabled && slices.Contains(previous.Interfaces, i.Name)) {
			continue
		}
		if i.SetDNS(clients[i.Name], next.Upstreams) {
			if err := a.apply(ctx, i); err != nil {
				return err
			}
		}
	}
	return nil
}

// changeRecords loads the records, lets change edit them and puts the result to work.
func (a *Agent) changeRecords(ctx context.Context, change func(*hostadmin.DNS) error) (any, error) {
	d, err := a.loadDNS()
	if err != nil {
		return nil, err
	}
	previous := d
	if err := change(&d); err != nil {
		return nil, err
	}
	done := map[string]string{"result": "ok"}
	if d.Config() == previous.Config() { // groups and notes only; the service need not restart
		return done, a.saveJSON(dnsFile, d)
	}
	return done, a.applyDNS(ctx, previous, d)
}

func (a *Agent) addDNSRecords(r *http.Request) (any, error) {
	var body struct{ Records []hostadmin.NewDNSRecord }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.Add(body.Records) })
}

func (a *Agent) changeDNSRecord(r *http.Request) (any, error) {
	var body hostadmin.NewDNSRecord
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.Change(r.PathValue("name"), body) })
}

func (a *Agent) deleteDNSRecord(r *http.Request) (any, error) {
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.Remove(r.PathValue("name")) })
}

func (a *Agent) addDNSGroup(r *http.Request) (any, error) {
	var body hostadmin.DNSGroupChange
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.AddGroup(body.Name, body.Names) })
}

func (a *Agent) changeDNSGroup(r *http.Request) (any, error) {
	var body hostadmin.DNSGroupChange
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.ChangeGroup(r.PathValue("name"), body) })
}

func (a *Agent) deleteDNSGroup(r *http.Request) (any, error) {
	return a.changeRecords(r.Context(), func(d *hostadmin.DNS) error { return d.RemoveGroup(r.PathValue("name")) })
}

// applyDNS makes next the DNS in force and saves it. The new configuration is checked before the
// service sees it and asked for a record afterwards; when either fails, previous stays in force.
func (a *Agent) applyDNS(ctx context.Context, previous, next hostadmin.DNS) error {
	switch {
	case next.Enabled:
		if !a.Run.Has("dnsmasq") {
			return hostadmin.Fail(http.StatusConflict, "notInstalled")
		}
		if err := a.dnsPortFree(ctx, next); err != nil {
			return err
		}
		if err := a.startDNS(ctx, previous, next); err != nil {
			return err
		}
	case previous.Enabled:
		if _, err := a.run(ctx, time.Minute, "", "stopFailed", "systemctl", "disable", "--now", dnsUnit); err != nil {
			return err
		}
	}
	if err := a.saveJSON(dnsFile, next); err != nil {
		return err
	}
	if previous.Enabled == next.Enabled && slices.Equal(previous.Interfaces, next.Interfaces) {
		return nil
	}
	return a.refreshFirewall(ctx) // it reads what was just saved
}

func (a *Agent) startDNS(ctx context.Context, previous, next hostadmin.DNS) error {
	conf, text := a.dnsConf(), []byte(next.Config())
	trial := conf + ".new"
	if err := writeFile(trial, text, 0o600); err != nil {
		return err
	}
	defer os.Remove(trial)
	if _, err := a.run(ctx, 30*time.Second, "", "dnsFailed", "dnsmasq", "--test", "--conf-file="+trial); err != nil {
		return err
	}
	old, _ := os.ReadFile(conf)
	if err := writeFile(conf, text, 0o600); err != nil {
		return err
	}
	err := a.restartDNS(ctx, next)
	if err == nil {
		return nil
	}
	// Going back must not stop halfway because the browser went away.
	back := context.WithoutCancel(ctx)
	if !previous.Enabled {
		a.systemctl(back, "disable", "--now", dnsUnit)
		os.Remove(conf)
		return err
	}
	if e := writeFile(conf, old, 0o600); e != nil {
		slog.Error("put the DNS configuration back", "error", e)
	} else if e := a.restartDNS(back, previous); e != nil {
		slog.Error("the previous DNS configuration does not start either", "error", e)
	}
	return err
}

// restartDNS restarts the service and waits until it answers on every interface that is up.
func (a *Agent) restartDNS(ctx context.Context, d hostadmin.DNS) error {
	if err := a.writeDNSUnit(ctx); err != nil {
		return err
	}
	if _, err := a.run(ctx, time.Minute, "", "dnsFailed", "systemctl", "enable", dnsUnit); err != nil {
		return err
	}
	// A service that failed too often in a row is not started again without this.
	a.systemctl(ctx, "reset-failed", dnsUnit)
	if _, err := a.run(ctx, time.Minute, "", "dnsFailed", "systemctl", "restart", dnsUnit); err != nil {
		return err
	}
	used, err := a.dnsInterfaces(d)
	if err != nil {
		return err
	}
	used = slices.DeleteFunc(used, func(i hostadmin.Interface) bool { return a.systemctl(ctx, "is-active", unit(i.Name)) != "active" })
	deadline := time.Now().Add(a.dnsWait)
	for {
		err = nil
		if a.systemctl(ctx, "is-active", dnsUnit) != "active" {
			err = fmt.Errorf("%s is not running", dnsUnit)
		}
		for _, i := range used {
			if err == nil {
				err = a.dnsAnswers(ctx, d, i)
			}
		}
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			logs, _ := a.Run.Run(ctx, "", "journalctl", "-u", dnsUnit, "-n", "3", "--no-pager", "-o", "cat")
			return &hostadmin.Error{Status: http.StatusBadGateway, Code: "dnsFailed", Detail: tail(err.Error() + "\n" + logs)}
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (a *Agent) writeDNSUnit(ctx context.Context) error {
	text := fmt.Appendf(nil, `[Unit]
Description=OwO! Host internal DNS (dnsmasq)
After=network.target

[Service]
ExecStart=/usr/sbin/dnsmasq --keep-in-foreground --conf-file=%s --pid-file=
Restart=on-failure
RestartSec=5
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
NoNewPrivileges=yes

[Install]
WantedBy=multi-user.target
`, a.dnsConf())
	if old, err := os.ReadFile(a.Paths.DNSUnit); err == nil && bytes.Equal(old, text) {
		return nil
	}
	if err := writeFile(a.Paths.DNSUnit, text, 0o644); err != nil {
		return err
	}
	a.systemctl(ctx, "daemon-reload")
	return nil
}

// dnsPortFree refuses when another program holds port 53 where DNS has to listen.
func (a *Agent) dnsPortFree(ctx context.Context, d hostadmin.DNS) error {
	used, err := a.dnsInterfaces(d)
	if err != nil {
		return err
	}
	wanted := []netip.Addr{netip.IPv4Unspecified(), netip.IPv6Unspecified()}
	for _, i := range used {
		wanted = append(wanted, i.Address.Addr())
		if i.Address6.IsValid() {
			wanted = append(wanted, i.Address6.Addr())
		}
	}
	// "0" while the service is not running, which no program has.
	self := "pid=" + a.systemctl(ctx, "show", "--property=MainPID", "--value", dnsUnit) + ","
	out, _ := a.Run.Run(ctx, "", "ss", "-Hlntup")
	for _, line := range strings.Split(out, "\n") {
		if addr, ok := port53(line); ok && slices.Contains(wanted, addr) && !strings.Contains(line, self) {
			return &hostadmin.Error{Status: http.StatusConflict, Code: "dnsPortTaken", Detail: program(line)}
		}
	}
	return nil
}

// port53 is the address a line of ss listens on when its port is 53.
func port53(line string) (netip.Addr, bool) {
	f := strings.Fields(line)
	if len(f) < 5 {
		return netip.Addr{}, false
	}
	host, port, err := net.SplitHostPort(strings.Replace(f[4], "*:", "[::]:", 1))
	if err != nil || port != "53" {
		return netip.Addr{}, false
	}
	host, _, _ = strings.Cut(host, "%") // 127.0.0.53%lo
	addr, err := netip.ParseAddr(host)
	return addr, err == nil
}

// program is the program ss names in users:(("named",pid=1,fd=2)).
func program(line string) string {
	_, rest, _ := strings.Cut(line, `(("`)
	name, _, _ := strings.Cut(rest, `"`)
	return name
}

// dropDNSInterface takes an interface that was deleted out of the DNS settings; without any left
// DNS turns off.
func (a *Agent) dropDNSInterface(ctx context.Context, name string) error {
	d, err := a.loadDNS()
	if err != nil || !slices.Contains(d.Interfaces, name) {
		return err
	}
	next := d
	next.Interfaces = slices.DeleteFunc(slices.Clone(d.Interfaces), func(n string) bool { return n == name })
	next.Enabled = d.Enabled && len(next.Interfaces) > 0
	return a.applyDNS(ctx, d, next)
}

// dnsProtected are the inlets DNS needs, only on its own interfaces.
func (a *Agent) dnsProtected() []firewall.Protected {
	d, err := a.loadDNS()
	if err != nil || !d.Enabled {
		return nil
	}
	var keep []firewall.Protected
	for _, i := range d.Interfaces {
		for _, protocol := range []string{firewall.UDP, firewall.TCP} {
			keep = append(keep, firewall.Protected{Label: "Internal DNS", Protocol: protocol, Port: 53, Interface: i})
		}
	}
	return keep
}

type dnsLookup struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	// Source says where the answer comes from: "record" (Record names it), "suffix" for a name
	// below the suffix without one, "upstream", or "" when there was no answer.
	Source string `json:"source"`
	Record string `json:"record,omitempty"`
}

func (a *Agent) diagnoseDNS(r *http.Request) (any, error) {
	d, err := a.loadDNS()
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	used, err := a.dnsInterfaces(d)
	if err != nil {
		return nil, err
	}
	up := slices.DeleteFunc(slices.Clone(used), func(i hostadmin.Interface) bool { return a.systemctl(ctx, "is-active", unit(i.Name)) != "active" })
	if text := r.URL.Query().Get("name"); text != "" {
		lookup, err := a.lookupDNS(ctx, d, up, text)
		if err != nil {
			return nil, err
		}
		return map[string]any{"schemaVersion": 1, "lookup": lookup}, nil
	}
	checks := []check{{ID: "running", OK: a.systemctl(ctx, "is-active", dnsUnit) == "active"}}
	for _, i := range used {
		if !slices.ContainsFunc(up, func(o hostadmin.Interface) bool { return o.Name == i.Name }) {
			checks = append(checks, check{ID: "interface", Detail: i.Name})
			continue
		}
		checks = append(checks, check{ID: "answers", OK: a.dnsAnswers(ctx, d, i) == nil, Detail: i.Name + " " + i.Address.Addr().String()})
	}
	for _, server := range d.Upstreams {
		checks = append(checks, check{ID: "upstream", OK: a.upstreamAnswers(ctx, server), Detail: server.String()})
	}
	for _, i := range used {
		checks = append(checks, check{ID: "clientDns", OK: i.UsesDNS(), Detail: i.Name}, check{ID: "clientRoute", OK: i.Routed(i.Address.Addr()), Detail: i.Name})
	}
	policy, err := a.confirmed(ctx)
	if err != nil {
		return nil, err
	}
	blocked := a.firewall.status(ctx, a).Others
	if len(policy.Risky(a.dnsProtected())) > 0 {
		blocked = append(blocked, "udp/tcp 53")
	}
	checks = append(checks, check{ID: "firewall", OK: len(blocked) == 0, Detail: strings.Join(blocked, ", ")})
	logs, _ := a.Run.Run(ctx, "", "journalctl", "-u", dnsUnit, "-n", strconv.Itoa(80), "--no-pager", "-o", "short-iso")
	return map[string]any{"schemaVersion": 1, "checks": checks, "logs": logs}, nil
}

// lookupDNS asks for a name the way a client does.
func (a *Agent) lookupDNS(ctx context.Context, d hostadmin.DNS, up []hostadmin.Interface, text string) (dnsLookup, error) {
	name, err := d.FullName(text)
	if err != nil {
		return dnsLookup{}, err
	}
	l := dnsLookup{Name: name, Addresses: []string{}}
	if !d.Enabled || len(up) == 0 {
		return l, nil
	}
	answered := false
	for _, kind := range []uint16{typeA, typeAAAA} {
		answer, err := a.ask(ctx, up[0].Address.Addr(), name, kind)
		answered = answered || err == nil && (answer.Code == dnsOK || answer.Code == dnsNotFound)
		l.Addresses = append(l.Addresses, strs(answer.Addrs)...)
	}
	switch record := d.Match(name); {
	case !answered:
	case record != nil:
		l.Source, l.Record = "record", record.Name
	case !d.Public(name):
		l.Source = "suffix"
	default:
		l.Source = "upstream"
	}
	return l, nil
}
