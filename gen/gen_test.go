package gen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/tools/go/packages"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

var update = flag.Bool("update", false, "rewrite the golden files of the fixtures and the generated files of the examples")

// diagErr carries the diagnostics of a run with errors, for the tests.
type diagErr Diagnostics

func (d diagErr) Error() string { return Diagnostics(d).Format("") }

// generate runs newman, and returns its diagnostics as an error when there
// are errors.
func generate(cfg Config) (*Result, error) {
	res, err := Run(context.Background(), cfg)
	if err != nil {
		return nil, err
	}
	if !res.OK() {
		return nil, diagErr(res.Diagnostics)
	}
	return res, nil
}

func asDiags(err error) (Diagnostics, bool) {
	var d diagErr
	if errors.As(err, &d) {
		return Diagnostics(d), true
	}
	return nil, false
}

func fixture(name string) string { return filepath.Join("testdata", name) }

// golden compares got with the file name of a fixture, or rewrites the file
// with -update. A file that is missing is an empty one. The fragments that
// the tests look for say what matters in each fixture; the golden files show
// every change of the output, wanted or not, in the diff of a commit.
func golden(t *testing.T, fixtureName, name, got string) {
	t.Helper()
	path := filepath.Join(fixture(fixtureName), name)
	if *update {
		if got == "" {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			return
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("output differs from %s; run go test ./gen -update and review the diff. Got:\n%s", path, got)
	}
}

// typeCheck loads dir with the generated files overlaid and fails on any
// error: the generated code must compile.
func typeCheck(t *testing.T, dir string, res *Result) {
	t.Helper()
	overlay := map[string][]byte{res.Path: res.Source}
	for _, f := range res.Files {
		if f.Source != nil {
			overlay[f.Path] = f.Source
		}
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Dir:     dir,
		Overlay: overlay,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		t.Fatal(err)
	}
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			t.Errorf("generated code does not compile: %s\n%s", e, res.Source)
		}
	})
}

