// Package ctl installs, configures and runs the OwO! Host panel as a background service.
package ctl

import (
	"errors"
	"fmt"
	"net"
	"owohost/internal/i18n"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"owohost/internal/alert"
	"owohost/internal/netcfg"
)

// Config is everything the service needs to start the panel.
type Config struct {
	Source         string   `json:"source"`   // vmware, mock or none
	Endpoint       string   `json:"endpoint"` // vmrest address
	Listen         string   `json:"listen"`
	Port           int      `json:"port"`
	Protect        []string `json:"protect,omitempty"`
	Hosts          []string `json:"hosts,omitempty"`
	UpdateCheck    bool     `json:"updateCheck"`
	VMRun          string   `json:"vmrun,omitempty"`
	VMDir          string   `json:"vmDir,omitempty"`     // where new virtual machines are created; empty turns creation off
	ImagesDir      string   `json:"imagesDir,omitempty"` // installer ISO library; empty uses the data directory
	Terminal       bool     `json:"terminal,omitempty"`  // browser terminal, SSH connections and keys
	Language       string   `json:"language,omitempty"`  // of alerts, email and logs; empty follows the system
	VMRestUser     string   `json:"vmrestUser,omitempty"`
	VMRestPassword string   `json:"-"` // kept apart from the file's plain text
	// AlertWebhooks are "format=address" entries. Robot addresses contain their key, so they are
	// stored like the password and reach the panel through its environment, never its arguments.
	AlertWebhooks []string `json:"-"`
	ManageVMRest  bool     `json:"manageVmrest"`
	VMRestPath    string   `json:"vmrestPath,omitempty"`
	Extra         []string `json:"extra,omitempty"` // arguments this tool does not know, kept as they are
	DataDir       string   `json:"-"`               // where the panel keeps its data; filled by Load
}

func DefaultConfig() Config {
	return Config{Source: "none", Listen: netcfg.Auto, Port: 8780, UpdateCheck: true}
}

// Validate checks values that would make the panel refuse to start or start somewhere unexpected.
func (c Config) Validate() error {
	switch c.Source {
	case "none":
		if c.Endpoint != "" {
			return errors.New("endpoint needs source vmware or mock")
		}
	case "mock":
	case "vmware":
		if c.Endpoint == "" {
			return errors.New("source vmware needs an endpoint, for example http://127.0.0.1:8697")
		}
	default:
		return fmt.Errorf("source must be none, mock or vmware, not %q", c.Source)
	}
	if err := netcfg.Check(c.Listen); err != nil {
		return err
	}
	if c.Port < 1 || c.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	for _, name := range append(slices.Clone(c.Protect), c.Hosts...) {
		if name == "" || strings.ContainsAny(name, "\"\\\n\r") {
			return fmt.Errorf("%q cannot be used as a name here", name)
		}
	}
	for _, name := range c.Hosts {
		// The panel's certificate cannot hold such a name, and a browser sends the xn-- form anyway.
		if strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII }) {
			return i18n.Errorf("%q has letters a certificate cannot hold; give the xn-- form of the name", name)
		}
	}
	for _, value := range []string{c.Endpoint, c.VMRun, c.VMDir, c.ImagesDir, c.VMRestUser, c.VMRestPassword} {
		if strings.ContainsAny(value, "\n\r") {
			return i18n.Errorf("a setting cannot contain a line break")
		}
	}
	if l, ok := i18n.Match(c.Language); c.Language != "" && (!ok || string(l) != c.Language) {
		return i18n.Errorf("language must be auto, %s", i18n.List(languageNames()))
	}
	for _, spec := range c.AlertWebhooks {
		if _, err := alert.ParseChannel(spec); err != nil {
			return i18n.Errorf("invalid alert channel: %w", err)
		}
	}
	if (c.VMRestUser == "") != (c.VMRestPassword == "") && c.Source == "vmware" {
		return errors.New("set both the vmrest account and its password, or neither")
	}
	return nil
}

// listening is where the panel listens: -listen and -port, "auto" resolved, or the settings
// page's choice.
func (c Config) listening() (string, int) {
	if c.DataDir != "" {
		return netcfg.Open(c.DataDir).Effective(c.Listen, c.Port, time.Now(), nil)
	}
	if c.Listen == netcfg.Auto {
		return netcfg.Default(), c.Port
	}
	return netcfg.Join(netcfg.Split(c.Listen)), c.Port
}

// Address is the first IP address the panel listens on, the one its URL uses.
func (c Config) Address() string {
	address, _ := c.listening()
	return netcfg.Split(address)[0]
}

