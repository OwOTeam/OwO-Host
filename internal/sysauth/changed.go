package sysauth

import (
	"strconv"
	"sync"
	"time"
)

// changes turns the age Windows gives for a password, in whole seconds, into a mark that stays the
// same until the password changes.
type changes struct {
	mu   sync.Mutex
	last map[string]uint32 // the moment each account's password was set, as first seen
}

// jitter is how far the same moment may move between two readings of whole seconds.
const jitter = 2

// mark is "" for an age of 0: that is a password set this very second, or no age at all.
func (c *changes) mark(name string, now time.Time, age uint32) string {
	if age == 0 {
		return ""
	}
	set := uint32(now.Unix()) - age
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.last[name]; ok && set-last+jitter <= 2*jitter {
		set = last
	}
	if c.last == nil {
		c.last = map[string]uint32{}
	}
	c.last[name] = set
	return strconv.FormatUint(uint64(set), 16)
}
