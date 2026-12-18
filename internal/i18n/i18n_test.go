package i18n_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"owohost/internal/i18n"
	"owohost/internal/manual"
)

var verb = regexp.MustCompile(`%(?:\[\d+\])?[-+# 0]*[\d.]*([a-zA-Z])`)

func verbs(s string) []string {
	var out []string
	for _, m := range verb.FindAllStringSubmatch(strings.ReplaceAll(s, "%%", ""), -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return out
}

// sources collects the English texts handed to this package, and the manual's.
func sources(t *testing.T) []string {
	var out []string
	for _, root := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "i18n" || (sel.Sel.Name != "T" && sel.Sel.Name != "M" && sel.Sel.Name != "Errorf") {
					return true
				}
				if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					out = append(out, s)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, section := range manual.Sections {
		out = append(out, section.Title)
		for _, c := range section.Commands {
			out = append(out, c.Summary, c.Details)
		}
	}
	for _, s := range manual.Settings {
		out = append(out, s.Summary)
	}
	return out
}

// Every language must translate every text and keep its format verbs.
func TestCatalogsAreComplete(t *testing.T) {
	texts := sources(t)
	for _, l := range i18n.Languages()[1:] {
		raw, err := os.ReadFile("locales/" + string(l) + ".json")
		if err != nil {
			t.Fatal(err)
		}
		catalog := map[string]string{}
		if err := json.Unmarshal(raw, &catalog); err != nil {
			t.Fatal(err)
		}
		for _, s := range texts {
			// Product names and command syntax without words read the same everywhere.
			if s == "" || !strings.ContainsAny(s, " ") {
				continue
			}
			if _, ok := catalog[s]; !ok && !sameEverywhere(s) {
				t.Errorf("%s has no translation of %q", l, s)
			}
		}
		for source, translated := range catalog {
			if translated == "" || !slices.Equal(verbs(source), verbs(translated)) {
				t.Errorf("%s: %q does not fit %q", l, translated, source)
			}
		}
	}
}

func sameEverywhere(s string) bool {
	return strings.HasPrefix(s, "%s") && len(strings.Fields(s)) < 4 && !strings.ContainsAny(strings.ReplaceAll(s, "%s", ""), "abcdefghijklmnopqrstuvwxyz")
}

func TestMatchAndRender(t *testing.T) {
	for tag, want := range map[string]i18n.Lang{"zh-CN": "zh-CN", "zh_CN.UTF-8": "zh-CN", "zh-TW": "zh-CN", "en-GB": "en"} {
		if got, ok := i18n.Match(tag); !ok || got != want {
			t.Errorf("Match(%q) = %q, %v", tag, got, ok)
		}
	}
	if _, ok := i18n.Match("fr-FR"); ok {
		t.Error("fr-FR is not offered")
	}
	cause := i18n.Errorf("the connection timed out")
	err := i18n.Errorf("cannot deliver: %w", cause)
	if err.Error() != "cannot deliver: the connection timed out" {
		t.Error(err)
	}
	if got := i18n.Localize("zh-CN", err); got != "无法送达：连接超时" {
		t.Error(got)
	}
}
