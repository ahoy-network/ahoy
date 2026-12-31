package bootstrap_test

// Architecture tests: the layout rules of the go-hex-architecture skill as a
// lint that runs in `go test` (go/ast only, no extra dependencies). Each rule
// is a function over parsed files returning violations, so it is proven on
// fixtures (TestArchitectureRulesCatchViolations) and run on the real code.
//
// Adapt the three variables below to the project; never weaken a rule to make
// a violation pass — fix the code or, if the rule is wrong, change the rule
// here and in AGENTS.md together.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// modulePath is the Go module path + "/internal/".
const modulePath = "github.com/ahoy-network/ahoy/server/internal/"

// foundation packages (first path segment under internal/) import no domain.
var foundation = map[string]bool{
	"errx": true, "identity": true, "query": true, "config": true,
	"txn": true, "event": true, "blob": true, "permission": true,
	"httpx": true, "pgerr": true, "text": true, "optional": true,
	"secretbox": true, "database": true, "plainyaml": true, "setting": true,
}

// wiring packages (composition root) may import everything.
var wiring = map[string]bool{"bootstrap": true, "server": true}

// programs run on a person's machine and know the server only by its HTTP API:
// they import nothing under internal/, and nothing there imports them.
var programs = map[string]bool{"cli": true}

// forbiddenInCore: a domain root package and its *svc never touch transport
// or SQL; that is the adapters' job.
var forbiddenInCore = []string{
	"net/http", "database/sql", "github.com/jmoiron/sqlx", "github.com/lib/pq",
	"github.com/jackc/pgx", "github.com/gofiber/fiber", "github.com/labstack/echo",
	"github.com/gin-gonic/gin", "google.golang.org/grpc",
}

type goFile struct {
	rel  string // relative to internal/, slash-separated
	file *ast.File
	fset *token.FileSet
}

// sources parses every .go file under internal/ (the test runs in internal/bootstrap).
func sources(t *testing.T, withTests bool) []goFile {
	t.Helper()
	fset := token.NewFileSet()
	var out []goFile
	err := filepath.WalkDir("..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") {
			return err
		}
		if !withTests && strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		out = append(out, goFile{rel: filepath.ToSlash(strings.TrimPrefix(p, "../")), file: f, fset: fset})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// pkgRole classifies a package dir relative to internal/:
//
//	errx/...                    → "foundation", ""
//	bootstrap                   → "wiring", ""
//	cli                         → "program", ""
//	widget                      → "domain", "widget"
//	widget/widgetsvc            → "svc", "widget"
//	widget/widgetmodule         → "module", "widget"
//	widget/adapters/widgetpg    → "adapter", "widget"   (any depth under adapters/)
type pkgRole struct{ kind, domain, dir string }

func roleOf(dir string) pkgRole {
	parts := strings.Split(dir, "/")
	r := pkgRole{dir: dir}
	switch {
	case foundation[parts[0]]:
		r.kind = "foundation"
	case wiring[parts[0]]:
		r.kind = "wiring"
	case programs[parts[0]]:
		r.kind = "program"
	case len(parts) == 1:
		r.kind, r.domain = "domain", parts[0]
	case parts[1] == "adapters":
		r.kind, r.domain = "adapter", parts[0]
	case parts[1] == parts[0]+"svc":
		r.kind, r.domain = "svc", parts[0]
	case parts[1] == parts[0]+"module":
		r.kind, r.domain = "module", parts[0]
	default: // other sub-packages of a domain behave like its root
		r.kind, r.domain = "domain", parts[0]
	}
	return r
}

// importViolations: the dependency rules between layers.
func importViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		from := roleOf(path.Dir(f.rel))
		for _, imp := range f.file.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			pos := f.fset.Position(imp.Pos()).String()
			if from.kind == "domain" || from.kind == "svc" {
				for _, bad := range forbiddenInCore {
					if p == bad || strings.HasPrefix(p, bad+"/") {
						out = append(out, pos+": "+from.kind+" "+from.dir+" must not import "+p+" (transport/SQL belong in adapters)")
					}
				}
			}
			if !strings.HasPrefix(p, modulePath) {
				continue
			}
			to := roleOf(strings.TrimPrefix(p, modulePath))
			bad := ""
			switch {
			case from.kind == "program" && !programs[strings.Split(to.dir, "/")[0]]:
				bad = "a program knows the server only by its HTTP API; it must not import " + to.dir
			case to.kind == "program" && from.kind != "program":
				bad = "the server must not import the program " + to.dir
			case to.kind == "wiring" && from.kind != "wiring":
				bad = "only the composition root (and cmd) may import " + to.dir
			case from.kind == "foundation" && to.kind != "foundation":
				bad = "foundation packages import no domain code"
			case from.kind == "wiring", to.kind == "foundation", to.kind == "domain":
				// wiring sees everything; everyone may use foundation and domain roots
			case from.kind == "module" && to.domain == from.domain:
				// the assembler wires its own svc and adapters
			case to.kind == "module":
				bad = "only the composition root imports assemblers (" + to.dir + ")"
			case to.kind == "svc":
				bad = "depend on the Commands/Queries ports in " + to.domain + ", not on the service " + to.dir
			case to.kind == "adapter" && from.kind == "adapter" && to.dir != from.dir && strings.HasPrefix(to.dir, from.dir+"/"):
				// an adapter's own sub-package
			case to.kind == "adapter":
				bad = "adapters are wired by the assembler; " + from.kind + " " + from.dir + " must not import " + to.dir
			}
			if bad != "" {
				out = append(out, pos+": "+bad)
			}
		}
	}
	sort.Strings(out)
	return out
}

