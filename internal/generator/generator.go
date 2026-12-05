// Package generator runs the three stages of newman — analysis, dependency
// graph and code generation — and decides where the generated file goes.
package generator

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/analysis"
	"github.com/gucodero/newman/internal/codegen"
	"github.com/gucodero/newman/internal/config"
	"github.com/gucodero/newman/internal/depgraph"
	"github.com/gucodero/newman/internal/diag"
)

// DefaultFilename is the name of the generated file.
const DefaultFilename = "newman_gen.go"

// Config configures a generator run.
type Config struct {
	// Dir is the working directory; patterns and Output are relative to it.
	Dir string
	// Patterns select the packages to scan, e.g. "./...". Empty means ".".
	Patterns []string
	// Tags are extra build tags used while loading.
	Tags []string
	// Output is the path of the generated file. Empty means newman_gen.go in
	// the directory of the package that declares NewmanApplication.
	Output string
}

// Result is the outcome of a successful run.
type Result struct {
	// Path is the absolute path where Source should be written.
	Path string
	// Source is the formatted generated code.
	Source []byte
	// Graph is the validated dependency graph.
	Graph *depgraph.Graph
	// Warnings are non-fatal diagnostics.
	Warnings diag.List
	// Files are the other files that newman writes: the constructors of the
	// struct modules of each package, sorted by path.
	Files []File

	out *types.Package // the package that receives the generated file
}

// File is a generated file besides the one at Result.Path.
type File struct {
	// Path is absolute.
	Path string
	// Source is nil for a file that newman generated before and no longer
	// does, which Write removes.
	Source []byte
}

// Run analyzes the packages selected by cfg and generates the wiring code.
// When the user's code has problems, the returned error is a diag.List with
// every problem found, sorted by position.
func Run(cfg Config) (*Result, error) {
	dir, err := filepath.Abs(orDot(cfg.Dir))
	if err != nil {
		return nil, err
	}
	conf, diags, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, sorted(diags)
	}
	var rules []*config.Rule
	if conf != nil {
		rules = conf.Rules
	}
	prog, adiags, err := analysis.Load(analysis.Config{
		Dir:      dir,
		Patterns: cfg.Patterns,
		Tags:     cfg.Tags,
		Rules:    rules,
	})
	if err != nil {
		return nil, err
	}
	diags = append(diags, adiags...)
	if diags.HasErrors() {
		return nil, sorted(diags)
	}

	out, path := outputPackage(prog, dir, cfg.Output, &diags)
	if out != nil {
		checkReserved(out, &diags)
		diags = append(diags, analysis.CheckAccess(prog, out.Types)...)
	}
	if diags.HasErrors() {
		return nil, sorted(diags)
	}

	g, gdiags := depgraph.Build(prog)
	diags = append(diags, gdiags...)
	if diags.HasErrors() {
		return nil, sorted(diags)
	}

	src, err := codegen.Generate(g, out)
	if l, ok := AsDiagnostics(err); ok {
		return nil, sorted(append(diags, l...))
	}
	if err != nil {
		return nil, err
	}
	files, err := structFiles(prog, g)
	if err != nil {
		return nil, err
	}
	res := &Result{Path: path, Source: src, Graph: g, Warnings: sorted(diags), Files: files, out: out.Types}
	vdiags, err := verify(dir, cfg, res)
	if err != nil {
		return nil, err
	}
	if len(vdiags) > 0 {
		return nil, sorted(append(diags, vdiags...))
	}
	return res, nil
}

// verify type-checks the scanned packages with the generated files in
// place, as the build will see them. An error in a generated file is a bug of
// newman; one in the user's code is a wrong use of what newman generates,
// such as runApp called with another function.
func verify(dir string, cfg Config, res *Result) (diag.List, error) {
	overlay := map[string][]byte{res.Path: res.Source}
	generated := map[string]bool{res.Path: true}
	for _, f := range res.Files {
		if f.Source != nil {
			overlay[f.Path] = f.Source
			generated[f.Path] = true
		}
	}
	patterns := cfg.Patterns
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	pkgs, err := packages.Load(&packages.Config{
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:        dir,
		BuildFlags: []string{analysis.TagsFlag(dir, cfg.Tags)},
		Overlay:    overlay,
	}, patterns...)
	if err != nil {
		return nil, fmt.Errorf("newman: checking the generated code: %w", err)
	}
	var diags diag.List
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		for _, e := range pkg.Errors {
			pos := analysis.ParsePos(e.Pos)
			if generated[pos.Filename] {
				d := diags.Report(diag.Internal, pos, "the generated code does not compile: %s", e.Msg)
				d.Details = []string{"this is a bug in newman; please report it with the code that produces it"}
			} else if e.Kind != packages.ListError || !strings.HasPrefix(e.Msg, "# ") {
				diags.Report(diag.CompileError, pos, "%s", e.Msg)
			}
		}
	})
	return diags, nil
}

