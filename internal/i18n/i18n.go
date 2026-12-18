// Package i18n translates the Go programs' messages. English is written in the code and doubles
// as the key; each other language is one file in locales/ mapping English to its translation, so
// adding a language means adding a file. A message without a translation shows in English.
package i18n

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync/atomic"
)

// Lang is a BCP 47 tag such as "en" or "zh-CN".
type Lang string

// English is the language of the source text and the fallback.
const English Lang = "en"

//go:embed locales/*.json
var files embed.FS

var catalogs = load()

func load() map[Lang]map[string]string {
	out := map[Lang]map[string]string{English: {}}
	names, err := fs.Glob(files, "locales/*.json")
	if err != nil {
		panic(err)
	}
	for _, name := range names {
		raw, err := files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		entries := map[string]string{}
		if err := json.Unmarshal(raw, &entries); err != nil {
			panic(name + ": " + err.Error()) // embedded at build time; the tests catch it
		}
		out[Lang(strings.TrimSuffix(path.Base(name), ".json"))] = entries
	}
	return out
}

// Languages lists what is available, English first.
func Languages() []Lang {
	out := []Lang{}
	for l := range catalogs {
		if l != English {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return append([]Lang{English}, out...)
}

// Match returns the available language for a tag such as "zh-CN", "zh_CN.UTF-8" or "en-GB": an
// exact match, else one with the same base language.
func Match(tag string) (Lang, bool) {
	tag, _, _ = strings.Cut(strings.TrimSpace(tag), ".")
	tag = strings.ReplaceAll(tag, "_", "-")
	if tag == "" {
		return "", false
	}
	base := func(s string) string { b, _, _ := strings.Cut(s, "-"); return strings.ToLower(b) }
	for _, l := range Languages() {
		if strings.EqualFold(string(l), tag) {
			return l, true
		}
	}
	for _, l := range Languages() {
		if base(string(l)) == base(tag) {
			return l, true
		}
	}
	return "", false
}

// Detect picks the language from OWOHOST_LANG, then the usual locale variables, then the
// operating system's setting.
func Detect() Lang {
	for _, name := range []string{"OWOHOST_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(name); v != "" {
			if l, ok := Match(v); ok {
				return l
			}
			return English // a set but unknown locale (C, fr_FR) means English
		}
	}
	if l, ok := Match(systemTag()); ok {
		return l
	}
	return English
}

var current atomic.Value

// SetDefault sets the language of messages that have no reader of their own: the command line,
// logs shown to the administrator, alerts and email.
func SetDefault(l Lang) { current.Store(l) }

// Default is that language; English until SetDefault.
func Default() Lang {
	if l, ok := current.Load().(Lang); ok {
		return l
	}
	return English
}

// Message is a text that can still be rendered in any language.
type Message struct {
	Format string
	Args   []any
}

// M makes a Message. Format is the English text, with fmt verbs for Args.
func M(format string, args ...any) Message { return Message{format, args} }

// List is a list argument, joined the way the language writes lists.
type List []any

// In renders the message. Arguments that are themselves messages are translated too.
func (m Message) In(l Lang) string {
	format := m.Format
	if t := catalogs[l][format]; t != "" {
		format = t
	}
	if len(m.Args) == 0 {
		return format
	}
	args := make([]any, len(m.Args))
	for i, a := range m.Args {
		args[i] = localize(l, a)
	}
	return fmt.Sprintf(strings.ReplaceAll(format, "%w", "%v"), args...)
}

func localize(l Lang, a any) any {
	switch v := a.(type) {
	case Message:
		return v.In(l)
	case List:
		sep := ", "
		if t := catalogs[l][sep]; t != "" {
			sep = t
		}
		items := make([]string, len(v))
		for i, item := range v {
			items[i] = fmt.Sprint(localize(l, item))
		}
		return strings.Join(items, sep)
	case error:
		return Localize(l, v)
	}
	return a
}

func (m Message) String() string { return m.In(Default()) }

// T renders a message in the default language.
func T(format string, args ...any) string { return M(format, args...).String() }

// Error is an error whose text can be rendered in any language.
type Error struct{ Message }

func (e *Error) Error() string { return e.Message.String() }

// Unwrap returns the errors among the arguments, so errors.Is and errors.As see through.
func (e *Error) Unwrap() []error {
	var out []error
	for _, a := range e.Args {
		if err, ok := a.(error); ok {
			out = append(out, err)
		}
	}
	return out
}

// Errorf is errors.New and fmt.Errorf for translated text; %w wraps as usual.
func Errorf(format string, args ...any) error { return &Error{M(format, args...)} }

// Localize renders err in l. An error that was not made here keeps its own text.
func Localize(l Lang, err error) string {
	var e *Error
	if errors.As(err, &e) && e.Error() == err.Error() {
		return e.In(l)
	}
	return err.Error()
}
