package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"owovm/internal/cloudflare"
	"owovm/internal/ddns"
	"owovm/internal/forward"
	"owovm/internal/host"
	"owovm/internal/httpapi"
	"owovm/internal/journal"
)

// openForwards starts the port forwards.
func openForwards(dir string) (*forward.Manager, error) {
	opts := forward.Options{Dir: dir, Sockets: listeningSockets}
	m, err := forward.Open(opts)
	if err != nil && setAside(dir, "forwards.json", err) {
		return forward.Open(opts)
	}
	return m, err
}

func listeningSockets(protocol string) []forward.Socket {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var out []forward.Socket
	for _, s := range host.Sockets(ctx, protocol) {
		out = append(out, forward.Socket(s))
	}
	return out
}

func openDDNS(dir string, record *journal.Journal) (*ddns.Service, error) {
	opts := ddns.Options{Dir: dir, Provider: cloudflare.New(), PublicIP: ddns.PublicIP, Report: httpapi.DDNSReport(record)}
	s, err := ddns.Open(opts)
	if err != nil && setAside(dir, "ddns.json", err) {
		return ddns.Open(opts)
	}
	return s, err
}

// setAside keeps a damaged settings file for inspection, so the panel can start without it.
func setAside(dir, name string, reason error) bool {
	file := filepath.Join(dir, name)
	slog.Warn("settings are damaged and were set aside", "file", file+".damaged", "error", reason)
	return os.Rename(file, file+".damaged") == nil
}
