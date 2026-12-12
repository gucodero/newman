package depgraph

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"sort"

	"github.com/dominikbraun/graph"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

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
		id := b.add(p)
		if len(dups) == 0 {
			continue
		}
		if b.parent != nil {
			b.duplicates[id] = dups
		} else {
			b.reportDuplicate(p, dups)
		}
	}
}

func (b *builder) reportDuplicate(p *analysis.Provider, dups []*analysis.Provider) {
	msg := "multiple providers for %s; a type must have at most one default constructor; give the others an identifier with //newman:named <name>"
	if p.Named != "" {
		msg = "multiple providers for %s; each identifier must be used by one constructor of the type"
	}
	d := b.diags.Report(diag.Duplicate, p.Pos, msg, p.KeyString())
	for _, q := range append([]*analysis.Provider{p}, dups...) {
		d.Details = append(d.Details, fmt.Sprintf("%s at %s", q.Name(), q.Pos))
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
// providers of those parameters, nil for a //newman:arg parameter. Each
// parameter needs the module of type Need with the identifier Inject ("" for
// the default module); a newman.All[T] needs the collection of T.
//
// Provider parameters are edges too: calling a provider from the constructor
// that receives it would build the cycle anyway.
func (b *builder) link(from int, consumer string, params []analysis.Param) []*analysis.Provider {
	deps := make([]*analysis.Provider, len(params))
	for i, q := range params {
		if q.Arg {
			continue
		}
		to := b.lookup(q.Need, q.Inject)
		if elem, isAll := analysis.CollectedType(q.Need); isAll && to < 0 {
			to = b.collection(from, q.Need, elem, q.Pos)
		}
		if to < 0 {
			d := b.reportMissing(q, consumer)
			b.addMissingPath(d, from, q)
			continue
		}
		b.reach(from, to)
		deps[i] = b.providers[to]
		b.checkArgs(q, deps[i], consumer)
		if q.Deferred {
			b.addEdge(from, to, graph.EdgeAttribute("style", "dashed"), graph.EdgeAttribute("label", "Provider"))
		} else {
			b.addEdge(from, to)
			// A direct dependency wins over a provider of the same module
			// in an earlier parameter, which drew the edge as its own.
			_ = b.dag.UpdateEdge(from, to, func(e *graph.EdgeProperties) { e.Attributes = map[string]string{} })
		}
	}
	return deps
}

// addEdge adds the edge from -> to, reporting the cycle it would close.
func (b *builder) addEdge(from, to int, attrs ...func(*graph.EdgeProperties)) {
	err := b.dag.AddEdge(from, to, attrs...)
	switch {
	case err == nil, errors.Is(err, graph.ErrEdgeAlreadyExists):
	case errors.Is(err, graph.ErrEdgeCreatesCycle):
		b.reportCycle(from, to)
	default:
		b.diags.Report(diag.Internal, b.pos(from), "adding dependency %s -> %s: %v", b.label(from), b.label(to), err)
	}
}

// collection adds the module of type all, a newman.All[elem], that collects
// every module of elem, and returns its vertex. pos is that of the first
// parameter that needs it: an empty collection is reported there, as a
// warning.
func (b *builder) collection(from int, all, elem types.Type, pos token.Position) int {
	var elems []*analysis.Provider
	for _, q := range b.providers {
		if q.Kind() != analysis.KindCollection && types.Identical(q.Type, elem) {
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
	p := analysis.NewCollection(all, elem, elems, pos)
	id := b.add(p)
	b.deps[p] = elems
	b.reach(from, id)
	if len(elems) == 0 {
		d := b.diags.Report(diag.EmptyCollection, p.Pos, "%s is empty: no module provides %s", p.TypeString(), analysis.TypeString(elem))
		for _, q := range b.providers {
			if isPointerTo(elem, q.Type) || isPointerTo(q.Type, elem) {
				d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s; did you mean that type?", q.Name(), q.TypeString()))
			}
		}
	}
	for _, q := range elems {
		if q.TakesArgs() {
			d := b.diags.Report(diag.CollectedArgs, p.Pos, "%s cannot hold %s: its constructor takes arguments (%s)", p.TypeString(), q.Describe(), analysis.TypeList(q.ArgTypes()))
			d.Details = append(d.Details, "remove //newman:arg, or give the module another type")
			continue
		}
		to := slices.Index(b.providers, q)
		b.reach(id, to)
		b.addEdge(id, to)
	}
	return id
}

// checkArgs reports a parameter q that receives dep the wrong way: a module
// with arguments (//newman:arg) is only received through a provider that
// takes the same argument types, and a provider with arguments only gives a
// module that takes them.
func (b *builder) checkArgs(q analysis.Param, dep *analysis.Provider, consumer string) {
	args := dep.ArgTypes()
	if sameTypes(q.ProviderArgs, args) {
		return
	}
	pos, name := q.Pos, q.Label()
	want := providerType(dep)
	switch {
	case len(args) > 0 && !q.Deferred:
		d := b.diags.Report(diag.ArgsMismatch, pos, "parameter %s of %s cannot receive %s: its constructor takes arguments (%s)", name, consumer, dep.Describe(), analysis.TypeList(args))
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s and call it with them", want))
	case len(args) > 0:
		d := b.diags.Report(diag.ArgsMismatch, pos, "parameter %s of %s has type %s, but %s takes arguments (%s)", name, consumer, analysis.TypeString(q.Var.Type()), dep.Describe(), analysis.TypeList(args))
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s", want))
	default:
		d := b.diags.Report(diag.ArgsMismatch, pos, "parameter %s of %s has type %s, but %s takes no arguments", name, consumer, analysis.TypeString(q.Var.Type()), dep.Describe())
		d.Details = append(d.Details, fmt.Sprintf("declare it as %s, or mark parameters of its constructor with //newman:arg", want))
	}
}

// providerType spells the provider through which a module is received:
// newman.Provider[T], or newman.Provider1[A, T] and the like when its
// constructor takes arguments.
func providerType(p *analysis.Provider) string {
	args := p.ArgTypes()
	if len(args) == 0 {
		return "newman.Provider[" + p.TypeString() + "]"
	}
	return fmt.Sprintf("newman.Provider%d[%s, %s]", len(args), analysis.TypeList(args), p.TypeString())
}

func sameTypes(a, b []types.Type) bool {
	return slices.EqualFunc(a, b, types.Identical)
}

// linkBound adds the edge from a module added by //newman:bind to the module
// of its constructor, and returns the latter as its only dependency.
func (b *builder) linkBound(from int, p *analysis.Provider) []*analysis.Provider {
	to := slices.Index(b.providers, p.Bound)
	if to < 0 {
		// The binding points to a duplicate constructor. Report the
		// ambiguity if this is the first path to its module.
		b.reach(from, b.lookup(p.Bound.Type, p.Bound.Named))
		return []*analysis.Provider{nil}
	}
	b.reach(from, to)
	b.addEdge(from, to, graph.EdgeAttribute("style", "dotted"), graph.EdgeAttribute("label", "bind"))
	return []*analysis.Provider{p.Bound}
}
