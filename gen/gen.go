// Package gen runs newman as a library, as its command does: it analyzes
// the packages, validates the dependency graph and returns the generated
// files, the diagnostics and a description of the program. Other generators,
// such as netman's, use it to chain their output in memory before writing
// anything:
//
//	res, err := gen.Run(ctx, gen.Config{Dir: dir, Patterns: []string{"./..."}})
//	if err != nil { ... }    // the environment failed: no go command, cancelled
//	if !res.OK() { ... }     // problems in the code: res.Diagnostics
//	next := res.Overlay()    // for the next generator
//	err = res.Write()
package gen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"io"
	"maps"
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
	// Empty means the current directory.
	Dir string
	// Patterns select the packages to scan, e.g. "./...". Empty means ".".
	Patterns []string
	// Tags are build tags, added to those of GOFLAGS.
	Tags []string
	// Output is the path of the generated file. Empty means newman_gen.go in
	// the directory of the package that declares NewmanApplication, or else
	// NewmanScope.
	Output string
	// Overlay holds files that are not written yet, by absolute path: the
	// output of a generator that ran before, which newman sees as if it were
	// on disk.
	Overlay map[string][]byte
	// NoVerify skips compiling the packages with the generated code, for a
	// caller that compiles once after all of its generators.
	NoVerify bool
}

// Result is the outcome of a run. When there are errors, only Diagnostics
// is set.
type Result struct {
	// Path is the absolute path of newman_gen.go, and Source its content.
	Path   string
	Source []byte
	// Files are the other files that newman writes: the constructors of the
	// struct modules of each package, sorted by path.
	Files []File
	// Diagnostics are the problems found in the code, errors and warnings,
	// sorted by position.
	Diagnostics Diagnostics
	// Program describes the generated code: its modules and how code of the
	// output package reaches them.
	Program *Program

	graph *depgraph.Graph
	out   *types.Package // the package that receives the generated file
}

// File is a generated file besides the one at Result.Path.
type File struct {
	// Path is absolute.
	Path string
	// Source is nil for a file that newman generated before and no longer
	// does, which Write removes.
	Source []byte
}

// OK reports whether there are no errors, so the files can be written.
func (r *Result) OK() bool { return !r.Diagnostics.HasErrors() }

// Overlay returns the files of r for the Overlay of the next generator: the
// new sources, and the files to remove as Go files with only their package
// clause, which the go command reads as empty.
func (r *Result) Overlay() map[string][]byte {
	out := make(map[string][]byte, len(r.Files)+1)
	if r.Source != nil {
		out[r.Path] = r.Source
	}
	for _, f := range r.Files {
		if f.Source != nil {
			out[f.Path] = f.Source
		} else if src, err := os.ReadFile(f.Path); err == nil {
			out[f.Path] = packageClause(src)
		}
	}
	return out
}

// packageClause returns the package clause of a Go file.
func packageClause(src []byte) []byte {
	for line := range bytes.Lines(src) {
		if name, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("package ")); ok {
			return fmt.Appendf(nil, "package %s\n", name)
		}
	}
	return nil
}

// WriteDOT writes the dependency graph in Graphviz format.
func (r *Result) WriteDOT(w io.Writer) error {
	if r.graph == nil {
		return errNotGenerated
	}
	return r.graph.WriteDOT(w)
}

// errNotGenerated is the error of Write, Check and WriteDOT on a Result
// with errors, which has no files.
var errNotGenerated = errors.New("newman: there are errors; nothing was generated")

// Run analyzes the packages selected by cfg and generates the wiring code.
// It returns an error only when it cannot run, as when the go command fails
// or ctx is cancelled; problems in the code are in the Diagnostics of the
// Result.
func Run(ctx context.Context, cfg Config) (*Result, error) {
	res, err := run(ctx, cfg)
	if ctx.Err() != nil {
		return nil, ctx.Err() // go/packages does not always wrap it
	}
	var l diag.List
	if errors.As(err, &l) {
		return &Result{Diagnostics: fromList(sorted(l))}, nil
	}
	return res, err
}

// run is Run with the problems of the code as a diag.List error.
func run(ctx context.Context, cfg Config) (*Result, error) {
	dir, err := filepath.Abs(orDot(cfg.Dir))
	if err != nil {
		return nil, err
	}
	conf, diags, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	if diags.HasErrors() {
		return nil, diags
	}
	var rules []*config.Rule
	if conf != nil {
		rules = conf.Rules
	}
	output := cfg.Output
	if output != "" && !filepath.IsAbs(output) {
		output = filepath.Join(dir, output)
	}
	prog, adiags, err := analysis.Load(analysis.Config{
		Context:  ctx,
		Dir:      dir,
		Patterns: cfg.Patterns,
		Tags:     cfg.Tags,
		Rules:    rules,
		Overlay:  cfg.Overlay,
		Output:   output,
	})
	if err != nil {
		return nil, err
	}
	diags = append(diags, adiags...)
	if diags.HasErrors() {
		return nil, diags
	}

	out, path := outputPackage(prog, dir, cfg.Output, &diags)
	if out != nil {
		checkReserved(out, &diags)
		diags = append(diags, analysis.CheckAccess(prog, out.Types)...)
	}
	if diags.HasErrors() {
		return nil, diags
	}

	g, gdiags := depgraph.Build(prog)
	diags = append(diags, gdiags...)
	if diags.HasErrors() {
		return nil, diags
	}

	src, err := codegen.Generate(g, out)
	var l diag.List
	if errors.As(err, &l) {
		return nil, append(diags, l...)
	}
	if err != nil {
		return nil, err
	}
	files, err := structFiles(prog, g)
	if err != nil {
		return nil, err
	}
	res := &Result{Path: path, Source: src, Diagnostics: fromList(sorted(diags)), Files: files, graph: g, out: out.Types}
	if !cfg.NoVerify {
		vdiags, err := verify(ctx, dir, cfg, prog, res)
		if err != nil {
			return nil, err
		}
		if len(vdiags) > 0 {
			return nil, append(diags, vdiags...)
		}
	}
	res.Program = res.describe()
	return res, nil
}

// verify type-checks the scanned packages with the generated files in
// place, as the build will see them. An error in a generated file is a bug of
// newman; one in the user's code is a wrong use of what newman generates,
// such as runApp called with another function.
func verify(ctx context.Context, dir string, cfg Config, prog *analysis.Program, res *Result) (diag.List, error) {
	// The overlay of the run, with the files of newman blanked: those that
	// are no longer generated stay so.
	overlay := maps.Clone(prog.Overlay)
	if overlay == nil {
		overlay = make(map[string][]byte)
	}
	overlay[res.Path] = res.Source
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
		Context:    ctx,
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:        dir,
		BuildFlags: []string{prog.Tags},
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
	if !r.OK() {
		return errNotGenerated
	}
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
		switch {
		case prog.Application != nil:
			return prog.Application.Package, filepath.Join(filepath.Dir(prog.Application.Pos.Filename), DefaultFilename)
		case prog.Scope != nil:
			// A program with another entry point, such as the serve of
			// netman: newmanBeginScope goes next to NewmanScope.
			return prog.Scope.Package, filepath.Join(filepath.Dir(prog.Scope.Pos.Filename), DefaultFilename)
		}
		diags.Report(diag.NoApplication, token.Position{}, "no %s or %s function found; declare one or pass -out to choose the output package",
			analysis.ApplicationName, analysis.ScopeName)
		return nil, ""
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
