// Package peer pairs OwO! Host panels on a network so each can show the others' status. Pairing
// needs a one-time code shown on the other panel, which is sent only to the certificate an
// administrator compared with that panel's own page; afterwards each side pins the other's TLS
// key and calls it with a token of its own. A panel may renew its certificate with the same key;
// one with another key is refused until an administrator accepts it. What a peer may read is a fixed, read-only
// summary; it can also leave a text message for the administrators.
package peer

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"owohost/internal/rescue"
)

// Status is what a panel tells its peers: a read-only summary.
type Status struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	CPU      *float64 `json:"cpu"`
	Memory   *float64 `json:"memory"` // percent used
	Disk     *float64 `json:"disk"`   // percent used of the first volume
	DiskPath string   `json:"diskPath,omitempty"`
	GPUs     []GPU    `json:"gpus"`
	VMs      []VM     `json:"vms"`
	Alerts   []Alert  `json:"alerts"`
	Cockpit  string   `json:"cockpit,omitempty"` // the host's Cockpit console, if it has one
}

type GPU struct {
	Name        string `json:"name"`
	MemoryUsed  uint64 `json:"memoryUsed"`
	MemoryTotal uint64 `json:"memoryTotal"`
}

type VM struct {
	Name  string `json:"name"`
	Power string `json:"power"`
}

type Alert struct {
	Severity string `json:"severity"`
	Title    string `json:"title"`
}

// Peer is a paired panel. TokenIn is the hash of the token it uses to call us; TokenOut is the
// token we call it with.
type Peer struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Fingerprint string     `json:"fingerprint"`         // SHA-256 of its TLS certificate
	PublicKey   string     `json:"publicKey,omitempty"` // SHA-256 of that certificate's key, known after the first call
	TokenIn     string     `json:"tokenIn"`
	TokenOut    string     `json:"tokenOut"`
	PairedAt    time.Time  `json:"pairedAt"`
	LastSeen    *time.Time `json:"lastSeen,omitempty"`
	Online      bool       `json:"online"`
	Status      *Status    `json:"status,omitempty"`
	failures    int
	offered     string // fingerprint of a certificate with another key, waiting to be accepted
}

// View is a peer without its secrets, for the page.
type View struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	Fingerprint string     `json:"fingerprint"`
	PairedAt    time.Time  `json:"pairedAt"`
	LastSeen    *time.Time `json:"lastSeen,omitempty"`
	Online      bool       `json:"online"`
	Status      *Status    `json:"status,omitempty"`
	// NewFingerprint is set while the peer shows a certificate that is not trusted yet.
	NewFingerprint string `json:"newFingerprint,omitempty"`
}

type Message struct {
	ID       string    `json:"id"`
	PeerID   string    `json:"peerId"`
	PeerName string    `json:"peerName"`
	From     string    `json:"from"` // the administrator who wrote it
	Text     string    `json:"text"`
	At       time.Time `json:"at"`
	Incoming bool      `json:"incoming"`
	Read     bool      `json:"read"`
}

const (
	codeLife     = 10 * time.Minute
	codeAttempts = 5
	maxMessages  = 200
	maxText      = 1000
	offlineAfter = 3 // failed polls in a row
)

var (
	ErrCode      = errors.New("wrong or expired pairing code")
	ErrInvalid   = errors.New("invalid")
	ErrNotFound  = errors.New("no such peer")
	ErrSelf      = errors.New("this is the same panel")
	ErrUnreached = errors.New("the other panel did not answer")
	ErrRefused   = errors.New("the other panel refused")
	ErrTooFast   = errors.New("the other panel takes no more for now")
	ErrPaired    = errors.New("already paired")
	ErrMismatch  = errors.New("the other panel shows another certificate than it announced")
	ErrChanged   = errors.New("the other panel shows another certificate")
)

// Options are what the store needs from the panel.
type Options struct {
	Dir  string
	Name func() string // this panel's name
	// Self is the address other panels reach this one at, https://…, and the fingerprint of its TLS
	// certificate. Both may change while the panel runs, and are "" while it is on this machine only.
	Self   func() (url, fingerprint string)
	Status func() Status
}

type Store struct {
	opt  Options
	file string
	mu   sync.Mutex
	list []*Peer
	msgs []Message
	code *pairingCode
}

type pairingCode struct {
	value    string
	until    time.Time
	attempts int
}

type stored struct {
	Peers    []*Peer   `json:"peers"`
	Messages []Message `json:"messages"`
}

