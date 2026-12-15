package host

import (
	"context"
	"os"
	"runtime"
	"strings"

	system "github.com/shirou/gopsutil/v4/host"
)

// release names the installed system the way its vendor does, such as "Debian GNU/Linux 12
// (bookworm)" or "Microsoft Windows 11 Pro 23H2", and returns the kernel or build number beside it.
func release(ctx context.Context) (name, kernel string) {
	kernel, _ = system.KernelVersionWithContext(ctx)
	// Windows reports "10.0.22631.4602 Build 22631.4602": the first half says it all.
	kernel, _, _ = strings.Cut(kernel, " Build ")
	if runtime.GOOS == "linux" {
		for _, path := range []string{"/etc/os-release", "/usr/lib/os-release"} {
			if data, err := os.ReadFile(path); err == nil {
				return osRelease(string(data)), kernel
			}
		}
		return "", kernel
	}
	platform, _, version, err := system.PlatformInformationWithContext(ctx)
	if err != nil {
		return "", kernel
	}
	return strings.TrimSpace(platform + " " + version), kernel
}

// osRelease reads PRETTY_NAME from an os-release file, or NAME and VERSION when it is missing.
func osRelease(text string) string {
	fields := map[string]string{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok || strings.HasPrefix(key, "#") {
			continue
		}
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		fields[key] = value
	}
	if name := fields["PRETTY_NAME"]; name != "" {
		return name
	}
	return strings.TrimSpace(fields["NAME"] + " " + fields["VERSION"])
}
