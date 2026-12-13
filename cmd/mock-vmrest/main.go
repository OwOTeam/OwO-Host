package main

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"net/http"
	"owovm/internal/vmware"
	"sync"
	"time"
)

type fixture struct {
	ID, Path, Power string
	CPU, Memory     int
}

var machines = []fixture{
	{"vm-01", "/srv/vm/Atlas Linux.vmx", "poweredOn", 4, 8192},
	{"vm-02", `D:\VMs\Windows Studio.vmx`, "poweredOff", 8, 16384},
	{"vm-03", "/srv/vm/Debian Lab.vmx", "suspended", 2, 4096},
}

func handler(scenario string) http.Handler {
	started := time.Now()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/vms", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", vmware.Media)
		if scenario == "auth" {
			w.WriteHeader(401)
			return
		}
		if scenario == "timeout" {
			select {
			case <-time.After(6 * time.Second):
			case <-r.Context().Done():
				return
			}
		}
		list := []map[string]string{}
		if scenario != "empty" {
			for _, m := range machines {
				list = append(list, map[string]string{"id": m.ID, "path": m.Path})
			}
		}
		json.NewEncoder(w).Encode(list)
	})
	find := func(r *http.Request) (fixture, bool) {
		for _, m := range machines {
			if m.ID == r.PathValue("id") && !(scenario == "missing" && m.ID == "vm-02") {
				return m, true
			}
		}
		return fixture{}, false
	}
	mux.HandleFunc("GET /api/vms/{id}", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", vmware.Media)
		json.NewEncoder(w).Encode(map[string]any{"id": m.ID, "cpu": map[string]int{"processors": m.CPU}, "memory": m.Memory})
	})
	var mu sync.Mutex
	changed := map[string]string{} // power states set by PUT, which also stop the cycle
	currentPower := func(m fixture) string {
		mu.Lock()
		defer mu.Unlock()
		if power, ok := changed[m.ID]; ok {
			return power
		}
		power := m.Power
		if scenario == "cycle" && m.ID == "vm-01" && int(time.Since(started).Seconds()/10)%2 == 1 {
			power = "poweredOff"
		}
		return power
	}
	mux.HandleFunc("GET /api/vms/{id}/nic", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		nics := []vmware.Adapter{}
		if m.ID != "vm-03" {
			nics = append(nics, vmware.Adapter{Index: 0, Type: "nat", VMnet: "vmnet8", MAC: "00:50:56:00:00:01"})
		}
		if m.ID == "vm-01" {
			nics = append(nics, vmware.Adapter{Index: 1, Type: "hostonly", VMnet: "vmnet1", MAC: "00:50:56:00:00:02"})
		}
		w.Header().Set("Content-Type", vmware.Media)
		json.NewEncoder(w).Encode(map[string]any{"num": len(nics), "nics": nics})
	})
	mux.HandleFunc("GET /api/vms/{id}/ip", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		if currentPower(m) != "poweredOn" {
			w.WriteHeader(409)
			return
		}
		w.Header().Set("Content-Type", vmware.Media)
		json.NewEncoder(w).Encode(map[string]string{"ip": "192.0.2.10"})
	})
	mux.HandleFunc("GET /api/vms/{id}/power", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		power := currentPower(m)
		w.Header().Set("Content-Type", vmware.Media)
		json.NewEncoder(w).Encode(map[string]string{"power_state": power})
	})
	mux.HandleFunc("PUT /api/vms/{id}/power", func(w http.ResponseWriter, r *http.Request) {
		m, ok := find(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		action, _ := io.ReadAll(io.LimitReader(r.Body, 16))
		power, ok := map[string]string{"on": "poweredOn", "off": "poweredOff", "shutdown": "poweredOff", "suspend": "suspended", "pause": "paused", "unpause": "poweredOn"}[string(action)]
		if !ok || r.Header.Get("Content-Type") != vmware.Media {
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		changed[m.ID] = power
		mu.Unlock()
		w.Header().Set("Content-Type", vmware.Media)
		json.NewEncoder(w).Encode(map[string]string{"power_state": power})
	})
	return mux
}
func main() {
	scenario := flag.String("scenario", "cycle", "cycle, steady, empty, missing, auth, timeout")
	port := flag.String("port", "8698", "loopback port")
	flag.Parse()
	switch *scenario {
	case "cycle", "steady", "empty", "missing", "auth", "timeout":
	default:
		log.Fatal("unknown scenario")
	}
	srv := http.Server{Addr: "127.0.0.1:" + *port, Handler: handler(*scenario), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("mock vmrest on %s (%s)", srv.Addr, *scenario)
	log.Fatal(srv.ListenAndServe())
}
