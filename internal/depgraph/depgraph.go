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
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"io"
	"slices"
	"sort"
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
	// collected maps each newman.All[T] module, added to providers when a
	// parameter needs it, to the modules of T.
	collected map[*analysis.Provider][]*analysis.Provider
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
		prog:      prog,
		dag:       graph.New(graph.IntHash, graph.Directed(), graph.PreventCycles()),
		cycles:    make(map[string]bool),
		collected: make(map[*analysis.Provider][]*analysis.Provider),
	}
	b.dedupe()
	// Not an index of providers, which grows with the newman.All modules.
	b.appID = -1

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
		if p.Bound != nil {
			g.Deps[p] = b.linkBound(i, p)
			continue
		}
		g.Deps[p] = b.link(i, consumer{p.Name(), p.Params, p.DepTypes, p.Deferred, p.DeferredArgs, p.Inject, p.Args})
	}
	if app := prog.Application; app != nil {
		g.AppDeps = b.link(b.appID, consumer{analysis.ApplicationName, app.Params, app.DepTypes, app.Deferred, app.DeferredArgs, app.Inject, nil})
	}
	for p, elems := range b.collected {
		g.Deps[p] = elems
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
		if p.Scope == newman.ScopeSingleton && p.Bound == nil {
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

// consumer describes the parameters of a constructor or of NewmanApplication,
// as in analysis.Provider.
type consumer struct {
	name         string
	params       []*types.Var
	needs        []types.Type
	deferred     []bool
	deferredArgs [][]types.Type
	names        []string
	args         []bool // nil, or the //newman:arg parameters, which are skipped
}

// link adds one edge per parameter of the consumer vertex and returns the
// providers of those parameters, nil for a //newman:arg parameter. needs holds
// the module type each parameter needs (T for a newman.Provider[T]), deferred
// which parameters are providers and names the identifier each parameter asks
// for, "" for the default module.
//
// Provider parameters are edges too: calling a provider from the constructor
// that receives it would build the cycle anyway.
func (b *builder) link(from int, c consumer) []*analysis.Provider {
	deps := make([]*analysis.Provider, 0, len(c.params))
	for i, v := range c.params {
		if c.args != nil && c.args[i] {
			deps = append(deps, nil)
			continue
		}
		name := ""
		if i < len(c.names) {
			name = c.names[i]
		}
		to := b.lookup(c.needs[i], name)
		if elem, isAll := analysis.CollectedType(c.needs[i]); isAll && to < 0 {
			to = b.collection(c.needs[i], elem, v)
		}
		if to < 0 {
			b.reportMissing(v, c.needs[i], c.deferred[i], name, c.name)
			deps = append(deps, nil)
			continue
		}
		dep := b.providers[to]
		deps = append(deps, dep)
		b.checkArgs(v, c.deferred[i], c.deferredArgs[i], dep, c.name)
		var attrs []func(*graph.EdgeProperties)
		if c.deferred[i] {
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

// collection adds the module of type all, a newman.All[elem], that collects
// every module of elem, and returns its vertex. v is the first parameter that
// needs it: an empty collection is reported there, as a warning.
func (b *builder) collection(all, elem types.Type, v *types.Var) int {
	id := len(b.providers)
	p := &analysis.Provider{Scope: newman.ScopeFactory, Type: all, Elem: elem, Pos: b.posOf(v)}
	var elems []*analysis.Provider
	for _, q := range b.providers {
		if q.Elem == nil && types.Identical(q.Type, elem) {
			elems = append(elems, q)
		}
	}
	// The default module first, then the named ones by identifier.
	sort.SliceStable(elems, func(i, j int) bool {
		if (elems[i].Named == "") != (elems[j].Named == "") {
			return elems[i].Named == ""
		}
		return elems[i].Named < elems[j].Named
	})
	p.Deferred = make([]bool, len(elems))
	b.providers = append(b.providers, p)
	b.collected[p] = elems
	_ = b.dag.AddVertex(id, vertexAttrs(p)...)
	if len(elems) == 0 {
		d := b.diags.Warnf(p.Pos, "%s is empty: no module provides %s", p.TypeString(), analysis.TypeString(elem))
		for _, q := range b.providers {
			if isPointerTo(elem, q.Type) || isPointerTo(q.Type, elem) {
				d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s; did you mean that type?", q.Name(), q.TypeString()))
			}
		}
	}
	for _, q := range elems {
		if len(q.ArgTypes) > 0 {
			d := b.diags.Errorf(p.Pos, "%s cannot hold %s: its constructor takes arguments (%s)", p.TypeString(), q.Describe(), typeList(q.ArgTypes))
			d.Details = append(d.Details, "remove //newman:arg, or give the module another type")
			continue
		}
		to := slices.Index(b.providers, q)
		err := b.dag.AddEdge(id, to)
		if errors.Is(err, graph.ErrEdgeCreatesCycle) {
			b.reportCycle(id, to)
		}
	}
	return id
}

// checkArgs reports a parameter v that receives dep the wrong way: a module
// with arguments (//newman:arg) is only received through a provider that
// takes the same argument types, and a provider with arguments only gives a
// module that takes them.
func (b *builder) checkArgs(v *types.Var, deferred bool, args []types.Type, dep *analysis.Provider, consumer string) {
	if sameTypes(args, dep.ArgTypes) {
		return
	}
	pos, name := b.posOf(v), b.paramName(v)
	want := providerType(dep)
	switch {
	case len(dep.ArgTypes) > 0 && !deferred:
		d := b.diags.Errorf(pos, "parameter %s of %s cannot receive %s: its constructor takes arguments (%s)", name, consumer, dep.Describe(), typeList(dep.ArgTypes))
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s and call it with them", want))
	case len(dep.ArgTypes) > 0:
		d := b.diags.Errorf(pos, "parameter %s of %s has type %s, but %s takes arguments (%s)", name, consumer, analysis.TypeString(v.Type()), dep.Describe(), typeList(dep.ArgTypes))
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s", want))
	default:
		d := b.diags.Errorf(pos, "parameter %s of %s has type %s, but %s takes no arguments", name, consumer, analysis.TypeString(v.Type()), dep.Describe())
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s, or mark parameters of its constructor with //newman:arg", want))
	}
}

// providerType spells the provider through which a module is received:
// newman.Provider[T], or newman.Provider1[A, T] and the like when its
// constructor takes arguments.
func providerType(p *analysis.Provider) string {
	if len(p.ArgTypes) == 0 {
		return "newman.Provider[" + p.TypeString() + "]"
	}
	return fmt.Sprintf("newman.Provider%d[%s, %s]", len(p.ArgTypes), typeList(p.ArgTypes), p.TypeString())
}

func typeList(ts []types.Type) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = analysis.TypeString(t)
	}
	return strings.Join(parts, ", ")
}

func sameTypes(a, b []types.Type) bool {
	return slices.EqualFunc(a, b, types.Identical)
}

// linkBound adds the edge from a module added by //newman:bind to the module
// of its constructor, and returns the latter as its only dependency.
func (b *builder) linkBound(from int, p *analysis.Provider) []*analysis.Provider {
	to := -1
	for i, q := range b.providers {
		if q == p.Bound {
			to = i
		}
	}
	if to < 0 {
		return []*analysis.Provider{nil} // the constructor is a reported duplicate
	}
	err := b.dag.AddEdge(from, to, graph.EdgeAttribute("style", "dotted"), graph.EdgeAttribute("label", "bind"))
	if errors.Is(err, graph.ErrEdgeCreatesCycle) {
		b.reportCycle(from, to)
	}
	return []*analysis.Provider{p.Bound}
}

// reportMissing reports that parameter v needs a module of type t that does
// not exist. deferred is true when v is a newman.Provider[t].
func (b *builder) reportMissing(v *types.Var, t types.Type, deferred bool, ident, consumer string) {
	pos := b.posOf(v)
	want := analysis.TypeString(t)
	name := b.paramName(v)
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
		case types.IsInterface(t) && p.Bound == nil && p.Elem == nil && p.Input == nil && types.AssignableTo(p.Type, t):
			// Only a constructor can take //newman:bind.
			d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s, which implements %s; add //newman:bind %s above it",
				p.Name(), p.TypeString(), want, types.TypeString(t, relativeTo(p.Func.Pkg()))))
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
		if p.Scope != newman.ScopeSingleton || p.Bound != nil {
			continue
		}
		for i, dep := range g.Deps[p] {
			if dep == nil || p.Deferred[i] || g.InScope[dep] {
				continue
			}
			if dep.Elem != nil {
				// A collection holds what its modules give.
				for _, e := range g.Deps[dep] {
					if e.Scope == newman.ScopeFactory {
						d := b.diags.Warnf(p.Pos, "singleton %s depends on factory %s through %s; it will keep a single %s for its whole life",
							p.Name(), e.Name(), dep.TypeString(), e.KeyString())
						d.Details = append(d.Details, fmt.Sprintf("to collect new ones when needed, declare the parameter as newman.Provider[%s]", dep.TypeString()))
					}
				}
				continue
			}
			if dep.Scope == newman.ScopeFactory {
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

// paramName is the name of parameter v, or #<index> when it has none.
func (b *builder) paramName(v *types.Var) string {
	if v.Name() == "" || v.Name() == "_" {
		return "#" + fmt.Sprint(b.paramIndex(v))
	}
	return v.Name()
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

// relativeTo qualifies types with package names, except those of pkg: the
// way code in pkg spells them.
func relativeTo(pkg *types.Package) types.Qualifier {
	return func(p *types.Package) string {
		if p == pkg {
			return ""
		}
		return p.Name()
	}
}

func isPointerTo(ptr, elem types.Type) bool {
	p, ok := ptr.(*types.Pointer)
	return ok && types.Identical(p.Elem(), elem)
}

func vertexAttrs(p *analysis.Provider) []func(*graph.VertexProperties) {
	label := fmt.Sprintf(`%s\n%s (%s)`, p.KeyString(), p.Name(), p.Scope)
	if p.Elem != nil {
		label = fmt.Sprintf(`%s\nevery module of %s`, p.KeyString(), analysis.TypeString(p.Elem))
	}
	if p.Bound != nil {
		label = fmt.Sprintf(`%s\n//newman:bind on %s (%s)`, p.KeyString(), p.Name(), p.Scope)
	}
	if p.Input != nil {
		label = fmt.Sprintf(`%s\nparameter %s of %s`, p.KeyString(), p.Input.Name(), p.Name())
	}
	attrs := []func(*graph.VertexProperties){
		graph.VertexAttribute("label", strings.ReplaceAll(label, `"`, `\"`)),
	}
	switch {
	case p.Input != nil:
		attrs = append(attrs, graph.VertexAttribute("shape", "oval"))
	case p.Elem != nil:
		attrs = append(attrs, graph.VertexAttribute("shape", "box3d"))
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
