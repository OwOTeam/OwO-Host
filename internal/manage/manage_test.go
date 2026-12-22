package manage

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/power"
)

// fake stands in for vmrest, vmrun and vmware-vdiskmanager.
type fake struct {
	mu        sync.Mutex
	state     string
	registry  map[string]string // id -> vmx
	disks     []string
	grown     []string
	snaps     []Snapshot
	calls     []string
	failDisk  bool
	failAfter string
	block     chan struct{} // holds TakeSnapshot until closed
	deleting  chan struct{} // set to pause DeleteSnapshot after it left the list
	working   chan string   // set to pause GrowDisk, Shrink and Clone: gets the target, then waits for block
}

// pause holds a long operation on target until the test closes block.
func (f *fake) pause(target string) {
	if f.working != nil {
		f.working <- target
		<-f.block
	}
}

func (f *fake) Read(context.Context) ([]inventory.Machine, string) {
	var out []inventory.Machine
	for id, path := range f.registry {
		out = append(out, inventory.Machine{ID: id, Path: path, Name: strings.TrimSuffix(filepath.Base(path), ".vmx"), Power: f.state})
	}
	return out, "connected"
}
func (f *fake) PowerState(context.Context, string) (string, string) { return f.state, "" }
func (f *fake) Register(_ context.Context, _, path string) (string, string) {
	f.calls = append(f.calls, "register")
	if f.failAfter == "register" {
		return "", "upstreamError"
	}
	id := "id" + filepath.Base(path)
	f.registry[id] = path
	return id, ""
}
func (f *fake) Delete(_ context.Context, id string) string {
	f.calls = append(f.calls, "delete")
	// vmrest removes the machine's own files but leaves other files and the folder.
	path := f.registry[id]
	dir := filepath.Dir(path)
	os.Remove(path)
	disks, _ := filepath.Glob(filepath.Join(dir, "*.vmdk"))
	for _, d := range disks {
		os.Remove(d)
	}
	delete(f.registry, id)
	return ""
}
func (f *fake) CreateDisk(_ context.Context, file string, _ int) string {
	if f.failDisk {
		return "upstreamError"
	}
	f.disks = append(f.disks, file)
	os.WriteFile(file, []byte("RW 2097152 SPARSE \"x\"\n"), 0o600)
	return ""
}
func (f *fake) GrowDisk(_ context.Context, file string, _ int) string {
	f.pause(file)
	f.grown = append(f.grown, file)
	return ""
}
func (f *fake) Snapshots(context.Context, string) ([]Snapshot, string) { return f.snaps, "" }
func (f *fake) Clone(_ context.Context, src, dst string, linked bool, snapshot, name string) string {
	f.pause(dst)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("clone %s linked=%t snapshot=%s name=%s", filepath.Base(dst), linked, snapshot, name))
	if f.failAfter == "clone" {
		os.MkdirAll(filepath.Dir(dst), 0o750)
		os.WriteFile(dst, []byte("half"), 0o600) // a half-made copy
		return "upstreamError"
	}
	os.MkdirAll(filepath.Dir(dst), 0o750)
	// vmrun copies the source's settings, fixed MAC addresses included.
	return writeFile(dst, "displayName = \""+name+"\"\nethernet0.present = \"TRUE\"\nethernet0.addressType = \"static\"\nethernet0.address = \"00:50:56:3a:00:42\"\n")
}
func (f *fake) Upgrade(_ context.Context, path string) string {
	f.calls = append(f.calls, "upgrade "+filepath.Base(path))
	return ""
}
func (f *fake) InstallTools(_ context.Context, path string) string {
	f.calls = append(f.calls, "tools "+filepath.Base(path))
	return ""
}
func (f *fake) Defragment(_ context.Context, disk string) string {
	f.calls = append(f.calls, "defragment "+filepath.Base(disk))
	return ""
}
func (f *fake) Shrink(_ context.Context, disk string) string {
	f.pause(disk)
	f.calls = append(f.calls, "shrink "+filepath.Base(disk))
	return ""
}

