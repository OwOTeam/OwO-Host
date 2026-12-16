package access

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"owohost/internal/auth"
)

var (
	root  = auth.Account{Name: "root", Super: true}
	bob   = auth.Account{Name: "bob", Groups: []string{"bob", "ops"}}
	carol = auth.Account{Name: "carol", Groups: []string{"carol"}}
)

func policy() Policy {
	return Policy{Groups: []Group{
		{Name: "运维", Permissions: map[Section]Level{Monitor: Operate, VMs: View}, SystemGroups: []string{"ops"}},
		{Name: "虚拟机", Permissions: map[Section]Level{VMs: Operate}, Users: []string{"bob"}},
	}}
}

func TestLevelsComeFromEveryGroupTheAccountIsIn(t *testing.T) {
	p := policy()
	if p.Level(bob, Monitor) != Operate || p.Level(bob, VMs) != Operate || p.Level(bob, System) != None {
		t.Fatalf("%v", p.Levels(bob))
	}
	if p.Level(root, Host) != Manage || !p.MaySignIn(root) {
		t.Fatal("a super user may do everything")
	}
	if p.MaySignIn(carol) || p.Level(carol, Monitor) != None {
		t.Fatal("an account no group lists stays out")
	}
	if !p.MaySignIn(bob) {
		t.Fatal("bob is listed")
	}
}

func TestLevelsReadAndWriteAsWords(t *testing.T) {
	raw, _ := json.Marshal(map[Section]Level{Monitor: View, VMs: Manage})
	if string(raw) != `{"monitor":"view","vms":"manage"}` {
		t.Fatal(string(raw))
	}
	var l Level
	if json.Unmarshal([]byte(`"root"`), &l) == nil {
		t.Fatal("an unknown level passes")
	}
}

func TestTheStoreChecksAndKeepsThePolicy(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil || len(s.Get().Groups) != 0 {
		t.Fatalf("%v %+v", err, s.Get())
	}
	saved, err := s.Save(Policy{Groups: []Group{{Name: "运维", Permissions: map[Section]Level{Monitor: View}, Users: []string{"bob", "bob", "alice"}}}})
	if err != nil {
		t.Fatal(err)
	}
	g := saved.Groups[0]
	if len(g.Users) != 2 || g.Users[0] != "alice" || g.Permissions[System] != None || g.SystemGroups == nil {
		t.Fatalf("not normalised: %+v", g)
	}
	again, err := Open(dir)
	if err != nil || again.Get().Groups[0].Name != "运维" {
		t.Fatalf("%v %+v", err, again.Get())
	}
	for name, bad := range map[string]Policy{
		"empty name": {Groups: []Group{{Name: " "}}},
		"twice":      {Groups: []Group{{Name: "a"}, {Name: "a"}}},
		"section":    {Groups: []Group{{Name: "a", Permissions: map[Section]Level{"terminal": View}}}},
		"member":     {Groups: []Group{{Name: "a", Users: []string{"evil\nname"}}}},
	} {
		if _, err := s.Save(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	os.WriteFile(filepath.Join(dir, "access.json"), []byte("{"), 0o600)
	if _, err := Open(dir); err == nil {
		t.Fatal("a damaged file passed")
	}
}
