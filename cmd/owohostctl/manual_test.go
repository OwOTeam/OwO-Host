package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"testing"

	"owohost/internal/manual"
)

// caseLabels returns the string cases of the switch statements in function fn of file, not counting
// function literals inside it.
func caseLabels(t *testing.T, file, fn string) []string {
	t.Helper()
	parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, decl := range parsed.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Name.Name != fn {
			continue
		}
		ast.Inspect(f.Body, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false // helpers inside the function have switches of their own
			}
			if c, ok := n.(*ast.CaseClause); ok {
				for _, e := range c.List {
					if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						s, _ := strconv.Unquote(lit.Value)
						labels = append(labels, s)
					}
				}
			}
			return true
		})
	}
	return labels
}

// The manual and the commands must not drift apart: every command owohostctl accepts is in the
// manual, and every command in the manual is one it accepts.
func TestManualCoversEveryCommand(t *testing.T) {
	accepted := caseLabels(t, "main.go", "run")
	internal := []string{"-h", "--help", "run-panel"} // aliases and the supervisor started by the scheduled task
	documented := map[string]bool{}
	for _, section := range manual.Sections {
		if section.Program != "owohostctl" {
			continue
		}
		for _, c := range section.Commands {
			documented[c.Name] = true
			if c.Name != "" && !slices.Contains(accepted, c.Name) {
				t.Errorf("the manual lists %q, which owohostctl does not accept", c.Name)
			}
		}
	}
	for _, name := range accepted {
		if !documented[name] && !slices.Contains(internal, name) {
			t.Errorf("owohostctl accepts %q, which the manual does not explain", name)
		}
	}
}

func TestManualCoversEverySetting(t *testing.T) {
	accepted := caseLabels(t, "config.go", "setKey")
	slices.Sort(accepted)
	keys := manual.SettingKeys()
	slices.Sort(keys)
	if !slices.Equal(accepted, keys) {
		t.Fatalf("config set accepts %v, the manual lists %v", accepted, keys)
	}
}

func TestManualCoversThePanelCommands(t *testing.T) {
	accepted := caseLabels(t, "../owohost/main.go", "main")
	for _, section := range manual.Sections {
		if section.Program != "owohost" {
			continue
		}
		for _, c := range section.Commands {
			if c.Name != "" && !slices.Contains(accepted, c.Name) {
				t.Errorf("the manual lists owohost %q, which it does not accept", c.Name)
			}
		}
	}
	for _, name := range accepted {
		if !slices.ContainsFunc(manual.Sections, func(s manual.Section) bool {
			return s.Program == "owohost" && slices.ContainsFunc(s.Commands, func(c manual.Command) bool { return c.Name == name })
		}) {
			t.Errorf("owohost accepts %q, which the manual does not explain", name)
		}
	}
}
