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
package depgraph

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"io"
	"strings"

	"github.com/dominikbraun/graph"
	"github.com/dominikbraun/graph/draw"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/analysis"
	"github.com/gucodero/newman/internal/diag"
)

// Graph is a validated, acyclic dependency graph.
type Graph struct {
	// Order lists every provider with its dependencies before itself.
	Order []*analysis.Provider
	// Deps maps a provider to the providers of its parameters, in parameter
	// order.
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
}

// builder carries the state used while constructing a Graph.
type builder struct {
	prog      *analysis.Program
	providers []*analysis.Provider // canonical providers; vertex i is providers[i]
	appID     int
	dag       graph.Graph[int, int]
	diags     diag.List
	cycles    map[string]bool
}

// Build links the providers and the application of prog into a DAG. It
// reports, as diagnostics, duplicated providers, missing providers (with
// hints) and circular dependencies. A nil Graph is returned when any error
// diagnostic was produced.
func Build(prog *analysis.Program) (*Graph, diag.List) {
	b := &builder{
		prog:   prog,
		dag:    graph.New(graph.IntHash, graph.Directed(), graph.PreventCycles()),
		cycles: make(map[string]bool),
	}
	b.dedupe()
	b.appID = len(b.providers)

	for i, p := range b.providers {
		_ = b.dag.AddVertex(i, vertexAttrs(p)...)
	}
	if prog.Application != nil {
		_ = b.dag.AddVertex(b.appID,
			graph.VertexAttribute("label", analysis.ApplicationName),
			graph.VertexAttribute("shape", "doubleoctagon"))
	}

	g := &Graph{
		Deps:        make(map[*analysis.Provider][]*analysis.Provider),
		Application: prog.Application,
		Scope:       prog.Scope,
		InScope:     make(map[*analysis.Provider]bool),
		dag:         b.dag,
	}
	for i, p := range b.providers {
		g.Deps[p] = b.link(i, p.Params, p.DepTypes, p.Deferred, p.Inject, p.Name())
	}
	if app := prog.Application; app != nil {
		g.AppDeps = b.link(b.appID, app.Params, app.DepTypes, app.Deferred, app.Inject, analysis.ApplicationName)
	}
	if b.diags.HasErrors() {
		return nil, b.diags
	}

	order, err := graph.StableTopologicalSort(b.dag, func(a, c int) bool { return a < c })
	if err != nil {
		b.diags.Errorf(token.Position{}, "computing initialization order: %v", err)
		return nil, b.diags
	}
	// Edges point from consumers to dependencies, so the topological order
	// lists consumers first; reverse it.
	for i := len(order) - 1; i >= 0; i-- {
		if order[i] != b.appID {
			g.Order = append(g.Order, b.providers[order[i]])
		}
	}
	b.checkScopes(g)
	if b.diags.HasErrors() {
		return nil, b.diags
	}
	b.warnCaptive(g)
	return g, b.diags
}

// checkScopes fills g.InScope and reports singletons and the application that
// depend on a module that needs a scope, even through a newman.Provider: they
// outlive every scope, so there is no scope to take it from.
func (b *builder) checkScopes(g *Graph) {
	for _, p := range g.Order {
		if p.Scope == newman.ScopeScoped {
			g.InScope[p] = true
			continue
		}
		for _, d := range g.Deps[p] {
			if g.InScope[d] && p.Scope == newman.ScopeFactory {
				g.InScope[p] = true
			}
		}
	}
	check := func(what, name string, params []*types.Var, deps []*analysis.Provider, hint string) {
		for i, d := range deps {
			if !g.InScope[d] {
				continue
			}
			path := []string{name}
			end := d
			for end.Scope != newman.ScopeScoped {
				path = append(path, end.Name())
				for _, e := range g.Deps[end] {
					if g.InScope[e] {
						end = e
						break
					}
				}
			}
			path = append(path, end.Name())
			e := b.diags.Errorf(b.posOf(params[i]), "%s cannot depend on %s, which is scoped: there is one per scope, and %s outlives every scope",
				what, end.Describe(), what)
			if len(path) > 2 {
				e.Details = append(e.Details, "path: "+strings.Join(path, " -> "))
			}
			e.Details = append(e.Details, hint)
			return // one diagnostic per consumer
		}
	}
	for _, p := range g.Order {
		if p.Scope == newman.ScopeSingleton {
			check("singleton "+p.Name(), p.Name(), p.Params, g.Deps[p],
				"make it scoped too (New<Name>Scoped), or pass the value as an argument to the method that needs it")
		}
	}
	if app := g.Application; app != nil {
		check(analysis.ApplicationName, analysis.ApplicationName, app.Params, g.AppDeps,
			"resolve it inside a scope: newmanBeginScope(...) and its methods")
	}
}

// sameKey reports whether two providers provide the same module: the same
// type and the same identifier ("" for the default module).
func sameKey(p, q *analysis.Provider) bool {
	return p.Named == q.Named && types.Identical(p.Type, q.Type)
}

