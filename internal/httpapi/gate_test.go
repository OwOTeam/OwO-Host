package httpapi

import (
	"context"

	"owohost/internal/access"
	"owohost/internal/auth"
)

// The host's accounts in tests: alice is in sudo, bob is an ordinary user. Both use testPassword.
const testPassword = "long enough password"

type testAccounts struct{}

var testUsers = map[string]auth.Account{
	"alice": {Name: "alice", Groups: []string{"alice", "sudo"}, Super: true},
	"bob":   {Name: "bob", Groups: []string{"bob", "dev"}},
}

func (testAccounts) Verify(_ context.Context, name, password string) (auth.Account, error) {
	a, ok := testUsers[name]
	if !ok || password != testPassword {
		return auth.Account{}, auth.ErrWrongPassword
	}
	return a, nil
}

func (testAccounts) Lookup(_ context.Context, name string) (auth.Account, error) {
	a, ok := testUsers[name]
	if !ok {
		return auth.Account{}, auth.ErrNoAccount
	}
	return a, nil
}

// testGate lets in the super users, as a fresh panel does.
func testGate() *auth.Gate {
	g := auth.NewGate(testAccounts{}, auth.SuperOnly)
	g.Refusal = 0
	return g
}

// signIn is the login body for alice.
const signIn = `{"user":"alice","password":"` + testPassword + `"}`

// noGroups is a panel where nobody but the super users has been let in.
func noGroups() *access.Store {
	s, _ := access.Open("")
	return s
}
