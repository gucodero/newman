// Package codegen is the third stage of the newman generator: it renders a
// validated dependency graph as Go source.
//
// The generated file declares, in the output package:
//
//   - newmanModules: one method per module. Singleton modules are cached in a
//     newman.Lazy field and built on first use; factory modules call their
//     constructor on every resolution, with the constructors of their factory
//     dependencies written inline (see inlineBudget).
//   - newmanInstance: a package variable with every module. Its zero value is
//     ready to use, so runApp neither allocates nor synchronizes anything
//     before resolving its parameters.
//   - (*newmanModules).setup: creates the *newman.Container on the first call
//     of newmanContainer, with newman.NewLazyContainer, so nothing is
//     registered until its first lookup. runApp never looks anything up.
//   - (*newmanModules).register: registers each module in the container, with
//     newman.Bind or, for modules marked with //newman:named,
//     newman.BindNamed. The container calls it before its first lookup.
//   - newmanContainer(): the container, for newman.Resolve[T].
//   - (*newmanModules).close and newmanClose(), only when some singleton has a
//     Close method: close the singletons that were built, dependents first,
//     and empty them and the singletons that depend on them, so the next
//     resolution builds them again instead of handing out closed values.
//   - runApp(app): resolves the parameters of NewmanApplication by calling the
//     typed module methods directly (no reflection) and invokes app. When
//     there is something to close, it calls close before returning.
//   - newmanReplace(t), newmanReplacer and newmanReplacements: replace modules
//     for the rest of a test. A replaced singleton is stored in its Lazy slot,
//     so reading it costs nothing more; factory methods check
//     m.replacements, nil outside tests, and while it is set they stop
//     inlining their factory dependencies so replacements reach them too.
//   - newmanScope, newmanBeginScope and End, only when there is a NewmanScope
//     or a scoped module: a scope holds the values of NewmanScope and a
//     newman.Lazy field per scoped module, in a single allocation. The modules
//     that need a scope (scoped ones and the factories that depend on them)
//     are methods of *newmanScope, which reach the other modules through
//     newmanInstance. End closes the scoped modules that were built.
//
// setup, register and close are methods, so they add no identifier to the
// package. Module methods are named after their constructors (see
// nameModules: userRepositorySingleton, buildUserRepositorySingleton,
// sqlStoreSingletonAsStore, allRoute), so they never take those names.
//
// A module added by //newman:bind is a method that returns the value of its
// constructor's module (sqlStoreSingletonAsStore); a newman.All is a method
// that calls the method of each module of the type (allRoute); a factory with
// //newman:arg parameters has them as parameters of its method, which is
// what its newman.Provider1 (or Provider2, Provider3) receives. None of them
// is ever inlined, so that their replacements apply. runApp builds the
// singletons marked with //newman:eager before resolving its parameters.
package codegen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/depgraph"
	"github.com/keltam-labs/newman/internal/diag"
	"golang.org/x/tools/go/packages"
)

// header is the first line of every generated file.
const header = analysis.Header

// kind says what a module is in generated code, and so how its method
// obtains its value.
type kind int

const (
	kindSingleton  kind = iota // cached in a newman.Lazy field of newmanModules
	kindScoped                 // cached in a newman.Lazy field of newmanScope
	kindFactory                // built on every call
	kindInput                  // a value of NewmanScope: a field of newmanScope
	kindBound                  // //newman:bind: the value of its constructor's module
	kindCollection             // newman.All: the values of every module of a type
)

// module is a provider plus the identifiers chosen for it in generated code.
type module struct {
	p    *analysis.Provider
	kind kind
	// inScope is set for the modules that need a scope: their methods are
	// methods of *newmanScope, and the others of *newmanModules.
	inScope bool
	// method is the getter, m.<method>() or s.<method>() (T, error); for a
	// scope input, the field of newmanScope that holds it.
	method string
	// build builds the value of a singleton or scoped module. For a factory
	// it is its body without inlining, used while modules are replaced in a
	// test.
	build string
	field string // singleton and scoped only: newman.Lazy[T] slot
	// replacer is the exported name of the newmanReplacer method, or "" for
	// a module that cannot be replaced (a scope input or a collection).
	replacer string
}

// recv is the receiver of the module's methods: s in a method of
// *newmanScope, m in one of *newmanModules.
func (m *module) recv() string {
	if m.inScope {
		return "s"
	}
	return "m"
}

// reach is the expression on which a method of m calls the method of dep: its
// own receiver, or newmanInstance for a module of newmanModules from a method
// of *newmanScope.
func (m *module) reach(dep *module) string {
	if m.inScope && !dep.inScope {
		return "newmanInstance"
	}
	return m.recv()
}

// receiver returns the receiver declaration of the module's methods and the
// expression of the replacements.
func (m *module) receiver() (decl, replacements string) {
	if m.inScope {
		return m.recv() + " *newmanScope", "newmanInstance.replacements"
	}
	return m.recv() + " *newmanModules", m.recv() + ".replacements"
}

// cached reports whether the module keeps its value in a newman.Lazy slot.
func (m *module) cached() bool { return m.kind == kindSingleton || m.kind == kindScoped }

type generator struct {
	g       *depgraph.Graph
	imports *importSet
	modules map[*analysis.Provider]*module
	order   []*module
	sizes   map[*analysis.Provider]int // memo of inlineSize
	// users maps a module to those that keep a value of it, built by
	// dependents on its first call.
	users map[*analysis.Provider][]*analysis.Provider
	// hidden are the names of the types that inBody found hidden.
	hidden map[string]bool
	buf    bytes.Buffer
}