func writeFile(path, text string) string {
	if os.WriteFile(path, []byte(text), 0o600) != nil {
		return "saveFailed"
	}
	return ""
}
func (f *fake) TakeSnapshot(_ context.Context, _, name string) string {
	if f.block != nil {
		<-f.block
	}
	f.snaps = append(f.snaps, Snapshot{Name: name})
	f.calls = append(f.calls, "take "+name)
	return ""
}
func (f *fake) RevertSnapshot(_ context.Context, _, name string) string {
	f.calls = append(f.calls, "revert "+name)
	return ""
}
func (f *fake) DeleteSnapshot(_ context.Context, _, name string) string {
	if f.deleting != nil {
		f.snaps = nil // vmrun forgets the snapshot before the merge is done
		f.deleting <- struct{}{}
		<-f.block
	}
	f.calls = append(f.calls, "delete "+name)
	return ""
}

func setup(t *testing.T, protected ...string) (*Service, *fake, string, *images.Store) {
	t.Helper()
	root := t.TempDir()
	store, err := images.Open(filepath.Join(root, "images"))
	if err != nil {
		t.Fatal(err)
	}
	d := &fake{state: "poweredOff", registry: map[string]string{}}
	monitor := inventory.New("mock", d)
	return New(d, power.New(d2{d}, protected), monitor, store, filepath.Join(root, "vms")), d, root, store
}

// d2 gives power.Service the one method it needs from the fake.
type d2 struct{ *fake }

func (d2) Power(context.Context, inventory.Machine, string) string { return "" }

func newMachine(image string) NewMachine {
	return NewMachine{Name: "Lab", Guest: "ubuntu-64", Firmware: "bios", Network: "nat", CPU: 2, MemoryMiB: 2048, DiskGiB: 20, Image: image}
}

func TestCreateWritesFilesAndRegisters(t *testing.T) {
	s, d, root, store := setup(t)
	store.Save("u.iso", strings.NewReader("iso"), 100)
	id, code := s.Create(context.Background(), newMachine("u.iso"))
	if code != "" || id != "idLab.vmx" {
		t.Fatal(id, code)
	}
	text, err := os.ReadFile(filepath.Join(root, "vms", "Lab", "Lab.vmx"))
	if err != nil || !strings.Contains(string(text), `displayName = "Lab"`) || !strings.Contains(string(text), "u.iso") {
		t.Fatalf("%v\n%s", err, text)
	}
	if len(d.disks) != 1 {
		t.Fatal("no disk was created")
	}
	if _, code := s.Create(context.Background(), newMachine("")); code != "exists" {
		t.Fatal("a second machine with the same folder must be refused:", code)
	}
}

func TestCreateRefusesBadInputAndCleansUp(t *testing.T) {
	s, d, root, _ := setup(t)
	bad := newMachine("")
	bad.Name = "../x"
	if _, code := s.Create(context.Background(), bad); code != "invalidSpec" {
		t.Fatal(code)
	}
	bad = newMachine("")
	bad.MemoryMiB = 2050
	if _, code := s.Create(context.Background(), bad); code != "invalidSpec" {
		t.Fatal(code)
	}
	if _, code := s.Create(context.Background(), newMachine("missing.iso")); code != "imageMissing" {
		t.Fatal(code)
	}
	d.failAfter = "register"
	if _, code := s.Create(context.Background(), newMachine("")); code != "upstreamError" {
		t.Fatal(code)
	}
	if _, err := os.Stat(filepath.Join(root, "vms", "Lab")); !os.IsNotExist(err) {
		t.Fatal("a failed creation left its folder behind")
	}
	s.UsePlaces(oneFolder(""))
	if _, code := s.Create(context.Background(), newMachine("")); code != "noVMDir" {
		t.Fatal(code)
	}
}

func TestDeleteTidiesOnlyItsOwnLeftovers(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	dir := filepath.Dir(vmxPath)
	os.WriteFile(vmxPath+".owohost.bak", []byte("old"), 0o600)
	os.WriteFile(filepath.Join(dir, "Lab.vmxf"), []byte("x"), 0o600)
	if code := s.Delete(context.Background(), "a", "Lab"); code != "" {
		t.Fatal(code)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("the emptied folder should go")
	}
	// A file the panel does not know keeps the folder, and itself.
	vmxPath = machineOnDisk(t, s, d, root)
	other := filepath.Join(filepath.Dir(vmxPath), "keep-me.txt")
	os.WriteFile(other, []byte("mine"), 0o600)
	if code := s.Delete(context.Background(), "a", "Lab"); code != "" {
		t.Fatal(code)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("an unrelated file was removed:", err)
	}
}

