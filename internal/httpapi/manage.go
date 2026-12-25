package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"owohost/internal/i18n"
	"slices"
	"strings"

	"owohost/internal/host"
	"owohost/internal/images"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/manage"
	"owohost/internal/vmx"
)

// MaxImageBytes caps one uploaded installer ISO.
const MaxImageBytes = 20 << 30

var manageStatus = map[string]int{
	"":                  http.StatusOK,
	"invalidSpec":       http.StatusBadRequest,
	"invalidName":       http.StatusBadRequest,
	"confirmRequired":   http.StatusBadRequest,
	"imageMissing":      http.StatusBadRequest,
	"limitsNotAccepted": http.StatusBadRequest,
	"notWindows11":      http.StatusUnprocessableEntity,
	"protected":         http.StatusForbidden,
	"notFound":          http.StatusNotFound,
	"exists":            http.StatusConflict,
	"busy":              http.StatusConflict,
	"stateConflict":     http.StatusConflict,
	"inUse":             http.StatusConflict,
	"hasSnapshots":      http.StatusConflict,
	"hasClones":         http.StatusConflict,
	"snapshotPath":      http.StatusConflict,
	"vmxEncoding":       http.StatusConflict,
	"noSlot":            http.StatusConflict,
	"noConsolePort":     http.StatusConflict,
	"noVMDir":           http.StatusConflict,
	"noSuchDisk":        http.StatusBadRequest,
	"readOnlyDisk":      http.StatusConflict,
	"outsideVMDir":      http.StatusBadRequest,
	"notOwned":          http.StatusConflict,
	"tooLarge":          http.StatusRequestEntityTooLarge,
	"stalled":           http.StatusBadRequest, // some browsers would repeat a request that gets 408
	"loginRequired":     http.StatusUnauthorized,
	"tooManyUploads":    http.StatusTooManyRequests,
	"noSpace":           http.StatusInsufficientStorage,
	"unsupported":       http.StatusNotImplemented,
	"saveFailed":        http.StatusInternalServerError,
	"unavailable":       http.StatusInternalServerError,
}

// freeSpace is what the volume of dir has left; false when that cannot be read.
var freeSpace = func(ctx context.Context, dir string) (uint64, bool) {
	if u := host.Usage(ctx, dir); u != nil {
		return u.Free, true
	}
	return 0, false
}

type changeBody struct {
	Op      string `json:"op"`
	Name    string `json:"name"`
	Slot    string `json:"slot"`
	Type    string `json:"type"`
	Image   string `json:"image"`
	Value   int    `json:"value"`
	SizeGiB int    `json:"sizeGiB"`
}

