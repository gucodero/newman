package codegen

import (
	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/analysis"
)

// dependents returns the singletons that may keep a value of module m,
// directly or through factories, dependents first. A newman.Provider
// parameter counts like any other, as it does for newmanClose: a constructor
// can call the provider and keep what it returns.
func (gen *generator) dependents(m *module) []*module {
	if gen.users == nil {
		gen.users = make(map[*analysis.Provider][]*analysis.Provider)
		for _, u := range gen.order {
			for _, d := range gen.g.Deps[u.p] {
				if d != nil { // nil for a //newman:arg parameter
					gen.users[d] = append(gen.users[d], u.p)
				}
			}
		}
	}
	seen := make(map[*analysis.Provider]bool)
	var visit func(p *analysis.Provider)
	visit = func(p *analysis.Provider) {
		for _, u := range gen.users[p] {
			if !seen[u] {
				seen[u] = true
				visit(u)
			}
		}
	}
	visit(m.p)
	var out []*module
	for i := len(gen.order) - 1; i >= 0; i-- {
		if d := gen.order[i]; seen[d.p] && d.kind == kindSingleton {
			out = append(out, d)
		}
	}
	return out
}

// replaceReport is the statement that reports an error closing a value while
// modules are replaced.
const replaceReport = `r.t.Errorf("%%v", %s)`

// writeReplace writes newmanReplace and a newmanReplacer method per module.
func (gen *generator) writeReplace() {
	tb := "interface {\nCleanup(func())\nErrorf(format string, args ...any)\n}"
	gen.printf("// newmanReplace replaces modules for the rest of the test t, usually a\n")
	gen.printf("// *testing.T: newmanReplace(t).DBSingleton(fake). The entry point, providers,\n")
	gen.printf("// the container and every module that depends on a replaced one receive\n")
	gen.printf("// the replacement until the test ends. Replace modules before resolving\n")
	gen.printf("// them, and not in parallel tests: the modules are shared by the package.\n")
	gen.printf("func newmanReplace(t %s) newmanReplacer {\n", tb)
	gen.printf("return newmanReplacer{t: t}\n}\n\n")
	gen.printf("// newmanReplacer has a method per module; see newmanReplace.\n")
	gen.printf("type newmanReplacer struct {\nt %s\n}\n\n", tb)
	gen.printf("// modules returns the modules, ready to hold replacements.\n")
	gen.printf("func (r newmanReplacer) modules() *newmanModules {\n")
	gen.printf("m := &newmanInstance\nif m.replacements == nil {\nm.replacements = &newmanReplacements{}\n}\nreturn m\n}\n\n")
	for _, m := range gen.order {
		switch {
		case m.kind == kindInput, m.kind == kindCollection:
			// Given to newmanBeginScope, or replaced through its modules.
		case m.kind == kindSingleton:
			gen.writeReplaceSingleton(m)
		case m.kind == kindBound && m.p.Scope == newman.ScopeSingleton:
			gen.writeReplaceBoundSingleton(m)
		default:
			gen.writeReplaceFunc(m)
		}
	}
}

// dropDependents writes the statements that drop the singletons that keep a
// value of a replaced module, unless they are replaced themselves.
func (gen *generator) dropDependents(deps []*module) {
	for _, d := range deps {
		gen.printf("if !m.replacements.%s {\n", d.method)
		gen.writeDrop(d, replaceReport)
		gen.printf("}\n")
	}
}

// writeReplaceSingleton writes the replacer of a singleton, which stores the
// replacement in its Lazy slot.
func (gen *generator) writeReplaceSingleton(m *module) {
	p, t := m.p, gen.typ(m.p.Type)
	deps := gen.dependents(m)
	gen.printf("// %s replaces the %s module\n", m.replacer, gen.key(m))
	gen.printf("// (%s) with v until the test ends. The value it replaces, if\n", p.Name())
	gen.printf("// already built, is closed if it has a Close method; v is never closed.\n")
	gen.printf("// Singletons that keep it are built again.\n")
	gen.printf("func (r newmanReplacer) %s(v %s) {\n", m.replacer, t)
	gen.printf("m := r.modules()\n")
	gen.dropDependents(deps)
	if p.Closer != analysis.CloseNone {
		gen.printf("if !m.replacements.%s {\n", m.method)
		gen.writeDrop(m, replaceReport)
		gen.printf("}\n")
	}
	gen.printf("m.%s.Set(v)\nm.replacements.%s = true\n", m.field, m.method)
	gen.printf("r.t.Cleanup(func() {\n")
	gen.dropDependents(deps)
	gen.printf("m.replacements.%s = false\nm.%s.Reset()\n})\n}\n\n", m.method, m.field)
}

// writeReplaceBoundSingleton writes the replacer of an interface bound to a
// singleton, which takes a value like the singleton's.
func (gen *generator) writeReplaceBoundSingleton(m *module) {
	p, t := m.p, gen.typ(m.p.Type)
	deps := gen.dependents(m)
	gen.printf("// %s replaces the %s module\n", m.replacer, gen.key(m))
	gen.printf("// (//newman:bind on %s) with v until the test ends; v is never\n", p.Name())
	gen.printf("// closed. Singletons that keep it are built again.\n")
	gen.printf("func (r newmanReplacer) %s(v %s) {\n", m.replacer, t)
	gen.printf("m := r.modules()\n")
	gen.dropDependents(deps)
	gen.printf("m.replacements.%s = func() (%s, error) { return v, nil }\n", m.method, gen.inBody(t, "m", "r", "v"))
	gen.printf("r.t.Cleanup(func() {\n")
	gen.dropDependents(deps)
	gen.printf("m.replacements.%s = nil\n})\n}\n\n", m.method)
}

// writeReplaceFunc writes the replacer of the other modules, which takes a
// function called instead of the module's constructor.
func (gen *generator) writeReplaceFunc(m *module) {
	p := m.p
	deps := gen.dependents(m)
	gen.printf("// %s replaces the %s module\n", m.replacer, gen.key(m))
	switch m.kind {
	case kindBound:
		gen.printf("// (//newman:bind on %s) with v, called on every resolution,\n", p.Name())
		gen.printf("// until the test ends. Singletons that keep a value of it are built again.\n")
	case kindScoped:
		gen.printf("// (%s) with v, called once per scope, until the test ends. Its\n", p.Name())
		gen.printf("// values are closed by End like those of the constructor.\n")
	default:
		gen.printf("// (%s) with v, called on every resolution, until the test ends.\n", p.Name())
		gen.printf("// Singletons that keep a value of it are built again.\n")
	}
	gen.printf("func (r newmanReplacer) %s(v %s) {\n", m.replacer, gen.funcType(p))
	gen.printf("m := r.modules()\n")
	gen.dropDependents(deps)
	gen.printf("m.replacements.%s = v\n", m.method)
	gen.printf("r.t.Cleanup(func() {\n")
	gen.dropDependents(deps)
	gen.printf("m.replacements.%s = nil\n})\n}\n\n", m.method)
}