// portsViolations: ports.go declares only interfaces.
func portsViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		if path.Base(f.rel) != "ports.go" {
			continue
		}
		for _, decl := range f.file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				out = append(out, f.fset.Position(d.Pos()).String()+": ports.go declares only interfaces (func "+d.Name.Name+")")
			case *ast.GenDecl:
				if d.Tok == token.IMPORT {
					continue
				}
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok {
						out = append(out, f.fset.Position(spec.Pos()).String()+": ports.go declares only interfaces (no const/var)")
						continue
					}
					if _, ok := ts.Type.(*ast.InterfaceType); !ok {
						out = append(out, f.fset.Position(ts.Pos()).String()+": ports.go declares only interfaces ("+ts.Name.Name+" is not one)")
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// serviceConstViolations: a *svc only orchestrates; statuses, kinds and rules
// live in the domain package, tuning knobs stay unexported.
func serviceConstViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		if roleOf(path.Dir(f.rel)).kind != "svc" {
			continue
		}
		for _, decl := range f.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok || (gen.Tok != token.CONST && gen.Tok != token.VAR) {
				continue
			}
			for _, spec := range gen.Specs {
				for _, name := range spec.(*ast.ValueSpec).Names {
					if name.IsExported() {
						out = append(out, f.fset.Position(name.Pos()).String()+": exported "+gen.Tok.String()+" "+
							name.Name+" in a service; move it to the domain package or unexport it")
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// typedNilViolations: an errx function declared to return *Error never
// returns nil. `return errx.Wrap(nil, ...)` from a func returning error would
// otherwise be a typed nil: non-nil to callers, and Error() panics. Functions
// that may produce no error (Wrap, Wrapf, mappers) must return error.
func typedNilViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		if roleOf(path.Dir(f.rel)).dir != "errx" {
			continue
		}
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
				continue
			}
			star, ok := fn.Type.Results.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			if id, ok := star.X.(*ast.Ident); !ok || id.Name != "Error" {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.FuncLit:
					return false // a closure's returns are its own
				case *ast.ReturnStmt:
					if len(n.Results) == 1 {
						if id, ok := n.Results[0].(*ast.Ident); ok && id.Name == "nil" {
							out = append(out, f.fset.Position(n.Pos()).String()+": "+fn.Name.Name+
								" returns nil as *Error (typed nil once it becomes an error); declare the result as error")
						}
					}
				}
				return true
			})
		}
	}
	sort.Strings(out)
	return out
}

// isSelector reports whether e is pkg.name.
func isSelector(e ast.Expr, pkg, name string) bool {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg && sel.Sel.Name == name
}

