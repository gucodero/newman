package depgraph

import (
	"bytes"
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/config"
	"github.com/keltam-labs/newman/internal/diag"
)

func load(t *testing.T, name string) *analysis.Program {
	t.Helper()
	dir := filepath.Join("..", "..", "gen", "testdata", name)
	conf, diags, err := config.Load(dir)
	if err != nil || diags.HasErrors() {
		t.Fatalf("config.Load(%s): %v\n%s", name, err, diags)
	}
	var rules []*config.Rule
	if conf != nil {
		rules = conf.Rules
	}
	prog, diags, err := analysis.Load(analysis.Config{Dir: dir, Patterns: []string{"./..."}, Rules: rules})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load(%s): %v\n%s", name, err, diags)
	}
	return prog
}

func build(t *testing.T, name string) (*Graph, diag.List) {
	t.Helper()
	return Build(load(t, name))
}

func TestOrderPutsDependenciesFirst(t *testing.T) {
	g, diags := build(t, "ok")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	index := map[string]int{}
	for i, p := range g.Order {
		index[p.Name()] = i
	}
	for p, deps := range g.Deps {
		for _, d := range deps {
			if index[d.Name()] > index[p.Name()] {
				t.Errorf("%s comes before its dependency %s", p.Name(), d.Name())
			}
		}
	}
	if len(g.AppDeps) != 1 || g.AppDeps[0].Name() != "main.NewGreeterFactory" {
		t.Errorf("AppDeps = %v", g.AppDeps)
	}
}

func TestCycleAcrossPackages(t *testing.T) {
	g, diags := build(t, "cycle")
	if g != nil {
		t.Fatal("expected failure")
	}
	errs := diags.Errors()
	if len(errs) != 1 {
		t.Fatalf("want exactly one cycle diagnostic, got:\n%s", diags)
	}
	d := errs[0]
	if d.Message != "circular dependency detected" {
		t.Errorf("message = %q", d.Message)
	}
	path := strings.Join(d.Details, "\n")
	for _, want := range []string{"*a.A (a.NewASingleton", "*b.B (b.NewBFactory", "*c.C (c.NewCSingleton", "c.Pinger (main.NewPingerFactory"} {
		if !strings.Contains(path, want) {
			t.Errorf("cycle path misses %q:\n%s", want, path)
		}
	}
	if !strings.HasPrefix(d.Details[0], "   ") || !strings.HasPrefix(d.Details[len(d.Details)-1], "-> ") {
		t.Errorf("unexpected cycle layout:\n%s", path)
	}
	// The path is closed: it starts and ends with the same module.
	first := strings.TrimSpace(d.Details[0])
	last := strings.TrimPrefix(d.Details[len(d.Details)-1], "-> ")
	if first != last {
		t.Errorf("cycle is not closed: %q vs %q", first, last)
	}
}

func TestSelfCycle(t *testing.T) {
	_, diags := build(t, "selfcycle")
	out := diags.Error()
	if !strings.Contains(out, "circular dependency detected") || strings.Count(out, "*main.Node") != 2 {
		t.Errorf("unexpected diagnostics:\n%s", out)
	}
}

