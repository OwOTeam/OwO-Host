package httpapi

import (
	"encoding/json"
	"net"
	"net/http"
	"owohost/internal/inventory"
	"owohost/internal/journal"
	"owohost/internal/vmware"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

func RegisterNetwork(mux *http.ServeMux, machines *inventory.Monitor, client *vmware.Client) {
	mux.HandleFunc("GET /api/v1/vms/{id}/network", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if client == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(map[string]string{"error": "unconfigured"})
			return
		}
		id := r.PathValue("id")
		for _, machine := range machines.Snapshot().Machines {
			if machine.ID == id {
				json.NewEncoder(w).Encode(client.Network(r.Context(), id))
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]string{"error": "notFound"})
	})
}

// RegisterNetworks serves Workstation's virtual networks and the port forwards of NAT networks.
// Changing a forward opens a host port to a guest, so main registers this only behind a password.
func RegisterNetworks(mux *http.ServeMux, client *vmware.Client, record *journal.Journal) {
	mux.HandleFunc("GET /api/v1/networks", func(w http.ResponseWriter, r *http.Request) {
		nets, code := client.VMnets(r.Context())
		if code != "" {
			reply(w, http.StatusBadGateway, map[string]string{"error": code})
			return
		}
		out := []map[string]any{}
		for _, n := range nets {
			entry := map[string]any{"name": n.Name, "type": n.Type, "dhcp": n.DHCP == "true", "subnet": n.Subnet, "mask": n.Mask}
			if strings.EqualFold(n.Type, "nat") {
				forwards, code := client.PortForwards(r.Context(), n.Name)
				entry["forwards"], entry["forwardError"] = forwards, code
			}
			out = append(out, entry)
		}
		reply(w, http.StatusOK, map[string]any{"schemaVersion": 1, "networks": out})
	})
	// route checks the path and returns the network, protocol and host port, or replies with why not.
	route := func(w http.ResponseWriter, r *http.Request) (string, string, int, bool) {
		vmnet, protocol := r.PathValue("vmnet"), r.PathValue("protocol")
		port, err := strconv.Atoi(r.PathValue("port"))
		if !vmware.ValidVMnet(vmnet) || (protocol != "tcp" && protocol != "udp") || err != nil || port < 1 || port > 65535 {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidSpec"})
			return "", "", 0, false
		}
		return vmnet, protocol, port, true
	}
	result := func(w http.ResponseWriter, r *http.Request, action, target, code string) {
		outcome := code
		if outcome == "" {
			outcome = "ok"
		}
		record.Add(journal.Entry{Client: clientAddress(r), User: userName(r), Kind: "network", VM: target, Action: action, Result: outcome})
		if code != "" {
			reply(w, http.StatusBadGateway, map[string]string{"error": code})
			return
		}
		reply(w, http.StatusOK, map[string]string{"result": "ok"})
	}
	mux.HandleFunc("PUT /api/v1/networks/{vmnet}/forwards/{protocol}/{port}", func(w http.ResponseWriter, r *http.Request) {
		vmnet, protocol, port, ok := route(w, r)
		if !ok {
			return
		}
		var body struct {
			GuestIP   string `json:"guestIp"`
			GuestPort int    `json:"guestPort"`
			Desc      string `json:"desc"`
			Replace   bool   `json:"replace"` // the administrator saw the forward that is there
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body) != nil {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidSpec"})
			return
		}
		ip := net.ParseIP(body.GuestIP)
		if ip == nil || ip.To4() == nil || body.GuestPort < 1 || body.GuestPort > 65535 || len([]rune(body.Desc)) > 60 || strings.ContainsFunc(body.Desc, unicode.IsControl) {
			reply(w, http.StatusBadRequest, map[string]string{"error": "invalidSpec"})
			return
		}
		if !body.Replace {
			existing, code := client.PortForwards(r.Context(), vmnet)
			if code != "" {
				reply(w, http.StatusBadGateway, map[string]string{"error": code})
				return
			}
			if slices.ContainsFunc(existing, func(f vmware.PortForward) bool { return f.Port == port && strings.EqualFold(f.Protocol, protocol) }) {
				reply(w, http.StatusConflict, map[string]string{"error": "exists"})
				return
			}
		}
		target := vmnet + " " + protocol + "/" + strconv.Itoa(port) + " → " + body.GuestIP + ":" + strconv.Itoa(body.GuestPort)
		result(w, r, "setForward", target, client.SetPortForward(r.Context(), vmnet, protocol, port, body.GuestIP, body.GuestPort, body.Desc))
	})
	mux.HandleFunc("DELETE /api/v1/networks/{vmnet}/forwards/{protocol}/{port}", func(w http.ResponseWriter, r *http.Request) {
		vmnet, protocol, port, ok := route(w, r)
		if ok {
			result(w, r, "deleteForward", vmnet+" "+protocol+"/"+strconv.Itoa(port), client.DeletePortForward(r.Context(), vmnet, protocol, port))
		}
	})
}
