package codegen

import (
	"strings"

	"github.com/keltam-labs/newman/internal/analysis"
)

// writeScope writes newmanScope, newmanBeginScope and End when there is a
// NewmanScope or a scoped module.
func (gen *generator) writeScope() {
	var inputs, scoped []*module
	if gen.g.Scope != nil {
		// In the order of the parameters of NewmanScope.
		for _, p := range gen.g.Scope.Inputs {
			inputs = append(inputs, gen.modules[p])
		}
	}
	for _, m := range gen.order {
		if m.kind == kindScoped {
			scoped = append(scoped, m)
		}
	}
	if gen.g.Scope == nil && len(scoped) == 0 {
		return
	}
	gen.writeScopeType(inputs, scoped)
	gen.writeBeginScope(inputs)
	gen.writeScopeEnd(scoped)
}

// writeScopeType writes newmanScope: a field per value of NewmanScope and a
// Lazy slot per scoped module.
func (gen *generator) writeScopeType(inputs, scoped []*module) {
	gen.printf("// newmanScope holds one scope, such as an HTTP request: the values of\n")
	gen.printf("// %s and the scoped modules, built on first use and shared within\n", analysis.ScopeName)
	gen.printf("// the scope. Begin it with newmanBeginScope and finish it with End. Its\n")
	gen.printf("// methods may be called concurrently.\n")
	gen.printf("type newmanScope struct {\n")
	for _, m := range inputs {
		gen.printf("%s %s\n", m.method, gen.typ(m.p.Type))
	}
	for _, m := range scoped {
		gen.printf("%s %s.Lazy[%s]\n", m.field, gen.newman(), gen.typ(m.p.Type))
	}
	gen.printf("}\n\n")
}

// writeBeginScope writes newmanBeginScope, whose parameters are the values
// of NewmanScope.
func (gen *generator) writeBeginScope(inputs []*module) {
	params := make([]string, len(inputs))
	fields := make([]string, len(inputs))
	for i, m := range inputs {
		params[i] = m.method + " " + gen.typ(m.p.Type)
		fields[i] = m.method + ": " + m.method
	}
	if len(inputs) > 0 {
		gen.printf("// newmanBeginScope begins a scope with the values of the parameters of\n")
		gen.printf("// %s. It builds nothing: scoped modules are built on first use.\n", analysis.ScopeName)
		gen.printf("// Finish it with End.\n")
	} else {
		gen.printf("// newmanBeginScope begins a scope. It builds nothing: scoped modules are\n")
		gen.printf("// built on first use. Finish it with End.\n")
	}
	gen.printf("func newmanBeginScope(%s) *newmanScope {\n", strings.Join(params, ", "))
	gen.printf("return &newmanScope{%s}\n}\n\n", strings.Join(fields, ", "))
}

// writeScopeEnd writes End, which closes the scoped modules that have a
// Close method, dependents first.
func (gen *generator) writeScopeEnd(scoped []*module) {
	var closers []*module
	for i := len(scoped) - 1; i >= 0; i-- {
		if scoped[i].p.Closer != analysis.CloseNone {
			closers = append(closers, scoped[i])
		}
	}
	gen.printf("// End finishes the scope and returns err, the result of the work done in\n")
	if len(closers) == 0 {
		gen.printf("// it (nil on success). No scoped module has a Close method, so there is\n")
		gen.printf("// nothing to close. Do not use the scope afterwards.\n")
		gen.printf("func (s *newmanScope) End(err error) error {\nreturn err\n}\n\n")
		return
	}
	gen.printf("// it (nil on success), joined with the errors of Close. It closes the\n")
	gen.printf("// scoped modules that were built and have a Close method, dependents\n")
	gen.printf("// first; Close(error) receives err, so that a transaction can commit or\n")
	gen.printf("// roll back. Every Close runs even if another fails. Do not use the scope\n")
	gen.printf("// afterwards.\n")
	gen.printf("func (s *newmanScope) End(err error) error {\n")
	gen.printf("var out []error\n")
	for _, m := range closers {
		gen.writeCloseBuilt(m, "s", "p2", collectErr)
	}
	gen.printf("if len(out) == 0 {\nreturn err\n}\n")
	gen.printf("return %s(append([]error{err}, out...)...)\n}\n\n", gen.errorsJoin())
}