// RegisterManage serves creating, deleting and editing machines, snapshots and the image library.
// It must only be called when Secure has a password gate in front of it.
func RegisterManage(mux *http.ServeMux, machines *inventory.Monitor, svc *manage.Service, store *images.Store, record *journal.Journal) {
	named := func(id string) inventory.Machine {
		list := machines.Snapshot().Machines
		i := slices.IndexFunc(list, func(m inventory.Machine) bool { return m.ID == id })
		if i < 0 {
			return inventory.Machine{}
		}
		return list[i]
	}
	fail := func(w http.ResponseWriter, code string) {
		status, known := manageStatus[code]
		if !known {
			status = http.StatusBadGateway
		}
		reply(w, status, map[string]string{"error": errorCode(code)})
	}
	note := func(r *http.Request, kind string, m inventory.Machine, action, detail, code string) {
		result := code
		if result == "" {
			result = "ok"
		}
		slog.Info(kind, "client", clientAddress(r), "user", userName(r), "vm", m.Name, "action", action, "result", result)
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: kind, VMID: m.ID, VM: m.Name, Action: action, Detail: detail, Result: result})
	}
	// finish records the outcome and answers. A closed tab must not abort an operation halfway,
	// so handlers pass context.WithoutCancel(r.Context()) to the service.
	finish := func(w http.ResponseWriter, r *http.Request, kind string, m inventory.Machine, action, detail, code string, ok any) {
		note(r, kind, m, action, detail, code)
		if code == "" {
			reply(w, http.StatusOK, ok)
			return
		}
		fail(w, code)
	}
	// needed answers hasClones with the machines that stand in the way of deleting a machine or snapshot.
	needed := func(w http.ResponseWriter, r *http.Request, m inventory.Machine, action, snapshot string) {
		note(r, "vm", m, action, snapshot, "hasClones")
		reply(w, http.StatusConflict, map[string]any{"error": "hasClones", "clones": svc.CloneNames(m.ID, snapshot)})
	}
	// started answers work that goes on in the background; the journal gets its outcome when it ends.
	started := func(w http.ResponseWriter) {
		reply(w, http.StatusAccepted, map[string]string{"result": "started"})
	}
	decode := func(w http.ResponseWriter, r *http.Request, v any) bool {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(v) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidSpec"})
			return false
		}
		return true
	}
	work := func(r *http.Request) context.Context { return context.WithoutCancel(r.Context()) }

	mux.HandleFunc("GET /api/v1/manage", func(w http.ResponseWriter, r *http.Request) {
		reply(w, http.StatusOK, map[string]any{
			"schemaVersion": 1, "canCreate": svc.CanCreate(), "vmDir": svc.VMDir(), "imagesDir": store.Dir(),
			"guests": manage.Guests, "guestTable": guestTable(requestLang(r)), "maxCpu": manage.MaxCPU, "minMemoryMiB": manage.MinMemoryMiB,
			"maxMemoryMiB": manage.MaxMemoryMiB, "maxDiskGiB": manage.MaxDiskGiB, "maxImageBytes": int64(MaxImageBytes),
		})
	})

	mux.HandleFunc("POST /api/v1/vms", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name, Guest, Firmware, Network, Image string
			Location                              string
			CPU, MemoryMiB, DiskGiB               int
			Acknowledged                          bool
			Windows                               *manage.WindowsSetup
		}
		if !decode(w, r, &body) {
			return
		}
		id, code := svc.Create(work(r), manage.NewMachine(body))
		answer := map[string]string{"result": "ok", "id": id}
		m := inventory.Machine{ID: id, Name: body.Name}
		if code == "" && body.Windows != nil {
			// The machine exists either way; startError says why the installation has not begun.
			answer["startError"] = svc.StartInstall(work(r), id)
			note(r, "power", m, "on", "", answer["startError"])
		}
		finish(w, r, "vm", m, "create", "", code, answer)
	})

	mux.HandleFunc("DELETE /api/v1/vms/{id}", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Confirm string }
		if !decode(w, r, &body) {
			return
		}
		m := named(r.PathValue("id"))
		code := svc.Delete(work(r), r.PathValue("id"), body.Confirm)
		if code == "hasClones" {
			needed(w, r, m, "delete", "")
			return
		}
		finish(w, r, "vm", m, "delete", "", code, map[string]string{"result": "ok"})
	})

	// Cloning copies disks and can take long: it answers 202 and the page asks for the outcome.
	mux.HandleFunc("POST /api/v1/vms/{id}/clone", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Name, Snapshot, Location string
			Linked                   bool
		}
		if !decode(w, r, &body) {
			return
		}
		m := named(r.PathValue("id"))
		code := svc.Clone(work(r), r.PathValue("id"), manage.CloneSpec{Name: body.Name, Linked: body.Linked, Snapshot: body.Snapshot, Location: body.Location}, func(code string) {
			note(r, "vm", m, "clone", body.Name, code)
		})
		if code != "" {
			finish(w, r, "vm", m, "clone", body.Name, code, nil)
			return
		}
		started(w)
	})
	mux.HandleFunc("GET /api/v1/vms/{id}/clone", func(w http.ResponseWriter, r *http.Request) {
		task, ran := svc.CloneTask(r.PathValue("id"))
		answer := map[string]any{"schemaVersion": 1, "task": nil}
		if ran {
			answer["task"] = map[string]any{"name": task.Name, "running": task.Running, "error": task.Code}
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/vms/{id}/maintenance", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Action, Confirm string }
		if !decode(w, r, &body) {
			return
		}
		m := named(r.PathValue("id"))
		background, code := svc.Maintain(work(r), r.PathValue("id"), body.Action, body.Confirm, func(code string) {
			note(r, "vm", m, body.Action, "", code)
		})
		if background {
			started(w)
			return
		}
		finish(w, r, "vm", m, body.Action, "", code, map[string]string{"result": "ok"})
	})
	mux.HandleFunc("GET /api/v1/vms/{id}/maintenance", func(w http.ResponseWriter, r *http.Request) {
		answer := map[string]any{"schemaVersion": 1, "task": nil}
		if task, ok := svc.UpkeepTask(r.PathValue("id")); ok {
			answer["task"] = map[string]any{"action": task.Action, "running": task.Running, "error": task.Code}
		}
		reply(w, http.StatusOK, answer)
	})
	mux.HandleFunc("POST /api/v1/vms/register", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Path string }
		if !decode(w, r, &body) {
			return
		}
		id, code := svc.RegisterExisting(work(r), body.Path)
		finish(w, r, "vm", inventory.Machine{ID: id, Name: body.Path}, "register", "", code, map[string]string{"id": id})
	})

	mux.HandleFunc("GET /api/v1/vms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		c, code := svc.Config(r.PathValue("id"))
		if code != "" {
			fail(w, code)
			return
		}
		disks := []map[string]any{}
		for _, d := range c.Disks {
			disks = append(disks, map[string]any{"slot": d.Slot, "file": d.File, "sizeBytes": d.Bytes})
		}
		cds := []map[string]string{}
		for _, d := range c.CDs {
			cds = append(cds, map[string]string{"slot": d.Slot, "image": d.Image})
		}
		nics := []map[string]string{}
		for _, n := range c.NICs {
			nics = append(nics, map[string]string{"slot": n.Slot, "type": n.Type, "model": n.Model, "vmnet": n.VMnet, "mac": n.MAC})
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "cpu": c.CPU, "memoryMiB": c.MemoryMiB, "firmware": c.Firmware, "disks": disks, "cds": cds, "nics": nics,
			"options": c.Options, "optionTable": vmx.Options, "buses": vmx.Buses, "nicModels": vmx.NICModels})
	})

	mux.HandleFunc("POST /api/v1/vms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Confirm string
			Changes []changeBody
		}
		if !decode(w, r, &body) {
			return
		}
		changes := make([]manage.Change, len(body.Changes))
		ops := make([]string, len(body.Changes))
		for i, c := range body.Changes {
			changes[i] = manage.Change{Op: c.Op, Name: c.Name, Slot: c.Slot, Type: c.Type, Image: c.Image, Value: c.Value, SizeGiB: c.SizeGiB}
			ops[i] = c.Op
		}
		m := named(r.PathValue("id"))
		background, code := svc.Apply(work(r), r.PathValue("id"), body.Confirm, changes, func(code string) {
			note(r, "vm", m, "config", strings.Join(ops, ","), code)
		})
		if background {
			started(w)
			return
		}
		finish(w, r, "vm", m, "config", strings.Join(ops, ","), code, map[string]string{"result": "ok"})
	})

	mux.HandleFunc("GET /api/v1/vms/{id}/snapshots", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		task, ran := svc.Task(id)
		list, code := svc.Snapshots(r.Context(), id)
		// While an operation runs VMware may not answer; the page still needs to see the operation.
		if code != "" && !task.Running {
			fail(w, code)
			return
		}
		answer := map[string]any{"schemaVersion": 1, "snapshots": nil, "task": nil}
		if code == "" {
			out := []map[string]any{}
			for _, s := range list {
				out = append(out, map[string]any{"name": s.Name, "depth": s.Depth})
			}
			answer["snapshots"] = out
		}
		if ran {
			answer["task"] = map[string]any{"action": task.Action, "name": task.Name, "running": task.Running, "error": task.Code}
		}
		reply(w, http.StatusOK, answer)
	})

	// Snapshot operations answer 202 once started; the journal gets the outcome when they end.
	snapshotRoute := func(pattern, action string, start func(ctx context.Context, id, name, confirm string, done func(string)) string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			var body struct{ Name, Confirm string }
			if !decode(w, r, &body) {
				return
			}
			m := named(r.PathValue("id"))
			code := start(work(r), r.PathValue("id"), body.Name, body.Confirm, func(code string) {
				note(r, "vm", m, action, body.Name, code)
			})
			switch code {
			case "":
				started(w)
			case "hasClones":
				needed(w, r, m, action, body.Name)
			default:
				finish(w, r, "vm", m, action, body.Name, code, nil)
			}
		})
	}
	snapshotRoute("POST /api/v1/vms/{id}/snapshots", "snapshot", func(ctx context.Context, id, name, _ string, done func(string)) string {
		return svc.Take(ctx, id, name, done)
	})
	snapshotRoute("POST /api/v1/vms/{id}/snapshots/revert", "revert", svc.Revert)
	snapshotRoute("POST /api/v1/vms/{id}/snapshots/delete", "deleteSnapshot", svc.DeleteSnapshot)

	mux.HandleFunc("GET /api/v1/images", func(w http.ResponseWriter, r *http.Request) {
		list, err := store.List()
		if err != nil {
			slog.Error("list images", "error", err)
			reply(w, http.StatusInternalServerError, map[string]string{"error": "unavailable"})
			return
		}
		used := svc.Usage(list)
		out := []map[string]any{}
		for _, img := range list {
			machinesUsing := used[img.Name]
			if machinesUsing == nil {
				machinesUsing = []string{}
			}
			label := ""
			if path, err := store.Path(img.Name); err == nil {
				label = images.Label(path)
			}
			guest, family := manage.GuessGuest(img.Name, label)
			out = append(out, map[string]any{"name": img.Name, "sizeBytes": img.Size, "modified": img.Modified, "usedBy": machinesUsing,
				"label": label, "guest": guest, "family": family})
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "images": out, "disk": host.Usage(r.Context(), store.Dir())})
	})

	mux.HandleFunc("PUT /api/v1/images/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		code := ""
		switch err := error(nil); {
		case !images.ValidName(name):
			code = "invalidName"
		case r.ContentLength < 0:
			code = "invalidSpec"
		case r.ContentLength > MaxImageBytes:
			code = "tooLarge"
		default:
			err = store.Upload(name, r.Body, r.ContentLength, MaxImageBytes, func() (uint64, bool) { return freeSpace(r.Context(), store.Dir()) })
			switch {
			case err == nil:
			case errors.Is(err, images.ErrExists):
				code = "exists"
			case errors.Is(err, images.ErrTooLarge):
				code = "tooLarge"
			case errors.Is(err, images.ErrName):
				code = "invalidSpec"
			case errors.Is(err, images.ErrBusy):
				code = "tooManyUploads"
			case errors.Is(err, images.ErrNoSpace):
				code = "noSpace"
			case errors.Is(err, os.ErrDeadlineExceeded): // connlimit ended the body
				code = "stalled"
			case errors.Is(err, errSignedOut):
				code = "loginRequired"
			default:
				slog.Error("save image", "error", err)
				code = "saveFailed"
			}
		}
		finish(w, r, "image", inventory.Machine{Name: name}, "upload", "", code, map[string]string{"result": "ok"})
	})

	mux.HandleFunc("GET /api/v1/images/{name}/windows", func(w http.ResponseWriter, r *http.Request) {
		media, code := svc.WindowsMedia(r.PathValue("name"))
		if code != "" {
			fail(w, code)
			return
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "editions": media.Editions, "language": media.Language, "build": media.Build})
	})

	mux.HandleFunc("DELETE /api/v1/images/{name}", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		code := ""
		switch err := svc.RemoveImage(name); {
		case err == nil:
		case errors.Is(err, manage.ErrInUse):
			code = "inUse"
		case errors.Is(err, images.ErrName), errors.Is(err, images.ErrNotFound):
			code = "notFound"
		default:
			slog.Error("remove image", "error", err)
			code = "saveFailed"
		}
		finish(w, r, "image", inventory.Machine{Name: name}, "delete", "", code, map[string]string{"result": "ok"})
	})
}

// guestTable names the guest systems for one reader; only the generic ones have words to translate.
func guestTable(l i18n.Lang) []manage.Guest {
	out := slices.Clone(manage.GuestTable)
	for i := range out {
		out[i].Name = i18n.M(out[i].Name).In(l)
	}
	return out
}