func TestMissingWithHints(t *testing.T) {
	_, diags := build(t, "missing")
	out := diags.Error()
	for _, want := range []string{
		"no provider for main.Store, required by parameter s of main.NewServiceFactory",
		"*main.SQLStore, which implements main.Store",
		"no provider for *main.Config, required by parameter c of main.NewServiceFactory",
		"main.NewConfigSingleton provides main.Config; did you mean that type?",
		"no provider for int, required by parameter #1 of NewmanApplication",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestDuplicateProviders(t *testing.T) {
	_, diags := build(t, "duplicate")
	out := diags.Error()
	if !strings.Contains(out, "multiple providers for *main.DB") ||
		!strings.Contains(out, "main.NewDBSingleton") || !strings.Contains(out, "main.NewDatabaseFactory") {
		t.Errorf("unexpected diagnostics:\n%s", out)
	}
}

func TestCaptiveDependencyWarning(t *testing.T) {
	g, diags := build(t, "captive")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	w := diags.Warnings()
	if len(w) != 1 || !strings.Contains(w[0].Message, "singleton main.NewCacheSingleton depends on factory main.NewRequestFactory") {
		t.Fatalf("warnings = %v", w)
	}
	if !strings.Contains(strings.Join(w[0].Details, "\n"), "newman.Provider[*main.Request]") {
		t.Errorf("the warning must suggest newman.Provider: %v", w[0].Details)
	}
}

// TestProviders checks that a newman.Provider[T] parameter depends on T, with
// a dashed edge, and that a singleton receiving a provider of a factory is not
// a captive dependency.
func TestProviders(t *testing.T) {
	g, diags := build(t, "providers")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	if w := diags.Warnings(); len(w) != 0 {
		t.Errorf("providers must not be captive dependencies: %v", w)
	}
	for p, deps := range g.Deps {
		if p.Func.Name() != "NewServerSingleton" {
			continue
		}
		var got []string
		for _, d := range deps {
			got = append(got, d.Name())
		}
		if want := "main.NewRequestFactory main.NewAdminRequestFactory main.NewConfigSingleton"; strings.Join(got, " ") != want {
			t.Errorf("NewServerSingleton deps = %v, want %s", got, want)
		}
	}
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "style=\"dashed\"") {
		t.Errorf("provider edges must be dashed in DOT:\n%s", buf.String())
	}
}

// TestScopes checks which modules need a scope and how they are drawn.
func TestScopes(t *testing.T) {
	g, diags := build(t, "scopes")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	if w := diags.Warnings(); len(w) != 0 {
		t.Errorf("modules of a scope must not be captive dependencies: %v", w)
	}
	var in []string
	for _, p := range g.Order {
		if g.InScope[p] {
			in = append(in, p.Describe())
		}
	}
	sort.Strings(in)
	want := "*main.Audit (main.NewAuditScoped, scoped)|*main.Handler (main.NewHandlerFactory, factory)|*main.Repo (main.NewRepoFactory, factory)|" +
		"*main.Service (main.NewServiceScoped, scoped)|*main.Tx (main.NewTxScoped, scoped)|" +
		"context.Context (parameter ctx of main.NewmanScope)|main.RequestID (parameter id of main.NewmanScope)"
	if got := strings.Join(in, "|"); got != want {
		t.Errorf("in scope:\n%s\nwant:\n%s", got, want)
	}
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{`style="rounded"`, `shape="oval"`, `parameter ctx of main.NewmanScope`} {
		if !strings.Contains(buf.String(), w) {
			t.Errorf("DOT misses %s:\n%s", w, buf.String())
		}
	}
}

func TestScopeErrors(t *testing.T) {
	g, diags := build(t, "scopegraph")
	if g != nil {
		t.Fatal("Build must fail")
	}
	out := diags.Error()
	for _, w := range []string{
		"singleton main.NewCacheSingleton cannot depend on *main.Tx (main.NewTxScoped, scoped)",
		"path: main.NewCacheSingleton -> main.NewRepoFactory -> main.NewTxScoped",
		"singleton main.NewPoolSingleton cannot depend on *main.Tx",
		"NewmanApplication cannot depend on main.RequestID (parameter id of main.NewmanScope)",
		// A collection with a scoped module needs a scope.
		`singleton main.NewPipelineSingleton cannot depend on main.Step named "tx" (main.NewTxStepScoped, scoped, //newman:bind)`,
		"path: main.NewPipelineSingleton -> newman.All -> main.NewTxStepScoped",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("diagnostics miss %q:\n%s", w, out)
		}
	}
}

