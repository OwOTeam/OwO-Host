package agent

import "os/exec"

// killGroup leaves ending the program itself to os/exec: Windows has no process groups to signal.
func killGroup(*exec.Cmd) {}
