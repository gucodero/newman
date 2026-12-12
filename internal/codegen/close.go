package codegen

import (
	"fmt"
	"go/types"
	"slices"

	"github.com/keltam-labs/newman/internal/analysis"
)

// closeSet returns the singletons that newmanClose empties: those with a
// Close method and every singleton that depends on one, directly or not,
// which would keep a closed value. Dependents come first.
func (gen *generator) closeSet() []*module {
	// gen.order lists dependencies first, so one pass sees each dependency
	// before its users. A factory is marked too, though it holds nothing, so
	// the need to reset reaches the singletons that use it.
	reset := make(map[*analysis.Provider]bool)
	var out []*module
	for _, m := range gen.order {
		if m.inScope {
			continue // closed by End; no singleton depends on them
		}
		if m.kind == kindSingleton && m.p.Closer != analysis.CloseNone {
			reset[m.p] = true
		}
		for _, d := range gen.g.Deps[m.p] {
			if reset[d] {
				reset[m.p] = true
			}
		}
		if m.kind == kindSingleton && reset[m.p] {
			out = append(out, m)
		}
	}
	slices.Reverse(out)
	return out
}

// writeClose writes close and newmanClose if some singleton has a Close
// method, and reports whether it did.
func (gen *generator) writeClose() bool {
	singletons := gen.closeSet()
	if len(singletons) == 0 {
		return false
	}
	gen.printf("// newmanClose closes the singletons that were built and have a Close\n")
	gen.printf("// method, dependents first. It empties them and the singletons that use\n")
	gen.printf("// them, so the next resolution builds them again; other singletons stay.\n")
	if gen.g.Application != nil {
		gen.printf("// runApp calls it before returning; call it yourself if you only use\n")
		gen.printf("// newmanContainer. It must not run while modules are being resolved.\n")
	} else {
		gen.printf("// The entry point of the program calls it when it is done, after\n")
		gen.printf("// newmanStart. It must not run while modules are being resolved.\n")
	}
	gen.printf("func newmanClose() error {\nreturn newmanInstance.close()\n}\n\n")
	gen.printf("// close implements newmanClose. Every Close runs even if another fails;\n")
	gen.printf("// their errors are joined.\n")
	gen.printf("func (m *newmanModules) close() error {\n")
	gen.printf("var out []error\n")
	for _, m := range singletons {
		// A replacement belongs to the test: it is neither closed nor
		// emptied, so it stays for the rest of the test.
		gen.printf("if m.replacements == nil || !m.replacements.%s {\n", m.method)
		gen.writeDrop(m, collectErr)
		gen.printf("}\n")
	}
	gen.printf("return %s(out...)\n}\n\n", gen.errorsJoin())
	return true
}

// writeDrop writes the code that empties singleton m and, if it was built and
// its type has a Close method, closes it. report is a format with one %s for
// the expression of a Close error, a *newman.CloseError.
func (gen *generator) writeDrop(m *module, report string) {
	if m.p.Closer == analysis.CloseNone {
		gen.printf("m.%s.Reset()\n", m.field)
		return
	}
	gen.writeCloseBuilt(m, "m", "err", report)
}

// writeCloseBuilt writes the code that empties the Lazy slot of m, a field of
// recv, and closes its value if it was built. A Close that takes the result
// of the scope receives err; errVar is the variable that holds the error of
// Close, and report is as in writeDrop.
func (gen *generator) writeCloseBuilt(m *module, recv, errVar, report string) {
	cond := "p1"
	if nillable(m.p.Type) {
		cond += " && p0 != nil"
	}
	gen.printf("if p0, p1 := %s.%s.Reset(); %s {\n", recv, m.field, cond)
	arg := ""
	if m.p.Closer.TakesResult() {
		arg = "err"
	}
	if m.p.Closer.ReturnsError() {
		gen.printf("if %s := p0.Close(%s); %s != nil {\n", errVar, arg, errVar)
		gen.printf(report+"\n}\n", fmt.Sprintf("&%s.CloseError{Constructor: %q, Err: %s}", gen.newman(), m.p.Name(), errVar))
	} else {
		gen.printf("p0.Close(%s)\n", arg)
	}
	gen.printf("}\n")
}

// nillable reports whether a value of type t can be nil, so that close skips
// a singleton whose constructor returned nil instead of calling Close on it.
func nillable(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Pointer, *types.Interface, *types.Map, *types.Chan, *types.Signature, *types.Slice:
		return true
	}
	return false
}
