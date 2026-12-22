package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"owohost/internal/entry"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/manage"
	"owohost/internal/power"
)

// fakeVMware is a driver that only records what reached it.
type fakeVMware struct {
	stub
	calls []string
}

func (v *fakeVMware) PowerState(context.Context, string) (string, string)       { return "poweredOff", "" }
func (v *fakeVMware) Register(context.Context, string, string) (string, string) { return "9", "" }
func (v *fakeVMware) Delete(_ context.Context, id string) string {
	v.calls = append(v.calls, "delete "+id)
	return ""
}
func (v *fakeVMware) CreateDisk(context.Context, string, int) string { return "" }
func (v *fakeVMware) GrowDisk(context.Context, string, int) string   { return "" }
func (v *fakeVMware) Snapshots(context.Context, string) ([]manage.Snapshot, string) {
	return []manage.Snapshot{{Name: "base"}, {Name: "child", Depth: 1}}, ""
}
func (v *fakeVMware) Clone(context.Context, string, string, bool, string, string) string { return "" }
func (v *fakeVMware) Upgrade(context.Context, string) string                             { return "" }
func (v *fakeVMware) InstallTools(context.Context, string) string                        { return "" }
func (v *fakeVMware) Defragment(context.Context, string) string                          { return "" }
func (v *fakeVMware) Shrink(context.Context, string) string                              { return "" }
func (v *fakeVMware) TakeSnapshot(_ context.Context, _, name string) string {
	v.calls = append(v.calls, "snapshot "+name)
	return ""
}
func (v *fakeVMware) RevertSnapshot(_ context.Context, _, name string) string {
	v.calls = append(v.calls, "revert "+name)
	return ""
}
func (v *fakeVMware) DeleteSnapshot(_ context.Context, _, name string) string {
	v.calls = append(v.calls, "deleteSnapshot "+name)
	return ""
}

type readTwo struct{ *fakeVMware }

func (r readTwo) Read(context.Context) ([]inventory.Machine, string) {
	return []inventory.Machine{
		{ID: "1", Name: "prod", Path: "/x/prod.vmx", Power: "poweredOff"},
		{ID: "2", Name: "lab", Path: "/x/lab.vmx", Power: "poweredOff"},
	}, "connected"
}