// eventViolations: domains react to each other in one place. Only the
// composition root subscribes, under unique literal names (they are stored
// with each delivery); an events.go, the contract other domains read, depends
// on foundation only; and nobody but the composition root knows the audit
// domain, which hears of everything through events.
func eventViolations(files []goFile) []string {
	var out []string
	names := map[string]bool{}
	for _, f := range files {
		from := roleOf(path.Dir(f.rel))
		for _, imp := range f.file.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if !strings.HasPrefix(p, modulePath) {
				if path.Base(f.rel) == "events.go" && strings.Contains(strings.Split(p, "/")[0], ".") {
					out = append(out, f.fset.Position(imp.Pos()).String()+": events.go imports only the standard library and foundation, not "+p)
				}
				continue
			}
			to := roleOf(strings.TrimPrefix(p, modulePath))
			if path.Base(f.rel) == "events.go" && to.kind != "foundation" {
				out = append(out, f.fset.Position(imp.Pos()).String()+": events.go imports only the standard library and foundation, not "+to.dir)
			}
			if to.domain == "audit" && from.domain != "audit" && from.kind != "wiring" {
				out = append(out, f.fset.Position(imp.Pos()).String()+": publish an event instead of importing "+to.dir)
			}
		}
		if from.dir == "event" {
			continue // where Subscribe is defined
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fun := call.Fun
			if ix, ok := fun.(*ast.IndexExpr); ok { // Subscribe[P](...)
				fun = ix.X
			}
			arg := 0
			switch {
			case isSelector(fun, "event", "Subscribe"):
				arg = 3
			case isSelector(fun, "event", "SubscribeAll"):
				arg = 1
			default:
				return true
			}
			pos := f.fset.Position(call.Pos()).String()
			if from.kind != "wiring" {
				out = append(out, pos+": only the composition root subscribes to events")
			}
			if len(call.Args) <= arg {
				return true
			}
			lit, ok := call.Args[arg].(*ast.BasicLit)
			switch {
			case !ok:
				out = append(out, pos+": a subscription name must be a string literal")
			case names[lit.Value]:
				out = append(out, pos+": duplicate subscription name "+lit.Value)
			default:
				names[lit.Value] = true
			}
			return true
		})
	}
	sort.Strings(out)
	return out
}

// poolViolations: a repository reaches Postgres through database.Q(ctx, pool).
// Calling the pool directly would leave the transaction of txn.Runner.Do.
func poolViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		if roleOf(path.Dir(f.rel)).kind != "adapter" {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			method, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			name := ""
			switch x := method.X.(type) {
			case *ast.Ident:
				name = x.Name
			case *ast.SelectorExpr:
				name = x.Sel.Name
			}
			if name == "pool" {
				out = append(out, f.fset.Position(call.Pos()).String()+": use database.Q(ctx, pool) instead of pool."+method.Sel.Name)
			}
			return true
		})
	}
	sort.Strings(out)
	return out
}

// tenantlessRepositories find the tenant instead of receiving it.
var tenantlessRepositories = map[string]string{
	"auth": "a session is looked up by its cookie, before the tenant is known",
}

// tenantlessFinders may declare a Finder: queries that find a tenant, apart
// from the Repository, whose methods still receive it.
var tenantlessFinders = map[string]string{
	"team":         "a team is looked up by its address, its organization or its people, before the tenant is known",
	"machine":      "a machine is of a person, in every team of theirs",
	"appearance":   "how Ahoy looks is of a person, in every team of theirs",
	"push":         "a device is of a person, in every team of theirs, and notices are sent in any team",
	"schedule":     "the clock is one for every team: it looks for what has reached its time in any of them",
	"botpack":      "the address of a page names the bot, before the tenant is known",
	"agentsession": "the credential of a machine serves every team of its owner, and the session says in which it is",
}

// tenantViolations: after ctx, every Repository method takes the TenantID, or
// an entity of the domain that has a Tenant field. A Finder, which takes none,
// is only for the domains in tenantlessFinders.
func tenantViolations(files []goFile) []string {
	withTenant := map[string]bool{} // "<domain dir>.<Type>"
	for _, f := range files {
		dir := path.Dir(f.rel)
		ast.Inspect(f.file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if st, ok := ts.Type.(*ast.StructType); ok {
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						if name.Name == "Tenant" && isSelector(field.Type, "identity", "TenantID") {
							withTenant[dir+"."+ts.Name.Name] = true
						}
					}
				}
			}
			return true
		})
	}
	var out []string
	for _, f := range files {
		dir := path.Dir(f.rel)
		if path.Base(f.rel) != "ports.go" || tenantlessRepositories[dir] != "" {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if ok && ts.Name.Name == "Finder" && tenantlessFinders[dir] == "" {
				out = append(out, f.fset.Position(ts.Pos()).String()+": Finder takes no TenantID; use Repository, or give the reason in tenantlessFinders")
			}
			if !ok || ts.Name.Name != "Repository" {
				return true
			}
			iface, ok := ts.Type.(*ast.InterfaceType)
			if !ok {
				return true
			}
			for _, m := range iface.Methods.List {
				fn, ok := m.Type.(*ast.FuncType)
				if !ok {
					continue // embedded interface
				}
				var params []ast.Expr // one per parameter: (a, b T) counts twice
				for _, p := range fn.Params.List {
					for range max(1, len(p.Names)) {
						params = append(params, p.Type)
					}
				}
				if len(params) > 1 && isSelector(params[0], "context", "Context") {
					if isSelector(params[1], "identity", "TenantID") {
						continue
					}
					if id, ok := params[1].(*ast.Ident); ok && withTenant[dir+"."+id.Name] {
						continue
					}
				}
				out = append(out, f.fset.Position(m.Pos()).String()+": Repository."+m.Names[0].Name+" must take the TenantID (or an entity with one) right after ctx")
			}
			return true
		})
	}
	sort.Strings(out)
	return out
}

