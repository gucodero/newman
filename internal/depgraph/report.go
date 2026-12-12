package depgraph

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"github.com/dominikbraun/graph"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

// reportMissing reports that parameter q needs a module that does not
// exist: of type q.Need, with the identifier q.Inject.
func (b *builder) reportMissing(q analysis.Param, consumer string) *diag.Diagnostic {
	t, ident := q.Need, q.Inject
	pos := q.Pos
	want := analysis.TypeString(t)
	// param is how //newman:inject names the parameter; name, how the
	// diagnostic does.
	param := q.Label()
	name := param
	if q.Deferred {
		name += " (" + analysis.TypeString(q.Var.Type()) + ")"
	}
	named := b.namedOf(t)
	idents := make([]string, len(named))
	for i, p := range named {
		idents[i] = p.Named
	}

	if ident != "" {
		d := b.diags.Report(diag.NoNamed, pos, "no provider for %s named %q, required by parameter %s of %s", want, ident, name, consumer)
		if len(idents) > 0 {
			d.Details = append(d.Details, fmt.Sprintf("named providers of %s: %s", want, strings.Join(idents, ", ")))
		}
		if b.lookup(t, "") >= 0 {
			d.Details = append(d.Details, fmt.Sprintf("%s also has a default provider; remove %s from //newman:inject to use it", want, param))
		}
		d.Details = append(d.Details, fmt.Sprintf("declare a constructor that returns %s with //newman:named %s above it", want, ident))
		return d
	}
	if len(named) > 0 {
		d := b.diags.Report(diag.NoDefault, pos, "no default provider for %s, required by parameter %s of %s", want, name, consumer)
		choose := "choose one with //newman:inject " + param + "=<name>"
		if v := q.Var.Name(); v == "" || v == "_" {
			// The directive needs the name of a parameter.
			choose = "name the parameter and choose one with //newman:inject <parameter>=<name>"
		}
		d.Details = append(d.Details,
			fmt.Sprintf("%s has named providers %s: %s", want, strings.Join(idents, ", "), choose),
			fmt.Sprintf("or declare a constructor that returns %s without //newman:named", want))
		return d
	}

	d := b.diags.Report(diag.NoProvider, pos, "no provider for %s, required by parameter %s of %s", want, name, consumer)
	for _, p := range b.providers {
		switch {
		case isPointerTo(t, p.Type) || isPointerTo(p.Type, t):
			d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s; did you mean that type?", p.Name(), p.TypeString()))
		case types.IsInterface(t) && p.Kind() == analysis.KindConstructor && types.AssignableTo(p.Type, t):
			// Only a constructor can take //newman:bind.
			d.Details = append(d.Details, fmt.Sprintf("hint: %s provides %s, which implements %s; add //newman:bind %s above it",
				p.Name(), p.TypeString(), want, types.TypeString(t, relativeTo(p.Func.Pkg()))))
		}
	}
	d.Details = append(d.Details, fmt.Sprintf("declare a constructor New<Name>Singleton, New<Name>Factory or New<Name>Scoped that returns %s, or make it a module with a rule of newman.yaml", want))
	return d
}

// addMissingPath shows how the missing dependency was reached in a rooted build.
func (b *builder) addMissingPath(d *diag.Diagnostic, from int, q analysis.Param) {
	if b.parent == nil {
		return
	}
	missing := analysis.TypeString(q.Need)
	if q.Inject != "" {
		missing += fmt.Sprintf(" named %q", q.Inject)
	}
	path := []string{missing}
	for id := from; ; id = b.parent[id] {
		path = append(path, b.label(id))
		if id == b.appID || b.parent[id] == id {
			break
		}
	}
	slices.Reverse(path)
	d.Details = append(d.Details, "dependency path: "+strings.Join(path, " -> "))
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

	d := b.diags.Report(diag.Cycle, b.pos(from), "circular dependency detected")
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
