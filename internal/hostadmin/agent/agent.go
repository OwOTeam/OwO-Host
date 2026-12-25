// Package agent is the root helper behind the panel's host access pages. It listens on a Unix
// socket that only the panel's user may use, accepts the fixed operations in this package, checks
// each request with the rules in hostadmin and runs system programs with fixed arguments, never a shell.
package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"owohost/internal/hostadmin"
	"owohost/internal/turns"
)

// Paths are the files the helper reads and writes; tests point them at a scratch directory.
type Paths struct {
	State       string // the helper's own records, root only
	WireGuard   string // wg-quick's configuration directory
	Passwd      string
	Group       string
	Shadow      string
	Home        string   // where useradd puts new home folders
	SSHDConfig  string   // the main sshd_config
	DropIn      string   // the file the panel owns in sshd_config.d
	CAPublic    string   // TrustedUserCAKeys
	Revoked     string   // RevokedKeys
	WGClients   string   // the old wireguard-manager.sh's client folder, read when adopting
	GuardFile   string   // the SSH/RDP guard script for a gateway interface
	GuardUnit   string   // its systemd unit
	Sysctl      string   // where IP forwarding is turned on for good
	IPForward   string   // the running kernel's setting
	IPForward6  string   // the same for IPv6
	FwUnit      string   // the systemd unit that loads the firewall at boot
	DNSUnit     string   // the systemd unit of the internal DNS
	Resolv      []string // where the host's own DNS servers stand, the best place first
	SMBIOS      string   // the firmware table, read for the device page's memory modules
	Proc        string   // the process table
	Smartctl    string   // the program that asks drives about their health
	Sys         string   // sysfs, where USB drives are found and switched off
	UdevData    string   // udev's database: file system types and labels
	Mountinfo   string   // the host's mount table
	Media       string   // where the panel mounts USB drives
	AptArchives string   // apt's downloaded packages
	Journal     string   // journald's files
	Crash       string   // crash reports
	Speaker     string   // the PC speaker's input device (pcspkr)
	AptHistory  string   // apt's record of package changes
	Backups     string   // where installs, updates and deploys keep their backups
	Old         OldPaths
}

// OldPaths are where the helper kept its host files before the rename to OwO! Host.
type OldPaths struct {
	FwUnit, DropIn, CAPublic, Revoked string
}

// DefaultPaths are the real locations on a Debian host.
func DefaultPaths(state string) Paths {
	smartctl := "smartctl"
	if runtime.GOOS == "windows" {
		// Only where an ordinary user cannot put another program of that name.
		smartctl = filepath.Join(os.Getenv("ProgramFiles"), "smartmontools", "bin", "smartctl.exe")
	}
	return Paths{
		Proc: "/proc", Smartctl: smartctl,
		State: state, WireGuard: "/etc/wireguard",
		Passwd: "/etc/passwd", Group: "/etc/group", Shadow: "/etc/shadow", Home: "/home",
		SSHDConfig: "/etc/ssh/sshd_config", DropIn: "/etc/ssh/sshd_config.d/10-owohost.conf",
		CAPublic: "/etc/ssh/owohost_user_ca.pub", Revoked: "/etc/ssh/owohost_revoked_keys",
		WGClients: "/root/wireguard-clients", GuardFile: "/usr/local/sbin/wg-home-firewall.sh",
		GuardUnit: "/etc/systemd/system/wg-home-firewall.service",
		Sysctl:    "/etc/sysctl.d/99-wireguard.conf", IPForward: "/proc/sys/net/ipv4/ip_forward", IPForward6: "/proc/sys/net/ipv6/conf/all/forwarding",
		FwUnit: "/etc/systemd/system/owohost-firewall.service", DNSUnit: "/etc/systemd/system/" + dnsUnit,
		Resolv: []string{"/run/systemd/resolve/resolv.conf", "/etc/resolv.conf"},
		SMBIOS: "/sys/firmware/dmi/tables/DMI",
		Sys:    "/sys", UdevData: "/run/udev/data", Mountinfo: "/proc/1/mountinfo", Media: "/media/owohost",
		AptArchives: "/var/cache/apt/archives", Journal: "/var/log/journal", Crash: "/var/crash",
		Speaker: "/dev/input/by-path/platform-pcspkr-event-spkr", AptHistory: "/var/log/apt/history.log", Backups: "/var/backups",
		Old: OldPaths{
			FwUnit: "/etc/systemd/system/owovm-firewall.service", DropIn: "/etc/ssh/sshd_config.d/10-owovm.conf",
			CAPublic: "/etc/ssh/owovm_user_ca.pub", Revoked: "/etc/ssh/owovm_revoked_keys",
		},
	}
}

