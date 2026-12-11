package ctl

import "os"

func NewService() Service { return &systemd{run: execRunner{}, euid: os.Geteuid} }

// NewServiceAt ignores root: the systemd layout is fixed.
func NewServiceAt(string) Service { return NewService() }
