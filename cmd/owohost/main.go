package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"owohost/internal/access"
	"owohost/internal/alert"
	"owohost/internal/auth"
	"owohost/internal/buzzer"
	"owohost/internal/connections"
	"owohost/internal/ctl"
	"owohost/internal/devices"
	"owohost/internal/diskhealth"
	"owohost/internal/entry"
	"owohost/internal/guide"
	"owohost/internal/host"
	"owohost/internal/hostadmin"
	"owohost/internal/httpapi"
	"owohost/internal/i18n"
	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/manage"
	"owohost/internal/monitor"
	"owohost/internal/netcfg"
	"owohost/internal/notes"
	"owohost/internal/openrgb"
	"owohost/internal/overview"
	"owohost/internal/paneltitle"
	"owohost/internal/peer"
	"owohost/internal/places"
	"owohost/internal/power"
	"owohost/internal/rgb"
	"owohost/internal/schedule"
	"owohost/internal/shell"
	"owohost/internal/sshkeys"
	"owohost/internal/sysauth"
	"owohost/internal/terminal"
	"owohost/internal/update"
	"owohost/internal/vmrestaccount"
	"owohost/internal/vmstats"
	"owohost/internal/vmware"
	"owohost/web"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// pages are the paths of the web page. The login entry may not take one of their names.
var pages = []string{"/vms", "/vms/{id}", "/vms/{id}/edit", "/vms/{id}/console", "/images", "/networks", "/devices", "/lighting", "/cleanup", "/schedules", "/logs", "/peers", "/backups", "/operations", "/alerts", "/settings", "/cli", "/terminal", "/connections", "/update", "/accounts", "/ssh-certs", "/wireguard", "/dns", "/firewall", "/forwards", "/ddns", "/health", "/processes", "/access"}

// list collects a repeatable flag.
type list []string

func (l *list) String() string     { return strings.Join(*l, ",") }
func (l *list) Set(v string) error { *l = append(*l, v); return nil }

func defaultVMRun() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files (x86)\VMware\VMware Workstation\vmrun.exe`
	}
	return "vmrun"
}

// mountedDisks and machineFiles feed the choice of where new machines go.
func mountedDisks(ctx context.Context) []places.Disk {
	var disks []places.Disk
	for _, v := range host.ReadStorage(ctx).Volumes {
		if v.Capacity != nil {
			disks = append(disks, places.Disk{Path: v.Path, Total: v.Capacity.Total, Free: v.Capacity.Free})
		}
	}
	return disks
}

func machineFiles(m *inventory.Monitor) []string {
	var files []string
	for _, v := range m.Snapshot().Machines {
		files = append(files, v.Path)
	}
	return files
}

func defaultVMRest() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files (x86)\VMware\VMware Workstation\vmrest.exe`
	}
	return "vmrest"
}

func defaultVDiskManager() string {
	if runtime.GOOS == "windows" {
		return `C:\Program Files (x86)\VMware\VMware Workstation\vmware-vdiskmanager.exe`
	}
	return "vmware-vdiskmanager"
}

// worstSeverity is "critical", "warning" or "" for the active alerts.
func worstSeverity(active []alert.Alert) string {
	worst := ""
	for _, a := range active {
		switch {
		case a.Severity == alert.Critical:
			return "critical"
		case a.Severity == alert.Warning:
			worst = "warning"
		}
	}
	return worst
}

// openLights connects the lighting page to OpenRGB; mock serves made-up devices in this process.
func openLights(address, dir string) (*rgb.Manager, error) {
	if address == "mock" {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		go openrgb.NewFake().Serve(l)
		address = l.Addr().String()
	}
	return rgb.Open(address, dir)
}

