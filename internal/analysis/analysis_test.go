package analysis

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/diag"
)

func TestClassifyName(t *testing.T) {
	tests := []struct {
		name  string
		scope newman.Scope
		ok    bool
	}{
		{"NewUserFactory", newman.ScopeFactory, true},
		{"NewUserSingleton", newman.ScopeSingleton, true},
		{"newClockSingleton", newman.ScopeSingleton, true},
		{"NewHTTPServerSingleton", newman.ScopeSingleton, true},
		{"New2FAFactory", newman.ScopeFactory, true},
		{"New_internalFactory", newman.ScopeFactory, true},
		{"NewNewsletterFactory", newman.ScopeFactory, true},
		{"NewsletterFactory", 0, false}, // "sletter" does not start a word
		{"NewFactory", 0, false},
		{"NewSingleton", 0, false},
		{"NewTxScoped", newman.ScopeScoped, true},
		{"NewScoped", 0, false},
		{"NewUser", 0, false},
		{"CreateUserFactory", 0, false},
		{"NewUserFactoryImpl", 0, false},
	}
	for _, tt := range tests {
		scope, ok := ClassifyName(tt.name)
		if ok != tt.ok || scope != tt.scope {
			t.Errorf("ClassifyName(%q) = %v, %v; want %v, %v", tt.name, scope, ok, tt.scope, tt.ok)
		}
	}
}

func TestParsePos(t *testing.T) {
	tests := map[string]token.Position{
		"":               {},
		"-":              {},
		"/a/b.go:3:7":    {Filename: "/a/b.go", Line: 3, Column: 7},
		"./b.go:3":       {Filename: "./b.go", Line: 3},
		`C:\x\b.go:10:2`: {Filename: `C:\x\b.go`, Line: 10, Column: 2},
		"go.mod":         {Filename: "go.mod"},
	}
	for in, want := range tests {
		if got := parsePos(in); got != want {
			t.Errorf("parsePos(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestRefersToGenerated(t *testing.T) {
	for msg, want := range map[string]bool{
		"undefined: runApp":          true,
		"undefined: newmanContainer": true,
		"undefined: app.runApp":      true,
		"undefined: somethingElse":   false,
		"runApp redeclared":          false,
	} {
		if got := refersToGenerated(msg); got != want {
			t.Errorf("refersToGenerated(%q) = %v, want %v", msg, got, want)
		}
	}
}

func fixture(name string) string {
	return filepath.Join("..", "generator", "testdata", name)
}

func TestLoadFindsProvidersAndApplication(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("ok"), Patterns: []string{"./..."}})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	var names []string
	for _, p := range prog.Providers {
		names = append(names, p.Name()+":"+p.Scope.String()+":"+p.TypeString())
	}
	got := strings.Join(names, " ")
	want := "main.NewGreeterFactory:factory:*main.Greeter main.newClockSingleton:singleton:*main.Clock store.NewStoreSingleton:singleton:store.Store"
	if got != want {
		t.Errorf("providers =\n %s\nwant\n %s", got, want)
	}
	if prog.Application == nil || len(prog.Application.Params) != 1 || prog.Application.ReturnsError {
		t.Fatalf("application = %+v", prog.Application)
	}
	for _, p := range prog.Providers {
		if p.Name() == "store.NewStoreSingleton" && !p.ReturnsError {
			t.Error("store.NewStoreSingleton should return an error")
		}
	}
}

func TestLoadScope(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("scopes")})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	if prog.Scope == nil || len(prog.Scope.Inputs) != 2 {
		t.Fatalf("scope = %+v", prog.Scope)
	}
	var got []string
	for _, p := range prog.Providers {
		if p.Scope == newman.ScopeScoped {
			got = append(got, p.Describe()+":"+strconv.Itoa(int(p.Closer)))
		}
	}
	// The values of NewmanScope keep the order of its parameters and are
	// never closed; Tx takes the result of the scope.
	want := "*main.Audit (main.NewAuditScoped, scoped):2|*main.Service (main.NewServiceScoped, scoped):0|*main.Tx (main.NewTxScoped, scoped):3|" +
		"context.Context (parameter ctx of main.NewmanScope):0|main.RequestID (parameter id of main.NewmanScope):0"
	if strings.Join(got, "|") != want {
		t.Errorf("scoped modules:\n%s\nwant:\n%s", strings.Join(got, "|"), want)
	}
}