func TestManageNeedsLoginConfirmationAndSameSite(t *testing.T) {
	gate := testGate()
	driver := &fakeVMware{}
	monitor := inventory.New("vmware", readTwo{driver})
	monitor.Refresh(context.Background())
	operations := power.New(driver, []string{"prod"})
	store, err := images.Open(filepath.Join(t.TempDir(), "images"))
	if err != nil {
		t.Fatal(err)
	}
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterManage(mux, monitor, manage.New(driver, operations, monitor, store, ""), store, record)
	RegisterOperations(mux, record)
	server := httptest.NewServer(Secure(mux, gate, noGroups(), entry.Off(), []string{"127.0.0.1"}, record))
	defer server.Close()
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	call := func(method, path, body string, header ...string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(data)
	}
	expect := func(status int, contains, method, path, body string, header ...string) {
		t.Helper()
		if got, data := call(method, path, body, header...); got != status || !strings.Contains(data, contains) {
			t.Fatalf("%s %s: %d %s", method, path, got, data)
		}
	}

	for _, route := range [][2]string{
		{"GET", "/api/v1/manage"}, {"POST", "/api/v1/vms"}, {"DELETE", "/api/v1/vms/2"}, {"GET", "/api/v1/vms/2/config"},
		{"POST", "/api/v1/vms/2/config"}, {"GET", "/api/v1/vms/2/snapshots"}, {"POST", "/api/v1/vms/2/snapshots"},
		{"POST", "/api/v1/vms/2/snapshots/revert"}, {"POST", "/api/v1/vms/2/snapshots/delete"},
		{"GET", "/api/v1/images"}, {"PUT", "/api/v1/images/a.iso"}, {"DELETE", "/api/v1/images/a.iso"},
		{"GET", "/api/v1/images/a.iso/windows"},
	} {
		expect(401, "loginRequired", route[0], route[1], "{}")
	}
	expect(200, `"authenticated":true`, "POST", "/api/v1/login", signIn)

	// Writes from another site are refused before they reach a handler.
	cross := []string{"Sec-Fetch-Site", "cross-site"}
	expect(403, "", "DELETE", "/api/v1/vms/2", `{"confirm":"lab"}`, cross...)
	expect(403, "", "POST", "/api/v1/vms", `{"name":"w","guest":"windows11-64","windows":{"edition":1,"user":"tom"}}`, cross...)
	expect(403, "", "POST", "/api/v1/vms/2/snapshots", `{"name":"x"}`, cross...)
	expect(403, "", "PUT", "/api/v1/images/a.iso", "data", cross...)

	// Windows 11 is only made once the user accepts what it lacks without a TPM.
	windows := `{"name":"w","guest":"windows11-64","firmware":"efi","network":"nat","cpu":2,"memoryMiB":4096,"diskGiB":64`
	expect(400, "limitsNotAccepted", "POST", "/api/v1/vms", windows+`}`)
	expect(409, "noVMDir", "POST", "/api/v1/vms", windows+`,"acknowledged":true}`)
	if err := store.Save("other.iso", strings.NewReader("iso"), 100); err != nil {
		t.Fatal(err)
	}
	expect(422, "notWindows11", "GET", "/api/v1/images/other.iso/windows", "")
	expect(404, "notFound", "GET", "/api/v1/images/missing.iso/windows", "")

	// Deleting needs the name, and a protected machine cannot be deleted at all.
	expect(400, "confirmRequired", "DELETE", "/api/v1/vms/2", `{}`)
	expect(403, "protected", "DELETE", "/api/v1/vms/1", `{"confirm":"prod"}`)
	if len(driver.calls) != 0 {
		t.Fatal("a refused request reached VMware:", driver.calls)
	}
	expect(200, "ok", "DELETE", "/api/v1/vms/2", `{"confirm":"lab"}`)

	// Reverting a protected machine needs its name; other snapshot calls pass through.
	expect(400, "confirmRequired", "POST", "/api/v1/vms/1/snapshots/revert", `{"name":"base"}`)
	// Accepted at once; the outcome shows up in the list's task and in the journal.
	ended := func(id string) {
		t.Helper()
		for range 500 {
			if _, data := call("GET", "/api/v1/vms/"+id+"/snapshots", ""); strings.Contains(data, `"running":false`) {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("the snapshot task never ended")
	}
	expect(202, "started", "POST", "/api/v1/vms/1/snapshots/revert", `{"name":"base","confirm":"prod"}`)
	ended("1")
	expect(409, "exists", "POST", "/api/v1/vms/2/snapshots", `{"name":"base"}`)
	expect(200, `"depth":1`, "GET", "/api/v1/vms/2/snapshots", "")
	expect(400, "invalidName", "POST", "/api/v1/vms/2/snapshots", `{"name":"-x"}`)
	expect(404, "notFound", "POST", "/api/v1/vms/2/snapshots/delete", `{"name":"nope"}`)
	expect(202, "started", "POST", "/api/v1/vms/2/snapshots/delete", `{"name":"child"}`)
	ended("2")
	expect(409, "noVMDir", "POST", "/api/v1/vms", `{"name":"New","guest":"ubuntu-64","firmware":"bios","network":"nat","cpu":1,"memoryMiB":1024,"diskGiB":8}`)

	// Images: only plain .iso names, no overwriting, and a refused name never touches the disk.
	expect(400, "invalidName", "PUT", "/api/v1/images/a.exe", "data")
	expect(400, "invalidName", "PUT", "/api/v1/images/..%5Cx.iso", "data")
	expect(200, "ok", "PUT", "/api/v1/images/a.iso", "data")
	expect(409, "exists", "PUT", "/api/v1/images/a.iso", "data")
	expect(200, `"name":"a.iso"`, "GET", "/api/v1/images", "")
	expect(200, `"disk":{"total":`, "GET", "/api/v1/images", "")
	expect(200, "ok", "DELETE", "/api/v1/images/a.iso", "")
	expect(404, "notFound", "DELETE", "/api/v1/images/a.iso", "")

	_, log := call("GET", "/api/v1/operations", "")
	for _, want := range []string{`"kind":"vm"`, `"action":"delete"`, `"action":"revert"`, `"detail":"base"`, `"kind":"image"`, `"result":"protected"`} {
		if !strings.Contains(log, want) {
			t.Fatalf("journal lacks %s: %s", want, log)
		}
	}
	want := "delete 2,revert base,deleteSnapshot child"
	if strings.Join(driver.calls, ",") != want {
		t.Fatal(driver.calls)
	}
}

type readFrom struct {
	*fakeVMware
	list []inventory.Machine
}

func (r readFrom) Read(context.Context) ([]inventory.Machine, string) { return r.list, "connected" }

// The answer says which clones stand in the way, and disk work is accepted at once and followed later.
func TestManageNamesClonesAndFollowsDiskWork(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		path := filepath.Join(dir, name, name+".vmx")
		os.MkdirAll(filepath.Dir(path), 0o700)
		os.WriteFile(path, []byte("scsi0:0.present = \"TRUE\"\nscsi0:0.fileName = \"disk.vmdk\"\n"), 0o600)
		os.WriteFile(filepath.Join(dir, name, "disk.vmdk"), []byte(text), 0o600)
		return path
	}
	source := write("lab", "RW 2097152 SPARSE \"x\"\n")
	clone := write("copy", "parentFileNameHint=\""+filepath.ToSlash(filepath.Join(dir, "lab", "disk.vmdk"))+"\"\n")
	os.WriteFile(filepath.Join(dir, "lab", "lab.vmsd"), []byte("snapshot0.displayName = \"base\"\nsnapshot0.disk0.fileName = \"disk.vmdk\"\n"), 0o600)
	driver := &fakeVMware{}
	monitor := inventory.New("vmware", readFrom{driver, []inventory.Machine{{ID: "1", Name: "lab", Path: source}, {ID: "2", Name: "copy", Path: clone}}})
	monitor.Refresh(context.Background())
	store, err := images.Open(filepath.Join(dir, "images"))
	if err != nil {
		t.Fatal(err)
	}
	record := journal.Open("")
	mux := http.NewServeMux()
	RegisterManage(mux, monitor, manage.New(driver, power.New(driver, nil), monitor, store, ""), store, record)
	expect := func(status int, contains, method, path, body string) {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
	}
	expect(409, `"clones":["copy"]`, "DELETE", "/api/v1/vms/1", `{"confirm":"lab"}`)
	expect(409, `"clones":["copy"]`, "POST", "/api/v1/vms/1/snapshots/delete", `{"name":"base"}`)
	if len(driver.calls) != 0 || record.Recent("", 1)[0].Result != "hasClones" {
		t.Fatal(driver.calls, record.Recent("", 9))
	}
	expect(200, "ok", "DELETE", "/api/v1/vms/2", `{"confirm":"copy"}`)

	expect(200, `"task":null`, "GET", "/api/v1/vms/1/maintenance", "")
	expect(202, "started", "POST", "/api/v1/vms/1/maintenance", `{"action":"defragment"}`)
	for range 500 {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/vms/1/maintenance", nil))
		if strings.Contains(w.Body.String(), `"running":false`) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	expect(200, `"action":"defragment","error":"","running":false`, "GET", "/api/v1/vms/1/maintenance", "")
	if e := record.Recent("", 1)[0]; e.Action != "defragment" || e.Result != "ok" {
		t.Fatalf("%+v", e)
	}
}
