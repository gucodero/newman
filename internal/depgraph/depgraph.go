// Package depgraph is the second stage of the newman generator: it links every
// constructor parameter to the provider of its type and builds a directed
// acyclic graph with github.com/dominikbraun/graph.
//
// Edges go from a consumer to its dependency. Cycle prevention is enabled, so
// an edge that would close a cycle is rejected; the cycle is then
// reconstructed with a shortest-path search and reported with its full path.
//
// It also checks the scopes: a module that needs a scope (a scoped module, a
// value of NewmanScope or a factory that depends on one of them) cannot be a
// dependency of a singleton or of NewmanApplication, which outlive scopes.
//
// A parameter of type newman.All[T] adds a module that depends on every
// module of T; a module added by //newman:bind depends on the module of its
// constructor; and a module with //newman:arg parameters can only be received
// through a provider with the same argument types.
package depgraph

import (
	"go/token"

	"github.com/dominikbraun/graph"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

// Graph is a validated, acyclic dependency graph.
type Graph struct {
	// Order lists every provider with its dependencies before itself.
	Order []*analysis.Provider
	// Deps maps a provider to the providers of its dependencies, parallel
	// to its Params: those of the parameters of a constructor, with nil for
	// a //newman:arg parameter; the module of its constructor, for a module
	// added by //newman:bind; the modules of T, for a newman.All[T].
	Deps map[*analysis.Provider][]*analysis.Provider
	// Application is the entry point, or nil.
	Application *analysis.Application
	// AppDeps are the providers of the Application parameters, in order.
	AppDeps []*analysis.Provider
	// Scope is the NewmanScope declaration, or nil.
	Scope *analysis.ScopeDecl
	// InScope holds the providers that need a scope: scoped modules, scope
	// inputs and the factories that depend on any of them, directly or not.
	InScope map[*analysis.Provider]bool

	dag graph.Graph[int, int]
	// vertices are the providers by vertex, for WriteDOT.
	vertices []*analysis.Provider
}

// builder carries the state used while constructing a Graph.
type builder struct {
	prog      *analysis.Program
	providers []*analysis.Provider // canonical providers; vertex i is providers[i]
	// appID is the vertex of NewmanApplication. It is not an index of
	// providers, which grows with the newman.All modules.
	appID int
	// deps maps each provider to those of its parameters; a newman.All[T]
	// module, added to providers when a parameter needs it, to the modules
	// of T.
	deps   map[*analysis.Provider][]*analysis.Provider
	dag    graph.Graph[int, int]
	diags  diag.List
	cycles map[string]bool // cycles already reported, by canonicalCycle

	// In a rooted build, parent records the path by which a vertex was
	// reached, and pending holds the vertices to link.
	parent     map[int]int
	pending    []int
	duplicates map[int][]*analysis.Provider
}

// Build links the providers and the application of prog into a DAG. It
// reports, as diagnostics, duplicated providers, missing providers (with
// hints) and circular dependencies. A nil Graph is returned when any error
// diagnostic was produced.
func Build(prog *analysis.Program) (*Graph, diag.List) {
	return BuildRoots(prog, nil)
}

// BuildRoots builds the closure of roots and the entry. Nil roots link every candidate.
func BuildRoots(prog *analysis.Program, roots []ModuleKey) (*Graph, diag.List) {
	b := &builder{
		prog:   prog,
		appID:  -1,
		dag:    graph.New(graph.IntHash, graph.Directed(), graph.PreventCycles()),
		cycles: make(map[string]bool),
		deps:   make(map[*analysis.Provider][]*analysis.Provider),
	}
	if roots != nil {
		b.parent = make(map[int]int)
		b.duplicates = make(map[int][]*analysis.Provider)
	}
	b.dedupe()
	if prog.Application != nil {
		_ = b.dag.AddVertex(b.appID,
			graph.VertexAttribute("label", analysis.ApplicationName),
			graph.VertexAttribute("shape", "doubleoctagon"))
	}

	var appDeps []*analysis.Provider
	if roots == nil {
		for i := range b.providers {
			b.linkProvider(i)
		}
		if app := prog.Application; app != nil {
			appDeps = b.link(b.appID, analysis.ApplicationName, app.Params)
		}
	} else {
		appDeps = b.linkRoots(roots)
	}
	if b.diags.HasErrors() {
		return nil, b.diags
	}
	order := b.order()
	if b.diags.HasErrors() {
		return nil, b.diags
	}

	g := &Graph{
		vertices:    b.providers,
		Order:       order,
		Deps:        b.deps,
		Application: prog.Application,
		AppDeps:     appDeps,
		Scope:       prog.Scope,
		InScope:     inScope(order, b.deps),
		dag:         b.dag,
	}
	b.checkScopes(g)
	if b.diags.HasErrors() {
		return nil, b.diags
	}
	b.warnCaptive(g)
	return g, b.diags
}

// order lists every provider with its dependencies before itself.
func (b *builder) order() []*analysis.Provider {
	sorted, err := graph.StableTopologicalSort(b.dag, func(a, c int) bool { return a < c })
	if err != nil {
		b.diags.Report(diag.Internal, token.Position{}, "computing initialization order: %v", err)
		return nil
	}
	// Edges point from consumers to dependencies, so the topological order
	// lists consumers first; reverse it.
	var out []*analysis.Provider
	for i := len(sorted) - 1; i >= 0; i-- {
		if sorted[i] != b.appID {
			out = append(out, b.providers[sorted[i]])
		}
	}
	return out
}

// add appends p to the providers and adds its vertex, which keeps vertex i
// being providers[i], and returns the vertex.
func (b *builder) add(p *analysis.Provider) int {
	id := len(b.providers)
	b.providers = append(b.providers, p)
	_ = b.dag.AddVertex(id, vertexAttrs(p)...)
	return id
}

// linkProvider links an ordinary provider or a binding. Collections are
// linked when created.
func (b *builder) linkProvider(id int) {
	p := b.providers[id]
	if p.Kind() == analysis.KindBound {
		b.deps[p] = b.linkBound(id, p)
	} else if p.Kind() != analysis.KindCollection {
		b.deps[p] = b.link(id, p.Name(), p.Params)
	}
}
