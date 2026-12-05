package codegen

import (
	"bytes"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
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

// TestInlineFactories checks the bodies of factory methods on a chain of 18
// factories: the singleton is read once, factory dependencies are inlined up
// to inlineBudget constructor calls, and past it the method is called.
func TestInlineFactories(t *testing.T) {
	src := string(generate(t, "inline"))
	body := func(method string) string {
		start := strings.Index(src, "func (m *newmanModules) "+method+"()")
		if start < 0 {
			t.Fatalf("no method %s:\n%s", method, src)
		}
		end := strings.Index(src[start:], "\n}\n")
		return src[start : start+end]
	}
	t17 := body("t17Factory")
	if n := strings.Count(t17, "m.configSingleton()"); n != 1 {
		t.Errorf("t17Factory reads the singleton %d times, want 1:\n%s", n, t17)
	}
	if n := strings.Count(t17, "Factory(p"); n != inlineBudget+1 {
		t.Errorf("t17Factory has %d constructor calls, want %d:\n%s", n, inlineBudget+1, t17)
	}
	if strings.Contains(t17, "m.t16Factory()") {
		t.Errorf("t17Factory must inline t16Factory:\n%s", t17)
	}
	if t18 := body("t18Factory"); !strings.Contains(t18, "m.t17Factory()") || strings.Contains(t18, "NewT1Factory") {
		t.Errorf("t18Factory must call t17Factory, past the budget:\n%s", t18)
	}
	// The singleton itself is read through its method, never inlined.
	if t1 := body("t1Factory"); !strings.Contains(t1, "m.configSingleton()") || strings.Contains(t1, "NewConfigSingleton") {
		t.Errorf("t1Factory must read the singleton through its method:\n%s", t1)
	}
}

// TestProviderArguments checks that a newman.Provider parameter receives the
// method of its module, in constructors, in inlined factories and in runApp.
func TestProviderArguments(t *testing.T) {
	src := string(generate(t, "providers"))
	for _, want := range []string{
		"return NewServerSingleton(m.requestFactory, m.adminRequestFactory, m.configSingleton), nil",
		"p0 := NewJobFactory(m.requestFactory)",
		"app(p0, p1, m.requestFactory)",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code misses %q:\n%s", want, src)
		}
	}
	// Providers build nothing when injected: no call to the module.
	if strings.Contains(src, "m.requestFactory()") {
		t.Errorf("a provider must not resolve its module when injected:\n%s", src)
	}
}

// TestClose checks the generated close: dependents first, both kinds of
// Close, a nil check only for types that can be nil, resets of the
// singletons that keep a closed value, and nothing generated without closers.
func TestClose(t *testing.T) {
	src := string(generate(t, "closers"))
	start := strings.Index(src, "func (m *newmanModules) close() error {")
	if start < 0 {
		t.Fatalf("no close method:\n%s", src)
	}
	body := src[start : start+strings.Index(src[start:], "\n}\n")]
	order := []string{"cacheSingletonLazy.Reset(); p1 {", "repoSingletonLazy.Reset(); p1 && p0 != nil {",
		"usersSingletonLazy.Reset()", "workerSingletonLazy.Reset()", "dbSingletonLazy.Reset(); p1 && p0 != nil {"}
	last := -1
	for _, want := range order {
		i := strings.Index(body, want)
		if i <= last {
			t.Fatalf("close misses %q or has it out of order:\n%s", want, body)
		}
		last = i
	}
	for _, unwanted := range []string{"config", "odd", "counter", "session"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("close must not touch %s:\n%s", unwanted, body)
		}
	}
	for _, want := range []string{"func newmanClose() error {", "(err error) {\n\tm := &newmanInstance\n\tdefer func() {"} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code misses %q", want)
		}
	}
	if ok := string(generate(t, "ok")); strings.Contains(ok, "newmanClose") || strings.Contains(ok, `"errors"`) {
		t.Errorf("without closers nothing must be generated:\n%s", ok)
	}
}

// TestScopes checks the scope code: where each module lives and how scope
// values are named, in the codegen package, for coverage.
func TestScopes(t *testing.T) {
	for fixture, wants := range map[string][]string{
		"scopes": {
			"func (s *newmanScope) txScoped() (*Tx, error) {\n\treturn s.txScopedLazy.Get(s.buildTxScoped)",
			"if p0 := newmanInstance.replacements; p0 != nil && p0.txScoped != nil {",
			"txScoped func() (*Tx, error)",
			"func (r newmanReplacer) TxScoped(v func() (*Tx, error)) {",
			"called once per scope",
			"if p2 := p0.Close(err); p2 != nil {",
			"p0.Close()\n\t}",
			"return errors.Join(append([]error{err}, out...)...)",
		},
		"scopenames": {
			"func newmanBeginScope(input0 Token, input1 Mode, input2 Level, input3 Shard) *newmanScope {",
			"func() (Level, error) { return s.input2, nil }",
			"newmanInstance.clockFactory",
			"nothing to close",
		},
		"scopeonly": {"func newmanBeginScope() *newmanScope {", "// newmanBeginScope begins a scope. It builds nothing"},
	} {
		src := regexp.MustCompile(`([^\s]) +`).ReplaceAllString(string(generate(t, fixture)), "$1 ")
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s: generated code misses %q:\n%s", fixture, want, src)
			}
		}
		if strings.Contains(src, "ScopeScoped") {
			t.Errorf("%s: the container must not hold scoped modules", fixture)
		}
	}
}