// structFiles returns the constructors of the struct modules of each package,
// and the files of the scanned packages that no longer have any.
func structFiles(prog *analysis.Program, g *depgraph.Graph) ([]File, error) {
	gen, err := codegen.Structs(g)
	if err != nil {
		return nil, err
	}
	var files []File
	have := make(map[string]bool)
	for _, f := range gen {
		path := filepath.Join(packageDir(f.Package), analysis.StructsFilename)
		files = append(files, File{Path: path, Source: f.Source})
		have[path] = true
	}
	for _, pkg := range prog.Packages {
		dir := packageDir(pkg)
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, analysis.StructsFilename)
		if have[path] {
			continue
		}
		if src, err := os.ReadFile(path); err == nil && codegen.IsGenerated(src) {
			files = append(files, File{Path: path})
			have[path] = true
		}
	}
	slices.SortFunc(files, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return files, nil
}

// packageDir is the directory of pkg, or "" if it has no files.
func packageDir(pkg *packages.Package) string {
	for _, list := range [][]string{pkg.GoFiles, pkg.CompiledGoFiles, pkg.IgnoredFiles} {
		if len(list) > 0 {
			return filepath.Dir(list[0])
		}
	}
	return ""
}

// Write stores the generated source at r.Path and the other files, and
// removes the files that newman no longer generates. The constructors of
// struct modules go first, as newman_gen.go calls them. A file that already
// holds its source is left untouched, so that tools watching the files see no
// change; the others are replaced whole, never left half written.
func (r *Result) Write() error {
	for _, f := range r.Files {
		var err error
		if f.Source == nil {
			err = os.Remove(f.Path)
			if errors.Is(err, os.ErrNotExist) {
				err = nil
			}
		} else {
			err = writeFile(f.Path, f.Source)
		}
		if err != nil {
			return err
		}
	}
	return writeFile(r.Path, r.Source)
}

// writeFile writes src at path unless the file holds it already, through a
// temporary file in the same directory that replaces it.
func writeFile(path string, src []byte) error {
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, src) {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(src)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func outputPackage(prog *analysis.Program, dir, output string, diags *diag.List) (*packages.Package, string) {
	if output == "" {
		if prog.Application == nil {
			diags.Report(diag.NoApplication, token.Position{}, "no %s function found; declare one or pass -out to choose the output package", analysis.ApplicationName)
			return nil, ""
		}
		pkg := prog.Application.Package
		return pkg, filepath.Join(filepath.Dir(prog.Application.Pos.Filename), DefaultFilename)
	}
	if !filepath.IsAbs(output) {
		output = filepath.Join(dir, output)
	}
	outDir := filepath.Dir(output)
	for _, pkg := range prog.Packages {
		for _, f := range pkg.GoFiles {
			if filepath.Dir(f) != outDir {
				continue
			}
			if app := prog.Application; app != nil && app.Package != pkg {
				diags.Report(diag.OutputPackage, app.Pos, "-out %s is in package %s, but runApp must be generated in package %s, which declares %s",
					output, pkg.PkgPath, app.Package.PkgPath, analysis.ApplicationName)
				return nil, ""
			}
			return pkg, output
		}
	}
	diags.Report(diag.OutputDirectory, token.Position{}, "output directory %s does not contain any of the scanned packages", outDir)
	return nil, ""
}

// checkReserved reports user declarations that clash with the identifiers
// declared by the generated file.
func checkReserved(pkg *packages.Package, diags *diag.List) {
	for _, name := range analysis.GeneratedIdents {
		if obj := pkg.Types.Scope().Lookup(name); obj != nil {
			diags.Report(diag.Reserved, pkg.Fset.Position(obj.Pos()), "%s is reserved for code generated by newman; rename it", name)
		}
	}
}

func sorted(l diag.List) diag.List {
	l.Sort()
	return l
}

func orDot(s string) string {
	if s == "" {
		return "."
	}
	return s
}

// AsDiagnostics returns the diagnostics carried by err, if err came from Run
// because of problems in the user's code.
func AsDiagnostics(err error) (diag.List, bool) {
	var l diag.List
	if errors.As(err, &l) {
		return l, true
	}
	return nil, false
}