func run() error {
	source := flag.String("source", "none", "none, mock or vmware")
	endpoint := flag.String("endpoint", "", "vmrest base URL")
	listen := flag.String("listen", netcfg.Auto, "loopback or LAN addresses to listen on, separated by commas, or auto: the LAN IPv4 address; never a public one")
	port := flag.Uint("port", 8780, "port")
	dataDir := flag.String("data", defaultDataDir(), "directory for the password and certificate")
	certFile := flag.String("tls-cert", "", "TLS certificate file")
	keyFile := flag.String("tls-key", "", "TLS key file")
	checkUpdates := flag.Bool("update-check", true, "ask GitHub for new releases every few hours")
	vmrun := flag.String("vmrun", defaultVMRun(), "vmrun executable")
	vmrestProgram := flag.String("vmrest", defaultVMRest(), "vmrest executable, to set up its account from the settings page")
	vdisk := flag.String("vdiskmanager", defaultVDiskManager(), "vmware-vdiskmanager executable")
	vmDir := flag.String("vm-dir", "", "folder for new virtual machines; empty turns creation off")
	imagesDir := flag.String("images", "", "folder for installer ISOs; default is images in the data directory")
	terminalOn := flag.Bool("terminal", false, "offer a shell on this host and SSH connections in the browser; needs a password")
	openRGB := flag.String("openrgb", openrgb.DefaultAddress, "OpenRGB SDK server for the lighting page (experimental), or mock")
	adminSocket := flag.String("admin-socket", DefaultAdminSocket, "socket of the privileged helper for WireGuard, accounts, SSH and the firewall (owohostctl admin on)")
	var names, protected list
	flag.Var(&names, "host", "extra host name browsers may use (repeatable)")
	flag.Var(&protected, "protect", "virtual machine name that needs confirmation (repeatable)")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unknown command %q; sign in to the panel with an account of this host", flag.Arg(0))
	}

	listenOption := *listen
	if err := netcfg.Check(listenOption); err != nil {
		return err
	}
	if (*certFile == "") != (*keyFile == "") {
		return errors.New("tls-cert and tls-key go together")
	}
	var ownCert *tls.Certificate
	if *certFile != "" {
		pair, err := tls.LoadX509KeyPair(*certFile, *keyFile)
		if err != nil {
			return err
		}
		ownCert = &pair
	}
	helper := hostadmin.NewClient(*adminSocket)
	policy, err := access.Open(*dataDir)
	if err != nil {
		return fmt.Errorf("permission groups: %w", err)
	}
	accounts := sysauth.New(helper)
	gate := auth.NewGate(accounts, func(a auth.Account) bool { return policy.Get().MaySignIn(a) })
	forgetOldPassword(*dataDir)
	door, err := entry.Open(*dataDir)
	if err != nil {
		return fmt.Errorf("login entry: %w", err)
	}
	// The settings page may have picked another address and port.
	choices := netcfg.Open(*dataDir)
	lines := &listening{
		option: listenOption, port: int(*port), names: lowerNames(names), dataDir: *dataDir, own: ownCert,
		automatic: netcfg.Automatic, present: netcfg.HostAddresses,
	}
	lines.chosen, lines.chosenPort, _ = choices.Chosen(listenOption, int(*port), time.Now())

	var reader inventory.Reader
	var client *vmware.Client
	account := vmrestaccount.Open(*dataDir)
	envUser, envPassword := ctl.Setting("VMREST_USER"), ctl.Setting("VMREST_PASSWORD")
	switch *source {
	case "none":
		if *endpoint != "" {
			return fmt.Errorf("endpoint requires a source")
		}
	case "mock", "vmware":
		if *source == "mock" && *endpoint == "" {
			*endpoint = "http://127.0.0.1:8698"
		}
		user, password := "", ""
		if *source == "vmware" {
			// An account given on the settings page applies until the environment's changes.
			user, password = account.Effective(envUser, envPassword)
		}
		c, e := vmware.New(*endpoint, user, password)
		if e != nil {
			return e
		}
		if *source == "vmware" {
			c.VMRun = *vmrun
			c.Inventory = vmware.DefaultInventory()
			c.VDiskManager = *vdisk
		}
		reader = c
		client = c
	default:
		return fmt.Errorf("unknown source")
	}
	files := web.Files()
	if _, e := fs.Stat(files, "index.html"); e != nil {
		return fmt.Errorf("build web assets first: npm --prefix web run build")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	m := inventory.New(*source, reader)
	record := journal.Open(*dataDir)
	memo, err := notes.Open(*dataDir)
	if err != nil {
		return fmt.Errorf("read notes: %w", err)
	}
	mux := http.NewServeMux()
	// Power operations exist only behind a password.
	var operations *power.Service
	if client != nil {
		operations = power.New(client, protected)
		httpapi.RegisterPower(mux, m, operations, record)
		httpapi.RegisterStuck(mux, m, client, vmrestaccount.Restart, operations, record)
		if *imagesDir == "" {
			*imagesDir = filepath.Join(*dataDir, "images")
		}
		library, err := images.Open(*imagesDir)
		if err != nil {
			return fmt.Errorf("image folder: %w", err)
		}
		folders := &places.Places{
			VMDir: *vmDir, File: filepath.Join(*dataDir, "places.json"),
			Disks:    func() []places.Disk { return mountedDisks(ctx) },
			Machines: func() []string { return machineFiles(m) },
			Usage: func(path string) (total, free uint64) {
				if u := host.Usage(ctx, path); u != nil {
					total, free = u.Total, u.Free
				}
				return
			},
		}
		machines := manage.New(client, operations, m, library, *vmDir)
		machines.UsePlaces(folders)
		httpapi.RegisterManage(mux, m, machines, library, record)
		httpapi.RegisterConsole(mux, &httpapi.Console{Machines: m, Consoles: machines, Resize: client.SetScreen, Record: record})
		httpapi.RegisterPlaces(mux, gate, folders, record)
		httpapi.RegisterNetworks(mux, client, record)
	}
	folders, err := openGroups(*dataDir)
	if err != nil {
		return fmt.Errorf("read machine groups: %w", err)
	}
	httpapi.Register(mux, m, operations, memo, folders)
	httpapi.RegisterOperations(mux, record)
	restart := make(chan struct{}, 1)
	restartPanel := func() {
		select {
		case restart <- struct{}{}:
		default:
		}
	}
	updater := update.New(update.Options{DataDir: *dataDir, Exe: programFile, Enabled: *checkUpdates})
	httpapi.RegisterUpdate(mux, updater, record, restartPanel)
	httpapi.RegisterNotes(mux, m, memo)
	httpapi.RegisterGroups(mux, m, folders, record)
	httpapi.RegisterNetwork(mux, m, client)
	usage := vmstats.New(vmstats.NewSource(), vmstats.FromInventory(m), vmstats.Options{DiskIO: vmDiskIO(helper), Packets: vmstats.PacketSource()})
	httpapi.RegisterVMStats(mux, usage)
	drives := diskhealth.NewMonitor(readDrives(helper))
	httpapi.RegisterHealth(mux, drives, usage.PIDs)
	nameServer := &dnsWatch{helper: helper}
	var peers *peer.Store // made below; the alert rule reads it once it exists
	hostIdentity := host.Identify(ctx)
	hostMonitor := monitor.New(hostIdentity)
	thresholds, err := alert.OpenThresholds(*dataDir)
	if err != nil {
		slog.Warn("threshold settings are damaged and were set aside", "error", err)
		os.Rename(filepath.Join(*dataDir, "thresholds.json"), filepath.Join(*dataDir, "thresholds.json.damaged"))
		thresholds, _ = alert.OpenThresholds(*dataDir)
	}
	var vmwareInstalled func() bool
	if *source == "vmware" {
		// Looked up each time, so Workstation installed or removed later shows without a restart.
		vmwareInstalled = func() bool { _, err := exec.LookPath(*vmrestProgram); return err == nil }
	}
	// A host without Workstation is a normal setup; a vmrest on another host is always expected.
	vmwareMissing := func() bool { return vmwareInstalled != nil && client.Local() && !vmwareInstalled() }
	alerts := alert.NewManager(*dataDir, hostIdentity.Name, alertChannels(), alertInputs(m, operations, vmwareMissing, hostMonitor, usage, thresholds, record, updater, drives, protected, peerAlerts(&peers), nameServer.last))
	httpapi.RegisterAlerts(mux, alerts)
	httpapi.RegisterThresholds(mux, thresholds, record)
	emailStore, err := alert.OpenEmailStore(*dataDir)
	if err != nil {
		// Keep the damaged file for inspection and start again, so saving works.
		slog.Warn("mail settings are damaged and were set aside", "error", err)
		os.Rename(filepath.Join(*dataDir, "email.json"), filepath.Join(*dataDir, "email.json.damaged"))
		emailStore, _ = alert.OpenEmailStore(*dataDir)
	}
	alerts.SetEmail(emailStore.Get())
	httpapi.RegisterEmail(mux, alerts, emailStore, record)
	// The terminal runs any command as this service's user, so it is off unless asked for.
	var terminals *terminal.Table
	if *terminalOn {
		authorized, err := sshkeys.DefaultPath()
		if err != nil {
			return fmt.Errorf("terminal: %w", err)
		}
		terminals = terminal.NewTable(httpapi.TerminalOwner(gate), httpapi.ClosedFunc(record))
		httpapi.RegisterTerminal(mux, &httpapi.Terminal{
			Gate: gate, Table: terminals, Record: record,
			Connections: connections.Open(*dataDir), Keys: sshkeys.OpenStore(*dataDir),
			KnownHosts: filepath.Join(*dataDir, "known_hosts"), Authorized: authorized,
		})
	}
	httpapi.RegisterSettings(mux, terminals != nil)
	titles, err := paneltitle.Open(*dataDir)
	if err != nil {
		slog.Warn("the panel title could not be read; it starts empty", "error", err)
	}
	httpapi.RegisterTitle(mux, titles, record)
	guides, err := guide.Open(*dataDir, usedBefore(record, policy.Get()))
	if err != nil {
		slog.Warn("the first-use guide's progress could not be read or saved", "error", err)
	}
	httpapi.RegisterGuide(mux, guides)
	layouts, err := openOrSetAside(*dataDir, "overview.json", func() (*overview.Store, error) { return overview.Open(*dataDir) })
	if err != nil {
		slog.Warn("the saved overview layouts could not be read; everybody gets the default one", "error", err)
	}
	system := &httpapi.System{
		Gate: gate, Record: record, Choices: choices, Listen: listenOption, BasePort: int(*port), Listening: lines.state, TLS: ownCert != nil,
		Entry: door, Helper: helper,
		Restart: restartPanel, Account: account, EnvUser: envUser, EnvPass: envPassword,
		ProgramEnv: shell.Env(), RestartVMRest: vmrestaccount.Restart,
	}
	if *source == "vmware" {
		system.VMRest = client
		if program, err := exec.LookPath(*vmrestProgram); err == nil {
			system.Program = program
		}
	}
	httpapi.RegisterSystem(mux, system)
	admin := httpapi.NewAdmin(gate, policy, record, helper)
	httpapi.RegisterAdmin(mux, admin)
	httpapi.RegisterBackups(mux, admin)
	httpapi.RegisterComponents(mux, admin, vmwareInstalled, guides)
	directory, _ := accounts.(httpapi.Directory)
	httpapi.RegisterAccess(mux, gate, policy, directory, record)
	httpapi.RegisterEntry(mux, gate, door, record)
	forwards, err := openForwards(*dataDir)
	if err != nil {
		return fmt.Errorf("port forwards: %w", err)
	}
	defer forwards.Close()
	dns, err := openDDNS(*dataDir, record)
	if err != nil {
		return fmt.Errorf("dynamic DNS: %w", err)
	}
	httpapi.RegisterForwards(mux, gate, forwards, record)
	httpapi.RegisterDDNS(mux, gate, dns, record)
	httpapi.RegisterEndpoints(mux, wireGuardEndpoints())
	httpapi.RegisterManual(mux)
	httpapi.RegisterHost(mux, hostMonitor)
	deviceMonitor := devices.New()
	notices, err := alert.OpenNotices(*dataDir)
	if err != nil {
		slog.Warn("notice options are damaged and were set aside", "error", err)
		os.Rename(filepath.Join(*dataDir, "notices.json"), filepath.Join(*dataDir, "notices.json.damaged"))
		notices, _ = alert.OpenNotices(*dataDir)
	}
	deviceMonitor.OnUSB = func(c devices.Change) { reportUSB(c, record, alerts, notices) }
	httpapi.RegisterNotices(mux, notices, record)
	httpapi.RegisterDevices(mux, deviceMonitor, admin.Firmware)
	lights, err := openOrSetAside(*dataDir, "rgb.json", func() (*rgb.Manager, error) { return openLights(*openRGB, *dataDir) })
	if err != nil {
		return fmt.Errorf("lighting: %w", err)
	}
	go lights.Restore(ctx, 30*time.Second, 20)
	alerts.OnChange(func(active []alert.Alert) { lights.Alerts(ctx, worstSeverity(active)) })
	play, speaker := httpapi.HelperBuzzer(helper)
	beeper, err := openOrSetAside(*dataDir, "buzzer.json", func() (*buzzer.Manager, error) { return buzzer.Open(*dataDir, play) })
	if err != nil {
		return fmt.Errorf("buzzer: %w", err)
	}
	alerts.OnChange(func(active []alert.Alert) { beeper.Alerts(ctx, active) })
	httpapi.RegisterBuzzer(mux, gate, beeper, speaker, record)
	planner := &httpapi.Schedules{Gate: gate, Machines: m, Operations: operations, Record: record, Wake: schedule.Wake}
	planner.Store, err = openOrSetAside(*dataDir, "schedules.json", func() (*schedule.Store, error) { return schedule.Open(*dataDir, planner.Run) })
	if err != nil {
		return fmt.Errorf("schedules: %w", err)
	}
	go planner.Store.Run(ctx)
	httpapi.RegisterSchedules(mux, planner)
	panelName := func() string {
		if title := titles.Get(); title != "" {
			return title
		}
		return hostIdentity.Name
	}
	cockpit := &host.Cockpit{Host: lines.first}
	httpapi.RegisterCockpit(mux, cockpit)
	peerOptions := peer.Options{Dir: *dataDir, Name: panelName, Self: lines.self, Status: peerStatus(panelName, hostMonitor, m, alerts, cockpit)}
	if peers, err = peer.Open(peerOptions); err != nil {
		return fmt.Errorf("peers: %w", err)
	}
	found := peer.NewDiscovery(peers)
	go peers.Run(ctx)
	go found.Run(ctx)
	httpapi.RegisterPeers(mux, gate, peers, found, record)
	layoutSync := httpapi.NewOverviewSync(layouts, peers, accounts)
	go layoutSync.Run(ctx)
	httpapi.RegisterOverview(mux, layoutSync, peers, record)
	httpapi.RegisterRGB(mux, gate, lights, record)
	for _, path := range pages {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "index.html") })
	}
	mux.Handle("GET /", http.FileServerFS(files))
	srv := newServer(ctx, httpapi.SecureHosts(mux, gate, policy, door, lines.knows, record), lines.certificate)
	lines.serve = func(ln net.Listener, secure bool) error {
		if secure {
			return srv.ServeTLS(ln, "", "")
		}
		return srv.Serve(ln)
	}
	if err := lines.check(time.Now()); err != nil {
		return err
	}
	go lines.keep(ctx)
	go deviceMonitor.Run(ctx)
	go hostMonitor.Run(ctx)
	go m.Run(ctx)
	go updater.Run(ctx)
	system.ScheduleRevert()
	go gate.Run(ctx)
	go alerts.Run(ctx)
	go usage.Run(ctx)
	go drives.Run(ctx)
	go nameServer.run(ctx)
	if terminals != nil {
		go terminals.Run(ctx)
	}
	go dns.Run(ctx)
	select {
	case <-ctx.Done():
		finish(srv, 3*time.Second)
		return nil
	case <-restart:
		// End the streams and free the port first, then start the program that was just installed.
		stop()
		finish(srv, 3*time.Second)
		forwards.Close() // relaunch may replace this process, so nothing deferred would run
		slog.Info("restarting after update")
		if os.Getenv("OWOHOST_SUPERVISED") == "1" {
			return errRestartRequested
		}
		return relaunch(programFile)
	}
}

func main() {
	i18n.SetDefault(i18n.Detect())
	var err error
	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "version":
		fmt.Println("owohost", update.Version)
	case "apply-update":
		err = applyUpdate(os.Args[2:])
	case "rollback":
		err = rollbackUpdate(os.Args[2:])
	case "admin-agent":
		err = runAdminAgent(os.Args[2:])
	default:
		err = run()
	}
	if errors.Is(err, errRestartRequested) {
		os.Exit(75) // ctl.RestartCode
	}
	if err != nil {
		slog.Error("startup", "error", err)
		os.Exit(1)
	}
}
