package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"owohost/internal/hostadmin"
)

// Cert is the record of one issued certificate. The private key is never kept.
type Cert struct {
	Serial      uint64     `json:"serial"`
	User        string     `json:"user"`
	KeyID       string     `json:"keyId"`
	Fingerprint string     `json:"fingerprint"`
	PublicKey   string     `json:"publicKey"` // the certified key, as RevokedKeys lists it
	ValidAfter  time.Time  `json:"validAfter"`
	ValidBefore time.Time  `json:"validBefore"`
	Created     time.Time  `json:"created"`
	RevokedAt   *time.Time `json:"revokedAt"`
	// Privileged says whether the account was in one of rootGroups when this was issued, and so its
	// own password was asked for. nil is a record from before this was kept.
	Privileged *bool `json:"privileged,omitempty"`
}

// certView is a certificate on the page. Promoted: it still opens an account that is as good as root,
// and was not when it was issued, or that was not kept. So nobody may have given the account's password.
type certView struct {
	Cert
	Promoted bool `json:"promoted"`
}

type certFile struct {
	Next  uint64 `json:"next"`
	Certs []Cert `json:"certs"`
}

const maxDays = 365

func (a *Agent) caPrivate() string { return filepath.Join(a.Paths.State, "user_ca") }

func (a *Agent) loadCerts() (certFile, error) {
	f := certFile{Next: 1, Certs: []Cert{}}
	return f, a.loadJSON("certs.json", &f)
}

// caSigner reads the CA's private key, or reports that there is none yet.
func (a *Agent) caSigner() (ssh.Signer, error) {
	data, err := os.ReadFile(a.caPrivate())
	if errors.Is(err, os.ErrNotExist) {
		return nil, hostadmin.Fail(http.StatusConflict, "noCA")
	}
	if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(data)
}

func (a *Agent) certs(*http.Request) (any, error) {
	f, err := a.loadCerts()
	if err != nil {
		return nil, err
	}
	ca := map[string]any{"exists": false}
	if signer, err := a.caSigner(); err == nil {
		ca = map[string]any{
			"exists": true, "fingerprint": ssh.FingerprintSHA256(signer.PublicKey()),
			"publicKey": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey()))) + " owohost-user-ca",
		}
	} else if hostadmin.AsError(err) == nil {
		return nil, err
	}
	accounts, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	list := []certView{}
	for _, c := range slices.Backward(f.Certs) { // newest first
		u, there := accounts.user(c.User)
		open := c.RevokedAt == nil && c.ValidBefore.After(a.Now())
		list = append(list, certView{c, open && there && (c.Privileged == nil || !*c.Privileged) && accounts.privileged(u)})
	}
	return map[string]any{"ca": ca, "certs": list}, nil
}

// createCA makes the user CA and has sshd trust it. If sshd does not take the new setting, the CA
// is removed again so that the next attempt starts clean.
func (a *Agent) createCA(r *http.Request) (any, error) {
	if _, err := os.Stat(a.caPrivate()); err == nil {
		return nil, hostadmin.Fail(http.StatusConflict, "exists")
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	block, err := ssh.MarshalPrivateKey(private, "owohost-user-ca")
	if err != nil {
		return nil, err
	}
	signer, err := ssh.NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	if err := writeFile(a.caPrivate(), pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer))) + " owohost-user-ca\n"
	if err := writeFile(a.Paths.CAPublic, []byte(line), 0o644); err != nil {
		os.Remove(a.caPrivate())
		return nil, err
	}
	s, err := a.loadSSH()
	if err == nil {
		err = a.writeSSHD(r.Context(), s)
	}
	if err != nil {
		os.Remove(a.caPrivate())
		os.Remove(a.Paths.CAPublic)
		a.writeSSHD(r.Context(), s) // take TrustedUserCAKeys out again
		return nil, err
	}
	return map[string]string{"fingerprint": ssh.FingerprintSHA256(signer)}, nil
}

