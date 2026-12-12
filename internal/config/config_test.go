package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/diag"
)

func TestParse(t *testing.T) {
	f, diags := Parse("newman.yaml", []byte(`
version: 1
rules:
  - funcs: "New*Client"
    lifetime: singleton
  - funcs: "New*Repo"
    packages: "example.com/app/..."
    lifetime: scoped
  - structs: "*Controller"
    lifetime: auto
`))
	if len(diags) != 0 {
		t.Fatalf("diagnostics:\n%s", diags.Format(""))
	}
	if len(f.Rules) != 3 || f.Rules[2].Structs != "*Controller" || f.Rules[2].Funcs != "" || !f.Rules[2].Auto || f.Rules[2].Lifetime != newman.ScopeSingleton || f.Rules[1].Auto {
		t.Fatalf("got %d rules", len(f.Rules))
	}
	r := f.Rules[1]
	if r.Funcs != "New*Repo" || r.Packages != "example.com/app/..." || r.Lifetime != newman.ScopeScoped || r.Pos.Line != 6 || r.Pos.Column != 5 {
		t.Errorf("got %+v", r)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"syntax", "version: 1\nrules: [\n", "newman.yaml:2: newman: invalid YAML: did not find expected node content (NM601)"},
		{"empty", "", "newman.yaml:1:1: newman: newman.yaml is empty; it needs version: 1"},
		{"only a comment", "# nothing\n", "newman.yaml is empty"},
		{"no version", "rules: []\n", "newman.yaml:1:1: newman: newman.yaml needs version: 1"},
		{"version 2", "version: 2\n", "newman.yaml:1:10: newman: unsupported version 2; this newman reads version: 1, a number"},
		{"version string", "version: \"1\"\n", "unsupported version 1; this newman reads version: 1, a number"},
		{"two documents", "version: 1\n---\nrules: []\n", "newman.yaml:2:1: newman: newman.yaml holds one YAML document; remove the --- and what follows"},
		{"not a mapping", "- 1\n", "newman.yaml must be a mapping with the keys version, rules"},
		{"unknown key", "version: 1\nmodules: []\n", `newman.yaml:2:1: newman: unknown key "modules" in newman.yaml; the keys are version, rules`},
		{"twice", "version: 1\nversion: 1\n", `newman.yaml:2:1: newman: key "version" appears twice in newman.yaml`},
		{"rules not a list", "version: 1\nrules: {}\n", "newman.yaml:2:8: newman: rules must be a list"},
		{"rule not a mapping", "version: 1\nrules: [New*]\n", "newman.yaml:2:9: newman: a rule must be a mapping"},
		{"no lifetime", "version: 1\nrules:\n  - funcs: New*\n", "newman.yaml:3:5: newman: a rule needs lifetime"},
		{"lifetime not a scalar", "version: 1\nrules:\n  - funcs: New*\n    lifetime: [singleton]\n", `unknown lifetime ""`},
		{"funcs empty", "version: 1\nrules:\n  - funcs: \"\"\n    lifetime: factory\n", "funcs must be a pattern"},
		{"funcs and structs", "version: 1\nrules:\n  - funcs: New*\n    structs: \"*X\"\n    lifetime: factory\n", "newman.yaml:4:14: newman: a rule has funcs or structs, not both"},
		{"bad structs", "version: 1\nrules:\n  - structs: \"[x\"\n    lifetime: factory\n", `structs "[x" is not a valid pattern`},
		{"packages empty", "version: 1\nrules:\n  - funcs: New*\n    packages: /...\n    lifetime: factory\n", `packages "/..." must be an import path`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, diags := Parse("newman.yaml", []byte(tt.src))
			got := diags.Format("")
			if f != nil || !strings.Contains(got, tt.want) {
				t.Errorf("got file %v and\n%s\nwant %q", f, got, tt.want)
			}
			for _, d := range diags {
				if d.Code != diag.BadConfig {
					t.Errorf("code %s, want %s", d.Code, diag.BadConfig)
				}
			}
		})
	}
}