// lockViolations: in a domain whose Repository has Lock, an exported service
// method that changes or removes something stored must take it. Otherwise two
// requests check the same state and both write. Creating the entity needs no
// lock: nobody else knows it yet.
func lockViolations(files []goFile) []string {
	lockable := map[string]bool{} // domain
	for _, f := range files {
		if path.Base(f.rel) != "ports.go" {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok || ts.Name.Name != "Repository" {
				return true
			}
			if iface, ok := ts.Type.(*ast.InterfaceType); ok {
				for _, m := range iface.Methods.List {
					if len(m.Names) == 1 && m.Names[0].Name == "Lock" {
						lockable[path.Dir(f.rel)] = true
					}
				}
			}
			return true
		})
	}
	type method struct {
		pos         string
		repo, calls []string // s.repo.X and s.X
	}
	services := map[string]map[string]method{} // dir -> method name
	for _, f := range files {
		r := roleOf(path.Dir(f.rel))
		if r.kind != "svc" || !lockable[r.domain] {
			continue
		}
		if services[r.dir] == nil {
			services[r.dir] = map[string]method{}
		}
		for _, decl := range f.file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || receiverType(fn) == "" || len(fn.Recv.List[0].Names) == 0 || fn.Body == nil {
				continue
			}
			self := fn.Recv.List[0].Names[0].Name
			m := method{pos: f.fset.Position(fn.Pos()).String()}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if isSelector(sel.X, self, "repo") {
					m.repo = append(m.repo, sel.Sel.Name)
				} else if id, ok := sel.X.(*ast.Ident); ok && id.Name == self {
					m.calls = append(m.calls, sel.Sel.Name)
				}
				return true
			})
			services[r.dir][fn.Name.Name] = m
		}
	}
	var out []string
	for _, methods := range services {
		for name, m := range methods {
			if !ast.IsExported(name) {
				continue
			}
			used, seen := map[string]bool{}, map[string]bool{}
			var visit func(string)
			visit = func(n string) {
				if seen[n] {
					return
				}
				seen[n] = true
				for _, c := range methods[n].repo {
					used[c] = true
				}
				for _, c := range methods[n].calls {
					visit(c)
				}
			}
			visit(name)
			if used["Lock"] || used["Create"] {
				continue
			}
			for c := range used {
				for _, prefix := range []string{"Add", "Update", "Delete", "Remove"} {
					if strings.HasPrefix(c, prefix) {
						out = append(out, m.pos+": "+name+" calls repo."+c+" without repo.Lock")
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// agentInputPrefix is where the inputs of the tools an agent calls are declared.
const agentInputPrefix = "gateway/adapters/gatewaymcp/"

// whoFields are the names that say who acts. A tool takes none of them: the
// agent is whoever the key speaks for.
var whoFields = map[string]bool{
	"author": true, "by": true, "actor": true, "participant": true, "tool": true,
	"tenant": true, "tenant_id": true, "owner": true, "owner_id": true,
	"user": true, "user_id": true, "workspace": true, "workspace_id": true,
}

// agentInputViolations: no struct called ...Input in the MCP adapter declares
// a field that says who acts, by its name or its JSON name.
func agentInputViolations(files []goFile) []string {
	var out []string
	for _, f := range files {
		if !strings.HasPrefix(f.rel, agentInputPrefix) {
			continue
		}
		ast.Inspect(f.file, func(n ast.Node) bool {
			spec, ok := n.(*ast.TypeSpec)
			if !ok || !strings.HasSuffix(spec.Name.Name, "Input") {
				return true
			}
			st, ok := spec.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, field := range st.Fields.List {
				names := []string{}
				for _, id := range field.Names {
					names = append(names, strings.ToLower(id.Name))
				}
				if field.Tag != nil {
					tag, _ := strconv.Unquote(field.Tag.Value)
					if name, _, _ := strings.Cut(reflect.StructTag(tag).Get("json"), ","); name != "" {
						names = append(names, strings.ToLower(name))
					}
				}
				for _, name := range names {
					if whoFields[name] {
						out = append(out, f.fset.Position(field.Pos()).String()+": tool input "+spec.Name.Name+" declares "+name+"; the agent is who the key says")
					}
				}
			}
			return true
		})
	}
	sort.Strings(out)
	return out
}

func report(t *testing.T, violations []string) {
	t.Helper()
	for _, v := range violations {
		t.Error(v)
	}
}

func TestLayerDependencies(t *testing.T)   { report(t, importViolations(sources(t, false))) }
func TestPortsAreInterfaces(t *testing.T)  { report(t, portsViolations(sources(t, false))) }
func TestErrxNoTypedNil(t *testing.T)      { report(t, typedNilViolations(sources(t, false))) }
func TestEventsMeetInTheRoot(t *testing.T) { report(t, eventViolations(sources(t, false))) }
func TestRepositoriesJoinTheTransaction(t *testing.T) {
	report(t, poolViolations(sources(t, false)))
}
func TestRepositoriesAreTenantScoped(t *testing.T) { report(t, tenantViolations(sources(t, false))) }
func TestChangesTakeTheLock(t *testing.T)          { report(t, lockViolations(sources(t, false))) }
func TestToolsTakeNoAuthor(t *testing.T)           { report(t, agentInputViolations(sources(t, false))) }
func TestServicesExportNoConstants(t *testing.T) {
	report(t, serviceConstViolations(sources(t, false)))
}

// ---- fixtures: prove every rule fires (and stays quiet on correct code) ----

func parseFixtures(t *testing.T, fixtures map[string]string) []goFile {
	t.Helper()
	fset := token.NewFileSet()
	var files []goFile
	for rel, src := range fixtures {
		f, err := parser.ParseFile(fset, rel, src, 0)
		if err != nil {
			t.Fatal(rel, err)
		}
		files = append(files, goFile{rel: rel, file: f, fset: fset})
	}
	return files
}

func expectViolations(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d violations, want %d:\n%s", len(got), len(want), strings.Join(got, "\n"))
	}
	for _, w := range want {
		found := false
		for _, g := range got {
			file, msg, _ := strings.Cut(w, ": ")
			found = found || (strings.HasPrefix(g, file+":") && strings.Contains(g, msg)) || strings.Contains(g, w)
		}
		if !found {
			t.Errorf("missing violation containing %q in:\n%s", w, strings.Join(got, "\n"))
		}
	}
}

func TestArchitectureRulesCatchViolations(t *testing.T) {
	m := modulePath
	files := parseFixtures(t, map[string]string{
		// correct code: no violations expected from these
		"errx/errx.go":     `package errx`,
		"bootstrap/b.go":   `package bootstrap; import (_ "` + m + `widget/widgetmodule"; _ "` + m + `order/ordermodule")`,
		"widget/ports.go":  `package widget; import "context"; type Commands interface{ Create(context.Context) error }`,
		"widget/widget.go": `package widget; import (_ "` + m + `errx"; _ "` + m + `order")`,
		"widget/widgetsvc/s.go": `package widgetsvc
import (_ "` + m + `widget"; _ "` + m + `errx")
const batch = 10`,
		"widget/adapters/widgetpg/r.go":       `package widgetpg; import (_ "database/sql"; _ "` + m + `widget")`,
		"widget/adapters/widgethttp/h.go":     `package widgethttp; import _ "` + m + `widget/adapters/widgethttp/dto"`,
		"widget/adapters/widgethttp/dto/d.go": `package dto`,
		"widget/widgetmodule/m.go": `package widgetmodule
import (_ "` + m + `widget/widgetsvc"; _ "` + m + `widget/adapters/widgetpg")`,
		"order/order.go": `package order`,
		"cli/cli.go":     `package cli; import _ "net/http"`,

		// violations
		"cli/bad.go":                    `package cli; import _ "` + m + `errx"`,                                 // program → server
		"bootstrap/bad.go":              `package bootstrap; import _ "` + m + `cli"`,                            // server → program
		"identity/id.go":                `package identity; import _ "` + m + `widget"`,                          // foundation → domain
		"order/ordersvc/s.go":           `package ordersvc; import _ "` + m + `widget/widgetsvc"; const Max = 3`, // svc → svc, exported const
		"order/orderdb.go":              `package order; import _ "github.com/jmoiron/sqlx"`,                     // SQL in domain
		"order/adapters/orderhttp/h.go": `package orderhttp; import _ "` + m + `widget/adapters/widgetpg"`,       // adapter → adapter
		"order/ordermodule/m.go":        `package ordermodule; import _ "` + m + `widget/widgetmodule"`,          // module → other module
		"order/ports.go":                `package order; type Status string; func Helper() {}`,                   // ports with non-interfaces
		"widget/widget_boot.go":         `package widget; import _ "` + m + `bootstrap"`,                         // domain → wiring
	})
	expectViolations(t, importViolations(files),
		"cli/bad.go: a program knows the server only by its HTTP API",
		"bootstrap/bad.go: the server must not import the program cli",
		"identity/id.go: foundation packages import no domain code",
		"order/ordersvc/s.go: depend on the Commands/Queries ports in widget",
		"order/orderdb.go: domain order must not import github.com/jmoiron/sqlx",
		"order/adapters/orderhttp/h.go: adapters are wired by the assembler",
		"order/ordermodule/m.go: only the composition root imports assemblers",
		"widget/widget_boot.go: only the composition root (and cmd) may import bootstrap",
	)
	expectViolations(t, portsViolations(files),
		"order/ports.go: ports.go declares only interfaces (Status is not one)",
		"order/ports.go: ports.go declares only interfaces (func Helper)",
	)
	expectViolations(t, serviceConstViolations(files), "exported const Max in a service")
}

func TestEventRulesCatchViolations(t *testing.T) {
	m := modulePath
	files := parseFixtures(t, map[string]string{
		// correct
		"event/event.go":      `package event; func helper() { Subscribe(nil, "x", 1, "x", nil) }`,
		"widget/events.go":    `package widget; import (_ "time"; _ "` + m + `event"; _ "` + m + `identity")`,
		"audit/auditsvc/s.go": `package auditsvc; import _ "` + m + `audit"`,
		"bootstrap/a.go": `package bootstrap
import _ "` + m + `audit"
func f() { event.SubscribeAll(b, "audit.record", h); event.Subscribe[P](b, "widget.created", 1, "order.open", h) }`,

		// violations
		"order/events.go":     `package order; import (_ "` + m + `widget"; _ "github.com/google/uuid")`,
		"order/ordersvc/s.go": `package ordersvc; import _ "` + m + `audit"; func f() { event.Subscribe(b, "a", 1, "order.a", h) }`,
		"bootstrap/b.go":      `package bootstrap; func g() { event.Subscribe(b, "a", 1, "order.open", h); event.SubscribeAll(b, name, h) }`,
	})
	expectViolations(t, eventViolations(files),
		"order/events.go: events.go imports only the standard library and foundation, not widget",
		"order/events.go: events.go imports only the standard library and foundation, not github.com/google/uuid",
		"order/ordersvc/s.go: publish an event instead of importing audit",
		"order/ordersvc/s.go: only the composition root subscribes to events",
		`duplicate subscription name "order.open"`,
		"bootstrap/b.go: a subscription name must be a string literal",
	)
}

func TestRepositoryRulesCatchViolations(t *testing.T) {
	files := parseFixtures(t, map[string]string{
		// correct
		"widget/widget.go": `package widget; type Widget struct{ Tenant identity.TenantID }; type Loose struct{ ID int }`,
		"widget/ports.go": `package widget
type Repository interface {
	Create(ctx context.Context, w Widget) error
	Find(ctx context.Context, tenant identity.TenantID, id int) error
}
type Provisioner interface { Ensure(ctx context.Context) error }`,
		"auth/ports.go":                 `package auth; type Repository interface { Find(ctx context.Context, hash []byte) error }`, // exempt
		"widget/adapters/widgetpg/r.go": `package widgetpg; func (r *R) Find() { database.Q(ctx, r.pool).QueryRow(ctx, "x") }`,

		// violations
		"order/order.go":              `package order; type Order struct{ ID int }`,
		"order/ports.go":              `package order; type Repository interface { Create(ctx context.Context, o Order) error; Find(ctx context.Context, id int, tenant identity.TenantID) error; Purge(ctx context.Context) error }; type Finder interface { FindByName(ctx context.Context, name string) error }`,
		"team/ports.go":               `package team; type Repository interface { All(ctx context.Context) error }; type Finder interface { FindBySlug(ctx context.Context, slug string) error }`,
		"order/adapters/orderpg/r.go": `package orderpg; func (r *R) Find() { r.pool.QueryRow(ctx, "x") }; func g() { pool.Begin(ctx) }`,
	})
	expectViolations(t, tenantViolations(files),
		"order/ports.go: Repository.Create must take the TenantID",
		"order/ports.go: Repository.Find must take the TenantID",
		"order/ports.go: Repository.Purge must take the TenantID",
		"order/ports.go: Finder takes no TenantID",
		"team/ports.go: Repository.All must take the TenantID",
	)
	expectViolations(t, poolViolations(files),
		"order/adapters/orderpg/r.go: use database.Q(ctx, pool) instead of pool.QueryRow",
		"order/adapters/orderpg/r.go: use database.Q(ctx, pool) instead of pool.Begin",
	)
}

func TestLockRuleCatchesViolations(t *testing.T) {
	files := parseFixtures(t, map[string]string{
		"widget/ports.go": `package widget; type Repository interface { Lock(); Update(); RemovePart(); Create(); AddPart() }`,
		"loose/ports.go":  `package loose; type Repository interface { Update() }`,

		// correct: directly, through a helper, or on a new entity
		"widget/widgetsvc/ok.go": `package widgetsvc
func (s *Service) enter() { s.repo.Lock() }
func (s *Service) remove() { s.repo.RemovePart() }
func (s *Service) Rename() { s.enter(); s.repo.Update() }
func (s *Service) Create() { s.repo.Create(); s.repo.AddPart() }
func (s *Service) Get() { s.repo.Find() }`,
		"loose/loosesvc/ok.go": `package loosesvc; func (s *Service) Rename() { s.repo.Update() }`,

		// violations
		"widget/widgetsvc/bad.go": `package widgetsvc
func (s *Service) Resize() { s.tx.Do(func() { s.repo.Update() }) }
func (s *Service) Strip() { s.remove() }`,
	})
	expectViolations(t, lockViolations(files),
		"Resize calls repo.Update without repo.Lock",
		"Strip calls repo.RemovePart without repo.Lock",
	)
}

func TestTypedNilRuleCatchesViolations(t *testing.T) {
	files := parseFixtures(t, map[string]string{
		// correct: constructors always build; Wrap may return nil but returns error
		"errx/ok.go": `package errx
type Error struct{}
func (e *Error) Error() string { return "" }
func New() *Error { return &Error{} }
func Wrap(err error) error { if err == nil { return nil }; return &Error{} }
func find(errs []*Error) *Error { f := func() error { return nil }; _ = f; return errs[0] }`,
		"widget/w.go": `package widget; func Get() *int { return nil }`, // not errx
		// violation: the typed-nil trap
		"errx/bad.go": `package errx; func Wrapf(err error) *Error { if err == nil { return nil }; return &Error{} }`,
	})
	expectViolations(t, typedNilViolations(files), "errx/bad.go: Wrapf returns nil as *Error")
}

func TestAgentInputRuleCatchesViolations(t *testing.T) {
	files := parseFixtures(t, map[string]string{
		"gateway/adapters/gatewaymcp/ok.go": `package gatewaymcp
type sendInput struct { RoomID string ` + "`json:\"room_id\"`" + `; Body string }
type sendOutput struct { Author string; Tenant string }`,
		"gateway/adapters/gatewaymcp/bad.go": `package gatewaymcp
type whoInput struct { Author string }
type tenantInput struct { T string ` + "`json:\"tenant_id,omitempty\"`" + ` }
type toolInput struct { Name string ` + "`json:\"tool\"`" + ` }`,
		"widget/w.go": `package widget
type makeInput struct { Owner string }`,
	})
	expectViolations(t, agentInputViolations(files),
		"gateway/adapters/gatewaymcp/bad.go: tool input whoInput declares author",
		"gateway/adapters/gatewaymcp/bad.go: tool input tenantInput declares tenant_id",
		"gateway/adapters/gatewaymcp/bad.go: tool input toolInput declares tool",
	)
}
