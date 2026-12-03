package analysis

import (
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gucodero/newman"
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