// TestWriteDOT checks the whole output for a graph whose first module,
// vertex 0, is a dependency: the modules in the order of the program, then
// the edges.
func TestWriteDOT(t *testing.T) {
	g, diags := build(t, "bind")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	const want = `strict digraph {
	rankdir="LR";

	"-1" [ label="NewmanApplication", shape="doubleoctagon" ];
	"0" [ label="*main.DB\nmain.NewDBSingleton (singleton)", shape="box", style="bold" ];
	"1" [ label="main.fixed\nmain.NewFixedFactory (factory)", shape="box", style="dashed" ];
	"2" [ label="main.Clock\n//newman:bind on main.NewFixedFactory (factory)", shape="box", style="dashed" ];
	"3" [ label="main.MemStore named \"cache\"\nmain.NewMemStoreFactory (factory)", shape="box", style="dashed" ];
	"4" [ label="main.Store named \"cache\"\n//newman:bind on main.NewMemStoreFactory (factory)", shape="box", style="dashed" ];
	"5" [ label="*main.Report\nmain.NewReportSingleton (singleton)", shape="box", style="bold" ];
	"6" [ label="*main.SQLStore\nmain.NewSQLStoreSingleton (singleton)", shape="box", style="bold" ];
	"7" [ label="main.Store\n//newman:bind on main.NewSQLStoreSingleton (singleton)", shape="box", style="bold" ];
	"8" [ label="io.Closer\n//newman:bind on main.NewSQLStoreSingleton (singleton)", shape="box", style="bold" ];
	"9" [ label="*main.Service\nmain.NewServiceFactory (factory)", shape="box", style="dashed" ];

	"-1" -> "6";
	"-1" -> "8";
	"-1" -> "9";
	"2" -> "1" [ label="bind", style="dotted" ];
	"4" -> "3" [ label="bind", style="dotted" ];
	"5" -> "2" [ label="Provider", style="dashed" ];
	"6" -> "0";
	"7" -> "6" [ label="bind", style="dotted" ];
	"8" -> "6" [ label="bind", style="dotted" ];
	"9" -> "2";
	"9" -> "4";
	"9" -> "7";
}
`
	for i := 0; i < 3; i++ {
		var buf bytes.Buffer
		if err := g.WriteDOT(&buf); err != nil {
			t.Fatal(err)
		}
		if got := buf.String(); got != want {
			t.Fatalf("DOT output, call %d:\n%s\nwant:\n%s", i, got, want)
		}
	}
}

// TestWriteDOTEdges checks that the texts of a label are escaped and that a
// module received both directly and through a provider is a direct
// dependency, whatever the order of the parameters.
func TestWriteDOTEdges(t *testing.T) {
	g, diags := build(t, "dotedges")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	const want = `strict digraph {
	rankdir="LR";

	"-1" [ label="NewmanApplication", shape="doubleoctagon" ];
	"0" [ label="*main.A\nmain.NewASingleton (singleton)", shape="box", style="bold" ];
	"1" [ label="*main.B\nmain.NewBFactory (factory)", shape="box", style="dashed" ];
	"2" [ label="*main.C\nmain.NewCFactory (factory)", shape="box", style="dashed" ];
	"3" [ label="*main.D\nmain.NewDFactory (factory)", shape="box", style="dashed" ];
	"4" [ label="struct{Port int \"json:\\\"port\\\"\"}\nmain.NewSettingsSingleton (singleton)", shape="box", style="bold" ];

	"-1" -> "1";
	"-1" -> "2";
	"-1" -> "3";
	"-1" -> "4";
	"1" -> "0";
	"2" -> "0";
	"3" -> "0" [ label="Provider", style="dashed" ];
}
`
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != want {
		t.Errorf("DOT output:\n%s\nwant:\n%s", got, want)
	}
}

// TestWriteDOTScope checks how the values of NewmanScope are drawn, with and
// without a name, and that writing fails with the error of the writer.
func TestWriteDOTScope(t *testing.T) {
	g, diags := build(t, "scopenames")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`[ label="main.Token\nparameter #0 of main.NewmanScope", shape="oval" ]`,
		`[ label="main.Mode\nparameter m of main.NewmanScope", shape="oval" ]`,
	} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("DOT output misses %q:\n%s", want, buf.String())
		}
	}
	failed := errors.New("disk full")
	if err := g.WriteDOT(failingWriter{failed}); !errors.Is(err, failed) {
		t.Errorf("WriteDOT = %v, want the error of the writer", err)
	}
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

func TestCanonicalCycle(t *testing.T) {
	a := canonicalCycle([]int{3, 1, 2, 3})
	b := canonicalCycle([]int{1, 2, 3, 1})
	c := canonicalCycle([]int{2, 3, 1, 2})
	if a != b || b != c {
		t.Errorf("rotations differ: %q %q %q", a, b, c)
	}
	if canonicalCycle([]int{1, 3, 2, 1}) == a {
		t.Error("different direction must give a different key")
	}
}

