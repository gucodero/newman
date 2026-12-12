package codegen

import (
	"strings"

	"github.com/keltam-labs/newman/internal/analysis"
)

// writeRunApp writes runApp, which resolves the parameters of
// NewmanApplication and calls it. closes says whether there are singletons
// to close before it returns.
func (gen *generator) writeRunApp(closes bool) {
	app := gen.g.Application
	params := make([]string, len(app.Params))
	args := make([]string, len(app.Params))
	for i, q := range app.Params {
		params[i] = gen.typ(q.Var.Type())
		args[i] = localName(i)
	}
	result := ""
	if app.ReturnsError {
		result = " error"
	}
	var eager []*module
	for _, m := range gen.order {
		if m.p.Eager {
			eager = append(eager, m)
		}
	}
	gen.writeRunAppDoc(len(eager) > 0, closes)
	if closes {
		gen.printf("func runApp(app func(%s)%s) (err error) {\n", strings.Join(params, ", "), result)
	} else {
		gen.printf("func runApp(app func(%s)%s) error {\n", strings.Join(params, ", "), result)
	}
	if len(app.Params) > 0 || closes || len(eager) > 0 {
		gen.printf("m := &newmanInstance\n")
	}
	if closes {
		gen.printf("defer func() {\n")
		gen.printf("if p0 := m.close(); p0 != nil {\nerr = %s(err, p0)\n}\n", gen.errorsJoin())
		gen.printf("}()\n")
	}
	if len(eager) > 0 {
		// Dependencies first, before anything else, so that the program
		// fails at start-up rather than on first use.
		gen.printf("// Singletons marked with //newman:eager.\n")
		for _, m := range eager {
			gen.printf("if _, err := m.%s(); err != nil {\nreturn err\n}\n", m.method)
		}
	}
	for i, dep := range gen.g.AppDeps {
		if app.Params[i].Deferred {
			args[i] = "m." + gen.modules[dep].method
			continue
		}
		gen.printf("%s, err := m.%s()\n", args[i], gen.modules[dep].method)
		gen.printf("if err != nil {\nreturn err\n}\n")
	}
	if app.ReturnsError {
		gen.printf("return app(%s)\n}\n\n", strings.Join(args, ", "))
	} else {
		gen.printf("app(%s)\nreturn nil\n}\n\n", strings.Join(args, ", "))
	}
}

// writeRunAppDoc writes the doc comment of runApp.
func (gen *generator) writeRunAppDoc(eager, closes bool) {
	gen.printf("// runApp resolves the parameters of %s without reflection and\n", analysis.ApplicationName)
	if eager {
		gen.printf("// calls app with them. Singletons are built lazily on first use, except\n")
		gen.printf("// those marked with //newman:eager, which it builds first, dependencies\n")
		gen.printf("// first. It returns the first construction error")
	} else {
		gen.printf("// calls app with them. Singletons are built lazily on first use. It\n")
		gen.printf("// returns the first construction error")
	}
	if gen.g.Application.ReturnsError {
		gen.printf(" or the error returned by app")
	}
	gen.printf(".\n")
	if closes {
		gen.printf("// Before returning, it closes the singletons with a Close method\n")
		gen.printf("// (see newmanClose) and adds their errors to the result.\n")
	}
}

// writeStart writes newmanStart, for a program without NewmanApplication
// whose entry point is another, such as the serve function of netman: it
// builds the eager singletons, as runApp does first. closes says whether
// newmanClose exists; if not, it writes one that does nothing, so that such
// an entry point can always call both.
func (gen *generator) writeStart(closes bool) {
	var eager []*module
	for _, m := range gen.order {
		if m.p.Eager {
			eager = append(eager, m)
		}
	}
	gen.printf("// newmanStart builds the singletons marked with //newman:eager,\n")
	gen.printf("// dependencies first, so that the program fails at start-up rather than on\n")
	gen.printf("// first use, and returns the first construction error. Without\n")
	gen.printf("// %s, the entry point of the program calls it before using\n", analysis.ApplicationName)
	gen.printf("// the modules, and newmanClose when it is done.\n")
	gen.printf("func newmanStart() error {\n")
	if len(eager) > 0 {
		gen.printf("m := &newmanInstance\n")
		for _, m := range eager {
			gen.printf("if _, err := m.%s(); err != nil {\nreturn err\n}\n", m.method)
		}
	}
	gen.printf("return nil\n}\n\n")
	if !closes {
		gen.printf("// newmanClose would close the singletons with a Close method; there are\n")
		gen.printf("// none, so it does nothing.\n")
		gen.printf("func newmanClose() error { return nil }\n\n")
	}
}