func TestMatchStruct(t *testing.T) {
	r := &Rule{Structs: "*Controller", Packages: "example.com/app/..."}
	for _, tt := range []struct {
		pkg, name string
		want      bool
	}{
		{"example.com/app/users", "UsersController", true},
		{"example.com/app/users", "Controller", true},
		{"example.com/app/users", "UsersService", false},
		{"example.com/other", "UsersController", false},
	} {
		if got := r.MatchStruct(tt.pkg, tt.name); got != tt.want {
			t.Errorf("MatchStruct(%q, %q) = %v", tt.pkg, tt.name, got)
		}
	}
	if r.Match("example.com/app/users", "NewUsersController") {
		t.Error("a structs rule matches a function")
	}
	if (&Rule{Funcs: "New*"}).MatchStruct("a", "NewX") {
		t.Error("a funcs rule matches a type")
	}
}

func TestMatch(t *testing.T) {
	tests := []struct {
		funcs, packages, pkg, name string
		want                       bool
	}{
		{"New*Client", "", "a", "NewHTTPClient", true},
		{"New*Client", "", "a", "NewClient", true},
		{"New*", "", "a", "NewsClient", false}, // not New and an upper-case letter
		{"New*", "", "a", "New2FA", true},
		{"New*", "", "a", "New_x", true},
		{"New*", "", "a", "New", false},
		{"New*Client", "", "a", "MakeClient", false},
		{"New*", "example.com/app/...", "example.com/app", "NewX", true},
		{"New*", "example.com/app/...", "example.com/app/users", "NewX", true},
		{"New*", "example.com/app/...", "example.com/apples", "NewX", false},
		{"New*", "example.com/app/*", "example.com/app/users", "NewX", true},
		{"New*", "example.com/app/*", "example.com/app/users/db", "NewX", false},
		{"New*", "example.com/app", "example.com/app", "NewX", true},
	}
	for _, tt := range tests {
		r := &Rule{Funcs: tt.funcs, Packages: tt.packages}
		if got := r.Match(tt.pkg, tt.name); got != tt.want {
			t.Errorf("rule %s packages %q: Match(%q, %q) = %v", tt.funcs, tt.packages, tt.pkg, tt.name, got)
		}
	}
}

// TestLoad checks where newman looks for the file: in the directory and its
// parents, up to the root of the module.
func TestLoad(t *testing.T) {
	root := t.TempDir()
	mod := filepath.Join(root, "mod")
	pkg := filepath.Join(mod, "cmd", "app")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, FileName), "version: 1\n") // outside the module
	write(filepath.Join(mod, "go.mod"), "module example.com/mod\n")

	if f, _, err := Load(pkg); err != nil || f != nil {
		t.Fatalf("without a file in the module: got %v, %v", f, err)
	}
	write(filepath.Join(mod, FileName), "version: 1\nrules:\n  - funcs: New*Client\n    lifetime: singleton\n")
	f, diags, err := Load(pkg)
	if err != nil || len(diags) != 0 || f == nil || f.Path != filepath.Join(mod, FileName) || len(f.Rules) != 1 {
		t.Fatalf("got %+v, %v, %v", f, diags, err)
	}
	write(filepath.Join(pkg, FileName), "version: 1\n") // the closest one applies
	if f, _, err := Load(pkg); err != nil || f == nil || len(f.Rules) != 0 {
		t.Fatalf("got %+v, %v", f, err)
	}
}

// TestSchema checks that newman.schema.json describes what Parse reads.
func TestSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "newman.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Required   []string
		Properties struct {
			Version struct{ Const int }
			Rules   struct {
				Items struct {
					Required   []string
					Properties map[string]struct{ Enum []string }
				}
			}
		}
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Properties.Version.Const != Version || !slices.Equal(schema.Required, []string{"version"}) {
		t.Errorf("version: %+v", schema)
	}
	items := schema.Properties.Rules.Items
	var keys []string
	for k := range items.Properties {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"funcs", "lifetime", "packages", "structs"}) || !slices.Equal(items.Required, []string{"lifetime"}) {
		t.Errorf("rule keys %v, required %v", keys, items.Required)
	}
	want := []string{auto}
	for l := range lifetimes {
		want = append(want, l)
	}
	slices.Sort(want)
	got := slices.Sorted(slices.Values(items.Properties["lifetime"].Enum))
	if !slices.Equal(got, want) {
		t.Errorf("lifetimes %v, want %v", got, want)
	}
}
