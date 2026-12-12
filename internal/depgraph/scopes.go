package depgraph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

// checkScopes reports singletons and the application that depend on a module
// that needs a scope, even through a newman.Provider: they outlive every
// scope, so there is no scope to take it from.
func (b *builder) checkScopes(g *Graph) {
	for _, p := range g.Order {
		if p.Auto && p.Eager && p.Scope == newman.ScopeScoped && p.Kind() == analysis.KindConstructor {
			path, scoped := scopedPath(g, p)
			d := b.diags.Report(diag.BadEager, p.Pos, "//newman:eager on %s, whose lifetime is auto: it depends on %s, so it is scoped, which has no single value to build at start-up",
				p.Name(), scoped.Describe())
			if len(path) > 1 {
				d.Details = append(d.Details, "path: "+strings.Join(path, " -> "))
			}
		}
		if p.Scope == newman.ScopeSingleton && p.Kind() == analysis.KindConstructor {
			b.checkOutlives(g, "singleton "+p.Name(), p.Name(), p.Params, g.Deps[p],
				"make it scoped too (New<Name>Scoped), or pass the value as an argument to the method that needs it")
		}
	}
	if app := g.Application; app != nil {
		b.checkOutlives(g, analysis.ApplicationName, analysis.ApplicationName, app.Params, g.AppDeps,
			"resolve it inside a scope: newmanBeginScope(...) and its methods")
	}
}

// inScope returns the providers that need a scope: the scoped modules, the
// scope inputs and the factories that depend on any of them. It infers the
// lifetime of auto modules on the way: one that depends on a module that
// needs a scope, even through a newman.Provider, becomes scoped, and so do the
// interfaces that //newman:bind adds to it. order lists dependencies first,
// so one pass is enough.
func inScope(order []*analysis.Provider, deps map[*analysis.Provider][]*analysis.Provider) map[*analysis.Provider]bool {
	in := make(map[*analysis.Provider]bool)
	for _, p := range order {
		if p.Auto && p.Scope == newman.ScopeSingleton && slices.ContainsFunc(deps[p], func(d *analysis.Provider) bool { return in[d] }) {
			p.SetScoped()
		}
		if p.Scope == newman.ScopeScoped {
			in[p] = true
			continue
		}
		for _, d := range deps[p] {
			if in[d] && p.Scope == newman.ScopeFactory {
				in[p] = true
			}
		}
	}
	return in
}

// checkOutlives reports the first parameter of a consumer that outlives every
// scope (what describes it, and name starts the path) whose dependency needs
// one: one diagnostic per consumer.
func (b *builder) checkOutlives(g *Graph, what, name string, params []analysis.Param, deps []*analysis.Provider, hint string) {
	for i, d := range deps {
		if !g.InScope[d] {
			continue
		}
		path, scoped := scopedPath(g, d)
		e := b.diags.Report(diag.OutlivesScope, params[i].Pos, "%s cannot depend on %s, which is scoped: there is one per scope, and %s outlives every scope",
			what, scoped.Describe(), what)
		if len(path) > 1 {
			e.Details = append(e.Details, "path: "+name+" -> "+strings.Join(path, " -> "))
		}
		e.Details = append(e.Details, hint)
		return
	}
}

// scopedPath follows d, a module that needs a scope, down to the scoped
// module that makes it need one, and returns the names along the way and
// that module. It goes through the auto modules that are scoped because of
// it.
func scopedPath(g *Graph, d *analysis.Provider) (path []string, scoped *analysis.Provider) {
	for d.Scope != newman.ScopeScoped || d.Auto {
		path = append(path, d.Name())
		for _, e := range g.Deps[d] {
			if g.InScope[e] {
				d = e
				break
			}
		}
	}
	return append(path, d.Name()), d
}

// warnCaptive warns about singletons that depend on factories: the singleton
// captures a single instance of the factory's value for its whole life. A
// newman.Provider of the factory is the fix, so it is not warned about.
// It runs after checkScopes found no errors: no dependency of a singleton
// needs a scope.
func (b *builder) warnCaptive(g *Graph) {
	for _, p := range b.providers {
		if p.Scope != newman.ScopeSingleton || p.Kind() != analysis.KindConstructor {
			continue
		}
		for i, dep := range g.Deps[p] {
			if dep == nil || p.Params[i].Deferred {
				continue
			}
			if dep.Kind() == analysis.KindCollection {
				// A collection holds what its modules give.
				for _, e := range g.Deps[dep] {
					if e.Scope == newman.ScopeFactory {
						d := b.diags.Report(diag.Captive, p.Pos, "singleton %s depends on factory %s through %s; it will keep a single %s for its whole life",
							p.Name(), e.Name(), dep.TypeString(), e.KeyString())
						d.Details = append(d.Details, fmt.Sprintf("to collect new ones when needed, declare the parameter as newman.Provider[%s]", dep.TypeString()))
					}
				}
				continue
			}
			if dep.Scope == newman.ScopeFactory {
				d := b.diags.Report(diag.Captive, p.Pos, "singleton %s depends on factory %s; it will keep a single %s for its whole life",
					p.Name(), dep.Name(), dep.KeyString())
				d.Details = append(d.Details, fmt.Sprintf("to get a new one when needed, declare the parameter as newman.Provider[%s]", dep.TypeString()))
			}
		}
	}
}
