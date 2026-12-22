package ctl

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"
)

// binaryVersion runs `owohost version` and returns its first line.
func binaryVersion(binary string) (string, error) {
	// Windows scans a program before its first run, which can take many seconds.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "version").Output()
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if !strings.HasPrefix(line, "owohost ") {
		return "", errors.New("not an owohost program")
	}
	return line, nil
}
