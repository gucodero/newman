package gen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/keltam-labs/newman/internal/diag"
)

const targetsModule = "example.com/twographs"

func targetsFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, os.DirFS(fixture("twographs"))); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(dir, "go.mod")
	src := strings.ReplaceAll(string(targetSource(t, mod)), "=> ../../..", "=> "+strconv.Quote(repo))
	if err := os.WriteFile(mod, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func targetConfig(dir, target string, roots ...ModuleKey) Config {
	return Config{Dir: dir, Patterns: []string{"./..."}, TargetPackage: targetsModule + "/cmd/" + target, Roots: roots}
}

func runTarget(t *testing.T, cfg Config) *Result {
	t.Helper()
	res, err := Run(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func targetSource(t *testing.T, path string) []byte {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return src
}

func TestTargetGraphs(t *testing.T) {
	for _, order := range [][]string{{"server", "mcp"}, {"mcp", "server"}} {
		t.Run(strings.Join(order, "-then-"), func(t *testing.T) {
			dir := targetsFixture(t)
			configs := map[string]Config{
				"server": targetConfig(dir, "server", NamedTypeKey(targetsModule+"/api", "*Controller", "")),
				"mcp": targetConfig(dir, "mcp",
					NamedTypeKey(targetsModule+"/api", "*MCP", ""),
					NamedTypeKey(targetsModule+"/api", "*Hook", "")),
			}
			if order[0] == "mcp" {
				for target, cfg := range configs {
					cfg.Output = filepath.Join("cmd", target, "wiring.go")
					configs[target] = cfg
				}
			}
			first := runTarget(t, configs[order[0]])
			if !first.OK() {
				t.Fatal(first.Diagnostics)
			}
			if err := first.Write(); err != nil {
				t.Fatal(err)
			}
			second := runTarget(t, configs[order[1]])
			if !second.OK() {
				t.Fatal(second.Diagnostics)
			}
			shared := filepath.Join(dir, "api", StructsFilename)
			if len(first.Files) != 1 || len(second.Files) != 1 ||
				first.Files[0].Path != shared || second.Files[0].Path != shared ||
				!bytes.Equal(first.Files[0].Source, second.Files[0].Source) {
				t.Fatalf("different shared constructors: %v and %v", first.Files, second.Files)
			}
			for _, ctor := range []string{"func NewController(", "func NewMCP("} {
				if !bytes.Contains(second.Files[0].Source, []byte(ctor)) {
					t.Errorf("shared constructors lack %s", ctor)
				}
			}
			if err := second.Write(); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(targetSource(t, first.Path), first.Source) {
				t.Fatal("sibling graph changed")
			}
			cmd := exec.CommandContext(t.Context(), "go", "build", "./...")
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("building both destinations: %v\n%s", err, out)
			}

			results := map[string]*Result{order[0]: first, order[1]: second}
			for _, target := range order {
				res := results[target]
				name := targetGoldenFixture(target)
				golden(t, name, "newman_gen.go.golden", string(res.Source))
				golden(t, name, "warnings.golden", res.Diagnostics.Format(dir))
				desc, err := json.MarshalIndent(res.Program, "", "  ")
				if err != nil {
					t.Fatal(err)
				}
				golden(t, name, "program.golden", strings.ReplaceAll(string(desc), dir+string(filepath.Separator), ""))

				var structs strings.Builder
				for _, f := range res.Files {
					rel, err := filepath.Rel(dir, f.Path)
					if err != nil {
						t.Fatal(err)
					}
					fmt.Fprintf(&structs, "// %s\n%s\n", filepath.ToSlash(rel), f.Source)
				}
				golden(t, name, "structs.golden", structs.String())
			}
			server, mcp := results["server"], results["mcp"]
			if server.Program.Application == nil || mcp.Program.Application != nil || mcp.Program.Scope == nil {
				t.Fatal("incorrect entry points")
			}
			moduleTypes := func(res *Result) []string {
				var out []string
				for _, m := range res.Program.Modules {
					out = append(out, m.Type)
				}
				slices.Sort(out)
				return out
			}
			for res, want := range map[*Result][]string{
				server: {"*example.com/twographs/api.Controller", "*example.com/twographs/api.Hook", "*net/http.Request"},
				mcp: {
					"*example.com/twographs/api.Handler", "*example.com/twographs/api.Hook", "*example.com/twographs/api.MCP",
					"context.Context", "example.com/twographs/api.Service", "github.com/keltam-labs/newman.All[example.com/twographs/api.Service]",
				},
			} {
				if got := moduleTypes(res); !slices.Equal(got, want) {
					t.Errorf("%s modules = %v, want %v", res.Program.Package, got, want)
				}
			}
		})
	}
}

func targetGoldenFixture(target string) string {
	return filepath.Join("twographs", "cmd", target)
}

func TestTargetVerifiesUnimportedConstructors(t *testing.T) {
	dir := targetsFixture(t)
	path := filepath.Join(dir, "unused")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	// Both names have the same uppercase form, so their generated constructors collide.
	src := "package unused\n\ntype σController struct{}\ntype ςController struct{}\n"
	if err := os.WriteFile(filepath.Join(path, "unused.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"server", "mcp"} {
		t.Run(target, func(t *testing.T) {
			cfg := targetConfig(dir, target)
			cfg.Roots = []ModuleKey{}
			res := runTarget(t, cfg)
			if res.OK() || res.Source != nil || len(res.Files) != 0 {
				t.Fatalf("invalid constructors should prevent generation: %+v", res)
			}
			got := res.Diagnostics.Format(dir)
			if !strings.Contains(got, "newΣController redeclared") {
				t.Fatalf("missing constructor error: %s", got)
			}
			golden(t, targetGoldenFixture(target), "diagnostics.golden", got)
		})
	}
}

func TestTargetVerifiesSiblingConstructorsBeforeItsGraph(t *testing.T) {
	dir := targetsFixture(t)
	path := filepath.Join(dir, "cmd", "server", "main.go")
	src := string(targetSource(t, path)) + "\ntype localController struct{}\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := targetConfig(dir, "mcp", NamedTypeKey(targetsModule+"/api", "*MCP", ""))
	res := runTarget(t, cfg)
	if !res.OK() || len(res.Files) != 2 {
		t.Fatalf("expected shared and sibling constructors: %+v", res)
	}
	if err := res.Write(); err != nil {
		t.Fatal(err)
	}

	// Removing the struct makes the sibling constructor file stale. The
	// sibling's other undefined names still belong to its pending graph.
	src = strings.ReplaceAll(src, "type localController struct{}", "var _ = newLocalController")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	res = runTarget(t, cfg)
	if res.OK() || len(res.Diagnostics) != 1 ||
		!strings.Contains(res.Diagnostics[0].Message, "undefined: newLocalController") {
		t.Fatalf("expected only the error for the removed constructor: %v", res.Diagnostics)
	}
}

func TestTargetDiagnostics(t *testing.T) {
	dir := targetsFixture(t)
	cfg := targetConfig(dir, "mcp", NamedTypeKey(targetsModule+"/api", "*MCP", ""))
	assertDiagnostic := func(cfg Config, code diag.Code) Diagnostic {
		t.Helper()
		res := runTarget(t, cfg)
		if len(res.Diagnostics) != 1 || res.Diagnostics[0].Code != string(code) {
			t.Fatalf("want one %s diagnostic, got %v", code, res.Diagnostics)
		}
		return res.Diagnostics[0]
	}
	unknown := cfg
	unknown.TargetPackage = targetsModule + "/cmd/missing"
	assertDiagnostic(unknown, diag.TargetNotScanned)
	wrongOutput := cfg
	wrongOutput.Output = "cmd/server/custom.go"
	assertDiagnostic(wrongOutput, diag.TargetOutput)
	missing := cfg
	missing.Roots = []ModuleKey{NamedTypeKey(targetsModule+"/api", "*Missing", "")}
	assertDiagnostic(missing, diag.RootNotFound)

	for _, pkg := range []string{"first", "second"} {
		path := filepath.Join(dir, pkg)
		if err := os.Mkdir(path, 0o755); err != nil {
			t.Fatal(err)
		}
		src := "package " + pkg + "\nfunc NewValueFactory() struct{ value int } { return struct{ value int }{} }\n"
		if err := os.WriteFile(filepath.Join(path, "value.go"), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ambiguous := cfg
	ambiguous.Roots = []ModuleKey{{Type: "struct{value int}"}}
	assertDiagnostic(ambiguous, diag.AmbiguousRoot)

	path := filepath.Join(dir, "api", "api.go")
	src := strings.Replace(string(targetSource(t, path)), "type MCP struct {", "type MCP struct {\n\tExtra *Extra", 1)
	src += `
type Extra struct{}
func NewExtraFactory(request *http.Request) *Extra { return &Extra{} }

type Broken struct{}
func newBrokenFactory(b *Broken) *Broken { return b }

type InvalidLifetime struct{}
func NewInvalidLifetimeSingleton(ctx context.Context) *InvalidLifetime {
	return &InvalidLifetime{}
}
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	d := assertDiagnostic(cfg, diag.NoProvider)
	details := strings.Join(d.Details, "\n")
	for _, want := range []string{"dependency path:", "*api.MCP", "*api.Extra", "*http.Request"} {
		if !strings.Contains(details, want) {
			t.Errorf("diagnostic is missing %q: %s", want, details)
		}
	}

	// An explicit empty root set still keeps the scope signature, but
	// ignores the unused constructors and their missing dependencies.
	cfg.Roots = []ModuleKey{}
	res := runTarget(t, cfg)
	if !res.OK() || len(res.Program.Modules) != 1 || res.Program.Modules[0].Type != "context.Context" {
		t.Fatalf("empty roots: %+v", res)
	}
}

func TestTargetPreservesImportedGraphInOverlay(t *testing.T) {
	dir := targetsFixture(t)
	const sibling = "package shared\n"
	shared := filepath.Join(dir, "shared")
	if err := os.Mkdir(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "shared.go"), []byte(sibling), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cmd", "mcp", "main.go")
	src := strings.Replace(string(targetSource(t, path)), `"context"`, `"context"
	"example.com/twographs/shared"`, 1)
	src += "\nvar _ = shared.Value\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}

	siblingEntry := filepath.Join(dir, "cmd", "server", "main.go")
	server := strings.Replace(string(targetSource(t, siblingEntry)), "func NewmanScope", "//newman:invalid\nfunc NewmanScope", 1)
	if err := os.WriteFile(siblingEntry, []byte(server), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := targetConfig(dir, "mcp")
	cfg.Output = "cmd/mcp/wiring.go"
	cfg.Roots = []ModuleKey{NamedTypeKey(targetsModule+"/api", "*Hook", "")}
	cfg.Overlay = map[string][]byte{}
	for _, name := range []string{DefaultFilename, "wiring.go"} {
		t.Run(name, func(t *testing.T) {
			graph := filepath.Join(shared, name)
			cfg.Overlay[graph] = []byte(Header + "\n" + sibling + "const Value = 42\n")
			defer delete(cfg.Overlay, graph)
			res := runTarget(t, cfg)
			if !res.OK() {
				t.Fatal(res.Diagnostics)
			}
			if _, ok := res.Overlay()[graph]; ok {
				t.Fatal("result modified the sibling graph")
			}
		})
	}
}
