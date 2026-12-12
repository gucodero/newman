package gen_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/keltam-labs/newman/gen"
)

func TestParseConfig(t *testing.T) {
	const path = "draft/newman.yaml"
	file, diags := gen.ParseConfig(path, []byte(`version: 1
rules:
  - structs: "*Controller"
    packages: "example.com/shop/internal/*/api"
    lifetime: auto
  - funcs: "New*Client"
    lifetime: singleton
  - structs: "*Service"
    lifetime: factory
  - structs: "*Session"
    lifetime: scoped
`))
	want := []gen.Rule{
		{Structs: "*Controller", Packages: "example.com/shop/internal/*/api", Lifetime: "auto", Position: gen.Position{File: path, Line: 3, Column: 5}},
		{Funcs: "New*Client", Lifetime: "singleton", Position: gen.Position{File: path, Line: 6, Column: 5}},
		{Structs: "*Service", Lifetime: "factory", Position: gen.Position{File: path, Line: 8, Column: 5}},
		{Structs: "*Session", Lifetime: "scoped", Position: gen.Position{File: path, Line: 10, Column: 5}},
	}
	if len(diags) != 0 || file == nil || !slices.Equal(file.Rules, want) {
		t.Fatalf("ParseConfig = %+v, %v; want rules %+v", file, diags, want)
	}
}

func TestParseConfigErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "newman.yaml")
	data := []byte("version: 1\nrules:\n  - structs: '*Controller'\n    lifetime: invalid\n    unknown: true\n")
	file, diags := gen.ParseConfig(path, data)
	if file != nil || len(diags) != 2 {
		t.Fatalf("ParseConfig = %+v, %v; want two diagnostics and no config", file, diags)
	}
	for i, want := range []gen.Position{{File: path, Line: 4, Column: 15}, {File: path, Line: 5, Column: 5}} {
		d := diags[i]
		if !d.IsError() || d.Code != "NM601" || (gen.Position{File: d.File, Line: d.Line, Column: d.Column}) != want {
			t.Errorf("diagnostic %d = %+v; want NM601 at %+v", i, d, want)
		}
	}

	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := gen.Run(t.Context(), gen.Config{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(diags, res.Diagnostics) {
		t.Errorf("ParseConfig diagnostics = %v; Run diagnostics = %v", diags, res.Diagnostics)
	}
}

func TestRuleMatchesStruct(t *testing.T) {
	const pkg = "example.com/shop/internal/orders/api"
	glob := gen.Rule{Structs: "*Controller", Packages: "example.com/shop/internal/*/api"}
	recursive := gen.Rule{Structs: "Order?Controller", Packages: pkg + "/..."}
	unrestricted := gen.Rule{Structs: "*Controller"}
	for _, tt := range []struct {
		label, name, pkg string
		rule             gen.Rule
		want             bool
	}{
		{"glob match", "OrdersController", pkg, glob, true},
		{"wrong name", "OrdersService", pkg, glob, false},
		{"star cannot cross slash", "OrdersController", "example.com/shop/internal/sales/orders/api", glob, false},
		{"recursive root", "OrdersController", pkg, recursive, true},
		{"recursive child", "OrdersController", pkg + "/v1/admin", recursive, true},
		{"recursive sibling", "OrdersController", pkg + "v2", recursive, false},
		{"without packages", "OrdersController", "other.example/api", unrestricted, true},
		{"funcs rule", "NewOrdersController", pkg, gen.Rule{Funcs: "New*Controller"}, false},
	} {
		t.Run(tt.label, func(t *testing.T) {
			if got := tt.rule.MatchesStruct(tt.name, tt.pkg); got != tt.want {
				t.Errorf("MatchesStruct(%q, %q) = %t; want %t", tt.name, tt.pkg, got, tt.want)
			}
		})
	}
}

func TestFindConfig(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "newman.yaml")
	nested := filepath.Join(root, "nested")
	child := filepath.Join(nested, "child")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := gen.FindConfig(child); err != nil || got != path {
		t.Fatalf("FindConfig(%q) = %q, %v; want %q", child, got, err, path)
	}
	if err := os.WriteFile(filepath.Join(nested, "go.mod"), []byte("module example.com/nested\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := gen.FindConfig(child); err != nil || got != "" {
		t.Errorf("FindConfig(%q) = %q, %v; want no config across module boundary", child, got, err)
	}
}