func Open(opt Options) (*Store, error) {
	s := &Store{opt: opt, file: filepath.Join(opt.Dir, "peers.json"), list: []*Peer{}, msgs: []Message{}}
	data, err := os.ReadFile(s.file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	var st stored
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if st.Peers != nil {
		s.list = st.Peers
	}
	if st.Messages != nil {
		s.msgs = st.Messages
	}
	for _, p := range s.list {
		if p.Status != nil {
			p.Status.fill()
		}
	}
	return s, err
}

// fill makes missing lists empty: another version may leave them out, and the page lists them.
func (s *Status) fill() {
	if s.GPUs == nil {
		s.GPUs = []GPU{}
	}
	if s.VMs == nil {
		s.VMs = []VM{}
	}
	if s.Alerts == nil {
		s.Alerts = []Alert{}
	}
}

// validName accepts what another panel may call itself: it goes into alerts and the operation history.
func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 64 && !strings.ContainsFunc(name, unicode.IsControl)
}

// Origin is the part of a panel's address that calls use, https://host:port. An address copied from
// the browser also holds the login entry, a secret that is neither needed nor recorded. It is ""
// for anything but an https address.
func Origin(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return ""
	}
	return "https://" + u.Host
}

// Enabled says whether other panels can reach this one: only over HTTPS on a network address.
func (s *Store) Enabled() bool {
	url, fingerprint := s.opt.Self()
	return strings.HasPrefix(url, "https://") && fingerprint != ""
}

func (s *Store) Self() map[string]string {
	url, fingerprint := s.opt.Self()
	return map[string]string{"name": s.opt.Name(), "url": url, "fingerprint": fingerprint}
}

func (s *Store) save() error {
	data, err := json.MarshalIndent(stored{s.list, s.msgs}, "", "  ")
	if err != nil {
		return err
	}
	temp := s.file + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, s.file)
}

func random(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// List returns the peers without secrets, and the messages, newest first.
func (s *Store) List() ([]View, []Message) {
	s.mu.Lock()
	defer s.mu.Unlock()
	views := make([]View, 0, len(s.list))
	for _, p := range s.list {
		views = append(views, View{p.ID, p.Name, p.URL, p.Fingerprint, p.PairedAt, p.LastSeen, p.Online, p.Status, p.offered})
	}
	msgs := slices.Clone(s.msgs)
	slices.Reverse(msgs)
	return views, msgs
}

// NewCode makes a pairing code for this panel, valid for ten minutes, replacing any older one.
func (s *Store) NewCode(now time.Time) (string, time.Time) {
	b := make([]byte, 5)
	rand.Read(b)
	code := base32.StdEncoding.EncodeToString(b) // 8 letters and digits
	s.mu.Lock()
	defer s.mu.Unlock()
	s.code = &pairingCode{value: code, until: now.Add(codeLife)}
	return code, s.code.until
}

// CodeActive says whether a pairing code is waiting, which is also when this panel announces itself.
func (s *Store) CodeActive(now time.Time) (bool, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.code == nil || now.After(s.code.until) {
		return false, time.Time{}
	}
	return true, s.code.until
}

// PairRequest is what a panel sends to pair with this one.
type PairRequest struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Fingerprint string `json:"fingerprint"`
	Token       string `json:"token"` // for us to call it with
}

// PairReply is this panel's answer: its name and the token to call it with.
type PairReply struct {
	Name  string `json:"name"`
	Token string `json:"token"`
}

// Accept handles a pairing request from another panel. A code works once; five refused requests,
// incomplete ones included, void it.
func (s *Store) Accept(now time.Time, req PairRequest) (PairReply, Peer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.code
	if c == nil || now.After(c.until) {
		return PairReply{}, Peer{}, ErrCode
	}
	refuse := func(err error) (PairReply, Peer, error) {
		if c.attempts++; c.attempts >= codeAttempts {
			s.code = nil
		}
		return PairReply{}, Peer{}, err
	}
	address := Origin(req.URL)
	if !validName(req.Name) || address == "" || len(req.Fingerprint) != 64 || len(req.Token) < 32 {
		return refuse(ErrInvalid)
	}
	if subtle.ConstantTimeCompare([]byte(strings.ToUpper(strings.TrimSpace(req.Code))), []byte(c.value)) != 1 {
		return refuse(ErrCode)
	}
	s.code = nil
	if _, own := s.opt.Self(); req.Fingerprint == own {
		return PairReply{}, Peer{}, ErrSelf
	}
	token := random(32)
	p := &Peer{ID: random(6), Name: req.Name, URL: address, Fingerprint: req.Fingerprint,
		TokenIn: hash(token), TokenOut: req.Token, PairedAt: now}
	s.replace(p)
	return PairReply{Name: s.opt.Name(), Token: token}, *p, s.save()
}

