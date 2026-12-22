package main

import (
	"math"
	"slices"

	"owohost/internal/access"
	"owohost/internal/journal"
)

// usedBefore lists the accounts that worked with this panel before it kept guide progress: those
// in the operations journal and those a permission group names.
func usedBefore(record *journal.Journal, policy access.Policy) []string {
	var names []string
	for _, e := range record.Recent("", math.MaxInt) {
		if e.User != "" && e.Result == "ok" {
			names = append(names, e.User)
		}
	}
	for _, g := range policy.Groups {
		names = append(names, g.Users...)
	}
	slices.Sort(names)
	return slices.Compact(names)
}
