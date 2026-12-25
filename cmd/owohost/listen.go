package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"owohost/internal/connlimit"
	"owohost/internal/httpapi"
	"owohost/internal/netcfg"
	"owohost/internal/peer"
)

const (
	listenEvery = 5 * time.Second
	// settleTime is how long a different LAN address must stay before "auto" follows it.
	settleTime = time.Minute
	certEvery  = time.Hour
)

// listening keeps the panel on the addresses it should answer on. One that is missing, because the
// network is not up yet or a cable is out, is tried again until it can be opened; meanwhile the
// panel answers where it can. Connections that are open stay open when the addresses change.
type listening struct {
	chosen     []string // picked on the settings page, nil without a choice
	chosenPort int
	option     string // -listen
	port       int    // -port
	names      []string
	dataDir    string
	own        *tls.Certificate // the administrator's, instead of a self-signed one
	serve      func(ln net.Listener, secure bool) error
	automatic  func() netcfg.Address   // what "auto" stands for now
	present    func() []netcfg.Address // this host's addresses

	auto      follower
	certAt    time.Time
	certHosts []string

	guests *connlimit.Counter // the connections of all addresses, set with the first one

	mu     sync.RWMutex // the rest is read by requests
	wanted group
	active group
	open   map[string]net.Listener // by address and port
	seen   []string                // every address so far: connections to an earlier one may still be open
	cert   *tls.Certificate
}

// group is addresses that are opened together. One that leads to the LAN makes all of them HTTPS.
type group struct {
	addresses []string
	port      int
}

func (g group) endpoint(address string) string {
	return net.JoinHostPort(address, strconv.Itoa(g.port))
}

func loopback(address string) bool { return net.ParseIP(address).IsLoopback() }

// follower decides when "auto" moves to another address.
type follower struct {
	current, next netcfg.Address
	since         time.Time
}

func (f *follower) follow(found netcfg.Address, now time.Time) string {
	switch {
	case f.current.IP == "" || found.LAN() && !f.current.LAN():
		f.current, f.next = found, netcfg.Address{} // the LAN came up: nobody else could reach the panel before
	case found.IP == f.current.IP || loopback(found.IP) || f.current.LAN() && !found.LAN():
		f.next = netcfg.Address{} // nothing better: the address it has may come back
	case f.next.IP != found.IP:
		f.next, f.since = found, now
	case now.Sub(f.since) >= settleTime:
		f.current, f.next = found, netcfg.Address{}
	}
	return f.current.IP
}

// groups are the places to listen, best first: the settings page's choice, the command line's
// addresses, and this machine only while the host has none of them.
func (l *listening) groups(now time.Time) []group {
	var out []group
	if l.chosen != nil {
		out = append(out, group{l.chosen, l.chosenPort})
	}
	if l.option == netcfg.Auto {
		return append(out, group{[]string{l.auto.follow(l.automatic(), now)}, l.port})
	}
	fixed := netcfg.Split(l.option)
	out = append(out, group{fixed, l.port})
	here := l.present()
	if !slices.ContainsFunc(fixed, func(a string) bool {
		return loopback(a) || slices.ContainsFunc(here, func(h netcfg.Address) bool { return h.IP == a })
	}) {
		out = append(out, group{[]string{"127.0.0.1"}, l.port})
	}
	return out
}

