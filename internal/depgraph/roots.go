package depgraph

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/diag"
)

// ModuleKey identifies a candidate by its qualified type and identifier.
type ModuleKey struct {
	// Type uses import paths as qualifiers, as in gen.Program.Modules.
	Type string
	// Name is the //newman:named identifier, or empty for the default module.
	Name string
}

func (b *builder) linkRoots(roots []ModuleKey) []*analysis.Provider {
	for _, key := range roots {
		ids := b.rootVertices(key)
		switch len(ids) {
		case 0:
			d := b.diags.Report(diag.RootNotFound, token.Position{}, "no module matches root %s", formatModuleKey(key))
			d.Details = append(d.Details, "use the qualified type and identifier of a module provided in this destination")
		case 1:
			b.reach(ids[0], ids[0])
		default:
			d := b.diags.Report(diag.AmbiguousRoot, token.Position{}, "root %s matches multiple distinct types", formatModuleKey(key))
			for _, id := range ids {
				p := b.providers[id]
				d.Details = append(d.Details, fmt.Sprintf("%s at %s", p.Name(), p.Pos))
			}
			d.Details = append(d.Details, "use a distinct named type or Newman identifier for the intended module")
		}
	}
	if scope := b.prog.Scope; scope != nil {
		for _, p := range scope.Inputs {
			id := b.lookup(p.Type, p.Named)
			b.reach(id, id)
		}
	}
	var appDeps []*analysis.Provider
	if app := b.prog.Application; app != nil {
		appDeps = b.link(b.appID, analysis.ApplicationName, app.Params)
	}
	for i := 0; i < len(b.pending); i++ {
		b.linkProvider(b.pending[i])
	}
	for id := range b.providers {
		if _, ok := b.parent[id]; !ok {
			_ = b.dag.RemoveVertex(id) // No edge was added to an unreached vertex.
		}
	}
	return appDeps
}

func formatModuleKey(key ModuleKey) string {
	if key.Name == "" {
		return key.Type
	}
	return fmt.Sprintf("%s named %q", key.Type, key.Name)
}

func (b *builder) rootVertices(key ModuleKey) (ids []int) {
	for id, p := range b.providers {
		if p.Named != key.Name {
			continue
		}
		if matchesType(key.Type, p.Type) || slices.ContainsFunc(b.duplicates[id], func(dup *analysis.Provider) bool {
			return matchesType(key.Type, dup.Type)
		}) {
			ids = append(ids, id)
		}
	}
	return ids
}

func matchesType(spelling string, t types.Type) bool {
	if types.TypeString(t, nil) == spelling {
		return true
	}
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok && len(spelling) > 0 && spelling[0] == '*' {
		return matchesType(spelling[1:], p.Elem())
	}
	return types.TypeString(t, nil) == spelling
}

func (b *builder) reach(from, to int) {
	if b.parent == nil {
		return
	}
	if _, ok := b.parent[to]; ok {
		return
	}
	b.parent[to] = from
	b.pending = append(b.pending, to)
	if dups := b.duplicates[to]; len(dups) != 0 {
		b.reportDuplicate(b.providers[to], dups)
	}
}
