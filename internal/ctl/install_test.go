//go:build linux

package ctl

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"owohost/deploy"
)

// scriptHost runs the real install.sh in a scratch root: its paths are rewritten, and the programs
// that would change the host are stand-ins that write down how they were called.
type scriptHost struct {
	t      *testing.T
	root   string
	script string
	user   string
}

func newScriptHost(t *testing.T) *scriptHost {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("needs bash")
	}
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	h := &scriptHost{t: t, root: t.TempDir(), user: me.Username}
	paths := strings.NewReplacer("/etc/", h.root+"/etc/", "/usr/local/", h.root+"/usr/local/", "/var/lib/", h.root+"/var/lib/",
		"/usr/bin/vmrest", h.root+"/usr/bin/vmrest", "$EUID -eq 0", "0 -eq 0")
	entries, _ := deploy.Linux.ReadDir("linux")
	for _, e := range entries {
		raw, _ := deploy.Linux.ReadFile("linux/" + e.Name())
		text := string(raw)
		if e.Name() == "install.sh" {
			text = paths.Replace(text)
		}
		h.write("deploy/"+e.Name(), text)
	}
	h.script = filepath.Join(h.root, "deploy/install.sh")
	// A unit is active or enabled when the matching file exists.
	h.write("stubs/systemctl", `#!/bin/sh
echo "$*" >>"`+h.root+`/calls"
for unit; do :; done
case $1 in is-active) [ -e "`+h.root+`/active/$unit" ];; is-enabled) [ -e "`+h.root+`/enabled/$unit" ];; esac
`)
	h.write("stubs/getent", "#!/bin/sh\necho \"x:x:1:1::"+h.root+"/home:/bin/sh\"\n")
	// Not root here: write down for whom it runs, then run it.
	h.write("stubs/runuser", "#!/bin/sh\necho \"$2\" >>\""+h.root+"/asUser\"\n[ \"$1 $3\" = \"-u --\" ] || exit 1\nshift 3\nexec \"$@\"\n")
	for _, dir := range []string{"etc/systemd/system", "usr/local/bin", "var/lib", "home", "active", "enabled"} {
		os.MkdirAll(filepath.Join(h.root, dir), 0o755)
	}
	h.write("package/owohost", "new")
	return h
}

func (h *scriptHost) write(name, text string) {
	h.t.Helper()
	path := filepath.Join(h.root, name)
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		h.t.Fatal(err)
	}
}

func (h *scriptHost) read(name string) string {
	raw, _ := os.ReadFile(filepath.Join(h.root, name))
	return string(raw)
}

// run returns the systemctl calls and what the script printed.
func (h *scriptHost) run(args ...string) (calls []string, output string) {
	h.t.Helper()
	os.Remove(filepath.Join(h.root, "calls"))
	cmd := exec.Command("bash", append([]string{h.script}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(h.root, "stubs")+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.t.Fatalf("%v\n%s", err, out)
	}
	return strings.Split(strings.TrimSpace(h.read("calls")), "\n"), string(out)
}

func TestInstallScriptRestartsWhatRuns(t *testing.T) {
	h := newScriptHost(t)
	binary := filepath.Join(h.root, "package/owohost")
	calls, out := h.run(binary, h.user)
	if slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "restart") }) || !strings.Contains(out, "not started yet") || strings.Contains(out, "passwd") {
		t.Fatalf("a first installation has nothing to restart: %v\n%s", calls, out)
	}
	for _, unit := range []string{"owohost", "owohost.service", "owohost-admin", "owohost-update.path"} {
		h.write("active/"+unit, "")
		h.write("enabled/"+unit, "")
	}
	calls, out = h.run(binary, h.user)
	helper, panel := slices.Index(calls, "restart owohost-admin"), slices.Index(calls, "restart owohost-vmrest owohost")
	if helper < 0 || panel < helper {
		t.Fatalf("both must move to the new program, the helper first: %v", calls)
	}
	if strings.Contains(out, "not started") {
		t.Fatalf("%s", out)
	}
	calls, _ = h.run("--no-restart", binary, h.user)
	if slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "restart") }) {
		t.Fatalf("owohostctl restarts after saving the settings: %v", calls)
	}
}

// The user's home is the user's: the list of machines is made as them, only where nothing is yet,
// and the installation goes on when that fails.
func TestInstallScriptMakesTheInventoryAsTheUser(t *testing.T) {
	h := newScriptHost(t)
	binary := filepath.Join(h.root, "package/owohost")
	const file = "home/.vmware/inventory.vmls"
	h.run(binary, h.user)
	if h.read(file) != ".encoding = \"UTF-8\"\n" || h.read("asUser") != h.user+"\n" {
		t.Fatalf("%q as %q", h.read(file), h.read("asUser"))
	}
	h.write(file, "mine")
	h.run(binary, h.user)
	if h.read(file) != "mine" {
		t.Fatal("an existing list was replaced")
	}
	os.Remove(filepath.Join(h.root, file))
	elsewhere := filepath.Join(h.root, "elsewhere")
	os.Symlink(elsewhere, filepath.Join(h.root, file))
	h.run(binary, h.user)
	if _, err := os.Lstat(elsewhere); err == nil {
		t.Fatal("a link was followed")
	}
	os.RemoveAll(filepath.Join(h.root, "home"))
	h.write("home", "not a folder")
	if _, out := h.run(binary, h.user); !strings.Contains(out, "could not create") || !strings.Contains(out, "Installed, not started yet") {
		t.Fatalf("%s", out)
	}
}

