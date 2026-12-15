package ddns

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// Both answer with the caller's address: the first as a line "ip=…", the second as plain text.
var ipSources = []string{"https://www.cloudflare.com/cdn-cgi/trace", "https://api64.ipify.org"}

// PublicIP asks the internet which address this host comes from, over IPv4 or IPv6 only.
func PublicIP(ctx context.Context, ipv6 bool) (netip.Addr, error) {
	return publicIP(ctx, ipv6, ipSources)
}

func publicIP(ctx context.Context, ipv6 bool, sources []string) (netip.Addr, error) {
	network := "tcp4"
	if ipv6 {
		network = "tcp6"
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	// No proxy: its address is not this host's.
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
		return dialer.DialContext(ctx, network, address)
	}}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport}
	for _, source := range sources {
		if ip, ok := askIP(ctx, client, source); ok && ip.Is6() == ipv6 && public(ip) {
			return ip, nil
		}
	}
	return netip.Addr{}, fail(CodeNoPublicIP)
}

func askIP(ctx context.Context, client *http.Client, source string) (netip.Addr, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return netip.Addr{}, false
	}
	res, err := client.Do(req)
	if err != nil {
		return netip.Addr{}, false
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if err != nil || res.StatusCode != http.StatusOK {
		return netip.Addr{}, false
	}
	text := strings.TrimSpace(string(body))
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, "ip="); ok {
			text = strings.TrimSpace(rest)
		}
	}
	ip, err := netip.ParseAddr(text)
	return ip, err == nil
}