// Runner runs one program with fixed arguments and returns its combined output.
type Runner interface {
	Run(ctx context.Context, input string, name string, args ...string) (string, error)
	Has(name string) bool
}

// Exec runs real programs. Output is forced to English so it can be matched.
type Exec struct{}

// maxOutput stops a program from filling the memory. It is well above the largest answer the
// helper asks for: 20,000 journal entries as JSON, some 25 MB.
const maxOutput = 64 << 20

var errOutput = errors.New("the program wrote more output than the helper accepts")

// Run ends the program with everything it started when ctx ends: runuser's child would otherwise
// live on and keep the output open.
func (Exec) Run(ctx context.Context, input string, name string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "DEBIAN_FRONTEND=noninteractive")
	cmd.Stdin = strings.NewReader(input)
	var out capped
	cmd.Stdout, cmd.Stderr = &out, &out
	killGroup(cmd)
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // it succeeded; something it left running still holds the output
	}
	if err == nil && out.over {
		err = errOutput
	}
	return out.String(), err
}

// capped keeps the first maxOutput bytes and drops the rest, so the program can still finish.
type capped struct {
	strings.Builder
	over bool
}

func (c *capped) Write(p []byte) (int, error) {
	keep := p[:min(len(p), maxOutput-c.Len())]
	c.over = c.over || len(keep) < len(p)
	c.Builder.Write(keep)
	return len(p), nil
}

func (Exec) Has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Agent serves the operations. Self is the panel's own user: it is never deleted or locked out.
type Agent struct {
	Paths     Paths
	Run       Runner
	Self      string
	Now       func() time.Time
	PanelPort int // kept open when the firewall drops by default
	// Full offers every page's operations (owohostctl admin on); without it only sign-in.
	Full     bool
	Trial    time.Duration // how long a firewall change waits for confirmation; TrialPeriod when 0
	firewall fwBackend     // nftables on Linux, Windows Firewall on Windows
	fwMu     sync.Mutex    // the firewall's own lock, taken after mu when both are needed
	trial    *fwTrial      // a firewall change that is not confirmed yet; under fwMu
	windows  bool
	services serviceManager
	ask      func(ctx context.Context, server netip.Addr, name string, kind uint16) (dnsAnswer, error)
	dnsWait  time.Duration      // how long a restarted DNS service may take to answer
	mu       sync.Mutex         // one change at a time
	guessed  map[string]guesses // wrong passwords for privileged accounts, by account; under mu

	signIns turns.Turns // one password check at a time for an account
	wrongMu sync.Mutex
	wrong   map[string]guesses // wrong passwords at sign-in, by the name given; under wrongMu

	packages    sync.Mutex      // one package job at a time, beside the other changes
	packageWait time.Duration   // how long a request waits for its package job
	stopping    context.Context // ends when the helper is asked to stop
}

func New(paths Paths, run Runner, self string) *Agent {
	a := &Agent{Paths: paths, Run: run, Self: self, Now: time.Now, firewall: nftables{}, services: defaultServices(), ask: askDNS, dnsWait: 3 * time.Second,
		guessed: map[string]guesses{}, wrong: map[string]guesses{}, packageWait: 15 * time.Minute, stopping: context.Background()}
	if runtime.GOOS == "windows" {
		a.windows = true
		a.firewall = windowsFirewall{}
	}
	return a
}

// features are the pages this helper serves. "auth" is signing in, offered always on Linux.
func (a *Agent) features() []string {
	if !a.Full {
		return []string{"auth"}
	}
	if runtime.GOOS != "linux" {
		return []string{"firewall", "disks", "events", "services"}
	}
	return []string{"auth", "wireguard", "dns", "accounts", "certs", "firewall", "disks", "events", "services", "usb", "cleanup", "buzzer", "logs", "cockpit", "backups"}
}

