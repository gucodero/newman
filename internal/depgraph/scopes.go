package depgraph

import (
	"fmt"
	"strings"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/analysis"
)

// checkScopes fills g.InScope and reports singletons and the application that
// depend on a module that needs a scope, even through a newman.Provider: they
// outlive every scope, so there is no scope to take it from.
func (b *builder) checkScopes(g *Graph) {
	markInScope(g)
	for _, p := range g.Order {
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

// markInScope fills g.InScope: the scoped modules, the scope inputs and the
// factories that depend on any module in it. g.Order lists dependencies
// first, so one pass is enough.
func markInScope(g *Graph) {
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
		e := b.diags.Errorf(params[i].Pos, "%s cannot depend on %s, which is scoped: there is one per scope, and %s outlives every scope",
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
// that module.
func scopedPath(g *Graph, d *analysis.Provider) (path []string, scoped *analysis.Provider) {
	for d.Scope != newman.ScopeScoped {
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
func (b *builder) warnCaptive(g *Graph) {
	for _, p := range b.providers {
		if p.Scope != newman.ScopeSingleton || p.Kind() != analysis.KindConstructor {
			continue
		}
		for i, dep := range g.Deps[p] {
			if dep == nil || p.Params[i].Deferred || g.InScope[dep] {
				continue
			}
			if dep.Kind() == analysis.KindCollection {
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
