package httpapi

import (
	"net/http"
	"owovm/internal/devices"
)

func RegisterDevices(mux *http.ServeMux, m *devices.Monitor) {
	registerSnapshot(mux, "/api/v1/devices", m.View)
}
