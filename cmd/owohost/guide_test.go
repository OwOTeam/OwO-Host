package main

import (
	"slices"
	"testing"

	"owohost/internal/access"
	"owohost/internal/journal"
)

func TestUsedBeforeKnowsWhoSignedInAndWhoAGroupNames(t *testing.T) {
	record := journal.Open("")
	for _, e := range []journal.Entry{
		{User: "alice", Kind: "login", Result: "ok"},
		{User: "alice", Kind: "power", Result: "ok"},
		{User: "guess", Kind: "login", Result: "wrongPassword"},
		{Kind: "update", Result: "ok"}, // the panel's own work
	} {
		record.Add(e)
	}
	got := usedBefore(record, access.Policy{Groups: []access.Group{{Users: []string{"bob", "alice"}}}})
	if !slices.Equal(got, []string{"alice", "bob"}) {
		t.Fatal(got)
	}
}
