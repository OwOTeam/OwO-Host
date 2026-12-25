package httpapi

import (
	"cmp"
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

	"owohost/internal/overview"
)

// The operation history shows words for what the journal records. These tests collect the actions
// and result codes from the source and fail when web/src/operationLabels.ts has no words for one.

const (
	repo   = "../../"
	webSrc = repo + "web/src/"
)

// labelKeys reads the keys of `export const <name>... = {` in a TypeScript file, one per line, with
// "group.key" for a map of maps. A spread or a named map brings in the keys of that map.
func labelKeys(t *testing.T, file, name string) map[string]bool {
	t.Helper()
	source, err := os.ReadFile(webSrc + file)
	if err != nil {
		t.Fatal(err)
	}
	_, body, ok := strings.Cut(string(source), "export const "+name+":")
	if !ok {
		t.Fatalf("%s has no %s", file, name)
	}
	body, _, _ = strings.Cut(body, "\n};")
	named := map[string]string{"adminMessages": "adminApi.ts", "manageMessages": "manageApi.ts", "ddnsMessages": "DDNS.tsx", "forwardMessages": "Forwards.tsx"}
	keys := map[string]bool{}
	group := ""
	entry := regexp.MustCompile(`^\s+(?:\.\.\.)?"?(\w*)"?(?:: (\w+|\{)?)?`)
	for _, line := range strings.Split(body, "\n")[1:] {
		if strings.TrimSpace(line) == "}," {
			group = ""
			continue
		}
		m := entry.FindStringSubmatch(line)
		if m == nil || strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		if from := named[m[1]]; from != "" {
			for key := range labelKeys(t, from, m[1]) {
				keys[group+key] = true
			}
		} else if from := named[m[2]]; from != "" {
			for key := range labelKeys(t, from, m[2]) {
				keys[m[1]+"."+key] = true
			}
		} else if m[2] == "{" {
			group = m[1] + "."
		} else {
			keys[group+m[1]] = true
		}
	}
	return keys
}

// goFiles parses the packages below the folders, tests left out.
func goFiles(t *testing.T, folders ...string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	for _, folder := range folders {
		err := filepath.WalkDir(repo+folder, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			files[path] = file
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func literal(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

func nameOf(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

// assigned lists the strings given to a variable below n.
func assigned(n ast.Node, name string) []string {
	var found []string
	ast.Inspect(n, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok {
			for i, left := range a.Lhs {
				if nameOf(left) == name && i < len(a.Rhs) {
					if s, ok := literal(a.Rhs[i]); ok {
						found = append(found, s)
					}
				}
			}
		}
		return true
	})
	return found
}

// writer is a function that journals the kind and action it is given. A kind that is fixed has no
// position.
type writer struct {
	kind             string
	kindAt, actionAt int
}

func position(params *ast.FieldList, name string) int {
	at := 0
	for _, field := range params.List {
		for _, n := range field.Names {
			if n.Name == name {
				return at
			}
			at++
		}
	}
	return -1
}

func TestEveryJournaledActionHasWords(t *testing.T) {
	labels := labelKeys(t, "operationLabels.ts", "actionLabels")
	seen := 0
	check := func(where, kind, action string) {
		t.Helper()
		seen++
		if !labels[kind+"."+action] {
			t.Errorf("%s journals %s %q, which actionLabels in web/src/operationLabels.ts has no words for", where, kind, action)
		}
	}
	// Actions that come from a table or a request instead of the journaling code.
	for _, route := range adminRoutes {
		if route.action != "" {
			check("adminRoutes", "admin", route.action)
		}
	}
	for _, action := range []string{"on", "off", "shutdown", "restart", "suspend", "pause", "unpause"} {
		check("power", "power", action)
	}
	for _, action := range []string{"upgrade", "installTools", "defragment", "shrink"} {
		check("maintenance", "vm", action)
	}
	for path, file := range goFiles(t, "internal/httpapi", "cmd/owohost") {
		where := filepath.Base(path)
		writers := map[string]writer{}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				// A function that journals may be called by another that passes the action on.
				for range 3 {
					journaled(fn, writers, nil)
				}
			}
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Body != nil {
				journaled(fn, writers, func(kind, action string, known bool) {
					if known {
						check(where, kind, action)
					} else {
						t.Errorf("%s: cannot tell which actions a %q entry in %s has", where, kind, fn.Name.Name)
					}
				})
			}
		}
	}
	if seen < 100 {
		t.Fatalf("only %d actions found; the test no longer reads the source", seen)
	}
}

// journaled reports the kinds and actions fn journals, and adds the functions in it that journal
// what they are given to writers.
func journaled(fn *ast.FuncDecl, writers map[string]writer, report func(kind, action string, known bool)) {
	if report == nil {
		report = func(string, string, bool) {}
	}
	named := map[*ast.FuncLit]string{}
	ast.Inspect(fn, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == 1 && len(a.Rhs) == 1 {
			if lit, ok := a.Rhs[0].(*ast.FuncLit); ok {
				named[lit] = nameOf(a.Lhs[0])
			}
		}
		return true
	})
	var visit func(n ast.Node, name string, params *ast.FieldList)
	visit = func(n ast.Node, name string, params *ast.FieldList) {
		write := func(kind string, kindFrom, action ast.Expr) {
			w := writer{kind: kind, kindAt: -1}
			if kindFrom != nil {
				var ok bool
				if w.kind, ok = literal(kindFrom); !ok {
					w.kindAt = position(params, nameOf(kindFrom))
				}
			}
			if action == nil {
				report(w.kind, "", true)
				return
			}
			if s, ok := literal(action); ok {
				report(w.kind, s, true)
				return
			}
			if _, ok := action.(*ast.SelectorExpr); ok {
				return // body.Action and the like: listed by the test
			}
			if w.actionAt = position(params, nameOf(action)); w.actionAt >= 0 {
				writers[name] = w
				return
			}
			values := assigned(fn, nameOf(action))
			for _, s := range values {
				report(w.kind, s, true)
			}
			if len(values) == 0 {
				report(w.kind, "", false)
			}
		}
		ast.Inspect(n, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				if named[n] != "" {
					visit(n.Body, named[n], n.Type.Params)
					return false
				}
			case *ast.CompositeLit:
				if nameOf(n.Type) != "Entry" {
					return true
				}
				fields := map[string]ast.Expr{}
				for _, e := range n.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						fields[nameOf(kv.Key)] = kv.Value
					}
				}
				write("", fields["Kind"], fields["Action"])
			case *ast.AssignStmt: // entry.Kind, entry.Action = "wol", "wake"
				if len(n.Lhs) > 1 && len(n.Rhs) == len(n.Lhs) && nameOf(n.Lhs[0]) == "Kind" && nameOf(n.Lhs[1]) == "Action" {
					write("", n.Rhs[0], n.Rhs[1])
				}
			case *ast.CallExpr:
				if w, ok := writers[nameOf(n.Fun)]; ok && w.actionAt < len(n.Args) {
					if w.kindAt >= 0 {
						write("", n.Args[w.kindAt], n.Args[w.actionAt])
					} else {
						write(w.kind, nil, n.Args[w.actionAt])
					}
				}
			}
			return true
		})
	}
	visit(fn.Body, fn.Name.Name, fn.Type.Params)
}