// dedupe keeps the first provider of each module key and reports the rest.
func (b *builder) dedupe() {
	reported := make(map[int]bool)
	for i, p := range b.prog.Providers {
		if reported[i] {
			continue
		}
		var dups []*analysis.Provider
		for j := i + 1; j < len(b.prog.Providers); j++ {
			if q := b.prog.Providers[j]; sameKey(p, q) {
				dups = append(dups, q)
				reported[j] = true
			}
		}
		b.providers = append(b.providers, p)
		if len(dups) == 0 {
			continue
		}
		msg := "multiple providers for %s; a type must have at most one default constructor; give the others an identifier with //newman:named <name>"
		if p.Named != "" {
			msg = "multiple providers for %s; each identifier must be used by one constructor of the type"
		}
		d := b.diags.Errorf(p.Pos, msg, p.KeyString())
		for _, q := range append([]*analysis.Provider{p}, dups...) {
			d.Details = append(d.Details, fmt.Sprintf("%s at %s", q.Name(), q.Pos))
		}
	}
}

// lookup returns the vertex of the provider of t with the given identifier
// ("" for the default module), or -1.
func (b *builder) lookup(t types.Type, name string) int {
	for i, p := range b.providers {
		if p.Named == name && types.Identical(p.Type, t) {
			return i
		}
	}
	return -1
}

// namedOf returns the providers of t that have an identifier.
func (b *builder) namedOf(t types.Type) []*analysis.Provider {
	var out []*analysis.Provider
	for _, p := range b.providers {
		if p.Named != "" && types.Identical(p.Type, t) {
			out = append(out, p)
		}
	}
	return out
}

// link adds one edge per parameter of the consumer vertex and returns the
// providers of those parameters. needs holds the module type each parameter
// needs (T for a newman.Provider[T]), deferred which parameters are providers
// and names the identifier each parameter asks for, "" for the default module.
//
// Provider parameters are edges too: calling a provider from the constructor
// that receives it would build the cycle anyway.
func (b *builder) link(from int, params []*types.Var, needs []types.Type, deferred []bool, names []string, consumer string) []*analysis.Provider {
	deps := make([]*analysis.Provider, 0, len(params))
	for i, v := range params {
		name := ""
		if i < len(names) {
			name = names[i]
		}
		to := b.lookup(needs[i], name)
		if to < 0 {
			b.reportMissing(v, needs[i], deferred[i], name, consumer)
			deps = append(deps, nil)
			continue
		}
		deps = append(deps, b.providers[to])
		var attrs []func(*graph.EdgeProperties)
		if deferred[i] {
			attrs = append(attrs, graph.EdgeAttribute("style", "dashed"), graph.EdgeAttribute("label", "Provider"))
		}
		err := b.dag.AddEdge(from, to, attrs...)
		switch {
		case err == nil, errors.Is(err, graph.ErrEdgeAlreadyExists):
		case errors.Is(err, graph.ErrEdgeCreatesCycle):
			b.reportCycle(from, to)
		default:
			b.diags.Errorf(b.pos(from), "adding dependency %s -> %s: %v", b.label(from), b.label(to), err)
		}
	}
	return deps
}

// reportMissing reports that parameter v needs a module of type t that does
// not exist. deferred is true when v is a newman.Provider[t].
func (b *builder) reportMissing(v *types.Var, t types.Type, deferred bool, ident, consumer string) {
	pos := b.posOf(v)
	want := analysis.TypeString(t)
	name := v.Name()
	if name == "" || name == "_" {
		name = "#" + fmt.Sprint(b.paramIndex(v))
	}
	if deferred {
		name += " (" + analysis.TypeString(v.Type()) + ")"
	}
	named := b.namedOf(t)
	idents := make([]string, len(named))
	for i, p := range named {
		idents[i] = p.Named
	}

	if ident != "" {
		d := b.diags.Errorf(pos, "no provider for %s named %q, required by parameter %s of %s", want, ident, name, consumer)
		if len(idents) > 0 {
			d.Details = append(d.Details, fmt.Sprintf("named providers of %s: %s", want, strings.Join(idents, ", ")))
		}
		if b.lookup(t, "") >= 0 {
			d.Details = append(d.Details, fmt.Sprintf("%s also has a default provider; remove %s from //newman:inject to use it", want, name))
		}
		d.Details = append(d.Details, fmt.Sprintf("declare a constructor that returns %s with //newman:named %s above it", want, ident))
		return
	}
	if len(named) > 0 {
		d := b.diags.Errorf(pos, "no default provider for %s, required by parameter %s of %s", want, name, consumer)
		d.Details = append(d.Details,
			fmt.Sprintf("%s has named providers %s: choose one with //newman:inject %s=<name>", want, strings.Join(idents, ", "), name),
			fmt.Sprintf("or declare a constructor that returns %s without //newman:named", want))
		return
	}

	d := b.diags.Errorf(pos, "no provider for %s, required by parameter %s of %s", want, name, consumer)
	for _, p := range b.providers {
		switch {
		case isPointerTo(t, p.Type) || isPointerTo(p.Type, t):
			d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s; did you mean that type?", p.Name(), p.TypeString()))
		case types.IsInterface(t) && types.AssignableTo(p.Type, t):
			d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s, which implements %s; make it return %s to bind it",
				p.Name(), p.TypeString(), want, want))
		}
	}
	d.Details = append(d.Details, fmt.Sprintf("declare a constructor New<Name>Factory or New<Name>Singleton that returns %s", want))
}