// Handler routes the operations. Every change holds the lock for its whole run, except those that
// may run apt: they can take very long, so they are routed as reads and packageJob keeps them apart.
func (a *Agent) Handler() http.Handler {
	mux := http.NewServeMux()
	read := func(pattern string, f func(*http.Request) (any, error)) { mux.HandleFunc(pattern, a.serve(f, false)) }
	write := func(pattern string, f func(*http.Request) (any, error)) { mux.HandleFunc(pattern, a.serve(f, true)) }
	read("GET /v1/status", func(*http.Request) (any, error) { return map[string]any{"ok": true, "features": a.features()}, nil })
	if runtime.GOOS == "linux" {
		read("POST /v1/auth/verify", a.verifyLogin)
		read("GET /v1/auth/users/{name}", a.lookupLogin)
		read("GET /v1/auth/directory", a.directory)
	}
	if !a.Full {
		return mux
	}

	read("GET /v1/firewall", a.firewallView)
	// The firewall has a lock of its own, see withFirewall.
	read("PUT /v1/firewall", a.withFirewall(a.changeFirewall))
	read("POST /v1/firewall/confirm", a.withFirewall(a.confirmFirewall))
	read("POST /v1/firewall/revert", a.withFirewall(a.revertFirewall))
	read("PUT /v1/firewall/panel-ports", a.withFirewall(a.setPanelPorts))

	read("GET /v1/disks", a.disks)
	read("GET /v1/events", a.events)
	read("GET /v1/services", a.serviceList)
	read("GET /v1/services/{name}/logs", a.serviceLogs)
	write("POST /v1/services/{name}", a.controlService)
	if runtime.GOOS != "linux" {
		return mux
	}

	read("GET /v1/smbios", a.smbios)

	read("GET /v1/usb", a.usbStorage)
	write("POST /v1/usb/mount", a.mountUSB)
	write("POST /v1/usb/unmount", a.unmountUSB)
	write("POST /v1/usb/eject", a.ejectUSB)

	read("GET /v1/vmio", a.vmio)
	read("GET /v1/cleanup", a.cleanupList)
	read("POST /v1/cleanup/{id}", a.cleanup)
	read("GET /v1/buzzer", a.speaker)
	read("GET /v1/logs/{kind}", a.logs)
	read("GET /v1/cockpit", a.cockpitState)
	read("POST /v1/cockpit/install", a.installCockpit)
	read("GET /v1/backups", a.backups)
	write("DELETE /v1/backups/{kind}/{name}", a.deleteBackup)
	write("POST /v1/buzzer", a.beep)
	read("GET /v1/components", a.componentList)
	read("POST /v1/components/{id}/install", a.installComponent)
	read("GET /v1/wireguard", a.wireGuard)
	write("POST /v1/wireguard/interfaces", a.createInterface)
	write("DELETE /v1/wireguard/interfaces/{name}", a.deleteInterface)
	write("POST /v1/wireguard/interfaces/{name}/service", a.serviceAction)
	write("POST /v1/wireguard/interfaces/{name}/peers", a.addPeer)
	write("PUT /v1/wireguard/interfaces/{name}/peers/{id}", a.updatePeer)
	write("DELETE /v1/wireguard/interfaces/{name}/peers/{id}", a.deletePeer)
	write("POST /v1/wireguard/interfaces/{name}/peers/{id}/config", a.peerConfig)
	write("POST /v1/wireguard/interfaces/{name}/peers/{id}/rotate", a.rotatePeer)
	write("PUT /v1/wireguard/interfaces/{name}", a.updateInterface)
	read("GET /v1/wireguard/interfaces/{name}/adopt", a.adoptPreview)
	write("POST /v1/wireguard/interfaces/{name}/adopt", a.adopt)
	read("GET /v1/wireguard/interfaces/{name}/diagnose", a.diagnose)
	write("POST /v1/wireguard/interfaces/{name}/repair", a.repair)
	write("POST /v1/wireguard/clients", a.createClient)
	write("POST /v1/wireguard/clients/import", a.importClient)
	write("PUT /v1/wireguard/clients/{name}", a.updateClient)
	write("DELETE /v1/wireguard/clients/{name}", a.deleteClient)
	write("POST /v1/wireguard/clients/{name}/service", a.clientService)
	write("POST /v1/wireguard/clients/{name}/adopt", a.adoptClient)
	read("GET /v1/wireguard/clients/{name}/diagnose", a.diagnoseClient)

	read("GET /v1/dns", a.dnsView)
	write("PUT /v1/dns", a.setDNS)
	write("POST /v1/dns/records", a.addDNSRecords)
	write("PUT /v1/dns/records/{name}", a.changeDNSRecord)
	write("DELETE /v1/dns/records/{name}", a.deleteDNSRecord)
	write("POST /v1/dns/groups", a.addDNSGroup)
	write("PUT /v1/dns/groups/{name}", a.changeDNSGroup)
	write("DELETE /v1/dns/groups/{name}", a.deleteDNSGroup)
	read("GET /v1/dns/diagnose", a.diagnoseDNS)

	read("GET /v1/accounts", a.accounts)
	write("POST /v1/accounts/users", a.createUser)
	write("DELETE /v1/accounts/users/{name}", a.deleteUser)
	write("PUT /v1/accounts/users/{name}/ssh", a.setSSH)
	write("PUT /v1/accounts/users/{name}/password", a.setPassword)
	read("GET /v1/accounts/users/{name}/keys", a.userKeys)
	write("PUT /v1/accounts/users/{name}/keys", a.setKeys)
	write("POST /v1/accounts/groups", a.createGroup)
	write("DELETE /v1/accounts/groups/{name}", a.deleteGroup)
	write("POST /v1/accounts/groups/{name}/members", a.setMember)

	read("GET /v1/certs", a.certs)
	write("POST /v1/certs/ca", a.createCA)
	write("POST /v1/certs", a.issueCert)
	write("POST /v1/certs/{serial}/revoke", a.revokeCert)
	return mux
}

