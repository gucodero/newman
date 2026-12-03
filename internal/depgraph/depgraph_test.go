package depgraph

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/newman/internal/analysis"
	"github.com/gucodero/newman/internal/diag"
)

func load(t *testing.T, name string) *analysis.Program {
	t.Helper()
	prog, diags, err := analysis.Load(analysis.Config{
		Dir:      filepath.Join("..", "generator", "testdata", name),
		Patterns: []string{"./..."},
	})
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
		t.Errorf("warnings = %v", w)
	}
}

func TestWriteDOT(t *testing.T) {
	g, diags := build(t, "ok")
	if g == nil {
		t.Fatalf("Build failed:\n%s", diags)
	}
	var buf bytes.Buffer
	if err := g.WriteDOT(&buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"digraph", "NewmanApplication", `store.Store\nstore.NewStoreSingleton (singleton)`, "->"} {
		if !strings.Contains(out, want) {
			t.Errorf("DOT output misses %q:\n%s", want, out)
		}
	}
}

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
