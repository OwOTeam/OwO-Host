// Package ddns keeps DNS records pointed at this host's public address. Who hosts the DNS is
// behind Provider; only its adapter knows the protocol.
package ddns

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Codes the page turns into messages.
const (
	CodeNoToken       = "noToken"
	CodeTokenFormat   = "tokenFormat"
	CodeTokenRejected = "tokenRejected"
	CodeNoPermission  = "noPermission"
	CodeNoZones       = "noZones"
	CodeRateLimited   = "rateLimited"
	CodeProvider      = "providerFailed"
	CodeOffline       = "providerOffline"
	CodeNoPublicIP    = "noPublicIP"
	CodeRecordExists  = "recordExists"
	CodeMultiple      = "multipleRecords"
	CodeInvalid       = "invalid"
	CodeName          = "recordName"
	CodeZone          = "zone"
	CodeDuplicate     = "duplicate"
	CodeTooMany       = "tooMany"
	CodeNotFound      = "notFound"
	CodeSaveFailed    = "saveFailed"
)

// Error is a failure with a code, and the provider's own words when there are any.
type Error struct{ Code, Detail string }

func (e *Error) Error() string { return strings.TrimSuffix(e.Code+": "+e.Detail, ": ") }

func fail(code string) error { return &Error{Code: code} }

// AsError gives any error a code.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Code: CodeProvider, Detail: err.Error()}
}

type Zone struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Record is an A or AAAA record at the provider.
type Record struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Proxied bool   `json:"proxied"`
}

// Provider is a DNS host. Failures are *Error.
type Provider interface {
	Zones(ctx context.Context, token string) ([]Zone, error)
	// List returns the A and AAAA records in a zone.
	List(ctx context.Context, token, zoneID string) ([]Record, error)
	// Find returns the records with exactly this type and name.
	Find(ctx context.Context, token, zoneID, kind, name string) ([]Record, error)
	Create(ctx context.Context, token, zoneID string, r Record) error
	// Update changes a record's address, and with proxied also whether traffic passes the provider.
	// Everything else about the record stays.
	Update(ctx context.Context, token, zoneID string, r Record, proxied *bool) error
}

// Binding is a record the panel keeps up to date.
type Binding struct {
	ID        string    `json:"id"`
	ZoneID    string    `json:"zoneId"`
	Zone      string    `json:"zone"`
	Name      string    `json:"name"` // the full name
	Type      string    `json:"type"` // "A" or "AAAA"
	Proxied   bool      `json:"proxied"`
	Enabled   bool      `json:"enabled"`
	IP        string    `json:"ip"`                 // the address last seen or set at the provider
	UpdatedAt time.Time `json:"updatedAt,omitzero"` // when the panel last changed it
}

// family is the address family a record type holds.
func family(kind string) (ipv6 bool) { return kind == "AAAA" }

var label = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)

// fullName joins what was typed with the zone: "home", "@" or "" for the zone itself, "*.lab" for a
// wildcard. A name typed in full is taken as it is.
func fullName(name, zone string) (string, error) {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	zone = strings.ToLower(zone)
	if name == "" || name == "@" || name == zone {
		return zone, nil
	}
	name = strings.TrimSuffix(name, "."+zone)
	for i, part := range strings.Split(name, ".") {
		if !label.MatchString(part) && !(i == 0 && part == "*") {
			return "", fail(CodeName)
		}
	}
	if name += "." + zone; len(name) > 253 {
		return "", fail(CodeName)
	}
	return name, nil
}

// cleanToken drops the spaces and invisible characters that copying from a web page brings along;
// with them the provider only says that the token is wrong.
func cleanToken(raw string) (string, error) {
	token := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, raw)
	valid := !strings.ContainsFunc(token, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-')
	})
	if len(token) < 20 || len(token) > 200 || !valid {
		return "", fail(CodeTokenFormat)
	}
	return token, nil
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// public reports whether ip can be reached from the internet, as far as the address tells.
func public(ip netip.Addr) bool {
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !carrierNAT.Contains(ip)
}
