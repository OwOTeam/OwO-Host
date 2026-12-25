package agent

import (
	"context"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"owohost/internal/hostadmin"
)

// The most keys one user's authorized_keys may hold through the panel.
const maxKeys = 100

type keyView struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment"`
}

// parseKeys checks an authorized_keys text: every line that is not blank or a comment must be one
// public key, options allowed. A bad line is reported by its number.
func parseKeys(text string) ([]keyView, error) {
	keys := []keyView{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || len(rest) > 0 {
			return nil, &hostadmin.Error{Status: http.StatusBadRequest, Code: "keys", Detail: strconv.Itoa(i + 1)}
		}
		keys = append(keys, keyView{Type: key.Type(), Fingerprint: ssh.FingerprintSHA256(key), Comment: comment})
	}
	if len(keys) > maxKeys {
		return nil, hostadmin.Fail(http.StatusBadRequest, "tooManyKeys")
	}
	return keys, nil
}

// keysFile is the user's authorized_keys, where sshd looks by default.
func keysFile(u hostadmin.Account) (string, error) {
	if !path.IsAbs(u.Home) {
		return "", hostadmin.Fail(http.StatusConflict, "noHome")
	}
	return path.Join(u.Home, ".ssh", "authorized_keys"), nil
}

// asUser runs a program as the user, so a link the user placed in their home cannot make root
// read or write anything the user could not.
func (a *Agent) asUser(ctx context.Context, u hostadmin.Account, input string, args ...string) (string, error) {
	return a.run(ctx, 30*time.Second, input, "commandFailed", "runuser", append([]string{"-u", u.Name, "--"}, args...)...)
}

// maxKeysFile is the largest authorized_keys read; a request saving one is no larger either.
const maxKeysFile = 64 << 10

// readKeys returns the user's authorized_keys; a missing file is an empty one. The user may have put
// anything there: dd takes no more than it needs from an endless file and does not wait for a pipe.
func (a *Agent) readKeys(ctx context.Context, u hostadmin.Account) (string, error) {
	file, err := keysFile(u)
	if err != nil {
		return "", err
	}
	out, err := a.asUser(ctx, u, "", "dd", "if="+file, "iflag=nonblock,fullblock", "bs="+strconv.Itoa(maxKeysFile+1), "count=1", "status=none")
	if err != nil && strings.Contains(out, "No such file or directory") {
		return "", nil
	}
	if err == nil && len(out) > maxKeysFile {
		return "", hostadmin.Fail(http.StatusConflict, "keysTooLarge")
	}
	return out, err
}

func (a *Agent) userKeys(r *http.Request) (any, error) {
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := ordinaryUser(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	text, err := a.readKeys(r.Context(), u)
	if err != nil {
		return nil, err
	}
	keys, err := parseKeys(text)
	if err != nil {
		keys = nil // written by hand: shown as text, checked when saved
	}
	return map[string]any{"name": u.Name, "text": text, "keys": keys, "revision": revision(text)}, nil
}

// setKeys replaces the user's authorized_keys: written next to it, then moved over it in one step.
// Revision is that of the text the page showed; one that changed meanwhile is not written over.
func (a *Agent) setKeys(r *http.Request) (any, error) {
	var body struct{ Keys, Current, Revision string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	text := strings.ReplaceAll(body.Keys, "\r", "")
	keys, err := parseKeys(text)
	if err != nil {
		return nil, err
	}
	if text = strings.TrimSpace(text); text != "" {
		text += "\n"
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := ordinaryUser(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if err := a.confirmPrivileged(r.Context(), f, u, body.Current); err != nil {
		return nil, err
	}
	file, err := keysFile(u)
	if err != nil {
		return nil, err
	}
	// useradd -M leaves no home; say so instead of mkdir's own words.
	if _, err := a.asUser(r.Context(), u, "", "test", "-d", u.Home); err != nil {
		return nil, hostadmin.Fail(http.StatusConflict, "noHome")
	}
	if body.Revision != "" {
		now, err := a.readKeys(r.Context(), u)
		if err != nil {
			return nil, err
		}
		if revision(now) != body.Revision {
			return nil, hostadmin.Fail(http.StatusConflict, "changed")
		}
	}
	next := file + ".owohost-new"
	steps := []struct {
		input string
		args  []string
	}{
		{"", []string{"mkdir", "-p", "-m", "700", path.Dir(file)}},
		{"", []string{"rm", "-f", next}},
		{text, []string{"dd", "of=" + next, "conv=excl", "status=none"}}, // writes nothing back, unlike tee; excl never opens a pipe left there
		{"", []string{"chmod", "600", next}},
		{"", []string{"mv", "-f", next, file}},
	}
	for _, s := range steps {
		if _, err := a.asUser(r.Context(), u, s.input, s.args...); err != nil {
			return nil, err
		}
	}
	return map[string]any{"name": u.Name, "keys": keys}, nil
}

// setPassword sets a new password for any ordinary user, the panel's own included. An account in
// one of rootGroups also needs its current one.
func (a *Agent) setPassword(r *http.Request) (any, error) {
	var body struct{ Password, Current string }
	if err := decode(r, &body); err != nil {
		return nil, err
	}
	if !hostadmin.ValidSecret(body.Password) {
		return nil, hostadmin.Fail(http.StatusBadRequest, "password")
	}
	f, err := a.readAccounts()
	if err != nil {
		return nil, err
	}
	u, err := ordinaryUser(f, r.PathValue("name"))
	if err != nil {
		return nil, err
	}
	if err := a.confirmPrivileged(r.Context(), f, u, body.Current); err != nil {
		return nil, err
	}
	// On standard input, never as an argument other users could see.
	if _, err := a.run(r.Context(), time.Minute, u.Name+":"+body.Password+"\n", "commandFailed", "chpasswd"); err != nil {
		return nil, err
	}
	return map[string]string{"name": u.Name}, nil
}