// TestExtras checks the modules added by //newman:bind and newman.All, the
// edges of //newman:arg and how they are drawn.
func TestExtras(t *testing.T) {
	var got []string
	dots := ""
	for _, fixture := range []string{"bind", "args", "collections"} {
		g, diags := build(t, fixture)
		if g == nil {
			t.Fatalf("Build(%s) failed:\n%s", fixture, diags)
		}
		for _, p := range g.Order {
			if p.Kind() == analysis.KindConstructor && !p.TakesArgs() {
				continue
			}
			var deps []string
			for _, d := range g.Deps[p] {
				if d == nil {
					deps = append(deps, "arg")
					continue
				}
				deps = append(deps, d.KeyString())
			}
			got = append(got, p.Describe()+": "+strings.Join(deps, ", "))
		}
		var buf bytes.Buffer
		if err := g.WriteDOT(&buf); err != nil {
			t.Fatal(err)
		}
		dots += buf.String()
	}
	want := []string{
		"main.Store (main.NewSQLStoreSingleton, singleton, //newman:bind): *main.SQLStore",
		`main.Store named "cache" (main.NewMemStoreFactory, factory, //newman:bind): main.MemStore named "cache"`,
		"main.Clock (main.NewFixedFactory, factory, //newman:bind): main.fixed",
		`main.Route named "health" (main.NewHealthSingleton, singleton, //newman:bind): *main.Health named "health"`,
		"io.Closer (main.NewSQLStoreSingleton, singleton, //newman:bind): *main.SQLStore",
		"*main.Report (main.NewReportFactory, factory): *main.DB, arg, *main.Clock, arg",
		`main.Greeting named "formal" (main.NewFormalGreetingFactory, factory): arg`,
		// The default module first, then the named ones by identifier.
		`newman.All[main.Route] (every module of main.Route): main.Route, main.Route named "admin", main.Route named "health", main.Route named "users"`,
		"newman.All[main.Plugin] (every module of main.Plugin): ",
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("modules:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, w := range []string{`label="bind"`, `style="dotted"`, `shape="box3d"`, `every module of main.Route`, `//newman:bind on main.NewSQLStoreSingleton (singleton)`} {
		if !strings.Contains(dots, w) {
			t.Errorf("DOT misses %s", w)
		}
	}
}

func TestExtraErrors(t *testing.T) {
	g, diags := build(t, "extragraph")
	if g != nil {
		t.Fatal("Build must fail")
	}
	out := diags.Error()
	for _, w := range []string{
		"parameter r of main.NewASingleton cannot receive *main.Report",
		"declare it as newman.Provider1[main.ID, *main.Report] and call it with them",
		"has type newman.Provider[*main.Report], but *main.Report (main.NewReportFactory, factory) takes arguments (main.ID)",
		"takes no arguments",
		"newman.All[*main.Report] cannot hold",
		"circular dependency detected",
		"add //newman:bind Store above it",
		"no provider for any, required by parameter x of main.NewGSingleton",
	} {
		if !strings.Contains(out, w) {
			t.Errorf("diagnostics miss %q:\n%s", w, out)
		}
	}
	if strings.Contains(out, "newman.All provides") {
		t.Errorf("a collection is hinted as a constructor to bind:\n%s", out)
	}
}

// TestCycleReportedOnce checks that a cycle reachable through two parallel
// edges (a constructor taking the same type twice) is reported only once.
func TestCycleReportedOnce(t *testing.T) {
	g, diags := build(t, "cycledup")
	if g != nil {
		t.Fatal("expected failure")
	}
	errs := diags.Errors()
	if len(errs) != 1 {
		t.Fatalf("want exactly one error diagnostic, got %d:\n%s", len(errs), diags)
	}
	if errs[0].Message != "circular dependency detected" {
		t.Errorf("message = %q", errs[0].Message)
	}
	if n := strings.Count(diags.Error(), "circular dependency detected"); n != 1 {
		t.Errorf("the cycle is reported %d times, want 1:\n%s", n, diags)
	}
}

// TestWriteDOTAuto checks that the DOT shows the lifetime that Build inferred
// for an auto module, which becomes scoped when it depends on the scope.
func TestWriteDOTAuto(t *testing.T) {
	g, diags := build(t, "auto")
	if g == nil {
		t.Fatalf("Build:\n%s", diags)
	}
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	dot := buf.String()
	for _, want := range []string{
		`main.NewRequestService (scoped)", shape="box", style="rounded"`,
		`main.NewConfigService (singleton)", shape="box", style="bold"`,
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("DOT misses %s:\n%s", want, dot)
		}
	}
}