func TestGenerateCompiles(t *testing.T) {
	tests := []struct {
		fixture string
		output  string
		want    []string
	}{
		{"ok", "", []string{
			"newman.Bind[store.Store](m.container, newman.ScopeSingleton, m.storeSingleton)",
			"return newClockSingleton(), nil", // unexported constructor in the same package
			`&newman.BuildError{Constructor: "store.NewStoreSingleton", Err: err}`,
			"func runApp(app func(*Greeter)) error {",
		}},
		{"aliases", "", []string{
			`sync2 "sync"`,
			`newman2 "github.com/keltam-labs/newman/gen/testdata/aliases/newman"`,
			`p0pkg "github.com/keltam-labs/newman/gen/testdata/aliases/p0"`,
			"func runApp(app func(*sync.Group, *newman2.Engine, p0pkg.Value, *sync2.Mutex)) error {",
		}},
		{"stale", "", []string{"func runApp(app func(*Config)) error {"}},
		{"captive", "", []string{"cacheSingleton"}},
		{"noapp", "app_gen.go", []string{"func newmanContainer()", "func newmanStart() error", "if _, err := m.poolSingleton(); err != nil", "func newmanClose() error"}},
		{"providers", "", []string{
			// A provider parameter receives the module's method, named or not.
			"return NewServerSingleton(m.requestFactory, m.adminRequestFactory, m.configSingleton), nil",
			// Also inside an inlined factory and in runApp.
			"p0 := NewJobFactory(m.requestFactory)",
			"app(p0, p1, m.requestFactory)",
		}},
		{"closers", "", []string{
			// Dependents first; a pointer method on a value type, and Close
			// without result.
			"if p0, p1 := m.cacheSingletonLazy.Reset(); p1 {\n\t\t\tp0.Close()\n\t\t}",
			`out = append(out, &newman.CloseError{Constructor: "main.NewRepoSingleton", Err: err})`,
			// Singletons that keep a closed value are reset, also through a factory.
			"m.usersSingletonLazy.Reset()",
			"m.workerSingletonLazy.Reset()",
			"func runApp(app func(*Repo, *Users, Cache, *Worker, *Odd, *Counter, *Config)) (err error) {",
			"if p0 := m.close(); p0 != nil {",
		}},
		{"inline", "", []string{
			// t17Factory inlines its 16 factory dependencies and reads the
			// singleton once.
			"p1 := NewT1Factory(p0)",
			"p5, err := NewT5Factory(p4, p0)",
			`return out, &newman.BuildError{Constructor: "main.NewT5Factory", Err: err}`,
			"return NewT17Factory(p16, p0), nil",
			// t18Factory would inline 17, past the budget: it calls t17Factory.
			"p0, err := m.t17Factory()",
		}},
		{"scopes", "", []string{
			// One allocation per scope: its values and a Lazy per scoped module.
			"func newmanBeginScope(ctx context.Context, id RequestID) *newmanScope {\n\treturn &newmanScope{ctx: ctx, id: id}",
			"txScopedLazy      newman.Lazy[*Tx]",
			// Modules that need a scope are methods of *newmanScope; they reach
			// the others through newmanInstance.
			"p0, err := newmanInstance.dbSingleton()",
			"if out, err = NewTxScoped(s.ctx, p0, s.id); err != nil {",
			"func (s *newmanScope) repoFactory() (out *Repo, err error) {",
			// Providers of scoped modules and of scope values.
			"NewServiceScoped(p0, p1, s.repoFactory, p2, func() (RequestID, error) { return s.id, nil }, p3)",
			// End closes dependents first and passes the result to Close(error).
			"if p2 := p0.Close(err); p2 != nil {",
			"newman.Bind[*DB](m.container, newman.ScopeSingleton, m.dbSingleton)",
		}},
		{"scopenames", "", []string{
			// Parameters of NewmanScope named _, like a generated local, or
			// taken by generated code get another name.
			"func newmanBeginScope(input0 Token, input1 Mode, input2 Level, input3 Shard) *newmanScope {",
			// A factory that needs a scope inlines the others, and gets
			// providers of scope values and of plain modules.
			"p1 := NewAFactory(s.input0, p0)",
			"return NewBFactory(p1, s.input1, func() (Level, error) { return s.input2, nil }, newmanInstance.clockFactory), nil",
			"return s.buildBFactory()",
			"func (s *newmanScope) End(err error) error {\n\treturn err\n}",
		}},
		{"scopeonly", "", []string{
			"func newmanBeginScope() *newmanScope {\n\treturn &newmanScope{}",
			"spanScopedLazy newman.Lazy[*Span]",
		}},
		{"eager", "", []string{
			// Before the parameters of NewmanApplication, dependencies first.
			"\t// Singletons marked with //newman:eager.\n\tif _, err := m.configSingleton(); err != nil {\n\t\treturn err\n\t}\n\tif _, err := m.dbSingleton(); err != nil {",
			"if _, err := m.aMetricsSingleton(); err != nil {\n\t\treturn err\n\t}\n\tp0, err := m.configSingleton()",
			"// those marked with //newman:eager, which it builds first",
		}},
		{"bind", "", []string{
			// The interface gets a module of its own, which takes the value of
			// the constructor's module: the container and the replacements
			// see it.
			"newman.Bind[Store](m.container, newman.ScopeSingleton, m.sqlStoreSingletonAsStore)",
			`newman.BindNamed[Store](m.container, "cache", newman.ScopeFactory, m.memStoreFactoryAsStore)`,
			"newman.Bind[io.Closer](m.container, newman.ScopeSingleton, m.sqlStoreSingletonAsCloser)",
			"func (m *newmanModules) sqlStoreSingletonAsStore() (Store, error) {",
			"\treturn m.sqlStoreSingleton()\n}",
			"func (r newmanReplacer) SQLStoreSingletonAsStore(v Store) {",
			"func (r newmanReplacer) FixedFactoryAsClock(v func() (Clock, error)) {",
			// A bound factory is called, not inlined.
			"p2, err := m.fixedFactoryAsClock()",
		}},
		{"args", "", []string{
			// The //newman:arg parameters are the parameters of the method.
			"func (m *newmanModules) reportFactory(a0 UserID, a1 Region) (out *Report, err error) {",
			"if out, err = NewReportFactory(p0, a0, p1, a1); err != nil {",
			"return p0.reportFactory(a0, a1)",
			"func (r newmanReplacer) ReportFactory(v func(UserID, Region) (*Report, error)) {",
			// The container holds the provider.
			"newman.Bind[newman.Provider2[UserID, Region, *Report]](m.container, newman.ScopeFactory, func() (newman.Provider2[UserID, Region, *Report], error) { return m.reportFactory, nil })",
			"return NewHandlerSingleton(m.reportFactory, m.formalGreetingFactory), nil",
			"return app(p0, m.reportFactory)",
		}},
		{"collections", "", []string{
			// The default module, then the named ones by identifier, bound
			// modules included; each through its method.
			"func (m *newmanModules) allRoute() (out newman.All[Route], err error) {",
			"return newman.All[Route]{p0, p1, p2, p3}, nil",
			"p2, err := m.healthSingletonAsRoute()",
			"func (m *newmanModules) allPlugin() (out newman.All[Plugin], err error) {\n\treturn nil, nil\n}",
			"newman.Bind[newman.All[Route]](m.container, newman.ScopeFactory, m.allRoute)",
			"return NewRouterFactory(p0, m.allRoute), nil",
		}},
		{"scopeextras", "", []string{
			// Bound modules, collections and arguments of modules that need a
			// scope are methods of *newmanScope too.
			"func (s *newmanScope) txScopedAsStep() (Step, error) {",
			"\treturn s.txScoped()\n}",
			"func (s *newmanScope) auditFactoryAsStep() (Step, error) {",
			"func (s *newmanScope) allStep() (out newman.All[Step], err error) {",
			"func (s *newmanScope) reportFactory(a0 int) (out *Report, err error) {",
			"return NewHandlerFactory(p0, s.reportFactory, p1), nil",
		}},
		{"named", "", []string{
			`newman.BindNamed[*DB](m.container, "replica", newman.ScopeSingleton, m.replicaDBSingleton)`,
			`newman.BindNamed[*DB](m.container, "analytics", newman.ScopeFactory, m.analyticsDBFactory)`,
			"newman.Bind[*DB](m.container, newman.ScopeSingleton, m.dbSingleton)",
			"func runApp(app func(*Report, *DB, *DB)) error {",
			"p1, err := m.analyticsDBFactory()",
			"p2, err := m.replicaDBSingleton()",
			// NewReportFactory(main, read): main is the default, read the replica.
			"p0, err := m.dbSingleton()",
			"p1, err := m.replicaDBSingleton()",
			`// replicaDBSingleton provides *DB named "replica" (singleton) using main.NewReplicaDBSingleton.`,
		}},
		{"replace", "", []string{
			// Replacing the DB empties the singletons that may keep it: the
			// one that receives it and the one that calls its provider.
			"func (r newmanReplacer) DBSingleton(v *DB) {",
			"if !m.replacements.poolSingleton {\n\t\tm.poolSingletonLazy.Reset()\n\t}",
			"if !m.replacements.repoSingleton {\n\t\tm.repoSingletonLazy.Reset()\n\t}",
		}},
		{"names", "", []string{
			// Two constructors with the same name take the name of their
			// package and, as that is the same too, a number.
			"func (m *newmanModules) routeHomeFactory() (out *route.Route, err error) {",
			"func (m *newmanModules) routeHomeFactory2() (out *route2.Route, err error) {",
			"func (r newmanReplacer) RouteHomeFactory2(v func() (*route2.Route, error)) {",
			// buildInfoSingleton is the build method of infoSingleton.
			"func (m *newmanModules) buildInfoSingleton() (out *Info, err error) {",
			"func (m *newmanModules) buildInfoSingleton2() (*BuildInfo, error) {",
			"func (m *newmanModules) buildBuildInfoSingleton2() (out *BuildInfo, err error) {",
			"func (r newmanReplacer) BuildInfoSingleton2(v *BuildInfo) {",
			// A name that does not start with a letter.
			"func (m *newmanModules) module2FAFactory() (out *TwoFA, err error) {",
			"func (r newmanReplacer) Module2FAFactory(v func() (*TwoFA, error)) {",
			// Collections of types of the same name, or with none.
			"func (m *newmanModules) allRoute() (out newman.All[*route.Route], err error) {",
			"func (m *newmanModules) allRoute2() (out newman.All[*route2.Route], err error) {",
			"func (m *newmanModules) allType() (out newman.All[map[string]int], err error) {",
			"func (m *newmanModules) allType2() (out newman.All[func()], err error) {",
		}},
		{"scopelocals", "", []string{
			// Types named like variables of the generated code, where the
			// variable does not hide them: typeCheck compiles the result.
			"newman.Bind[*app](m.container, newman.ScopeSingleton, m.appSingleton)",
			"func (r newmanReplacer) VFactoryAsR(v func() (r, error)) {",
			"func (s *newmanScope) mScoped() (m, error) {",
			"func runApp(app func(*app, t, newman.All[r], err)) error {",
			// a0 and p7 are not variables of the method that collects them.
			"return newman.All[a0]{p0, p1}, nil",
			"return newman.All[p7]{p0}, nil",
		}},
		{"dotedges", "", []string{"func runApp(app func(*B, *C, *D, struct {"}},
		{"internalalias", "", []string{
			// The collection is written as the first parameter that needs it
			// does, with an alias: the generated file does not import the
			// internal package of its element, not even for the comment.
			"func (m *newmanModules) allPool() (out store.Pools, err error) {",
			"// allPool provides store.Pools (factory): every module of type *pg.Pool.",
			"return store.Pools{p0}, nil",
		}},
		{"auto", "", []string{
			"func (m *newmanModules) configService() (*ConfigService, error) {",
			"func (m *newmanModules) httpClient() (*HTTPClient, error) {",
			"func (m *newmanModules) usersService() (*UsersService, error) {",
			"func (s *newmanScope) requestService() (*RequestService, error) {",
			"func (s *newmanScope) usersController() (*UsersController, error) {",
			"func (s *newmanScope) usersControllerAsHandler() (Handler, error) {",
			"func (s *newmanScope) reportController() (*ReportController, error) {",
			"func (s *newmanScope) counterFactory() (out *Counter, err error) {",
		}},
		{"structs", "", []string{
			"func (s *newmanScope) usersController() (out *users.UsersController, err error) {",
			"return users.NewUsersController(p0, s.usersRepo, p1), nil",
			"return newHealthController(p0), nil",
		}},
		{"configrules", "", []string{
			"func (m *newmanModules) httpClient() (*HTTPClient, error) {",
			"newman.Bind[*HTTPClient](m.container, newman.ScopeSingleton, m.httpClient)",
			"newman.Bind[*UsersHandler](m.container, newman.ScopeFactory, m.usersHandler)",
			"func (m *newmanModules) usersHandler() (out *UsersHandler, err error) {",
			"func (r newmanReplacer) UsersHandler(v func() (*UsersHandler, error)) {",
		}},
		{"embedded", "", []string{
			// A parameter named like the struct gets another name.
			"func NewClient(client *http.Client) *Client {\n\treturn &Client{Client: client}",
			// The module named Close does not take the name close.
			"func (m *newmanModules) close2() (*Close, error) {",
		}},
		{"feature_names", "", []string{
			"func (m *newmanModules) orderHistoryCreateOrderUseCase()",
			"func (m *newmanModules) returnsRepositorySingletonAsStore()",
			"orderHistorySourceSingleton2Lazy",
		}},
		{"scopeclash", "", []string{
			// The second value takes the name input1, which the first one
			// has; the third is named like a module and the fourth like End.
			"func newmanBeginScope(input1 A, input1_2 B, input2 C, input3 D) *newmanScope {",
			"return NewTxScoped(s.input1), nil",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			dir := fixture(tt.fixture)
			res, err := generate(Config{Dir: dir, Patterns: []string{"./..."}, Output: tt.output})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			src := string(res.Source)
			if !strings.HasPrefix(src, "// Code generated by newman. DO NOT EDIT.\n\npackage ") {
				t.Errorf("missing header:\n%s", src)
			}
			all := src // with the constructors of struct modules
			for _, f := range res.Files {
				all += string(f.Source)
			}
			for _, w := range tt.want {
				if !strings.Contains(all, w) {
					t.Errorf("generated code misses %q:\n%s", w, all)
				}
			}
			abs, err := filepath.Abs(dir)
			if err != nil {
				t.Fatal(err)
			}
			warnings := res.Diagnostics.Format(abs)
			golden(t, tt.fixture, "newman_gen.go.golden", src)
			golden(t, tt.fixture, "warnings.golden", warnings)
			if len(res.Files) > 0 {
				var all strings.Builder
				for _, f := range res.Files {
					rel, _ := filepath.Rel(abs, f.Path)
					fmt.Fprintf(&all, "// %s\n%s\n", filepath.ToSlash(rel), f.Source)
				}
				golden(t, tt.fixture, "structs.golden", all.String())
			}
			prog := res.Program
			checkDescription(t, prog, src)
			desc, err := json.MarshalIndent(prog, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			golden(t, tt.fixture, "program.golden", strings.ReplaceAll(string(desc), abs+string(filepath.Separator), ""))
			if tt.output == "" && filepath.Base(res.Path) != DefaultFilename {
				t.Errorf("Path = %s", res.Path)
			}
			if tt.fixture == "noapp" && strings.Contains(src, "runApp") {
				t.Error("runApp must not be generated without NewmanApplication")
			}
			if w := warnings; tt.fixture == "noapp" && strings.Contains(w, "NM206") {
				t.Errorf("NM206 is no longer reported:\n%s", w)
			}
			if !strings.HasPrefix(tt.fixture, "scope") && tt.fixture != "structs" && tt.fixture != "auto" && tt.fixture != "embedded" && strings.Contains(src, "newmanScope") {
				t.Error("newmanScope must not be generated without NewmanScope or scoped modules")
			}
			if tt.fixture == "scopes" && strings.Contains(src, "ScopeScoped") {
				t.Error("the container must not hold scoped modules")
			}
			if tt.fixture == "args" && strings.Contains(src, "newman.Bind[*Report]") {
				t.Error("the container cannot build a module with arguments")
			}
			if tt.fixture == "collections" && (strings.Contains(src, "AllRoute") || strings.Contains(src, "allRoute func")) {
				t.Error("a collection is replaced through its modules")
			}
			if tt.fixture == "collections" {
				w := warnings
				for _, want := range []string{
					"main.go:59:35: newman: warning: newman.All[main.Plugin] is empty: no module provides main.Plugin",
					"warning: singleton main.NewSitemapSingleton depends on factory main.NewAdminRouteFactory through newman.All[main.Route]",
				} {
					if !strings.Contains(w, want) {
						t.Errorf("warnings miss %q:\n%s", want, w)
					}
				}
			}
			typeCheck(t, dir, res)
			if tt.fixture == "feature_names" {
				goWithGenerated(t, dir, res, "test")
			}
		})
	}
}

// TestOutputDirectoryWithoutPackage passes -out in a directory that holds
// none of the scanned packages.
func TestOutputDirectoryWithoutPackage(t *testing.T) {
	dir, err := filepath.Abs(fixture("ok"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = generate(Config{Dir: dir, Patterns: []string{"./..."}, Output: "nowhere/app_gen.go"})
	diags, ok := asDiags(err)
	if !ok || len(diags) != 1 || diags[0].Code != string(diag.OutputDirectory) {
		t.Fatalf("want one %s diagnostic, got %v", diag.OutputDirectory, err)
	}
}

func TestGenerateErrors(t *testing.T) {
	tests := []struct {
		fixture string
		want    []string
	}{
		{"cycle", []string{"c/c.go:9:6: newman: circular dependency detected", "-> *a.A (a.NewASingleton, singleton)"}},
		{"selfcycle", []string{"main.go:5:6: newman: circular dependency detected"}},
		{"missing", []string{"main.go:17:24: newman: no provider for main.Store"}},
		{"duplicate", []string{"main.go:5:6: newman: multiple providers for *main.DB", "main.NewDatabaseFactory at main.go:7:6"}},
		{"badsig", []string{"main.go:5:6: newman: constructor main.NewVariadicFactory must not be variadic"}},
		{"unexported", []string{
			"dep/dep.go:9:6: newman: constructor dep.newVisibleSingleton is unexported",
			// A parameter without a name is named by its position.
			"dep/dep.go:45:24: newman: parameter #0 of dep.NewIndexSingleton needs newman.All[dep.getter], which uses dep.getter",
			// Types without a name with unexported members.
			"dep/dep.go:49:6: newman: constructor dep.NewAnonFactory returns struct{f int}, which uses dep.f, unexported in package",
			"dep/dep.go:51:6: newman: constructor dep.NewDoerFactory returns interface{do()}, which uses dep.do, unexported in package",
		}},
		{"hidden", []string{
			// A variable of the generated code would hide each of these
			// types where the code needs it.
			"main.go:8:6: newman: type m has the name of a variable of the code generated by newman, which could not refer to the type; rename it",
			"main.go:13:6: newman: type out has the name of a variable",
			"main.go:23:6: newman: type p0 has the name of a variable",
			"main.go:29:6: newman: type s has the name of a variable",
			"main.go:38:6: newman: type v has the name of a variable",
		}},
		{"hidden2", []string{
			// The other variables: the results and the receiver s of a
			// collection, the results, a local and a parameter around the
			// provider of a value of the scope, and the receiver r.
			"main.go:8:6: newman: type err has the name of a variable",
			"main.go:18:6: newman: type s has the name of a variable",
			"main.go:30:6: newman: type out has the name of a variable",
			"main.go:32:6: newman: type p0 has the name of a variable",
			"main.go:34:6: newman: type a0 has the name of a variable",
			"main.go:56:6: newman: type r has the name of a variable",
		}},
		{"internalpkg", []string{
			// The golden file shows that cfg.NewConfigSingleton, internal
			// to the output package, is fine.
			"store/internal/pg/pg.go:8:6: newman: constructor pg.NewConnSingleton is declared in internal package github.com/keltam-labs/newman/gen/testdata/internalpkg/store/internal/pg, which package github.com/keltam-labs/newman/gen/testdata/internalpkg cannot import",
			"store/store.go:8:6: newman: constructor store.NewPoolSingleton returns *pg.Pool, which uses pg.Pool, of internal package github.com/keltam-labs/newman/gen/testdata/internalpkg/store/internal/pg, which package github.com/keltam-labs/newman/gen/testdata/internalpkg cannot import",
		}},
		{"unnamed", []string{
			"main.go:13:37: newman: parameters #0 and #1 of NewmanScope have the same type context.Context",
			"main.go:13:56: newman: parameter #2 of NewmanScope must not be newman.Provider[*main.T]",
		}},
		{"unnamedgraph", []string{
			"main.go:9:24: newman: NewmanApplication cannot depend on main.RequestID (parameter #0 of main.NewmanScope)",
		}},
		{"twoapps", []string{"NewmanApplication is declared in 2 packages", "declared at two/two.go:3:6"}},
		{"structsbad", []string{
			"a rule of newman.yaml makes main.MailService a struct module, but it is not a struct type (NM110)",
			"struct module main.PairService must not be generic (NM110)",
			"main.AliasService is an alias; a struct module is the struct type it names",
			"main.NewCartService is declared, but newman generates it as the constructor of the struct module main.CartService (NM111)",
			`invalid tag newman:"" on field pay of main.OrderService`,
			`invalid tag newman:"two words" on field other of main.OrderService`,
			"field all of main.ListService has type newman.All[*main.PayService], which receives every module of the type, named or not; remove its tag newman:\"x\" (NM112)",
			"method Init of struct module main.InitService must be Init() or Init() error; it is Init(n int) bool (NM113)",
			"main.UsersController matches 2 rules; a struct module must match one (NM602)",
			"//newman:inject is not allowed on struct module main.ShopController",
			"newman directives are only allowed on the struct types that a structs rule of newman.yaml makes modules; Plain is not one (NM203)",
		}},
		{"autobad", []string{
			"main.go:15:6: newman: //newman:eager on main.NewAuditService, whose lifetime is auto: it depends on context.Context (parameter ctx of main.NewmanScope), so it is scoped, which has no single value to build at start-up (NM205)",
			"path: main.NewAuditService -> main.NewUsersService -> main.NewRequestService -> main.NewmanScope",
			"main.go:20:24: newman: NewmanApplication cannot depend on context.Context (parameter ctx of main.NewmanScope), which is scoped",
			"path: NewmanApplication -> main.NewUsersService -> main.NewRequestService -> main.NewmanScope",
		}},
		{"configconflict", []string{
			"main.go:7:6: newman: main.NewHTTPClient matches 2 rules; a constructor must match one (NM602)",
			"main.go:12:6: newman: main.NewDBSingleton matches 2 rules; a constructor must match one (NM602)",
			"the convention New<Name>Singleton",
		}},
		{"configbad", []string{
			"newman.yaml:1:10: newman: unsupported version 2; this newman reads version: 1, a number (NM601)",
			`newman.yaml:3:12: newman: funcs "Make*Client" must start with New, like the name of every constructor (NM601)`,
			`newman.yaml:5:12: newman: funcs "New[Client" is not a valid pattern`,
			`newman.yaml:6:15: newman: unknown lifetime "forever"; it is auto, singleton, factory or scoped (NM601)`,
			"newman.yaml:7:5: newman: a rule needs funcs, the pattern of the names of its constructors",
			`newman.yaml:8:5: newman: unknown key "scope" in a rule; the keys are funcs, structs, packages, lifetime (NM601)`,
			`newman.yaml:10:15: newman: packages "a/.../b" must be an import path`,
		}},
		{"mainctor", []string{"tool/main.go:6:6: newman: constructor main.NewToolSingleton is declared in another main package"}},
		{"reserved", []string{"main.go:3:6: newman: newmanContainer is reserved"}},
		{"noapp", []string{"newman: no NewmanApplication or NewmanScope function found; declare one or pass -out"}},
		// The golden file shows that nothing says there is no
		// NewmanApplication, which //newman:eager warns about.
		{"eagerbadapp", []string{"main.go:10:6: newman: NewmanApplication must return nothing or error; it returns int"}},
		{"appinjectall", []string{
			"main.go:12:1: newman: //newman:inject all=n: parameter all has type newman.All[main.Route], which receives every module of the type, named or not",
		}},
		{"injecthints", []string{
			"main.go:19:20: newman: no default provider for *main.Queue, required by parameter #0 of main.NewJobFactory",
			"*main.Queue has named providers fast: name the parameter and choose one with //newman:inject <parameter>=<name>",
			"main.go:24:21: newman: no default provider for *main.Queue, required by parameter q (newman.Provider[*main.Queue]) of main.NewSinkFactory",
			"*main.Queue has named providers fast: choose one with //newman:inject q=<name>",
			"*main.Cache also has a default provider; remove c from //newman:inject to use it",
		}},
		{"appinject", []string{
			"main.go:12:1: newman: //newman:inject refers to parameter q; NewmanApplication has parameters a",
		}},
		{"providerreturn", []string{
			"main.go:7:6: newman: constructor main.NewTFactory must not return newman.Provider[*main.T]: newman creates providers",
			"return *main.T, and declare a parameter of type newman.Provider[*main.T] where it is needed",
		}},
		{"providergraph", []string{
			// A provider is still an edge: calling it from the constructor would recurse.
			"main.go:11:6: newman: circular dependency detected",
			"main.go:17:18: newman: no provider for *main.Missing, required by parameter missing (newman.Provider[*main.Missing]) of main.NewCFactory",
		}},
		{"namedgraph", []string{
			`main.go:15:6: newman: multiple providers for *main.DB named "replica"`,
			"main.go:19:24: newman: no default provider for *main.DB, required by parameter db of main.NewServiceFactory",
			"*main.DB has named providers replica: choose one with //newman:inject db=<name>",
			`main.go:22:23: newman: no provider for *main.Cache named "hot", required by parameter c of main.NewWorkerFactory`,
			"*main.Cache also has a default provider; remove c from //newman:inject to use it",
		}},
		{"scopegraph", []string{
			"main.go:20:24: newman: singleton main.NewCacheSingleton cannot depend on *main.Tx (main.NewTxScoped, scoped), which is scoped",
			"path: main.NewCacheSingleton -> main.NewRepoFactory -> main.NewTxScoped",
			"make it scoped too (New<Name>Scoped)",
			// Also through a provider.
			"main.go:25:23: newman: singleton main.NewPoolSingleton cannot depend on *main.Tx",
			"main.go:27:34: newman: NewmanApplication cannot depend on main.RequestID (parameter id of main.NewmanScope)",
			"resolve it inside a scope",
		}},
		{"scopesig", []string{
			"main.go:13:1: newman: newman directives are not allowed on NewmanScope",
			"main.go:14:6: newman: NewmanScope must return nothing; it returns int",
			"main.go:14:21: newman: parameters a and b of NewmanScope have the same type context.Context",
			"main.go:14:40: newman: parameter p of NewmanScope must not be newman.Provider[*main.T]",
		}},
		{"scopeother", []string{
			"other/other.go:5:6: newman: NewmanScope must be declared in package github.com/keltam-labs/newman/gen/testdata/scopeother, which receives the generated file",
		}},
		{"extrasig", []string{
			"main.go:13:1: newman: //newman:eager is only allowed on singletons; main.NewAFactory is a factory",
			"main.go:16:1: newman: //newman:eager takes no arguments",
			"main.go:19:1: newman: //newman:bind Missing: undefined: Missing",
			"main.go:22:1: newman: //newman:bind takes interface types; main.T is not an interface",
			"main.go:25:1: newman: //newman:bind Putter: main.NewESingleton returns main.T, which does not implement main.Putter",
			"missing method Put",
			"main.go:28:1: newman: //newman:bind Getter: main.NewFSingleton is already bound to main.Getter",
			"main.go:31:1: newman: //newman:arg is only allowed on factories; main.NewGSingleton is a singleton",
			"main.go:34:1: newman: //newman:arg refers to parameter y",
			"main.go:37:1: newman: main.NewIFactory has 4 //newman:arg parameters; at most 3 are allowed: group them in a struct",
			"main.go:41:1: newman: parameter x is in //newman:arg and in //newman:inject",
			"main.go:44:1: newman: //newman:arg and //newman:bind cannot be used together on main.NewKFactory",
			"main.go:48:6: newman: constructor main.NewLFactory must not return newman.All[main.T]",
			"main.go:50:1: newman: //newman:inject all=n: parameter all has type newman.All[main.T], which receives every module of the type",
			"main.go:53:6: newman: constructor main.NewNFactory must not return newman.Provider1[int, main.T]",
			"main.go:55:1: newman: //newman:eager is not allowed on NewmanApplication",
			"main.go:56:1: newman: //newman:bind is not allowed on NewmanApplication",
			"main.go:57:1: newman: //newman:arg is not allowed on NewmanApplication",
			"main.go:60:1: newman: //newman:bind Getter: main.NewOSingleton already returns main.Getter",
			"main.go:71:1: newman: parameter x appears twice in //newman:arg",
			"main.go:76:1: newman: //newman:bind Box: generic type without instantiation; write its type arguments, with no spaces",
			"main.go:79:1: newman: //newman:bind NewPFactory: NewPFactory is not a type",
			"main.go:84:1: newman: //newman:bind Getter: main.NewSSingleton returns main.S, which does not implement main.Getter",
			// Generated code could not declare a value of a constraint.
			"main.go:94:1: newman: //newman:bind comparable: comparable is a type constraint, which cannot be the type of a value",
			"main.go:97:1: newman: //newman:bind Number: main.Number is a type constraint, which cannot be the type of a value",
		}},
		{"extragraph", []string{
			"main.go:18:20: newman: parameter r of main.NewASingleton cannot receive *main.Report (main.NewReportFactory, factory): its constructor takes arguments (main.ID)",
			"declare it as newman.Provider1[main.ID, *main.Report] and call it with them",
			"main.go:22:20: newman: parameter r of main.NewBSingleton has type newman.Provider[*main.Report], but *main.Report (main.NewReportFactory, factory) takes arguments (main.ID)",
			"main.go:26:20: newman: parameter r of main.NewCSingleton has type newman.Provider1[string, *main.Report]",
			"main.go:30:20: newman: parameter c of main.NewDSingleton has type newman.Provider1[main.ID, *main.Clock], but *main.Clock (main.NewClockFactory, factory) takes no arguments",
			"main.go:34:20: newman: newman.All[*main.Report] cannot hold *main.Report (main.NewReportFactory, factory): its constructor takes arguments (main.ID)",
			"-> newman.All[main.Route] (every module of main.Route)",
			"hint: main.NewSQLStoreSingleton provides *main.SQLStore, which implements main.Store; add //newman:bind Store above it",
		}},
		{"directives", []string{
			"main.go:10:1: newman: unknown directive //newman:nmed; did you mean //newman:named?",
			`main.go:13:1: newman: invalid identifier "Bad!" in //newman:named`,
			`main.go:16:1: newman: "// newman:named spaced" is not a newman directive`,
			"main.go:19:1: newman: //newman:named must be in the doc comment of a function or a struct type, right above it",
			"main.go:23:1: newman: newman directives are only allowed on constructors",
			"main.go:26:1: newman: //newman:inject refers to parameter x; constructor main.NewEFactory has parameters a",
			`main.go:29:1: newman: malformed "broken" in //newman:inject`,
			"main.go:32:1: newman: //newman:named is not allowed on NewmanApplication",
			"main.go:48:1: newman: newman directives are not allowed on methods (NewGFactory)",
			"main.go:51:1: newman: //newman:named takes exactly one identifier: //newman:named <name>",
			`main.go:55:1: newman: duplicate //newman:named; a constructor provides a single module (already named "one")`,
			"main.go:58:1: newman: //newman:inject needs at least one <parameter>=<name> pair",
			"main.go:61:1: newman: parameter a appears twice in //newman:inject",
			"main.go:64:1: newman: //newman:bind needs at least one interface type: //newman:bind <Interface>",
			"main.go:67:1: newman: //newman:arg needs at least one parameter: //newman:arg <parameter>",
			"main.go:71:1: newman: duplicate //newman:eager",
			"main.go:74:1: newman: unknown directive //newman:frobnicate; the directives are //newman:named, //newman:inject, //newman:eager, //newman:bind, //newman:arg",
			// init and _ are not in the scope of the package.
			"main.go:79:1: newman: newman directives are only allowed on constructors (New<Name>Factory, New<Name>Singleton, New<Name>Scoped, or matched by a rule of newman.yaml) and on NewmanApplication; init is neither",
			"main.go:82:1: newman: newman directives are only allowed on constructors (New<Name>Factory, New<Name>Singleton, New<Name>Scoped, or matched by a rule of newman.yaml) and on NewmanApplication; _ is neither",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			dir, err := filepath.Abs(fixture(tt.fixture))
			if err != nil {
				t.Fatal(err)
			}
			_, err = generate(Config{Dir: dir, Patterns: []string{"./..."}})
			diags, ok := asDiags(err)
			if !ok {
				t.Fatalf("want diagnostics, got %v", err)
			}
			out := diags.Format(dir)
			golden(t, tt.fixture, "diagnostics.golden", out)
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("diagnostics miss %q:\n%s", w, out)
				}
			}
		})
	}
}

// TestGeneratedIdents checks that analysis.GeneratedIdents, the identifiers
// that user packages can use before the file exists and cannot declare, are
// exactly what generated code declares in the package.
func TestGeneratedIdents(t *testing.T) {
	declared := make(map[string]bool)
	// Between them, these declare everything: closers has newmanClose,
	// scopes has newmanScope and newmanBeginScope, and noapp newmanStart.
	for _, name := range []string{"ok", "closers", "scopes", "noapp"} {
		output := ""
		if name == "noapp" {
			output = "app_gen.go"
		}
		res, err := generate(Config{Dir: fixture(name), Patterns: []string{"./..."}, Output: output})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		file, err := parser.ParseFile(token.NewFileSet(), res.Path, res.Source, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, decl := range file.Decls {
			switch decl := decl.(type) {
			case *ast.FuncDecl:
				if decl.Recv == nil {
					declared[decl.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range decl.Specs {
					switch spec := spec.(type) {
					case *ast.TypeSpec:
						declared[spec.Name.Name] = true
					case *ast.ValueSpec:
						for _, id := range spec.Names {
							declared[id.Name] = true
						}
					}
				}
			}
		}
	}
	got := slices.Sorted(maps.Keys(declared))
	want := slices.Sorted(slices.Values(analysis.GeneratedIdents))
	if !slices.Equal(got, want) {
		t.Errorf("generated code declares %v; analysis.GeneratedIdents is %v", got, want)
	}
}

// TestFixturesRun runs fixtures with their generated file overlaid: each
// main exercises the generated code and prints what happened.
func TestFixturesRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	for _, tt := range []struct {
		fixture string
		want    string
		check   func(t *testing.T, res *Result) // optional checks of the source
	}{
		{
			// What runApp and newmanClose closed.
			fixture: "closers",
			want: `closed: [cache repo db]
error: newman: closing main.NewDBSingleton: db already closed true
config kept: true users rebuilt: true
second close: newman: closing main.NewDBSingleton: db already closed [db]
`,
			check: func(t *testing.T, res *Result) {
				for _, unwanted := range []string{"configSingletonLazy.Reset", "oddSingletonLazy.Reset", "counterSingletonLazy.Reset", "Session"} {
					if strings.Contains(src(res, "func (m *newmanModules) close()"), unwanted) {
						t.Errorf("close must not touch %s:\n%s", unwanted, res.Source)
					}
				}
			},
		},
		{
			// Replaces a singleton that was already built and a factory
			// that another factory inlines, then checks runApp, the
			// dependents and the cleanup. A singleton that took the
			// replaced one from a provider is a dependent too: the fake
			// must not reach the next test through it.
			fixture: "replace",
			want: `real: new db; app: c=real a/real db svc=real a pool=real db; close real db
replace: new db; close real db
run twice: app: c=fake a/fake db svc=fake a pool=fake db; app: c=fake a/fake db svc=fake a pool=fake db
end: 
restored: new db; app: c=real a/real db svc=real a pool=real db; close real db
`,
		},
		{
			// Begins scopes and checks what they share, what End closes and
			// with which result, a construction error and a replaced scoped
			// module.
			fixture: "scopes",
			want: `app: new db; app
request a: begin a; same tx: true, same service: true, id: a; audit a; commit a; end: <nil>; end again: <nil>
request b fails: begin b; audit b; rollback b; end: handler failed
newman: closing main.NewTxScoped: rollback failed
request bad: resolve: newman: main.NewTxScoped: no tx; end: newman: main.NewTxScoped: no tx
unused scope: end: <nil>
replaced tx: fake tx; tx: fake; audit d; commit fake; end: <nil>
restored: begin e; commit e; end: <nil>
`,
		},
		{
			fixture: "eager",
			want: `run: new config; new db; new metrics; app; close db; err: <nil>
db fails: err: newman: main.NewDBSingleton: unreachable
`,
		},
		{
			// The bound modules share the singleton, closed once; each can
			// be replaced on its own, also for a provider.
			fixture: "bind",
			want: `run: new sql; new mem; app: sql:a mem:b 1 same: true; close sql
container: new sql; new mem; sql:x mem:y singleton factory
replaced: new mem; fake:a 99 report 99 sql:z
restored: new mem; sql:a; close sql
`,
		},
		{
			fixture: "args",
			want: `run: new db; app: db/ana@eu#1 db/bob@us#2 Dear Ana; error: newman: main.NewReportFactory: no user
container: db/cy@ap#4 Dear Cy has report: false
replaced: fake/dan@eu#0
restored: db/eve@eu#5
`,
		},
		{
			fixture: "scopeextras",
			want: `steps: tx a, audit of tx a; report page 2 of tx a; same tx: true
end: <nil>
`,
		},
		{
			// Init and Close promoted from an embedded module are not
			// called again: once each, for the embedded module.
			fixture: "embedded",
			want:    "[init base 1 init audit app shares base: true close audit close base] <nil>\n",
		},
		{
			fixture: "collections",
			want: `run: new home; new users; app: / /admin#1 /health /users /admin#2; plugins: 0 nil: true
container: 4 routes, last /users
replaced: / /fake /health /users /fake
`,
		},
	} {
		t.Run(tt.fixture, func(t *testing.T) {
			t.Parallel()
			dir, err := filepath.Abs(fixture(tt.fixture))
			if err != nil {
				t.Fatal(err)
			}
			res, err := generate(Config{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if tt.check != nil {
				tt.check(t, res)
			}
			if out := goWithGenerated(t, dir, res, "run"); out != tt.want {
				t.Errorf("output:\n%s\nwant:\n%s", out, tt.want)
			}
		})
	}
}

// goWithGenerated runs a Go subcommand with the generated files overlaid.
func goWithGenerated(t *testing.T, dir string, res *Result, subcommand string) string {
	t.Helper()
	tmp := t.TempDir()
	gen := filepath.Join(tmp, DefaultFilename)
	if err := os.WriteFile(gen, res.Source, 0o644); err != nil {
		t.Fatal(err)
	}
	replace := map[string]string{res.Path: gen}
	for i, f := range res.Files {
		if f.Source == nil {
			continue
		}
		p := filepath.Join(tmp, fmt.Sprintf("structs%d.go", i))
		if err := os.WriteFile(p, f.Source, 0o644); err != nil {
			t.Fatal(err)
		}
		replace[f.Path] = p
	}
	overlay, _ := json.Marshal(map[string]map[string]string{"Replace": replace})
	ov := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(ov, overlay, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", subcommand, "-overlay", ov, ".")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go %s: %v\n%s", subcommand, err, out)
	}
	return string(out)
}

// src returns the generated function that starts with header.
func src(res *Result, header string) string {
	s := string(res.Source)
	i := strings.Index(s, header)
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], "\n}\n")
	return s[i : i+j]
}

// TestOutputOtherPackage passes -out in a scanned package that does not
// declare NewmanApplication: runApp could not be called.
func TestOutputOtherPackage(t *testing.T) {
	_, err := generate(Config{Dir: fixture("structs"), Patterns: []string{"./..."}, Output: filepath.Join("users", "app_gen.go")})
	diags, ok := asDiags(err)
	if !ok || diags[0].Code != string(diag.OutputPackage) || !strings.Contains(diags.Format(""), "runApp must be generated in package github.com/keltam-labs/newman/gen/testdata/structs") {
		t.Fatalf("err = %v", err)
	}
}

// TestVerify checks that the generated code is type-checked with the user's
// code: a wrong call of runApp is a compile error, reported before writing.
func TestVerify(t *testing.T) {
	_, err := generate(Config{Dir: fixture("badcall"), Patterns: []string{"./..."}})
	diags, ok := asDiags(err)
	diags = slices.DeleteFunc(diags, func(d Diagnostic) bool { return !d.IsError() })
	if !ok || len(diags) != 2 {
		t.Fatalf("err = %v", err)
	}
	for i, line := range []int{14, 15} {
		if d := diags[i]; d.Code != string(diag.CompileError) || filepath.Base(d.File) != "main.go" || d.Line != line {
			t.Errorf("diagnostic %d: %v", i, d)
		}
	}
}

func TestOutputOutsideScannedPackages(t *testing.T) {
	_, err := generate(Config{Dir: fixture("ok"), Output: filepath.Join(os.TempDir(), "x.go")})
	diags, ok := asDiags(err)
	if !ok || !strings.Contains(diags.Format(""), "does not contain any of the scanned packages") {
		t.Fatalf("err = %v", err)
	}
}

// TestExamplesUpToDate regenerates the examples and the benchmark graph and
// compares the result with the committed newman_gen.go files. Run with
// -update to rewrite them.
func TestExamplesUpToDate(t *testing.T) {
	for _, ex := range []string{"examples/basic", "examples/multipkg", "examples/structs", "bench/app", "bench/scope"} {
		t.Run(ex, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join("..", filepath.FromSlash(ex))
			res, err := generate(Config{Dir: dir, Patterns: []string{"./..."}})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if *update {
				if err := res.Write(); err != nil {
					t.Fatal(err)
				}
				return
			}
			got, err := os.ReadFile(res.Path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, res.Source) {
				t.Errorf("%s is stale; run go generate ./examples/... ./bench/app ./bench/scope or go test ./gen -update", res.Path)
			}
			for _, f := range res.Files {
				got, err := os.ReadFile(f.Path)
				if err != nil || !bytes.Equal(got, f.Source) {
					t.Errorf("%s is stale; run go generate ./examples/... or go test ./gen -update", f.Path)
				}
			}
		})
	}
}

// checkDescription checks that what Describe says generated code declares is
// in src: the methods, the fields of the scope and the replacers.
func checkDescription(t *testing.T, prog *Program, src string) {
	t.Helper()
	for _, m := range prog.Modules {
		// A module with arguments takes them, as a0, a1...
		params := "()"
		if len(m.Args) > 0 {
			params = "(a0 "
		}
		var want string
		switch {
		case m.Field != "":
			want = "\t" + m.Field + " "
		case m.InScope:
			want = "func (s *newmanScope) " + m.Method + params
		default:
			want = "func (m *newmanModules) " + m.Method + params
		}
		if m.Method == "" && m.Field == "" || !strings.Contains(src, want) {
			t.Errorf("module %d (%s): generated code has no %q", m.ID, m.Type, want)
		}
		if m.Replacer != "" && !strings.Contains(src, "func (r newmanReplacer) "+m.Replacer+"(") {
			t.Errorf("module %d (%s): generated code has no replacer %s", m.ID, m.Type, m.Replacer)
		}
		for _, d := range m.Dependencies {
			if d.Module != nil && *d.Module >= m.ID {
				t.Errorf("module %d (%s) depends on module %d, which comes later", m.ID, m.Type, *d.Module)
			}
		}
	}
}

// TestWriteKeepsUnchangedFiles checks that Write leaves a file that holds its
// source as it is, replaces the others whole and leaves no temporary files.
func TestWriteKeepsUnchangedFiles(t *testing.T) {
	dir := t.TempDir()
	same, changed := filepath.Join(dir, "same.go"), filepath.Join(dir, "changed.go")
	old := time.Now().Add(-time.Hour)
	for _, p := range []string{same, changed} {
		if err := os.WriteFile(p, []byte("package p\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	res := &Result{Path: changed, Source: []byte("package p // new\n"), Files: []File{{Path: same, Source: []byte("package p\n")}}}
	if err := res.Write(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(same); err != nil || !st.ModTime().Equal(old) {
		t.Errorf("unchanged file was rewritten: %v %v", st.ModTime(), err)
	}
	if got, _ := os.ReadFile(changed); string(got) != "package p // new\n" {
		t.Errorf("changed file: %q", got)
	}
	if st, _ := os.Stat(changed); st.Mode().Perm() != 0o644 {
		t.Errorf("mode %v", st.Mode())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Errorf("files left: %v", entries)
	}
}

// TestScopeWithoutApplication checks a program whose entry point is not
// NewmanApplication: the file goes next to NewmanScope, with newmanStart and
// newmanClose for that entry point to call.
func TestScopeWithoutApplication(t *testing.T) {
	dir := fixture("scopelib")
	res, err := generate(Config{Dir: dir, Patterns: []string{"./..."}})
	if err != nil {
		t.Fatal(err)
	}
	abs, _ := filepath.Abs(dir)
	if res.Path != filepath.Join(abs, DefaultFilename) {
		t.Errorf("Path = %s", res.Path)
	}
	src := string(res.Source)
	for _, want := range []string{"package scopelib", "func newmanStart() error", "if _, err := m.poolSingleton(); err != nil",
		"func newmanClose() error", "func newmanBeginScope("} {
		if !strings.Contains(src, want) {
			t.Errorf("missing %q:\n%s", want, src)
		}
	}
	if strings.Contains(src, "runApp") || len(res.Diagnostics) > 0 { // not even in a comment
		t.Errorf("runApp or diagnostics: %v\n%s", res.Diagnostics, src)
	}
	if p := res.Program; p.Start != "newmanStart" || p.Close != "newmanClose" || p.Application != nil {
		t.Errorf("Program: start %q, close %q", p.Start, p.Close)
	}
	typeCheck(t, dir, res)
}

// TestOverlay checks that newman reads the Overlay as if it were on disk: a
// file that another generator has not written yet, and a stale newman_gen.go
// that does not compile, which it leaves out.
func TestOverlay(t *testing.T) {
	dir, _ := filepath.Abs(fixture("ok"))
	overlay := map[string][]byte{
		filepath.Join(dir, "extra_gen.go"):  []byte("package main\n\ntype Extra struct{}\n\nfunc NewExtraSingleton() *Extra { return &Extra{} }\n"),
		filepath.Join(dir, DefaultFilename): []byte("// Code generated by newman. DO NOT EDIT.\n\npackage main\n\nfunc broken( {\n"),
	}
	res, err := generate(Config{Dir: dir, Patterns: []string{"./..."}, Overlay: overlay})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(res.Source), "NewExtraSingleton") {
		t.Errorf("the module of the overlay is missing:\n%s", res.Source)
	}
	next := res.Overlay()
	if !bytes.Equal(next[res.Path], res.Source) {
		t.Error("Overlay does not hold newman_gen.go")
	}
}

// TestNoVerify checks that NoVerify skips compiling, so a call that does not
// compile is found by whoever compiles after, and that a cancelled context
// is an error rather than diagnostics.
func TestNoVerify(t *testing.T) {
	res, err := Run(context.Background(), Config{Dir: fixture("badcall"), Patterns: []string{"./..."}, NoVerify: true})
	if err != nil || !res.OK() || res.Program == nil {
		t.Fatalf("NoVerify: %v %v", err, res.Diagnostics)
	}
	bad, err := Run(context.Background(), Config{Dir: fixture("cycle"), Patterns: []string{"./..."}})
	if err != nil || bad.OK() {
		t.Fatalf("cycle: %v", err)
	}
	if _, err := bad.Check(); err == nil || bad.Write() == nil || bad.WriteDOT(io.Discard) == nil {
		t.Error("a Result with errors must not write nor check")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, Config{Dir: fixture("ok")}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

// TestResultOverlay checks that a file newman no longer generates is in the
// overlay with only its package clause, which removes its declarations.
func TestResultOverlay(t *testing.T) {
	old := filepath.Join(t.TempDir(), "newman_structs_gen.go")
	if err := os.WriteFile(old, []byte("// Code generated by newman. DO NOT EDIT.\n\npackage users\n\nfunc NewX() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := &Result{Path: "/x/newman_gen.go", Source: []byte("package x\n"), Files: []File{{Path: old}}}
	if got := string(r.Overlay()[old]); got != "package users\n" {
		t.Errorf("removed file: %q", got)
	}
}
