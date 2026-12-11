package main

import (
	"context"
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
	"owovm/internal/vmware"
	"owovm/web"
	"syscall"
	"time"
)

func run() error {
	source := flag.String("source", "none", "none, mock or vmware")
	endpoint := flag.String("endpoint", "", "vmrest base URL")
	port := flag.Uint("port", 8780, "loopback port")
	flag.Parse()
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
	httpapi.Register(mux, m)
	httpapi.RegisterNetwork(mux, m, client)
	hostMonitor := monitor.New(host.Identify(ctx))
	httpapi.RegisterHost(mux, hostMonitor)
	deviceMonitor := devices.New()
	httpapi.RegisterDevices(mux, deviceMonitor)
	for _, path := range []string{"/vms", "/devices"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "index.html") })
	}
	mux.Handle("GET /", http.FileServerFS(files))
	ln, e := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if e != nil {
		return e
	}
	srv := http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go deviceMonitor.Run(ctx)
	go hostMonitor.Run(ctx)
	go m.Run(ctx)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	slog.Info("dashboard ready", "address", ln.Addr().String(), "source", *source)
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
	if e := run(); e != nil {
		slog.Error("startup", "error", e)
		os.Exit(1)
	}
}