func TestLoadReportsScopeErrors(t *testing.T) {
	for dir, wants := range map[string][]string{
		"scopesig": {"directives are not allowed on NewmanScope", "NewmanScope must return nothing", "parameters a and b of NewmanScope", "parameter p of NewmanScope must not be"},
	} {
		_, diags, err := Load(Config{Dir: fixture(dir)})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range wants {
			if !strings.Contains(diags.Error(), w) {
				t.Errorf("%s: missing %q in:\n%s", dir, w, diags.Error())
			}
		}
	}
	prog, diags, err := Load(Config{Dir: fixture("scopeother"), Patterns: []string{"./..."}})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	if out := CheckAccess(prog, prog.Application.Package.Types).Error(); !strings.Contains(out, "NewmanScope must be declared in package") {
		t.Errorf("CheckAccess: %s", out)
	}
}

func TestLoadReportsInvalidSignatures(t *testing.T) {
	_, diags, err := Load(Config{Dir: fixture("badsig")})
	if err != nil {
		t.Fatal(err)
	}
	out := diags.Error()
	for _, want := range []string{
		"main.NewVariadicFactory must not be variadic",
		"main.NewGenericSingleton must not be generic",
		"main.NewNothingFactory must return T or (T, error); it returns nothing",
		"main.NewTwoValuesSingleton must return T or (T, error); it returns (*main.T, *main.T)",
		"main.NewOnlyErrorFactory must return T or (T, error); it returns error",
		"NewmanApplication must return nothing or error; it returns int",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing diagnostic %q in:\n%s", want, out)
		}
	}
	for _, notWanted := range []string{"Newsletter", "NewFactory", "BuildThing"} {
		if strings.Contains(out, notWanted) {
			t.Errorf("%s should not be treated as a constructor:\n%s", notWanted, out)
		}
	}
}

func TestLoadIgnoresStaleGeneratedFile(t *testing.T) {
	_, diags, err := Load(Config{Dir: fixture("stale")})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
}

func TestLoadNoPackages(t *testing.T) {
	_, diags, err := Load(Config{Dir: fixture("ok"), Patterns: []string{"./nothing/..."}})
	if err != nil {
		t.Fatal(err)
	}
	if !diags.HasErrors() {
		t.Fatal("expected a diagnostic")
	}
}