func TestInstallScriptKeepsWhatWasTurnedOff(t *testing.T) {
	h := newScriptHost(t)
	binary := filepath.Join(h.root, "package/owohost")
	enables := func(calls []string, want string) bool {
		return slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, "enable") && slices.Contains(strings.Fields(c), want) })
	}
	calls, _ := h.run(binary, h.user)
	if !enables(calls, "owohost") || !enables(calls, "owohost-update.path") {
		t.Fatalf("a first installation turns both on: %v", calls)
	}
	// Installed now, and nothing is enabled any more: autostart off, autoapply off.
	calls, out := h.run(binary, h.user)
	if enables(calls, "owohost") || enables(calls, "owohost-vmrest") || enables(calls, "owohost-update.path") || !strings.Contains(out, "autoapply on") {
		t.Fatalf("turned off is turned off: %v\n%s", calls, out)
	}
	if !enables(calls, "owohost-guests") {
		t.Fatalf("the shutdown hook does not depend on autostart: %v", calls)
	}
}

func TestInstallScriptWithTheInstalledProgramKeepsTheRollbackCopy(t *testing.T) {
	h := newScriptHost(t)
	h.write("usr/local/bin/owohost", "current")
	h.write("usr/local/bin/owohost.previous", "older")
	h.write("usr/local/bin/owohostctl", "current ctl")
	h.write("usr/local/bin/owohostctl.previous", "older ctl")
	h.write("package/owohostctl", "new ctl")
	h.run(filepath.Join(h.root, "usr/local/bin/owohost"), h.user)
	if h.read("usr/local/bin/owohost") != "current" || h.read("usr/local/bin/owohost.previous") != "older" || h.read("usr/local/bin/owohostctl.previous") != "older ctl" {
		t.Fatal("reinstalling the installed program must not touch either copy")
	}
	h.run(filepath.Join(h.root, "package/owohost"), h.user)
	if h.read("usr/local/bin/owohost") != "new" || h.read("usr/local/bin/owohost.previous") != "current" {
		t.Fatal("another program is installed and the current one kept")
	}
	if h.read("usr/local/bin/owohostctl") != "new ctl" || h.read("usr/local/bin/owohostctl.previous") != "current ctl" {
		t.Fatal("rollback needs owohostctl of the same version")
	}
}

func TestInstallScriptGoesOnWithoutAKnownVMDirectory(t *testing.T) {
	h := newScriptHost(t)
	binary := filepath.Join(h.root, "package/owohost")
	dir := filepath.Join(h.root, "Virtual Machines")
	os.MkdirAll(dir, 0o755)
	h.run(binary, h.user, dir)
	os.Remove(dir)
	if _, out := h.run(binary, h.user, dir); !strings.Contains(out, "is not there now") {
		t.Fatalf("a directory that is gone since is named: %s", out)
	}
	if guests := h.read("etc/systemd/system/owohost-guests.service"); !strings.Contains(guests, dir) {
		t.Fatalf("its disk may only be unmounted, so it stays:\n%s", guests)
	}
	cmd := exec.Command("bash", h.script, binary, h.user, filepath.Join(h.root, "typo"))
	cmd.Env = append(os.Environ(), "PATH="+filepath.Join(h.root, "stubs")+":"+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "missing directory") {
		t.Fatalf("a new directory must exist: %v\n%s", err, out)
	}
}

func TestInstallScriptWritesVMDirectoriesThatCanBeReadBack(t *testing.T) {
	h := newScriptHost(t)
	binary := filepath.Join(h.root, "package/owohost")
	h.run(binary, h.user)
	guests := h.read("etc/systemd/system/owohost-guests.service")
	if strings.Contains(guests, "RequiresMountsFor") || strings.Contains(guests, "@") || !strings.Contains(guests, "User="+h.user+"\n") {
		t.Fatalf("without a VM directory there is no mount to wait for:\n%s", guests)
	}
	var dirs []string
	for _, name := range []string{"plain", "Virtual Machines", "a&b|c", "100%", `quo"te`, "it's", `back\slash`} {
		dir := filepath.Join(h.root, "vms", name)
		os.MkdirAll(dir, 0o755)
		dirs = append(dirs, dir)
	}
	h.run(append([]string{binary, h.user}, dirs...)...)
	s, _ := newSystemd(t, 0)
	s.root = h.root
	if got := s.VMDirs(); !reflect.DeepEqual(got, dirs) {
		t.Fatalf("\n got %q\nwant %q\n%s", got, dirs, h.read("etc/systemd/system/owohost-guests.service"))
	}
	if got := s.VMUser(); got != h.user {
		t.Fatalf("user %q", got)
	}
}