func TestGrowNeedsNoSnapshots(t *testing.T) {
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	d.snaps = []Snapshot{{Name: "x"}}
	before, _ := os.ReadFile(vmxPath)
	if code := apply(s, context.Background(), "a", "", []Change{{Op: "cpu", Value: 3}, {Op: "growDisk", Slot: "scsi0:0", SizeGiB: 4}}); code != "hasSnapshots" {
		t.Fatal(code)
	}
	after, _ := os.ReadFile(vmxPath)
	if string(before) != string(after) || len(d.grown) != 0 {
		t.Fatal("a refused grow must change nothing")
	}
}

func TestDeleteNeedsNameStoppedAndNotProtected(t *testing.T) {
	s, d, _, _ := setup(t, "Prod")
	d.registry["a"] = "/x/Lab.vmx"
	d.registry["p"] = "/x/Prod.vmx"
	s.machines.Refresh(context.Background())
	ctx := context.Background()
	if code := s.Delete(ctx, "p", "Prod"); code != "protected" {
		t.Fatal(code)
	}
	if code := s.Delete(ctx, "a", ""); code != "confirmRequired" {
		t.Fatal(code)
	}
	d.state = "poweredOn"
	if code := s.Delete(ctx, "a", "Lab"); code != "stateConflict" {
		t.Fatal(code)
	}
	d.state = "poweredOff"
	if code := s.Delete(ctx, "nope", "Lab"); code != "notFound" {
		t.Fatal(code)
	}
	if len(d.calls) != 0 {
		t.Fatal("a refused request reached VMware:", d.calls)
	}
	if code := s.Delete(ctx, "a", "Lab"); code != "" || d.registry["a"] != "" {
		t.Fatal(code)
	}
}

const base = "displayName = \"Lab\"\nnumvcpus = \"1\"\nmemsize = \"1024\"\nscsi0.present = \"TRUE\"\nscsi0:0.present = \"TRUE\"\nscsi0:0.fileName = \"Lab.vmdk\"\nethernet0.present = \"TRUE\"\nethernet0.connectionType = \"nat\"\n"

func machineOnDisk(t *testing.T, s *Service, d *fake, root string) string {
	t.Helper()
	dir := filepath.Join(root, "vms", "Lab")
	os.MkdirAll(dir, 0o750)
	vmxPath := filepath.Join(dir, "Lab.vmx")
	os.WriteFile(vmxPath, []byte(base), 0o600)
	os.WriteFile(filepath.Join(dir, "Lab.vmdk"), []byte("RW 2097152 SPARSE \"Lab-s001.vmdk\"\n"), 0o600)
	d.registry["a"] = vmxPath
	s.machines.Refresh(context.Background())
	return vmxPath
}

func TestApplyEditsHardwareAtomically(t *testing.T) {
	s, d, root, store := setup(t, "Prod")
	vmxPath := machineOnDisk(t, s, d, root)
	store.Save("u.iso", strings.NewReader("iso"), 100)
	ctx := context.Background()

	cfg, code := s.Config("a")
	if code != "" || cfg.CPU != 1 || cfg.Disks[0].Bytes != 2097152*512 {
		t.Fatalf("%+v %s", cfg, code)
	}
	changes := []Change{
		{Op: "cpu", Value: 4}, {Op: "memory", Value: 4096}, {Op: "addDisk", SizeGiB: 10},
		{Op: "addCD", Image: "u.iso"}, {Op: "addNIC", Type: "hostonly"}, {Op: "growDisk", Slot: "scsi0:0", SizeGiB: 4},
	}
	if code := apply(s, ctx, "a", "", changes); code != "" {
		t.Fatal(code)
	}
	if len(d.disks) != 1 || !strings.HasSuffix(d.disks[0], "Lab-1.vmdk") || len(d.grown) != 1 {
		t.Fatal(d.disks, d.grown)
	}
	cfg, _ = s.Config("a")
	if cfg.CPU != 4 || cfg.MemoryMiB != 4096 || len(cfg.Disks) != 2 || len(cfg.CDs) != 1 || len(cfg.NICs) != 2 {
		t.Fatalf("%+v", cfg)
	}
	if _, err := os.Stat(vmxPath + ".owohost.bak"); err != nil {
		t.Fatal("the previous configuration was not kept")
	}

	// Anything wrong refuses the whole batch and writes nothing.
	before, _ := os.ReadFile(vmxPath)
	for name, bad := range map[string][]Change{
		"unknown slot":   {{Op: "cpu", Value: 2}, {Op: "remove", Slot: "scsi0:5"}},
		"too many cores": {{Op: "cpu", Value: 999}},
		"smaller disk":   {{Op: "growDisk", Slot: "scsi0:0", SizeGiB: 1}},
		"missing image":  {{Op: "setCD", Slot: "sata0:0", Image: "gone.iso"}},
		"unknown op":     {{Op: "format"}},
		"no changes":     nil,
	} {
		if code := apply(s, ctx, "a", "", bad); code == "" {
			t.Errorf("%s was accepted", name)
		}
	}
	after, _ := os.ReadFile(vmxPath)
	if string(before) != string(after) {
		t.Fatal("a refused batch changed the file")
	}
	d.state = "poweredOn"
	if code := apply(s, ctx, "a", "", changes[:1]); code != "stateConflict" {
		t.Fatal("a running machine must not be edited:", code)
	}
}

func TestApplyKeepsFilePermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no permission bits")
	}
	s, d, root, _ := setup(t)
	vmxPath := machineOnDisk(t, s, d, root)
	os.Chmod(vmxPath, 0o755)
	if code := apply(s, context.Background(), "a", "", []Change{{Op: "cpu", Value: 2}}); code != "" {
		t.Fatal(code)
	}
	if info, err := os.Stat(vmxPath); err != nil || info.Mode().Perm() != 0o755 {
		t.Fatal(info.Mode(), err)
	}
}

func TestApplyUndoesNewDisksWhenALaterStepFails(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	d.failDisk = true
	if code := apply(s, context.Background(), "a", "", []Change{{Op: "addDisk", SizeGiB: 5}}); code != "upstreamError" {
		t.Fatal(code)
	}
	cfg, _ := s.Config("a")
	if len(cfg.Disks) != 1 {
		t.Fatal("the failed disk was attached")
	}
}

func TestProtectedMachinesNeedTheirNameForEditsAndSnapshots(t *testing.T) {
	s, d, root, _ := setup(t, "Lab")
	machineOnDisk(t, s, d, root)
	ctx := context.Background()
	if code := apply(s, ctx, "a", "", []Change{{Op: "cpu", Value: 2}}); code != "confirmRequired" {
		t.Fatal(code)
	}
	if code := apply(s, ctx, "a", "Lab", []Change{{Op: "cpu", Value: 2}}); code != "" {
		t.Fatal(code)
	}
	// Taking a snapshot changes nothing; reverting and deleting do.
	if code := take(ctx, s, "before"); code != "" {
		t.Fatal(code)
	}
	if code := revert(ctx, s, "before", ""); code != "confirmRequired" {
		t.Fatal(code)
	}
	if code := drop(ctx, s, "before", ""); code != "confirmRequired" {
		t.Fatal(code)
	}
	if code := revert(ctx, s, "before", "Lab"); code != "" {
		t.Fatal(code)
	}
	if code := revert(ctx, s, "never", "Lab"); code != "notFound" {
		t.Fatal(code)
	}
}

func TestSnapshotRules(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	ctx := context.Background()
	for _, name := range []string{"", " x", "-x", strings.Repeat("n", 61), "a\nb", "2026/12/22", `a\b`} {
		if code := take(ctx, s, name); code != "invalidName" {
			t.Errorf("%q: %s", name, code)
		}
	}
	if code := take(ctx, s, "one"); code != "" {
		t.Fatal(code)
	}
	if code := take(ctx, s, "one"); code != "exists" {
		t.Fatal(code)
	}
	d.state = "suspended"
	if code := take(ctx, s, "two"); code != "stateConflict" {
		t.Fatal(code)
	}
	if code := drop(ctx, s, "one", ""); code != "" {
		t.Fatal("deleting works in any state:", code)
	}
}

func TestSnapshotRunsInTheBackgroundAndHoldsTheMachine(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	gate, outcome := make(chan struct{}), make(chan string, 1)
	d.block = gate
	if code := s.Take(context.Background(), "a", "slow", func(code string) { outcome <- code }); code != "" {
		t.Fatal(code)
	}
	if task, ok := s.Task("a"); !ok || !task.Running || task.Action != "snapshot" || task.Name != "slow" {
		t.Fatalf("%+v", task)
	}
	if code := apply(s, context.Background(), "a", "", []Change{{Op: "cpu", Value: 2}}); code != "busy" {
		t.Fatal("the machine must stay held:", code)
	}
	close(gate)
	if code := <-outcome; code != "" {
		t.Fatal(code)
	}
}

