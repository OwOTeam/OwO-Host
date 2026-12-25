// Package access decides what a signed-in account may do in the panel. Super users (root, sudo,
// wheel, Administrators) may do everything. Anyone else needs a permission group: the group lists
// system users and system groups, and a level for each section of the panel.
package access

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"owohost/internal/auth"
)

// Section is a part of the panel, as the navigation groups it.
type Section string

const (
	Monitor Section = "monitor" // overview, devices, alerts, health, processes and services
	VMs     Section = "vms"     // virtual machines, images, networks, the operations journal
	Host    Section = "access"  // host access: accounts, SSH, WireGuard, firewall, forwards, DNS
	System  Section = "system"  // settings, updates, alert channels
)

// Sections lists every section in the order the page shows them.
var Sections = []Section{Monitor, VMs, Host, System}

// Level is how much of a section a group may use; each level includes the ones below it.
type Level int

const (
	None    Level = iota
	View          // read
	Operate       // everyday actions: power, notes, mounting a USB drive, starting a service
	Manage        // create, delete and configure
)

var levelNames = []string{"none", "view", "operate", "manage"}

func (l Level) String() string { return levelNames[l] }

func (l Level) MarshalJSON() ([]byte, error) { return json.Marshal(l.String()) }

func (l *Level) UnmarshalJSON(data []byte) error {
	var name string
	if err := json.Unmarshal(data, &name); err != nil {
		return err
	}
	i := slices.Index(levelNames, name)
	if i < 0 {
		return fmt.Errorf("unknown level %q", name)
	}
	*l = Level(i)
	return nil
}

// Group grants levels to the users and system groups it lists.
type Group struct {
	Name         string            `json:"name"`
	Permissions  map[Section]Level `json:"permissions"`
	Users        []string          `json:"users"`
	SystemGroups []string          `json:"systemGroups"`
}

func (g Group) includes(a auth.Account) bool {
	return slices.Contains(g.Users, a.Name) || slices.ContainsFunc(g.SystemGroups, func(s string) bool { return slices.Contains(a.Groups, s) })
}

// Policy is every permission group.
type Policy struct {
	Groups []Group `json:"groups"`
}

// Level is the most any of the account's groups grants in a section.
func (p Policy) Level(a auth.Account, s Section) Level {
	if a.Super {
		return Manage
	}
	best := None
	for _, g := range p.Groups {
		if g.includes(a) {
			best = max(best, g.Permissions[s])
		}
	}
	return best
}

// MaySignIn lets in super users and anyone a group lists.
func (p Policy) MaySignIn(a auth.Account) bool {
	return a.Super || slices.ContainsFunc(p.Groups, func(g Group) bool { return g.includes(a) })
}

// Levels is the account's level in every section, for the page to show what it may use.
func (p Policy) Levels(a auth.Account) map[Section]Level {
	out := map[Section]Level{}
	for _, s := range Sections {
		out[s] = p.Level(a, s)
	}
	return out
}

var ErrInvalid = errors.New("invalid permission groups")

const maxGroups, maxMembers, maxName = 50, 200, 40

// Validate checks names and members; system account names follow the usual Linux rules, and on
// Windows they may hold spaces, so only control characters and separators are refused.
func (p Policy) Validate() error {
	if len(p.Groups) > maxGroups {
		return fmt.Errorf("%w: too many groups", ErrInvalid)
	}
	var seen []string
	for _, g := range p.Groups {
		name := strings.TrimSpace(g.Name)
		if name == "" || name != g.Name || utf8.RuneCountInString(name) > maxName || strings.ContainsFunc(name, isControl) {
			return fmt.Errorf("%w: group name %q", ErrInvalid, g.Name)
		}
		if slices.Contains(seen, name) {
			return fmt.Errorf("%w: two groups named %q", ErrInvalid, name)
		}
		seen = append(seen, name)
		if len(g.Users)+len(g.SystemGroups) > maxMembers {
			return fmt.Errorf("%w: too many members in %q", ErrInvalid, name)
		}
		for s, l := range g.Permissions {
			if !slices.Contains(Sections, s) || l < None || l > Manage {
				return fmt.Errorf("%w: section %q", ErrInvalid, s)
			}
		}
		for _, m := range append(slices.Clone(g.Users), g.SystemGroups...) {
			if m == "" || len(m) > 64 || strings.ContainsFunc(m, isControl) || strings.ContainsAny(m, ":/\\,") {
				return fmt.Errorf("%w: member %q", ErrInvalid, m)
			}
		}
	}
	return nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7f }

// Store keeps the policy in access.json in the data directory.
type Store struct {
	path string
	mu   sync.Mutex
	cur  Policy
}

// Open reads the policy from dir ("" keeps it in memory). A damaged file is an error.
func Open(dir string) (*Store, error) {
	s := &Store{cur: Policy{Groups: []Group{}}}
	if dir == "" {
		return s, nil
	}
	s.path = filepath.Join(dir, "access.json")
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var p Policy
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("access.json is damaged: %w", err)
	}
	if err := p.Validate(); err != nil {
		return nil, fmt.Errorf("access.json: %w", err)
	}
	s.cur = normal(p)
	return s, nil
}

func (s *Store) Get() Policy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cur
}

// Revision names this content of the policy: whoever saves says which one they changed.
func (p Policy) Revision() string {
	raw, _ := json.Marshal(normal(p))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// ErrChanged means that someone else saved meanwhile. The whole policy is replaced, so saving over
// it could give back what they took away.
var ErrChanged = errors.New("the permission groups were changed meanwhile")

// Save checks the policy and writes it through a temporary file.
func (s *Store) Save(p Policy) (Policy, error) { return s.Replace(p, "") }

// Replace saves the policy if the current one still has this revision; "" replaces any.
func (s *Store) Replace(p Policy, revision string) (Policy, error) {
	if err := p.Validate(); err != nil {
		return Policy{}, err
	}
	p = normal(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision != "" && revision != s.cur.Revision() {
		return Policy{}, ErrChanged
	}
	if s.path != "" {
		raw, _ := json.MarshalIndent(p, "", "  ")
		tmp := s.path + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return Policy{}, err
		}
		if err := os.Rename(tmp, s.path); err != nil {
			return Policy{}, err
		}
	}
	s.cur = p
	return p, nil
}

// normal fills in empty lists and every section, and drops repeated members, so the page and the
// file always look the same.
func normal(p Policy) Policy {
	out := Policy{Groups: make([]Group, 0, len(p.Groups))}
	for _, g := range p.Groups {
		n := Group{Name: g.Name, Permissions: map[Section]Level{}, Users: unique(g.Users), SystemGroups: unique(g.SystemGroups)}
		for _, s := range Sections {
			n.Permissions[s] = g.Permissions[s]
		}
		out.Groups = append(out.Groups, n)
	}
	return out
}

func unique(list []string) []string {
	out := []string{}
	for _, v := range list {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	slices.Sort(out)
	return out
}