func TestCheckAccess(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("unexported"), Patterns: []string{"./..."}})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	out := CheckAccess(prog, prog.Application.Package.Types).Error()
	for _, want := range []string{
		"dep.newVisibleSingleton is unexported",
		"dep.NewHiddenFactory returns *dep.hidden, which uses dep.hidden",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestValidIdentifier(t *testing.T) {
	for _, s := range []string{"replica", "db.read", "eu-west_1", "A"} {
		if !ValidIdentifier(s) {
			t.Errorf("ValidIdentifier(%q) = false", s)
		}
	}
	for _, s := range []string{"", "1db", "-x", "a b", "a=b", "Bad!", "ñandú"} {
		if ValidIdentifier(s) {
			t.Errorf("ValidIdentifier(%q) = true", s)
		}
	}
}

func TestSuggestVerb(t *testing.T) {
	tests := map[string]string{"nmed": "named", "name": "named", "injct": "inject", "inyect": "inject", "provide": ""}
	for in, want := range tests {
		if got := suggestVerb(in); got != want {
			t.Errorf("suggestVerb(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsSpacedDirective(t *testing.T) {
	tests := map[string]bool{
		"// newman:named x":    true,
		"//\tnewman:inject":    true,
		"//newman:named x":     false,
		"// see newman:named":  false,
		"//\t//newman:named x": false, // a directive quoted in a code block
	}
	for in, want := range tests {
		if got := isSpacedDirective(in); got != want {
			t.Errorf("isSpacedDirective(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestLoadReadsDirectives(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("named")})
	if err != nil || diags.HasErrors() {
		t.Fatalf("Load: %v\n%s", err, diags)
	}
	var got []string
	for _, p := range prog.Providers {
		got = append(got, fmt.Sprintf("%s=%s%v", p.Name(), p.KeyString(), p.Inject))
	}
	want := []string{
		`main.NewAnalyticsDBFactory=*main.DB named "analytics"[]`,
		"main.NewDBSingleton=*main.DB[]",
		`main.NewReplicaDBSingleton=*main.DB named "replica"[]`,
		"main.NewReportFactory=*main.Report[ replica]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("providers:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// The analytics factory takes the default *DB: one empty entry.
	for _, p := range prog.Providers {
		if p.Name() == "main.NewAnalyticsDBFactory" && (len(p.Inject) != 1 || p.Inject[0] != "") {
			t.Errorf("NewAnalyticsDBFactory inject = %q", p.Inject)
		}
	}
	if app := prog.Application; app == nil || strings.Join(app.Inject, ",") != ",analytics,replica" {
		t.Errorf("application inject = %v", prog.Application)
	}
}

func TestLoadReportsDirectiveErrors(t *testing.T) {
	_, diags, err := Load(Config{Dir: fixture("directives")})
	if err != nil {
		t.Fatal(err)
	}
	diags.Sort()
	var lines []int
	for _, d := range diags.Errors() {
		lines = append(lines, d.Pos.Line)
	}
	if fmt.Sprint(lines) != "[10 13 16 19 23 26 29 32]" {
		t.Errorf("error lines = %v, want one per bad directive:\n%s", lines, diags)
	}
}

func TestParseDirectivesEdgeCases(t *testing.T) {
	tests := map[string]string{
		"//newman:named":                     "takes exactly one identifier",
		"//newman:named a b":                 "takes exactly one identifier",
		"//newman:named a\n//newman:named b": "duplicate //newman:named",
		"//newman:inject":                    "needs at least one",
		"//newman:inject x=1a":               `invalid identifier "1a"`,
		"//newman:inject x=a x=b":            "parameter x appears twice",
		"//newman:":                          "unknown directive //newman:;",
		"//newman:provide x":                 "the directives are //newman:named and //newman:inject",
	}
	for src, want := range tests {
		fset := token.NewFileSet()
		var list []*ast.Comment
		for _, line := range strings.Split(src, "\n") {
			list = append(list, &ast.Comment{Text: line})
		}
		var diags diag.List
		if ds := parseDirectives(fset, list, &diags); ds != nil {
			t.Errorf("%q: parsed without errors", src)
			continue
		}
		if !strings.Contains(diags.Error(), want) {
			t.Errorf("%q: diagnostics %q do not contain %q", src, diags.Error(), want)
		}
	}
}

func TestCloserOf(t *testing.T) {
	src := `package p
type Err struct{}
func (Err) Close() error { return nil }
type Void struct{}
func (*Void) Close() {}
type Variadic struct{}
func (Variadic) Close(...int) {}
type Two struct{}
func (Two) Close() (int, error) { return 0, nil }
type Field struct{ Close func() error }
type Unexported struct{}
func (Unexported) close() error { return nil }
type I interface{ Close() error }
type Tx struct{}
func (*Tx) Close(error) error { return nil }
type Span struct{}
func (Span) Close(err error) {}
type Wrong struct{}
func (Wrong) Close(string) error { return nil }
`
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := new(types.Config).Check("p", fset, []*ast.File{f}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]Closer{
		"Err": CloseError, "Void": CloseVoid, "Variadic": CloseNone, "Two": CloseNone,
		"Field": CloseNone, "Unexported": CloseNone, "I": CloseError,
	} {
		if got := closerOf(pkg.Scope().Lookup(name).Type(), false); got != want {
			t.Errorf("closerOf(%s) = %d, want %d", name, got, want)
		}
	}
	// Scoped modules may also take the result of the scope.
	for name, want := range map[string]Closer{
		"Err": CloseError, "Tx": CloseResultError, "Span": CloseResultVoid, "Wrong": CloseNone, "Variadic": CloseNone,
	} {
		if got := closerOf(pkg.Scope().Lookup(name).Type(), true); got != want {
			t.Errorf("closerOf(%s, true) = %d, want %d", name, got, want)
		}
	}
	for name, want := range map[string]Closer{"Tx": CloseNone, "Span": CloseNone} {
		if got := closerOf(pkg.Scope().Lookup(name).Type(), false); got != want {
			t.Errorf("closerOf(%s, false) = %d, want %d", name, got, want)
		}
	}
}
