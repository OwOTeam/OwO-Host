package connections

import (
	"errors"
	"testing"
)

func TestValidation(t *testing.T) {
	good := []Connection{
		{Name: "bash", Kind: "local", Program: "/bin/bash", Args: []string{"-l"}},
		{Name: "test vm", Kind: "ssh", Host: "10.0.0.5", Port: 22, User: "admin", Auth: "password"},
		{Name: "prod", Kind: "ssh", Host: "fe80::1", Port: 2222, User: "root", Auth: "key", KeyID: "K"},
	}
	for _, c := range good {
		if !c.Valid() {
			t.Errorf("refused %+v", c)
		}
	}
	bad := []Connection{
		{Name: "", Kind: "local", Program: "/bin/sh"},
		{Name: "x\n", Kind: "local", Program: "/bin/sh"},
		{Name: "x", Kind: "local"},
		{Name: "x", Kind: "ssh", Host: "a b", Port: 22, User: "u", Auth: "password"},
		{Name: "x", Kind: "ssh", Host: "h", Port: 0, User: "u", Auth: "password"},
		{Name: "x", Kind: "ssh", Host: "h", Port: 22, User: "u@h", Auth: "password"},
		{Name: "x", Kind: "ssh", Host: "h", Port: 22, User: "u", Auth: "key"},
		{Name: "x", Kind: "telnet"},
	}
	for _, c := range bad {
		if c.Valid() {
			t.Errorf("accepted %+v", c)
		}
	}
}

func TestStore(t *testing.T) {
	s := Open(t.TempDir())
	c, err := s.Save(Connection{Name: "vm", Kind: "ssh", Host: "h", Port: 22, User: "u", Auth: "password"})
	if err != nil || c.ID == "" {
		t.Fatal(c, err)
	}
	c.Name = "renamed"
	if _, err := s.Save(c); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(c.ID); got.Name != "renamed" {
		t.Fatal(got)
	}
	if _, err := s.Save(Connection{ID: "nope", Name: "x", Kind: "local", Program: "/bin/sh"}); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if err := s.Delete(c.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 0 {
		t.Fatal(list)
	}
}
