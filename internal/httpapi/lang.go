package httpapi

import (
	"net/http"
	"strings"

	"owohost/internal/i18n"
)

// langCookie is set by the web UI from the reader's own choice.
const langCookie = "owo-lang"

// requestLang is the language to answer r in: the reader's choice, else the browser's first
// supported one, else the panel's default.
func requestLang(r *http.Request) i18n.Lang {
	if c, err := r.Cookie(langCookie); err == nil {
		if l, ok := i18n.Match(c.Value); ok {
			return l
		}
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ := strings.Cut(part, ";")
		if l, ok := i18n.Match(tag); ok {
			return l
		}
	}
	return i18n.Default()
}