func TestEveryJournaledResultHasWords(t *testing.T) {
	general := labelKeys(t, "operationLabels.ts", "resultLabels")
	own := labelKeys(t, "operationLabels.ts", "ownResults")
	code := regexp.MustCompile(`^[a-z]+([A-Z][a-z]+)*$`)
	// Written the same way as a result, but never journaled.
	other := map[string][]string{
		"agent/auth.go":        {"noAccount"},               // asking for a login's account
		"agent/diagnostics.go": {"noJournal"},               // reading
		"agent/logs.go":        {"noJournal"},               // reading
		"httpapi/console.go":   {"invalidSize"},             // the guest's resolution
		"vmware/screen.go":     {"noTools", "screenFailed"}, // the guest's resolution
		"httpapi/update.go":    {"checked", "throttled"},    // checking for a version
		"manage/guests.go":     {"windows"},
		"vmware/client.go":     {"connected", "partial"}, // the inventory's state
	}
	// Files whose entries have a kind with words of its own.
	kinds := map[string]string{"httpapi/peers.go": "peer", "httpapi/groups.go": "group"}
	seen := 0
	for folder, kind := range map[string]string{
		"internal/httpapi": "", "internal/power": "", "internal/manage": "", "internal/vmware": "", "internal/terminal": "",
		"internal/hostadmin": "admin", "internal/forward": "forward", "internal/ddns": "ddns", "internal/rgb": "rgb",
		"internal/peer": "peer", "internal/update": "update",
	} {
		for path, file := range goFiles(t, folder) {
			short := filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
			kind := cmp.Or(kinds[short], kind)
			found := func(e ast.Expr) {
				s, ok := literal(e)
				if !ok || !code.MatchString(s) || slices.Contains(other[short], s) {
					return
				}
				seen++
				if !general[s] && !own[kind+"."+s] {
					t.Errorf("%s: %q has no words in web/src/operationLabels.ts", strings.TrimPrefix(path, repo), s)
				}
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.KeyValueExpr:
					if name := nameOf(n.Key); name == "Result" || name == "Code" {
						found(n.Value)
					}
				case *ast.ValueSpec:
					for i, name := range n.Names {
						if strings.HasPrefix(name.Name, "Code") && i < len(n.Values) {
							found(n.Values[i])
						}
					}
				case *ast.AssignStmt:
					for i, left := range n.Lhs {
						if slices.Contains([]string{"result", "code", "reason", "authorized"}, nameOf(left)) && i < len(n.Rhs) {
							found(n.Rhs[i])
						}
					}
				case *ast.ReturnStmt:
					if kind == "" && folder != "internal/httpapi" || kind == "rgb" || kind == "forward" {
						for _, e := range n.Results {
							found(e)
						}
					}
				case *ast.CallExpr:
					if slices.Contains([]string{"Fail", "fail", "failed", "invalid", "New", "Close"}, nameOf(n.Fun)) {
						for _, e := range n.Args {
							found(e)
						}
					}
				}
				return true
			})
		}
	}
	// The sync names its problems in one place.
	for _, err := range []error{overview.ErrNoAccount, overview.ErrNotLinked, overview.ErrOutdated, overview.ErrUnreached, overview.ErrNoNode, overview.ErrForeign} {
		if s := overview.Code(err); !own["peer."+s] {
			t.Errorf("overview: %q has no words in web/src/operationLabels.ts", s)
		}
	}
	if seen < 100 {
		t.Fatalf("only %d codes found; the test no longer reads the source", seen)
	}
}
