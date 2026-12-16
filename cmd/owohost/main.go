package main

import (
	"context"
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
	"owohost/internal/alert"
	"owohost/internal/connections"
	"owohost/internal/ctl"
	"owohost/internal/ddns"
	"owohost/internal/devices"
	"owohost/internal/diskhealth"
	"owohost/internal/forward"
	"owohost/internal/host"
	"owohost/internal/hostadmin"
	"owohost/internal/httpapi"
	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/manage"
	"owohost/internal/monitor"
	"owohost/internal/netcfg"
	"owohost/internal/notes"
	"owohost/internal/paneltitle"
	"owohost/internal/places"
	"owohost/internal/power"
	"owohost/internal/shell"
	"owohost/internal/sshkeys"
	"owohost/internal/terminal"
	"owohost/internal/update"
	"owohost/internal/vmrestaccount"
	"owohost/internal/vmstats"
	"owohost/internal/vmware"
	"owohost/web"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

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

func run() error {
	source := flag.String("source", "none", "none, mock or vmware")
	endpoint := flag.String("endpoint", "", "vmrest base URL")
	listen := flag.String("listen", netcfg.Auto, "IP address to listen on, or auto: the LAN address once a password is set, else the loopback")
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
	adminSocket := flag.String("admin-socket", DefaultAdminSocket, "socket of the privileged helper for WireGuard, accounts, SSH and the firewall (owohostctl admin on)")
	var names, protected list
	flag.Var(&names, "host", "extra host name browsers may use (repeatable)")
	flag.Var(&protected, "protect", "virtual machine name that needs confirmation (repeatable)")
	flag.Parse()

	listenOption := *listen
	if a := net.ParseIP(listenOption); listenOption != netcfg.Auto && (a == nil || a.IsUnspecified()) {
		return errors.New("listen needs one specific IP address, or auto")
	}
	if (*certFile == "") != (*keyFile == "") {
		return errors.New("tls-cert and tls-key go together")
	}
	ownCert := *certFile != ""
	gate, err := loadGate(*dataDir)
	if err != nil {
		return err
	}
	// The settings page may have picked another address; one that cannot be used falls back.
	choices := netcfg.Open(*dataDir)
	address := net.ParseIP(choices.Effective(listenOption, gate != nil, time.Now(), func(ip string) bool {
		probe, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(int(*port))))
		if err == nil {
			probe.Close()
		}
		return err == nil
	}))
	hosts := []string{"localhost", "127.0.0.1", "::1", address.String()}
	for _, name := range names {
		hosts = append(hosts, strings.ToLower(name))
	}
	if !address.IsLoopback() {
		if gate == nil {
			return fmt.Errorf("set a password first: owohost passwd -data %s", *dataDir)
		}
		if *certFile == "" {
			if *certFile, *keyFile, err = selfSigned(*dataDir, hosts); err != nil {
				return err
			}
		}
	}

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
	if client != nil && gate != nil {
		operations = power.New(client, protected)
		httpapi.RegisterPower(mux, m, operations, record)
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
		}
		machines := manage.New(client, operations, m, library, *vmDir)
		machines.UsePlaces(folders)
		httpapi.RegisterManage(mux, m, machines, library, record)
		httpapi.RegisterPlaces(mux, gate, folders, record)
		httpapi.RegisterNetworks(mux, client, record)
	}
	folders, err := openGroups(*dataDir)
	if err != nil {
		return fmt.Errorf("read machine groups: %w", err)
	}
	httpapi.Register(mux, m, operations, memo, folders, gate != nil)
	httpapi.RegisterOperations(mux, record)
	restart := make(chan struct{}, 1)
	restartPanel := func() {
		select {
		case restart <- struct{}{}:
		default:
		}
	}
	updater := update.New(update.Options{DataDir: *dataDir, Exe: programFile, Enabled: *checkUpdates, CanInstall: gate != nil})
	httpapi.RegisterUpdate(mux, updater, gate != nil, record, restartPanel)
	if gate != nil {
		httpapi.RegisterNotes(mux, m, memo)
		httpapi.RegisterGroups(mux, m, folders, record)
	}
	httpapi.RegisterNetwork(mux, m, client)
	helper := hostadmin.NewClient(*adminSocket)
	usage := vmstats.New(vmstats.NewSource(), vmstats.FromInventory(m), vmstats.Options{DiskIO: vmDiskIO(helper), Packets: vmstats.PacketSource()})
	httpapi.RegisterVMStats(mux, usage)
	// What drives and processes say about the host is for signed-in administrators.
	var drives *diskhealth.Monitor
	if gate != nil {
		drives = diskhealth.NewMonitor(readDrives(helper))
		httpapi.RegisterHealth(mux, drives, usage.PIDs)
	}
	hostIdentity := host.Identify(ctx)
	hostMonitor := monitor.New(hostIdentity)
	alerts := alert.NewManager(*dataDir, hostIdentity.Name, alertChannels(), alertInputs(m, hostMonitor, record, updater, drives, protected))
	httpapi.RegisterAlerts(mux, alerts, gate != nil)
	emailStore, err := alert.OpenEmailStore(*dataDir)
	if err != nil {
		// Keep the damaged file for inspection and start again, so saving works.
		slog.Warn("mail settings are damaged and were set aside", "error", err)
		os.Rename(filepath.Join(*dataDir, "email.json"), filepath.Join(*dataDir, "email.json.damaged"))
		emailStore, _ = alert.OpenEmailStore(*dataDir)
	}
	alerts.SetEmail(emailStore.Get())
	httpapi.RegisterEmail(mux, alerts, emailStore, gate != nil, record)
	// The terminal runs any command as this service's user, so it is off unless asked for.
	var terminals *terminal.Table
	if gate != nil && *terminalOn {
		authorized, err := sshkeys.DefaultPath()
		if err != nil {
			return fmt.Errorf("terminal: %w", err)
		}
		terminals = terminal.NewTable(gate.Valid, httpapi.ClosedFunc(record))
		httpapi.RegisterTerminal(mux, &httpapi.Terminal{
			Gate: gate, Table: terminals, Record: record,
			Connections: connections.Open(*dataDir), Keys: sshkeys.OpenStore(*dataDir),
			KnownHosts: filepath.Join(*dataDir, "known_hosts"), Authorized: authorized,
		})
	} else if *terminalOn {
		slog.Warn("the terminal needs a password: owohost passwd")
	}
	httpapi.RegisterSettings(mux, gate, terminals != nil, func(encoded string) error { return savePassword(*dataDir, encoded) }, record)
	titles, err := paneltitle.Open(*dataDir)
	if err != nil {
		slog.Warn("the panel title could not be read; it starts empty", "error", err)
	}
	httpapi.RegisterTitle(mux, titles, record)
	var system *httpapi.System
	if gate != nil {
		system = &httpapi.System{
			Gate: gate, Record: record, Choices: choices, Listen: listenOption, Address: address.String(), Port: int(*port), TLS: ownCert,
			Restart: restartPanel, Account: account, EnvUser: envUser, EnvPass: envPassword,
			ProgramEnv: shell.Env(),
		}
		if *source == "vmware" {
			system.VMRest = client
			if program, err := exec.LookPath(*vmrestProgram); err == nil {
				system.Program = program
			}
		}
		httpapi.RegisterSystem(mux, system)
	}
	var admin *httpapi.Admin
	if gate != nil {
		admin = httpapi.NewAdmin(gate, record, helper)
		httpapi.RegisterAdmin(mux, admin)
	}
	// Port forwards and dynamic DNS reach beyond this host, so they too exist only behind a password.
	var forwards *forward.Manager
	var dns *ddns.Service
	if gate != nil {
		if forwards, err = openForwards(*dataDir); err != nil {
			return fmt.Errorf("port forwards: %w", err)
		}
		defer forwards.Close()
		if dns, err = openDDNS(*dataDir, record); err != nil {
			return fmt.Errorf("dynamic DNS: %w", err)
		}
		httpapi.RegisterForwards(mux, gate, forwards, record)
		httpapi.RegisterDDNS(mux, gate, dns, record)
	}
	httpapi.RegisterManual(mux)
	httpapi.RegisterHost(mux, hostMonitor)
	deviceMonitor := devices.New()
	notices, err := alert.OpenNotices(*dataDir)
	if err != nil {
		slog.Warn("notice options are damaged and were set aside", "error", err)
		os.Rename(filepath.Join(*dataDir, "notices.json"), filepath.Join(*dataDir, "notices.json.damaged"))
		notices, _ = alert.OpenNotices(*dataDir)
	}
	deviceMonitor.OnUSB = func(c devices.Change) { reportUSB(ctx, c, record, alerts, notices) }
	if gate != nil {
		httpapi.RegisterNotices(mux, notices, record)
	}
	var firmware devices.FirmwareReader
	if admin != nil {
		firmware = admin.Firmware
	}
	httpapi.RegisterDevices(mux, deviceMonitor, firmware)
	for _, path := range []string{"/vms", "/vms/{id}", "/vms/{id}/edit", "/images", "/networks", "/devices", "/operations", "/alerts", "/settings", "/cli", "/terminal", "/connections", "/update", "/accounts", "/ssh-certs", "/wireguard", "/firewall", "/forwards", "/ddns", "/health", "/processes"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "index.html") })
	}
	mux.Handle("GET /", http.FileServerFS(files))
	ln, e := net.Listen("tcp", net.JoinHostPort(address.String(), strconv.Itoa(int(*port))))
	if e != nil {
		return e
	}
	srv := http.Server{Handler: httpapi.Secure(mux, gate, hosts, record), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go deviceMonitor.Run(ctx)
	go hostMonitor.Run(ctx)
	go m.Run(ctx)
	go updater.Run(ctx)
	if system != nil {
		system.ScheduleRevert()
	}
	go alerts.Run(ctx)
	go usage.Run(ctx)
	if drives != nil {
		go drives.Run(ctx)
	}
	if terminals != nil {
		go terminals.Run(ctx)
	}
	if dns != nil {
		go dns.Run(ctx)
	}
	done := make(chan error, 1)
	go func() {
		if *certFile != "" {
			done <- srv.ServeTLS(ln, *certFile, *keyFile)
			return
		}
		done <- srv.Serve(ln)
	}()
	slog.Info("dashboard ready", "address", ln.Addr().String(), "source", *source, "tls", *certFile != "", "login", gate != nil)
	select {
	case e := <-done:
		return e
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	case <-restart:
		// Free the port first, then start the program that was just installed.
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
		forwards.Close() // relaunch may replace this process, so nothing deferred would run
		slog.Info("restarting after update")
		if os.Getenv("OWOHOST_SUPERVISED") == "1" {
			return errRestartRequested
		}
		return relaunch(programFile)
	}
}

func main() {
	var err error
	command := ""
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	switch command {
	case "passwd":
		err = setPassword(os.Args[2:])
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