// check opens what is missing in the best group that works and closes the others. It fails when
// nothing could be opened and nothing was open before.
func (l *listening) check(now time.Time) error {
	groups := l.groups(now)
	var failed error
	for _, g := range groups {
		opened, err := l.openGroup(groups[0], g, now)
		if opened {
			l.use(groups[0], g)
			return nil
		}
		failed = errors.Join(failed, err)
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	if len(l.open) > 0 {
		return nil // an address that is gone, or a port in use at the new one: stay
	}
	return failed
}

// openGroup opens the addresses of g that are not open yet and reports whether any is.
func (l *listening) openGroup(wanted, g group, now time.Time) (bool, error) {
	var failed error
	fresh := map[string]net.Listener{}
	some := false
	for _, a := range g.addresses {
		at := g.endpoint(a)
		if l.isOpen(at) {
			some = true
			continue
		}
		ln, err := net.Listen("tcp", at)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		fresh[at], some = ln, true
	}
	if !some {
		return false, failed
	}
	secure := l.own != nil || slices.ContainsFunc(g.addresses, func(a string) bool { return !loopback(a) })
	if secure {
		if err := l.certify(slices.Concat(wanted.addresses, g.addresses), now); err != nil {
			slog.Error("panel certificate", "error", err)
			if l.certificate() == nil {
				for _, ln := range fresh {
					ln.Close()
				}
				return false, err
			}
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open == nil {
		l.open, l.guests = map[string]net.Listener{}, connlimit.NewCounter(connlimit.UsualStalls.Write)
	}
	for _, a := range slices.Concat(wanted.addresses, g.addresses) {
		if !slices.Contains(l.seen, a) {
			l.seen = append(l.seen, a)
		}
	}
	for at, ln := range fresh {
		l.open[at] = ln
		go l.run(at, ln, secure)
		slog.Info("dashboard ready", "address", at, "tls", secure)
	}
	return true, nil
}

// run serves one address. When that ends by itself, the next check opens the address again.
func (l *listening) run(at string, ln net.Listener, secure bool) {
	err := l.serve(l.guests.Listen(ln), secure)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.open[at] != ln {
		return // closed by use
	}
	delete(l.open, at)
	if !errors.Is(err, http.ErrServerClosed) {
		slog.Error("a listen address stopped", "address", at, "error", err)
	}
}

// use closes every address outside active and says once which wanted ones are still missing.
func (l *listening) use(wanted, active group) {
	before := l.state()
	l.mu.Lock()
	l.wanted, l.active = wanted, active
	for at, ln := range l.open {
		if !slices.ContainsFunc(active.addresses, func(a string) bool { return active.endpoint(a) == at }) {
			delete(l.open, at)
			ln.Close()
			slog.Info("no longer listening", "address", at)
		}
	}
	l.mu.Unlock()
	if now := l.state(); len(now.Waiting) > 0 && !slices.Equal(now.Waiting, before.Waiting) {
		slog.Warn("cannot listen on these addresses yet; trying again", "addresses", now.Waiting, "port", now.WaitingPort)
	}
}

func (l *listening) isOpen(at string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.open[at] != nil
}

// state is where the panel answers now and what it still waits for.
func (l *listening) state() httpapi.Listening {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := httpapi.Listening{Addresses: []string{}, Waiting: []string{}, Port: l.active.port, WaitingPort: l.wanted.port}
	for _, a := range l.active.addresses {
		if l.open[l.active.endpoint(a)] != nil {
			out.Addresses = append(out.Addresses, a)
		}
	}
	for _, a := range l.wanted.addresses {
		if l.open[l.wanted.endpoint(a)] == nil {
			out.Waiting = append(out.Waiting, a)
		}
	}
	return out
}

// first is the address the panel's links use.
func (l *listening) first() string {
	if open := l.state().Addresses; len(open) > 0 {
		return open[0]
	}
	return ""
}

// knows says whether browsers may use name for this panel.
func (l *listening) knows(name string) bool {
	if name == "localhost" || name == "127.0.0.1" || name == "::1" || slices.Contains(l.names, name) {
		return true
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Contains(l.seen, name)
}

// self is where other panels reach this one, and its certificate; "" on this machine only.
func (l *listening) self() (url, fingerprint string) {
	state, cert := l.state(), l.certificate()
	i := slices.IndexFunc(state.Addresses, func(a string) bool { return !loopback(a) })
	if i < 0 || cert == nil {
		return "", ""
	}
	sum := sha256.Sum256(cert.Certificate[0])
	return peer.Address(state.Addresses[i], state.Port), hex.EncodeToString(sum[:])
}

func (l *listening) certificate() *tls.Certificate {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.cert
}

// certify makes sure the certificate names every address and has not nearly expired. Handshakes
// use a new one from then on, so the panel needs no restart.
func (l *listening) certify(addresses []string, now time.Time) error {
	if l.own != nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.cert = l.own
		return nil
	}
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	for _, h := range slices.Concat(addresses, l.names) {
		if !slices.Contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if l.certificate() != nil && slices.Equal(hosts, l.certHosts) && now.Sub(l.certAt) < certEvery {
		return nil
	}
	l.certHosts, l.certAt = hosts, now
	certFile, keyFile, err := selfSigned(l.dataDir, hosts)
	if err != nil {
		return err
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.cert = &cert
	return nil
}

// keep checks until ctx ends.
func (l *listening) keep(ctx context.Context) {
	tick := time.NewTicker(listenEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if err := l.check(now); err != nil {
				slog.Warn("no listen address can be opened; trying again", "error", err)
			}
		}
	}
}

// newServer answers with handler. It has no limit for a whole request: uploads, downloads and event
// streams may take hours. connlimit ends those where nothing moves any more.
func newServer(ctx context.Context, handler http.Handler, certificate func() *tls.Certificate) *http.Server {
	return &http.Server{
		Handler: connlimit.UsualStalls.Handler(handler), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 2 * time.Minute,
		HTTP2:       &http.HTTP2Config{MaxConcurrentStreams: connlimit.Streams},
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: connlimit.Remember,
		TLSConfig: &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			if c := certificate(); c != nil {
				return c, nil
			}
			return nil, errors.New("no certificate")
		}},
	}
}

// finish gives open requests a moment, then ends what is left: a stopped panel is not a failure.
func finish(srv *http.Server, wait time.Duration) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		slog.Info("ending requests that are still open")
		srv.Close()
	}
}

// lowerNames are the extra host names as browsers send them.
func lowerNames(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = strings.ToLower(n)
	}
	return out
}