// replace adds a peer in place of an earlier pairing with the same panel.
func (s *Store) replace(p *Peer) {
	s.list = slices.DeleteFunc(s.list, func(o *Peer) bool {
		return o.Fingerprint == p.Fingerprint || strings.EqualFold(o.URL, p.URL)
	})
	s.list = append(s.list, p)
}

// identity is what a panel's TLS certificate shows, as SHA-256 in hex.
type identity struct{ certificate, key string }

// accepts compares keys, so that a certificate renewed with the same key still passes. A pairing
// whose key is not known yet compares the certificate; an empty identity, which only looks at the
// certificate and sends nothing, takes any.
func (want identity) accepts(got identity) bool {
	if want.key != "" {
		return got.key == want.key
	}
	return want.certificate == "" || got.certificate == want.certificate
}

func fingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

// pinned accepts only the certificate want does, and reports the one it saw. A handshake that shows
// another one fails before anything is sent.
func pinned(want identity, seen *identity) *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: true, // replaced by the pin below: these certificates are self-signed
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("no certificate")
			}
			cert, err := x509.ParseCertificate(raw[0])
			if err != nil {
				return err
			}
			*seen = identity{fingerprint(cert.Raw), fingerprint(cert.RawSubjectPublicKeyInfo)}
			if !want.accepts(*seen) {
				return ErrChanged
			}
			return nil
		},
	}
}

// client calls one panel once, accepts only the certificate want does, and reports the one it saw.
func client(want identity, seen *identity) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		// A panel answers itself; one that sends us elsewhere would choose what this host calls,
		// with our token and past the certificate check.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives: true, // every call has its own client: a kept connection would never be used again
			TLSClientConfig:   pinned(want, seen),
		},
	}
}

// Certificate connects to the panel at address and says which certificate it shows, for the
// administrator to compare with that panel's own page. It sends nothing. announced is the fingerprint
// the panel gave when it was found on the network, "" for an address typed in: another certificate
// than the announced one is an ErrMismatch.
func (s *Store) Certificate(ctx context.Context, address, announced string) (origin, shown string, err error) {
	origin = Origin(address)
	if origin == "" {
		return "", "", ErrInvalid
	}
	u, _ := url.Parse(origin)
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "443")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var seen identity
	conn, err := (&tls.Dialer{Config: pinned(identity{}, &seen)}).DialContext(ctx, "tcp", host)
	if err != nil {
		return origin, "", fmt.Errorf("%w: %v", ErrUnreached, err)
	}
	conn.Close()
	if _, own := s.opt.Self(); seen.certificate == own {
		return origin, "", ErrSelf
	}
	if announced != "" && announced != seen.certificate {
		return origin, "", ErrMismatch
	}
	return origin, seen.certificate, nil
}

// PairWith asks the panel at address to pair, with the code its administrator shows. The code goes
// only to the certificate with the fingerprint the administrator compared, see Certificate; when
// another one answers, nothing is sent and the error is ErrChanged.
func (s *Store) PairWith(ctx context.Context, now time.Time, address, compared, code string) (Peer, error) {
	address = Origin(address)
	if address == "" || len(compared) != 64 || strings.TrimSpace(code) == "" {
		return Peer{}, ErrInvalid
	}
	ownURL, own := s.opt.Self()
	token := random(32)
	body, _ := json.Marshal(PairRequest{Code: code, Name: s.opt.Name(), URL: ownURL, Fingerprint: own, Token: token})
	var seen identity
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, address+"/peer/v1/pair", bytes.NewReader(body))
	res, err := client(identity{certificate: compared}, &seen).Do(req)
	if errors.Is(err, ErrChanged) {
		return Peer{}, ErrChanged
	}
	if err != nil {
		return Peer{}, fmt.Errorf("%w: %v", ErrUnreached, err)
	}
	defer res.Body.Close()
	if seen.certificate == own {
		return Peer{}, ErrSelf
	}
	if res.StatusCode != http.StatusOK {
		// 403: wrong code; 404: no code waiting there (or no panel at all).
		if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusNotFound {
			return Peer{}, ErrCode
		}
		return Peer{}, fmt.Errorf("%w: HTTP %d", ErrRefused, res.StatusCode)
	}
	var reply PairReply
	if json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&reply) != nil || reply.Token == "" || !validName(reply.Name) {
		return Peer{}, ErrRefused
	}
	p := &Peer{ID: random(6), Name: reply.Name, URL: address, Fingerprint: seen.certificate, PublicKey: seen.key, TokenIn: hash(token), TokenOut: reply.Token, PairedAt: now, Online: true}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.replace(p)
	return *p, s.save()
}

