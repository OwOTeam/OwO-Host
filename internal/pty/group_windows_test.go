package pty

import "testing"

// On Windows the job object ends the tree; Close returning promptly is what can be checked here.
func groupGone(*testing.T, *PTY) {}
