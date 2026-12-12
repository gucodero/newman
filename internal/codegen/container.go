package codegen

import (
	"fmt"

	"github.com/keltam-labs/newman"
)

func (gen *generator) writeModulesType() {
	nm := gen.newman()
	gen.printf("// newmanModules holds every module of the dependency graph. Singleton\n")
	gen.printf("// modules are cached in lazily initialized slots; factory modules are\n")
	gen.printf("// rebuilt on every resolution.\n")
	gen.printf("type newmanModules struct {\n")
	for _, m := range gen.order {
		if m.kind == kindSingleton {
			gen.printf("%s %s.Lazy[%s]\n", m.field, nm, gen.typ(m.p.Type))
		}
	}
	gen.printf("// replacements is nil outside tests; see newmanReplace.\n")
	gen.printf("replacements *newmanReplacements\n")
	// After the module types, so that a package of the graph named sync
	// keeps its name, as before the container was created lazily.
	gen.printf("containerOnce %s.Once\n", gen.imports.name("sync", "sync"))
	gen.printf("container *%s.Container\n", nm)
	gen.printf("}\n\n")
	gen.printf("// newmanReplacements holds the modules replaced with newmanReplace: true\n")
	gen.printf("// for a singleton whose Lazy slot holds a replacement, the replacement\n")
	gen.printf("// function for the others.\n")
	gen.printf("type newmanReplacements struct {\n")
	for _, m := range gen.order {
		switch m.kind {
		case kindSingleton:
			gen.printf("%s bool\n", m.method)
		case kindInput, kindCollection:
			// A collection is replaced through its modules.
		default:
			gen.printf("%s %s\n", m.method, gen.funcType(m.p))
		}
	}
	gen.printf("}\n\n")
}

func (gen *generator) writeInstance() {
	nm := gen.newman()
	gen.printf("// newmanInstance holds every module. Its zero value is ready to use:\n")
	gen.printf("// singletons are built on first use.\n")
	gen.printf("var newmanInstance newmanModules\n\n")
	gen.printf("// setup returns the container, creating it on the first call. register\n")
	gen.printf("// fills it before its first lookup, so code that never resolves by type\n")
	gen.printf("// never registers anything.\n")
	gen.printf("func (m *newmanModules) setup() *%s.Container {\n", nm)
	gen.printf("m.containerOnce.Do(func() { m.container = %s.NewLazyContainer(m.register) })\n", nm)
	gen.printf("return m.container\n}\n\n")
	gen.printf("// register registers every module in m.container, which calls it before\n")
	gen.printf("// its first lookup. Registering a module does not build it.\n")
	gen.printf("func (m *newmanModules) register(*%s.Container) {\n", nm)
	for _, m := range gen.order {
		if m.inScope {
			continue // a container holds no scoped modules
		}
		scope := "ScopeFactory"
		if m.p.Scope == newman.ScopeSingleton {
			scope = "ScopeSingleton"
		}
		typ, provide := gen.typ(m.p.Type), "m."+m.method
		if m.p.TakesArgs() {
			// The container cannot build it without its arguments: it holds
			// the provider, which takes them.
			typ = gen.providerType(m.p)
			provide = fmt.Sprintf("func() (%s, error) { return m.%s, nil }", typ, m.method)
		}
		typ = gen.inBody(typ, "m")
		if m.p.Named != "" {
			gen.printf("%s.BindNamed[%s](m.container, %q, %s.%s, %s)\n", nm, typ, m.p.Named, nm, scope, provide)
		} else {
			gen.printf("%s.Bind[%s](m.container, %s.%s, %s)\n", nm, typ, nm, scope, provide)
		}
	}
	gen.printf("}\n\n")
}

func (gen *generator) writeContainer() {
	gen.printf("// newmanContainer returns the container with every module, for use with\n")
	gen.printf("// newman.Resolve. The modules are registered on its first lookup and\n")
	gen.printf("// only built when resolved.\n")
	gen.printf("func newmanContainer() *%s.Container {\n", gen.newman())
	gen.printf("return newmanInstance.setup()\n}\n\n")
}