// ListenPort is the port the panel listens on: -port, or the one picked on the settings page.
func (c Config) ListenPort() int {
	_, port := c.listening()
	return port
}

// Loopback reports whether only this machine can reach the panel.
func (c Config) Loopback() bool {
	address, _ := c.listening()
	return !slices.ContainsFunc(netcfg.Split(address), func(a string) bool { ip := net.ParseIP(a); return ip == nil || !ip.IsLoopback() })
}

// URL is where a browser reaches the panel. A LAN address means HTTPS.
func (c Config) URL() string {
	scheme := "http"
	if !c.Loopback() {
		scheme = "https"
	}
	return scheme + "://" + net.JoinHostPort(c.Address(), strconv.Itoa(c.ListenPort()))
}

// Args builds the options for owohost. core adds the ones a systemd unit already passes itself.
func (c Config) Args(dataDir string, core bool) []string {
	var a []string
	if core {
		a = append(a, "-source", c.Source, "-data", dataDir, "-listen", c.Listen)
		if c.Endpoint != "" {
			a = append(a, "-endpoint", c.Endpoint)
		}
	}
	if c.Port != 8780 {
		a = append(a, "-port", strconv.Itoa(c.Port))
	}
	for _, name := range c.Protect {
		a = append(a, "-protect", name)
	}
	for _, name := range c.Hosts {
		a = append(a, "-host", name)
	}
	if !c.UpdateCheck {
		a = append(a, "-update-check=false")
	}
	if c.VMRun != "" {
		a = append(a, "-vmrun", c.VMRun)
	}
	if c.VMDir != "" {
		a = append(a, "-vm-dir", c.VMDir)
	}
	if c.ImagesDir != "" {
		a = append(a, "-images", c.ImagesDir)
	}
	if c.Terminal {
		a = append(a, "-terminal")
	}
	return append(a, c.Extra...)
}

// ApplyArgs reads the extra arguments of a systemd unit back into the config.
func (c *Config) ApplyArgs(args []string) {
	c.Port, c.Protect, c.Hosts, c.UpdateCheck, c.VMRun, c.VMDir, c.ImagesDir, c.Terminal, c.Extra = 8780, nil, nil, true, "", "", "", false, nil
	for i := 0; i < len(args); i++ {
		next := func() (string, bool) {
			if i+1 < len(args) {
				i++
				return args[i], true
			}
			return "", false
		}
		switch arg := strings.TrimLeft(args[i], "-"); {
		case arg == "port":
			if v, ok := next(); ok {
				if n, err := strconv.Atoi(v); err == nil {
					c.Port = n
					continue
				}
				c.Extra = append(c.Extra, "-port", v)
			}
		case arg == "protect":
			if v, ok := next(); ok {
				c.Protect = append(c.Protect, v)
			}
		case arg == "host":
			if v, ok := next(); ok {
				c.Hosts = append(c.Hosts, v)
			}
		case arg == "vmrun":
			if v, ok := next(); ok {
				c.VMRun = v
			}
		case arg == "vm-dir":
			if v, ok := next(); ok {
				c.VMDir = v
			}
		case arg == "images":
			if v, ok := next(); ok {
				c.ImagesDir = v
			}
		case arg == "update-check=false":
			c.UpdateCheck = false
		case arg == "update-check=true":
			c.UpdateCheck = true
		case arg == "terminal" || arg == "terminal=true":
			c.Terminal = true
		case arg == "terminal=false":
			c.Terminal = false
		default:
			c.Extra = append(c.Extra, args[i])
		}
	}
}

// SplitArgs splits a line into words as systemd does for $OWOHOST_ARGS: spaces separate words,
// double or single quotes keep them together, and a backslash takes the next character as it is.
func SplitArgs(line string) ([]string, error) {
	var words []string
	var cur strings.Builder
	var quote rune
	started, escaped := false, false
	for _, r := range line {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped, started = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t':
			if started || cur.Len() > 0 {
				words, cur, started = append(words, cur.String()), strings.Builder{}, false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 || escaped {
		return nil, errors.New("unclosed quote")
	}
	if started || cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words, nil
}

// JoinArgs is the reverse of SplitArgs: words with spaces, quotes or backslashes get double quotes.
func JoinArgs(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		if w == "" || strings.ContainsAny(w, " \t'\"\\") {
			w = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(w) + `"`
		}
		out[i] = w
	}
	return strings.Join(out, " ")
}

func languageNames() []any {
	var out []any
	for _, l := range i18n.Languages() {
		out = append(out, string(l))
	}
	return out
}
