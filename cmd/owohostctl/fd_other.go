package main

import "os"

// inFd is the terminal a password is read from.
func inFd(*app) uintptr { return os.Stdin.Fd() }