// Caller finds the peer a bearer token belongs to.
func (s *Store) Caller(token string) (Peer, bool) {
	if token == "" {
		return Peer{}, false
	}
	h := hash(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		if subtle.ConstantTimeCompare([]byte(p.TokenIn), []byte(h)) == 1 {
			return *p, true
		}
	}
	return Peer{}, false
}

func (s *Store) find(id string) (*Peer, bool) {
	i := slices.IndexFunc(s.list, func(p *Peer) bool { return p.ID == id })
	if i < 0 {
		return nil, false
	}
	return s.list[i], true
}

// call sends one request to a peer with our token for it, and says which certificate it showed.
func call(ctx context.Context, p Peer, method, path string, body any, out any) (seen identity, err error) {
	var r io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		r = bytes.NewReader(data)
	}
	req, _ := http.NewRequestWithContext(ctx, method, p.URL+path, r)
	req.Header.Set("Authorization", "Bearer "+p.TokenOut)
	res, err := client(identity{p.Fingerprint, p.PublicKey}, &seen).Do(req)
	if errors.Is(err, ErrChanged) {
		return seen, ErrChanged
	}
	if err != nil {
		return seen, fmt.Errorf("%w: %v", ErrUnreached, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var answer struct{ Error string }
		json.NewDecoder(io.LimitReader(res.Body, 4<<10)).Decode(&answer)
		return seen, &Refusal{Status: res.StatusCode, Code: answer.Error}
	}
	if out != nil {
		return seen, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	return seen, nil
}

// Refusal is an answer other than 200. It is an ErrRefused.
type Refusal struct {
	Status int
	Code   string // the reason the panel gave, if any
}

func (r *Refusal) Error() string { return fmt.Sprintf("%v: HTTP %d %s", ErrRefused, r.Status, r.Code) }
func (r *Refusal) Is(target error) bool {
	return target == ErrRefused || target == ErrTooFast && r.Status == http.StatusTooManyRequests
}

// Ask posts body to one of a peer's routes and reads its answer into out.
func (s *Store) Ask(ctx context.Context, id, path string, body, out any) error {
	s.mu.Lock()
	p, ok := s.find(id)
	var target Peer
	if ok {
		target = *p
	}
	s.mu.Unlock()
	if !ok {
		return ErrNotFound
	}
	_, err := call(ctx, target, http.MethodPost, path, body, out)
	return err
}

// Remove forgets a peer and tells it, so it forgets this panel too. The other side may be
// unreachable; it is forgotten here all the same.
func (s *Store) Remove(ctx context.Context, id string) (Peer, error) {
	s.mu.Lock()
	p, ok := s.find(id)
	if !ok {
		s.mu.Unlock()
		return Peer{}, ErrNotFound
	}
	gone := *p
	s.list = slices.DeleteFunc(s.list, func(o *Peer) bool { return o.ID == id })
	err := s.save()
	s.mu.Unlock()
	call(ctx, gone, http.MethodDelete, "/peer/v1/pair", nil, nil)
	return gone, err
}

// Forget is the other side of Remove: the caller unpaired itself.
func (s *Store) Forget(caller Peer) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = slices.DeleteFunc(s.list, func(o *Peer) bool { return o.ID == caller.ID })
	return s.save()
}

func (s *Store) addMessage(m Message) error {
	s.msgs = append(s.msgs, m)
	if len(s.msgs) > maxMessages {
		s.msgs = s.msgs[len(s.msgs)-maxMessages:]
	}
	return s.save()
}

// IncomingMessage is what one panel posts to another.
type IncomingMessage struct {
	From string `json:"from"`
	Text string `json:"text"`
}

func validText(text string) bool {
	t := strings.TrimSpace(text)
	return t != "" && len(text) <= maxText
}