func TestASnapshotStaysListedUntilItsDeletionEnds(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	d.snaps = []Snapshot{{Name: "old"}}
	d.deleting, d.block = make(chan struct{}), make(chan struct{})
	outcome := make(chan string, 1)
	if code := s.DeleteSnapshot(context.Background(), "a", "old", "", func(code string) { outcome <- code }); code != "" {
		t.Fatal(code)
	}
	<-d.deleting
	if list, code := s.Snapshots(context.Background(), "a"); code != "" || len(list) != 1 || list[0].Name != "old" {
		t.Fatal("gone too early:", list, code)
	}
	close(d.block)
	<-outcome
	for task, _ := s.Task("a"); task.Running; task, _ = s.Task("a") {
		time.Sleep(time.Millisecond)
	}
	if list, _ := s.Snapshots(context.Background(), "a"); len(list) != 0 {
		t.Fatal(list)
	}
}

func TestOneOperationPerMachine(t *testing.T) {
	s, d, root, _ := setup(t)
	machineOnDisk(t, s, d, root)
	release, ok := s.guard.Hold("a")
	if !ok {
		t.Fatal("hold")
	}
	defer release()
	if code := take(context.Background(), s, "x"); code != "busy" {
		t.Fatal(code)
	}
}

func TestRemoveImageRefusesMountedImage(t *testing.T) {
	s, d, root, store := setup(t)
	machineOnDisk(t, s, d, root)
	store.Save("u.iso", strings.NewReader("iso"), 100)
	if code := apply(s, context.Background(), "a", "", []Change{{Op: "addCD", Image: "u.iso"}}); code != "" {
		t.Fatal(code)
	}
	if err := s.RemoveImage("u.iso"); err != ErrInUse {
		t.Fatal("a mounted image was removed:", err)
	}
	if used := s.Usage([]images.Image{{Name: "u.iso"}})["u.iso"]; len(used) != 1 || used[0] != "Lab" {
		t.Fatal(used)
	}
	if err := apply(s, context.Background(), "a", "", []Change{{Op: "setCD", Slot: "sata0:0"}}); err != "" {
		t.Fatal(err)
	}
	if err := s.RemoveImage("u.iso"); err != nil {
		t.Fatal(err)
	}
}

// wait runs one snapshot call on machine "a" and returns how the background task it started ended.
func wait(s *Service, call func(done func(string)) string) string {
	out := make(chan string, 1)
	if code := call(func(code string) { out <- code }); code != "" {
		return code
	}
	code := <-out
	for task, _ := s.Task("a"); task.Running; task, _ = s.Task("a") {
		time.Sleep(time.Millisecond)
	}
	return code
}

// apply and maintain wait for the part that runs in the background, if there is one.
func apply(s *Service, ctx context.Context, id, confirm string, changes []Change) string {
	return waitUpkeep(s, id, func(done func(string)) (bool, string) { return s.Apply(ctx, id, confirm, changes, done) })
}
func maintain(s *Service, ctx context.Context, id, action, confirm string) string {
	return waitUpkeep(s, id, func(done func(string)) (bool, string) { return s.Maintain(ctx, id, action, confirm, done) })
}
func waitUpkeep(s *Service, id string, call func(done func(string)) (bool, string)) string {
	started, code := call(func(string) {})
	if !started {
		return code
	}
	for {
		if task, _ := s.UpkeepTask(id); !task.Running {
			for release, ok := s.guard.Hold(id); ; release, ok = s.guard.Hold(id) {
				if ok {
					release()
					return task.Code
				}
			}
		}
		time.Sleep(time.Millisecond)
	}
}
func take(ctx context.Context, s *Service, name string) string {
	return wait(s, func(done func(string)) string { return s.Take(ctx, "a", name, done) })
}
func revert(ctx context.Context, s *Service, name, confirm string) string {
	return wait(s, func(done func(string)) string { return s.Revert(ctx, "a", name, confirm, done) })
}
func drop(ctx context.Context, s *Service, name, confirm string) string {
	return wait(s, func(done func(string)) string { return s.DeleteSnapshot(ctx, "a", name, confirm, done) })
}