// Generate renders the source of newman_gen.go for package pkg. The error
// is a diag.List when the code cannot be written for the types that the
// package declares.
func Generate(g *depgraph.Graph, pkg *packages.Package) ([]byte, error) {
	out := pkg.Types
	gen := &generator{
		g:       g,
		imports: newImportSet(out),
		modules: make(map[*analysis.Provider]*module),
		sizes:   make(map[*analysis.Provider]int),
		hidden:  make(map[string]bool),
	}
	gen.nameModules()

	gen.writeModulesType()
	gen.writeInstance()
	gen.writeContainer()
	closes := gen.writeClose()
	gen.writeReplace()
	if g.Application != nil {
		gen.writeRunApp(closes)
	} else {
		gen.writeStart(closes)
	}
	gen.writeScope()
	for _, m := range gen.order {
		gen.writeModule(m)
	}
	if len(gen.hidden) > 0 {
		var diags diag.List
		for _, name := range slices.Sorted(maps.Keys(gen.hidden)) {
			var pos token.Position
			if obj := out.Scope().Lookup(name); obj != nil {
				pos = pkg.Fset.Position(obj.Pos())
			}
			diags.Report(diag.HiddenType, pos, "type %s has the name of a variable of the code generated by newman, which could not refer to the type; rename it", name)
		}
		diags.Sort()
		return nil, diags
	}

	var src bytes.Buffer
	src.WriteString(header + "\n\n")
	fmt.Fprintf(&src, "package %s\n\n", out.Name())
	gen.imports.write(&src)
	src.Write(gen.buf.Bytes())

	formatted, err := format.Source(src.Bytes())
	if err != nil {
		return src.Bytes(), fmt.Errorf("newman: formatting generated code: %w", err)
	}
	return formatted, nil
}

func (gen *generator) printf(format string, args ...any) {
	fmt.Fprintf(&gen.buf, format, args...)
}

func (gen *generator) typ(t types.Type) string {
	return types.TypeString(t, gen.imports.qualifier)
}

// inBody returns typ, a type spelled by typ or providerType, after checking
// that a generated function can use it in a statement of its body, where the
// variables named in locals are in scope. A type of the output package with
// one of those names would be hidden there by the variable, so Generate
// reports it instead of writing code that does not compile. Signatures need
// no check: the names of the receiver, the parameters and the results are
// not in scope in them.
func (gen *generator) inBody(typ string, locals ...string) string {
	expr, err := parser.ParseExpr(typ)
	if err != nil {
		return typ // format.Source reports what is wrong
	}
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.SelectorExpr:
			return false // a type of another package
		case *ast.Field:
			ast.Inspect(n.Type, visit) // not the names of fields and methods
			return false
		case *ast.Ident:
			// Without a package, it is a type of the output package or a
			// predeclared one, which no local is named after.
			if slices.Contains(locals, n.Name) {
				gen.hidden[n.Name] = true
			}
		}
		return true
	}
	ast.Inspect(expr, visit)
	return typ
}

func (gen *generator) funcRef(fn *types.Func) string {
	if q := gen.imports.qualifier(fn.Pkg()); q != "" {
		return q + "." + fn.Name()
	}
	return fn.Name()
}

func (gen *generator) newman() string { return gen.imports.name(analysis.RuntimePath, "newman") }

// errorsJoin spells errors.Join.
func (gen *generator) errorsJoin() string { return gen.imports.name("errors", "errors") + ".Join" }

// collectErr is the statement that keeps a Close error in the local out; see
// writeDrop.
const collectErr = "out = append(out, %s)"

// writeIfReplaced writes the statement with which the method of m returns
// the value of its replacement, if it has one: repl is the expression of the
// replacements, nil outside tests.
func (gen *generator) writeIfReplaced(m *module, repl string) {
	gen.printf("if p0 := %s; p0 != nil && p0.%s != nil {\nreturn p0.%s()\n}\n", repl, m.method, m.method)
}

// argParams returns the parameters of the method of a module whose
// constructor takes //newman:arg arguments ("a0 UserID, a1 Region") and the
// names a0, a1...; both empty for other modules.
func (gen *generator) argParams(p *analysis.Provider) (decl string, names []string) {
	args := p.ArgTypes()
	parts := make([]string, len(args))
	names = make([]string, len(args))
	for i, t := range args {
		names[i] = argName(i)
		parts[i] = names[i] + " " + gen.typ(t)
	}
	return strings.Join(parts, ", "), names
}

// typeList spells types for generated code, separated by commas.
func (gen *generator) typeList(ts []types.Type) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = gen.typ(t)
	}
	return strings.Join(parts, ", ")
}

// funcType is the type of the method of a module: func() (T, error), or
// func(A) (T, error) and the like when its constructor takes arguments.
func (gen *generator) funcType(p *analysis.Provider) string {
	return fmt.Sprintf("func(%s) (%s, error)", gen.typeList(p.ArgTypes()), gen.typ(p.Type))
}

// providerType spells newman.ProviderN[A..., T] for a module whose
// constructor takes arguments.
func (gen *generator) providerType(p *analysis.Provider) string {
	args := p.ArgTypes()
	return fmt.Sprintf("%s.Provider%d[%s, %s]", gen.newman(), len(args), gen.typeList(args), gen.typ(p.Type))
}