// Send delivers a message to a peer and keeps a copy here.
func (s *Store) Send(ctx context.Context, now time.Time, id, from, text string) (Message, error) {
	if !validText(text) {
		return Message{}, ErrInvalid
	}
	s.mu.Lock()
	p, ok := s.find(id)
	var target Peer
	if ok {
		target = *p
	}
	s.mu.Unlock()
	if !ok {
		return Message{}, ErrNotFound
	}
	if _, err := call(ctx, target, http.MethodPost, "/peer/v1/messages", IncomingMessage{From: from, Text: text}, nil); err != nil {
		return Message{}, err
	}
	m := Message{ID: random(6), PeerID: id, PeerName: target.Name, From: from, Text: text, At: now, Read: true}
	s.mu.Lock()
	defer s.mu.Unlock()
	return m, s.addMessage(m)
}

// Receive keeps a message a peer sent.
func (s *Store) Receive(now time.Time, caller Peer, in IncomingMessage) error {
	if !validText(in.Text) || len(in.From) > 64 {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addMessage(Message{ID: random(6), PeerID: caller.ID, PeerName: caller.Name, From: in.From, Text: in.Text, At: now, Incoming: true})
}

// MarkRead marks every received message read.
func (s *Store) MarkRead() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.msgs {
		s.msgs[i].Read = true
	}
	return s.save()
}

// Unread counts received messages not yet read.
func (s *Store) Unread() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.msgs {
		if m.Incoming && !m.Read {
			n++
		}
	}
	return n
}

// MyStatus is what this panel tells a peer.
func (s *Store) MyStatus() Status { return s.opt.Status() }

// Poll asks every peer for its status once.
func (s *Store) Poll(ctx context.Context, now time.Time) {
	s.mu.Lock()
	targets := make([]Peer, 0, len(s.list))
	for _, p := range s.list {
		targets = append(targets, *p)
	}
	s.mu.Unlock()
	for _, t := range targets {
		rescue.Do("node status", func() { s.poll(ctx, now, t) })
	}
}

// poll asks one peer. It is offline after three failures in a row, or at once when it shows a
// certificate with another key.
func (s *Store) poll(ctx context.Context, now time.Time, t Peer) {
	var st Status
	seen, err := call(ctx, t, http.MethodGet, "/peer/v1/status", nil, &st)
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.find(t.ID)
	if !ok || p.Fingerprint != t.Fingerprint {
		return // unpaired, or its new certificate was accepted meanwhile
	}
	switch {
	case err == nil:
		st.fill()
		if !validName(st.Name) {
			st.Name = p.Name
		}
		p.Name = st.Name
		p.Status, p.LastSeen, p.Online, p.failures, p.offered = &st, &now, true, 0, ""
		if p.Fingerprint != seen.certificate || p.PublicKey != seen.key {
			p.Fingerprint, p.PublicKey = seen.certificate, seen.key
			if err := s.save(); err != nil {
				slog.Error("peer save", "error", err)
			}
		}
	case errors.Is(err, ErrChanged):
		p.Online, p.failures, p.offered = false, offlineAfter, seen.certificate
	default:
		if p.failures++; p.failures >= offlineAfter {
			p.Online = false
		}
	}
}

// AcceptCertificate trusts the new certificate a peer shows, if it is still the one with the given
// fingerprint, and asks the peer for its status right away.
func (s *Store) AcceptCertificate(ctx context.Context, now time.Time, id, fingerprint string) (Peer, error) {
	s.mu.Lock()
	p, ok := s.find(id)
	if !ok {
		s.mu.Unlock()
		return Peer{}, ErrNotFound
	}
	if p.offered == "" || p.offered != fingerprint {
		defer s.mu.Unlock()
		return *p, ErrChanged
	}
	p.Fingerprint, p.PublicKey, p.offered = fingerprint, "", ""
	accepted, err := *p, s.save()
	s.mu.Unlock()
	if err == nil {
		s.poll(ctx, now, accepted)
	}
	return accepted, err
}

// Run polls every 30 seconds.
func (s *Store) Run(ctx context.Context) {
	for {
		s.Poll(ctx, time.Now().UTC())
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
	}
}

// States are the peers for the alert engine. A peer never seen since pairing counts as online
// until it has failed three times; changed marks one whose new certificate waits to be accepted.
func (s *Store) States() (ids, names []string, online, changed []bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.list {
		ids, names, online = append(ids, p.ID), append(names, p.Name), append(online, p.Online || p.failures < offlineAfter)
		changed = append(changed, p.offered != "")
	}
	return
}
