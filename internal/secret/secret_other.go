//go:build !windows

package secret

func protect(plain []byte) ([]byte, string, error) {
	return append([]byte(nil), plain...), "plain", nil
}

func unprotect(blob []byte, kind string) ([]byte, error) {
	if kind != "plain" {
		return nil, ErrUnreadable // it was protected on a system this one cannot read
	}
	return append([]byte(nil), blob...), nil
}
