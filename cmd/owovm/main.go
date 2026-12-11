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
	"os/signal"
	"owovm/internal/devices"
	"owovm/internal/host"
	"owovm/internal/httpapi"
	"owovm/internal/inventory"
	"owovm/internal/monitor"
	"owovm/internal/power"
	"owovm/internal/vmstats"
	"owovm/internal/vmware"
	"owovm/web"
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

func run() error {
	source := flag.String("source", "none", "none, mock or vmware")
	endpoint := flag.String("endpoint", "", "vmrest base URL")
	listen := flag.String("listen", "127.0.0.1", "IP address to listen on; other than loopback needs a password")
	port := flag.Uint("port", 8780, "port")
	dataDir := flag.String("data", defaultDataDir(), "directory for the password and certificate")
	certFile := flag.String("tls-cert", "", "TLS certificate file")
	keyFile := flag.String("tls-key", "", "TLS key file")
	vmrun := flag.String("vmrun", defaultVMRun(), "vmrun executable")
	var names, protected list
	flag.Var(&names, "host", "extra host name browsers may use (repeatable)")
	flag.Var(&protected, "protect", "virtual machine name that needs confirmation (repeatable)")
	flag.Parse()

	address := net.ParseIP(*listen)
	if address == nil || address.IsUnspecified() {
		return errors.New("listen needs one specific IP address")
	}
	if (*certFile == "") != (*keyFile == "") {
		return errors.New("tls-cert and tls-key go together")
	}
	gate, err := loadGate(*dataDir)
	if err != nil {
		return err
	}
	hosts := []string{"localhost", "127.0.0.1", "::1", address.String()}
	for _, name := range names {
		hosts = append(hosts, strings.ToLower(name))
	}
	if !address.IsLoopback() {
		if gate == nil {
			return fmt.Errorf("set a password first: owovm passwd -data %s", *dataDir)
		}
		if *certFile == "" {
			if *certFile, *keyFile, err = selfSigned(*dataDir, hosts); err != nil {
				return err
			}
		}
	}

	var reader inventory.Reader
	var client *vmware.Client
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
			user = os.Getenv("OWOVM_VMREST_USER")
			password = os.Getenv("OWOVM_VMREST_PASSWORD")
		}
		c, e := vmware.New(*endpoint, user, password)
		if e != nil {
			return e
		}
		if *source == "vmware" {
			c.VMRun = *vmrun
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
	mux := http.NewServeMux()
	// Power operations exist only behind a password.
	var operations *power.Service
	if client != nil && gate != nil {
		operations = power.New(client, protected)
		httpapi.RegisterPower(mux, m, operations)
	}
	httpapi.Register(mux, m, operations)
	httpapi.RegisterNetwork(mux, m, client)
	cpuSampler := vmstats.New(vmstats.NewSource(), vmstats.FromInventory(m))
	httpapi.RegisterVMStats(mux, cpuSampler)
	hostMonitor := monitor.New(host.Identify(ctx))
	httpapi.RegisterHost(mux, hostMonitor)
	deviceMonitor := devices.New()
	httpapi.RegisterDevices(mux, deviceMonitor)
	for _, path := range []string{"/vms", "/devices"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "index.html") })
	}
	mux.Handle("GET /", http.FileServerFS(files))
	ln, e := net.Listen("tcp", net.JoinHostPort(address.String(), strconv.Itoa(int(*port))))
	if e != nil {
		return e
	}
	srv := http.Server{Handler: httpapi.Secure(mux, gate, hosts), ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go deviceMonitor.Run(ctx)
	go hostMonitor.Run(ctx)
	go m.Run(ctx)
	go cpuSampler.Run(ctx)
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
	}
}

func main() {
	var err error
	if len(os.Args) > 1 && os.Args[1] == "passwd" {
		err = setPassword(os.Args[2:])
	} else {
		err = run()
	}
	if err != nil {
		slog.Error("startup", "error", err)
		os.Exit(1)
	}
}