// TestReplace checks the shape of the replacement code: factories check
// m.replacements and only those that inline something have a build method
// without inlining; replacer methods are named after the constructor.
func TestReplace(t *testing.T) {
	// gofmt aligns struct fields with spaces.
	src := regexp.MustCompile(`([^\s]) +`).ReplaceAllString(string(generate(t, "replace")), "$1 ")
	for _, want := range []string{
		"replacements *newmanReplacements",
		"aFactory func() (*A, error)",
		"dbSingleton bool",
		// C inlines B and A: while modules are replaced it calls their methods.
		"if p0 := m.replacements; p0 != nil {\n\t\tif p0.cFactory != nil {\n\t\t\treturn p0.cFactory()\n\t\t}\n\t\treturn m.buildCFactory()\n\t}",
		"func (m *newmanModules) buildCFactory() (out *C, err error) {\n\tp0, err := m.bFactory()",
		"func (r newmanReplacer) DBSingleton(v *DB) {",
		"func (r newmanReplacer) AFactory(v func() (*A, error)) {",
		// Replacing A empties Svc, which keeps a C that keeps an A.
		"m.replacements.aFactory = v",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("generated code misses %q:\n%s", want, src)
		}
	}
	// A inlines nothing: no build method for it.
	if strings.Contains(src, "buildAFactory") {
		t.Error("a factory that inlines nothing must not have a build method")
	}
	start := strings.Index(src, "func (r newmanReplacer) AFactory(")
	body := src[start : start+strings.Index(src[start:], "\n}\n")]
	if !strings.Contains(body, "m.svcSingletonLazy.Reset()") || strings.Contains(body, "repoSingletonLazy") {
		t.Errorf("AFactory must empty Svc and only Svc:\n%s", body)
	}
}

// TestExtras checks the code of //newman:eager, //newman:bind, //newman:arg
// and newman.All, in the codegen package, for coverage.
func TestExtras(t *testing.T) {
	for fixture, wants := range map[string][]string{
		"eager": {
			"// those marked with //newman:eager, which it builds first, dependencies\n// first.",
			"if _, err := m.configSingleton(); err != nil {\n\t\treturn err\n\t}",
		},
		"bind": {
			"sqlStoreSingletonAsStore func() (Store, error)",
			"// sqlStoreSingletonAsStore provides Store (singleton), bound by //newman:bind\n// on main.NewSQLStoreSingleton: the value of sqlStoreSingleton.",
			"if p0 := m.replacements; p0 != nil && p0.sqlStoreSingletonAsStore != nil {\n\t\treturn p0.sqlStoreSingletonAsStore()\n\t}\n\treturn m.sqlStoreSingleton()",
			"m.replacements.sqlStoreSingletonAsStore = func() (Store, error) { return v, nil }",
			"func (r newmanReplacer) MemStoreFactoryAsStore(v func() (Store, error)) {",
			// Closed once, through the constructor's module.
			"if p0, p1 := m.sqlStoreSingletonLazy.Reset(); p1 && p0 != nil {",
		},
		"args": {
			"reportFactory func(UserID, Region) (*Report, error)",
			"// Its parameters are the //newman:arg parameters of the constructor.",
			// It inlines the clock factory, so replacements use its build
			// method, with the arguments.
			"return m.buildReportFactory(a0, a1)",
			"func (m *newmanModules) buildReportFactory(a0 UserID, a1 Region) (out *Report, err error) {",
			"func (m *newmanModules) formalGreetingFactory(a0 string) (out Greeting, err error) {",
			`newman.BindNamed[newman.Provider1[string, Greeting]](m.container, "formal", newman.ScopeFactory, func() (newman.Provider1[string, Greeting], error) { return m.formalGreetingFactory, nil })`,
		},
		"collections": {
			"// allRoute provides newman.All[Route] (factory): every module of type Route.",
			"p1, err := m.adminRouteFactory()",
			"return NewSitemapSingleton(p0), nil",
		},
		"scopeextras": {
			"func (s *newmanScope) allStep() (out newman.All[Step], err error) {\n\tp0, err := s.txScopedAsStep()",
			"if p0 := newmanInstance.replacements; p0 != nil && p0.txScopedAsStep != nil {",
			"func (s *newmanScope) reportFactory(a0 int) (out *Report, err error) {",
		},
	} {
		src := regexp.MustCompile(`([^\s]) +`).ReplaceAllString(string(generate(t, fixture)), "$1 ")
		for _, want := range wants {
			if !strings.Contains(src, want) {
				t.Errorf("%s: generated code misses %q:\n%s", fixture, want, src)
			}
		}
	}
}
