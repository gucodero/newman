package codegen

import (
	"bytes"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/newman/internal/analysis"
	"github.com/gucodero/newman/internal/depgraph"
)

func generate(t *testing.T, fixture string) []byte {
	t.Helper()
	prog, diags, err := analysis.Load(analysis.Config{
		Dir:      filepath.Join("..", "generator", "testdata", fixture),
		Patterns: []string{"./..."},
	})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	g, diags := depgraph.Build(prog)
	if g == nil {
		t.Fatalf("Build:\n%s", diags)
	}
	src, err := Generate(g, prog.Application.Package.Types)
	if err != nil {
		t.Fatalf("Generate: %v\n%s", err, src)
	}
	return src
}

func TestGenerateIsDeterministicAndValid(t *testing.T) {
	a := generate(t, "ok")
	b := generate(t, "ok")
	if !bytes.Equal(a, b) {
		t.Fatal("two runs produced different code")
	}
	if _, err := parser.ParseFile(token.NewFileSet(), "newman_gen.go", a, parser.ParseComments); err != nil {
		t.Fatalf("generated code does not parse: %v", err)
	}
	src := string(a)
	for _, want := range []string{
		Header,
		"//go:build !newmangen",
		"storeSingletonLazy newman.Lazy[store.Store]",
		"func (m *newmanModules) storeSingleton() (store.Store, error) {\n\treturn m.storeSingletonLazy.Get(m.buildStoreSingleton)",
		"if out, err = store.NewStoreSingleton(); err != nil {",
		// Factories are not cached.
		"func (m *newmanModules) greeterFactory() (out *Greeter, err error) {",
		// runApp without error result still returns construction errors.
		"\tapp(p0)\n\treturn nil",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code misses %q:\n%s", want, src)
		}
	}
	if strings.Contains(src, "greeterFactoryLazy") {
		t.Error("factory modules must not have a Lazy slot")
	}
}