// reportCycle is called when the edge from -> to was rejected because to
// already reaches from. The cycle is from -> to -> ... -> from.
func (b *builder) reportCycle(from, to int) {
	cycle := []int{from}
	if from == to {
		cycle = append(cycle, from)
	} else {
		path, err := graph.ShortestPath(b.dag, to, from)
		if err != nil {
			path = []int{to, from}
		}
		cycle = append(cycle, path...)
	}
	key := canonicalCycle(cycle)
	if b.cycles[key] {
		return
	}
	b.cycles[key] = true

	d := b.diags.Errorf(b.pos(from), "circular dependency detected")
	for i, id := range cycle {
		prefix := "   "
		if i > 0 {
			prefix = "-> "
		}
		d.Details = append(d.Details, prefix+b.label(id))
	}
}

// canonicalCycle returns a key identifying a cycle regardless of the vertex
// it starts from.
func canonicalCycle(cycle []int) string {
	ring := cycle[:len(cycle)-1]
	start := 0
	for i, v := range ring {
		if v < ring[start] {
			start = i
		}
	}
	var sb strings.Builder
	for i := range ring {
		fmt.Fprintf(&sb, "%d,", ring[(start+i)%len(ring)])
	}
	return sb.String()
}

// warnCaptive warns about singletons that depend on factories: the singleton
// captures a single instance of the factory's value for its whole life. A
// newman.Provider of the factory is the fix, so it is not warned about.
func (b *builder) warnCaptive(g *Graph) {
	for _, p := range b.providers {
		if p.Scope != newman.ScopeSingleton {
			continue
		}
		for i, dep := range g.Deps[p] {
			if dep.Scope == newman.ScopeFactory && !p.Deferred[i] && !g.InScope[dep] {
				d := b.diags.Warnf(p.Pos, "singleton %s depends on factory %s; it will keep a single %s for its whole life",
					p.Name(), dep.Name(), dep.KeyString())
				d.Details = append(d.Details, fmt.Sprintf("to get a new one when needed, declare the parameter as newman.Provider[%s]", dep.TypeString()))
			}
		}
	}
}

func (b *builder) label(id int) string {
	if id == b.appID {
		return analysis.ApplicationName
	}
	return b.providers[id].Describe()
}

func (b *builder) pos(id int) token.Position {
	if id == b.appID {
		return b.prog.Application.Pos
	}
	return b.providers[id].Pos
}

func (b *builder) posOf(v *types.Var) token.Position {
	for _, pkg := range b.prog.Packages {
		if pkg.Types == v.Pkg() {
			return pkg.Fset.Position(v.Pos())
		}
	}
	return token.Position{}
}

func (b *builder) paramIndex(v *types.Var) int {
	for _, p := range b.providers {
		for i, q := range p.Params {
			if q == v {
				return i
			}
		}
	}
	if app := b.prog.Application; app != nil {
		for i, q := range app.Params {
			if q == v {
				return i
			}
		}
	}
	return -1
}

func isPointerTo(ptr, elem types.Type) bool {
	p, ok := ptr.(*types.Pointer)
	return ok && types.Identical(p.Elem(), elem)
}

func vertexAttrs(p *analysis.Provider) []func(*graph.VertexProperties) {
	label := fmt.Sprintf(`%s\n%s (%s)`, p.KeyString(), p.Name(), p.Scope)
	if p.Input != nil {
		label = fmt.Sprintf(`%s\nparameter %s of %s`, p.KeyString(), p.Input.Name(), p.Name())
	}
	attrs := []func(*graph.VertexProperties){
		graph.VertexAttribute("label", strings.ReplaceAll(label, `"`, `\"`)),
	}
	switch {
	case p.Input != nil:
		attrs = append(attrs, graph.VertexAttribute("shape", "oval"))
	case p.Scope == newman.ScopeSingleton:
		attrs = append(attrs, graph.VertexAttribute("shape", "box"), graph.VertexAttribute("style", "bold"))
	case p.Scope == newman.ScopeScoped:
		attrs = append(attrs, graph.VertexAttribute("shape", "box"), graph.VertexAttribute("style", "rounded"))
	default:
		attrs = append(attrs, graph.VertexAttribute("shape", "box"), graph.VertexAttribute("style", "dashed"))
	}
	return attrs
}

// WriteDOT writes the graph in Graphviz DOT format. Singletons are drawn with
// bold boxes, factories with dashed boxes, scoped modules with rounded boxes
// and the values of NewmanScope with ovals.
func (g *Graph) WriteDOT(w io.Writer) error {
	return draw.DOT(g.dag, w, draw.GraphAttribute("rankdir", "LR"))
}
