package ctl

import (
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type Health struct {
	OK           bool
	AuthRequired bool
	Err          string
}

// Probe asks a running panel whether it answers. The certificate is not checked: the panel's own
// self-signed one is the common case, and the address being asked is the one the admin configured.
func Probe(baseURL string, timeout time.Duration) Health {
	client := &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
	}
	res, err := client.Get(baseURL + "/api/v1/session")
	if err != nil {
		return Health{Err: err.Error()}
	}
	defer res.Body.Close()
	var body struct {
		AuthRequired bool `json:"authRequired"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&body); err != nil || res.StatusCode != http.StatusOK {
		return Health{Err: "unexpected answer from " + baseURL}
	}
	return Health{OK: true, AuthRequired: body.AuthRequired}
}