// issueCert makes a new key pair for the user and certifies it. The private key leaves only once,
// in this reply, encrypted with the passphrase the administrator chose.
func (a *Agent) issueCert(r *http.Request) (any, error) {
	var body struct {
		User       string
		Days       int
		Passphrase string
		Current    string // the user's own password, for an account in one of rootGroups
	}
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if body.Days < 1 || body.Days > maxDays {
		return nil, hostadmin.Fail(http.StatusBadRequest, "days")
	}
	if !hostadmin.ValidSecret(body.Passphrase) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "passphrase")
	}
	accounts, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := ordinaryUser(accounts, body.User)
	if err != nil {
		return nil, err
	}
	ca, err := a.caSigner()
	if err != nil {
		return nil, err
	}
	if err := a.confirmPrivileged(r.Context(), accounts, u, body.Current); err != nil {
		return nil, err
	}
	records, err := a.loadCerts()
	if err != nil {
		return nil, err
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		return nil, err
	}
	now := a.Now().UTC().Truncate(time.Second)
	serial := records.Next
	cert := &ssh.Certificate{
		Key: key, Serial: serial, CertType: ssh.UserCert,
		KeyId:           fmt.Sprintf("owohost:%s:%d", body.User, serial),
		ValidPrincipals: []string{body.User},
		// A little earlier than now, so a client whose clock runs behind can use it at once.
		ValidAfter:  uint64(now.Add(-5 * time.Minute).Unix()),
		ValidBefore: uint64(now.AddDate(0, 0, body.Days).Unix()),
		Permissions: ssh.Permissions{Extensions: map[string]string{
			"permit-pty": "", "permit-port-forwarding": "", "permit-agent-forwarding": "", "permit-X11-forwarding": "", "permit-user-rc": "",
		}},
	}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		return nil, err
	}
	comment := fmt.Sprintf("%s@owohost-%d", body.User, serial)
	block, err := ssh.MarshalPrivateKeyWithPassphrase(private, comment, []byte(body.Passphrase))
	if err != nil {
		return nil, err
	}
	publicLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	privileged := accounts.privileged(u)
	record := Cert{
		Privileged: &privileged,
		Serial:     serial, User: body.User, KeyID: cert.KeyId, Fingerprint: ssh.FingerprintSHA256(key), PublicKey: publicLine,
		ValidAfter: time.Unix(int64(cert.ValidAfter), 0).UTC(), ValidBefore: time.Unix(int64(cert.ValidBefore), 0).UTC(), Created: now,
	}
	records.Next++
	records.Certs = append(records.Certs, record)
	if err := a.saveJSON("certs.json", records); err != nil {
		return nil, err
	}
	return map[string]any{
		"cert":        record,
		"privateKey":  string(pem.EncodeToMemory(block)),
		"publicKey":   publicLine + " " + comment + "\n",
		"certificate": strings.TrimSpace(string(ssh.MarshalAuthorizedKey(cert))) + " " + comment + "\n",
	}, nil
}

func (a *Agent) revokeCert(r *http.Request) (any, error) {
	serial, err := strconv.ParseUint(r.PathValue("serial"), 10, 64)
	if err != nil {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	records, err := a.loadCerts()
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(records.Certs, func(c Cert) bool { return c.Serial == serial })
	if i < 0 {
		return nil, hostadmin.Fail(http.StatusNotFound, "notFound")
	}
	if records.Certs[i].RevokedAt == nil {
		now := a.Now().UTC()
		records.Certs[i].RevokedAt = &now
	}
	// Also when the record says so already: an earlier version could fail between the two files.
	if err := a.saveRevoked(records); err != nil {
		return nil, err
	}
	return map[string]string{"user": records.Certs[i].User}, nil
}

// revokeUser revokes every certificate of a user that is being deleted.
func (a *Agent) revokeUser(user string) error {
	records, err := a.loadCerts()
	if err != nil {
		return err
	}
	now := a.Now().UTC()
	changed := false
	for i := range records.Certs {
		if c := &records.Certs[i]; c.User == user && c.RevokedAt == nil {
			c.RevokedAt, changed = &now, true
		}
	}
	if !changed {
		return nil
	}
	return a.saveRevoked(records)
}

// saveRevoked writes the file sshd reads first: if that fails, the page goes on showing the
// certificate as valid, and it can be revoked again.
func (a *Agent) saveRevoked(records certFile) error {
	if err := a.writeRevokedOf(records); err != nil {
		return err
	}
	return a.saveJSON("certs.json", records)
}

// SettleRevoked writes what is revoked once more when the helper starts, in case that failed before.
func (a *Agent) SettleRevoked() {
	// Without the records there is nothing to go by, and an empty file would let every one in again.
	if _, err := os.Stat(filepath.Join(a.Paths.State, "certs.json")); err != nil {
		return
	}
	if err := a.writeRevoked(); err != nil {
		slog.Error("write the revoked SSH certificates", "error", err)
	}
}

// writeRevoked writes the RevokedKeys file from the records: one revoked key per line. sshd reads
// it at every login, so no reload is needed.
func (a *Agent) writeRevoked() error {
	records, err := a.loadCerts()
	if err != nil {
		return err
	}
	return a.writeRevokedOf(records)
}

func (a *Agent) writeRevokedOf(records certFile) error {
	var b strings.Builder
	b.WriteString("# Written by OwO! Host: keys whose certificates were revoked.\n")
	for _, c := range records.Certs {
		if c.RevokedAt != nil {
			b.WriteString(c.PublicKey + "\n")
		}
	}
	return writeFile(a.Paths.Revoked, []byte(b.String()), 0o644)
}