func (a *Agent) serve(f func(*http.Request) (any, error), change bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if change {
			a.mu.Lock()
			defer a.mu.Unlock()
		}
		body, err := f(r)
		if err == nil {
			reply(w, http.StatusOK, body)
			return
		}
		if e := hostadmin.AsError(err); e != nil {
			if e.Status >= 500 {
				slog.Warn("host change failed", "path", r.URL.Path, "error", e.Code, "detail", e.Detail)
			}
			reply(w, e.Status, e)
			return
		}
		slog.Error("host change", "path", r.URL.Path, "error", err)
		reply(w, http.StatusInternalServerError, hostadmin.Fail(http.StatusInternalServerError, "failed"))
	}
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

// decode reads a small JSON body; unknown fields are refused so a typo is not silently ignored.
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 64<<10))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return hostadmin.Fail(http.StatusBadRequest, "invalid")
	}
	return nil
}

// run runs a program; a failure becomes code with the last lines of its output as the detail. A
// timeout of 0 sets no limit.
func (a *Agent) run(ctx context.Context, timeout time.Duration, input, code string, name string, args ...string) (string, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	out, err := a.Run.Run(ctx, input, name, args...)
	if err != nil {
		detail := tail(readable(out))
		if detail == "" {
			detail = err.Error()
		}
		return out, &hostadmin.Error{Status: http.StatusBadGateway, Code: code, Detail: detail}
	}
	return out, nil
}

// tail keeps the end of a program's output: the error is usually on the last lines.
func tail(out string) string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	out = strings.Join(lines[max(0, len(lines)-4):], "\n")
	if len(out) > 600 {
		out = out[len(out)-600:]
	}
	return out
}

// writeFile replaces a file in one step, so a crash never leaves half of it.
func writeFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".owohost-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// revision names this content, so that a page can say what it changed. Everything else about the
// setting is replaced, which could give back what someone else took away.
func revision(v any) string {
	data, _ := json.Marshal(v)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}

func (a *Agent) saveJSON(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(a.Paths.State, name), data, 0o600)
}

// loadJSON fills v from the helper's records; a missing file leaves v as it is.
func (a *Agent) loadJSON(name string, v any) error {
	data, err := os.ReadFile(filepath.Join(a.Paths.State, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}
