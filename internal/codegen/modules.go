package codegen

import (
	"bytes"
	"fmt"
	"go/types"
	"strings"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/analysis"
)

// writeModule writes the method that obtains the value of m (none for a
// scope input, a field of newmanScope).
func (gen *generator) writeModule(m *module) {
	switch m.kind {
	case kindInput:
	case kindCollection:
		gen.writeCollection(m)
	case kindBound:
		gen.writeBound(m)
	case kindSingleton, kindScoped:
		gen.writeCached(m)
	default:
		gen.writeFactory(m)
	}
}

// key spells the module key of m for comments: its type, and its identifier.
func (gen *generator) key(m *module) string {
	if m.p.Named != "" {
		return fmt.Sprintf("%s named %q", gen.typ(m.p.Type), m.p.Named)
	}
	return gen.typ(m.p.Type)
}

// writeBound writes the method of a module added by //newman:bind: the value
// of its constructor's module, unless it is replaced.
func (gen *generator) writeBound(m *module) {
	p := m.p
	decl, repl := m.receiver()
	bound := gen.modules[p.Bound]
	gen.printf("// %s provides %s (%s), bound by //newman:bind\n", m.method, gen.key(m), p.Scope)
	gen.printf("// on %s: the value of %s.\n", p.Name(), bound.method)
	gen.printf("func (%s) %s() (%s, error) {\n", decl, m.method, gen.typ(p.Type))
	gen.writeIfReplaced(m, repl)
	gen.printf("return %s.%s()\n}\n\n", m.reach(bound), bound.method)
}

// writeCached writes the methods of a singleton or scoped module. It is only
// built once (per scope), so its build method just calls methods. A replaced
// singleton is stored in its Lazy slot; a replaced scoped module is built by
// its replacement.
func (gen *generator) writeCached(m *module) {
	p := m.p
	t := gen.typ(p.Type)
	decl, repl := m.receiver()
	recv := m.recv()
	gen.printf("// %s provides %s (%s) using %s.\n", m.method, gen.key(m), p.Scope, p.Name())
	gen.printf("func (%s) %s() (%s, error) {\n", decl, m.method, t)
	gen.printf("return %s.%s.Get(%s.%s)\n}\n\n", recv, m.field, recv, m.build)
	if m.kind == kindScoped {
		gen.printf("// %s calls %s. It runs at most once successfully per scope.\n", m.build, p.Name())
	} else {
		gen.printf("// %s calls %s. It runs at most once successfully.\n", m.build, p.Name())
	}
	gen.printf("func (%s) %s() (out %s, err error) {\n", decl, m.build, t)
	if m.kind == kindScoped {
		gen.writeIfReplaced(m, repl)
	}
	body, _ := gen.body(m, 0)
	gen.buf.Write(body)
}

// writeFactory writes the method of a factory. It inlines the constructors
// of its factory dependencies. While modules are replaced it uses its build
// method instead, which calls their methods, so that their replacements
// apply.
func (gen *generator) writeFactory(m *module) {
	p := m.p
	t := gen.typ(p.Type)
	decl, repl := m.receiver()
	recv := m.recv()
	gen.printf("// %s provides %s (%s) using %s.\n", m.method, gen.key(m), p.Scope, p.Name())
	if p.TakesArgs() {
		gen.printf("// Its parameters are the //newman:arg parameters of the constructor.\n")
	}
	body, inlined := gen.body(m, inlineBudget)
	params, names := gen.argParams(p)
	call := strings.Join(names, ", ")
	gen.printf("func (%s) %s(%s) (out %s, err error) {\n", decl, m.method, params, t)
	gen.printf("if p0 := %s; p0 != nil {\n", repl)
	gen.printf("if p0.%s != nil {\nreturn p0.%s(%s)\n}\n", m.method, m.method, call)
	if inlined {
		gen.printf("return %s.%s(%s)\n", recv, m.build, call)
	}
	gen.printf("}\n")
	gen.buf.Write(body)
	if inlined {
		gen.printf("// %s calls %s without inlining its factory dependencies.\n", m.build, p.Name())
		gen.printf("func (%s) %s(%s) (out %s, err error) {\n", decl, m.build, params, t)
		body, _ := gen.body(m, 0)
		gen.buf.Write(body)
	}
}

// writeCollection writes the method of a newman.All module: it obtains every
// module of the type through its method, so that replacements apply.
func (gen *generator) writeCollection(m *module) {
	decl, _ := m.receiver()
	t := gen.typ(m.p.Type)
	// The collection may be written without its element, through an alias.
	elem := types.TypeString(m.p.Elem, gen.imports.inComment)
	gen.printf("// %s provides %s (factory): every module of type %s.\n", m.method, t, elem)
	gen.printf("func (%s) %s() (out %s, err error) {\n", decl, m.method, t)
	elems := gen.g.Deps[m.p]
	if len(elems) == 0 {
		gen.printf("return nil, nil\n}\n\n")
		return
	}
	b := gen.newBodyWriter(m, 0, &gen.buf)
	vals := make([]string, len(elems))
	for i, e := range elems {
		vals[i] = b.value(e, false)
	}
	gen.printf("return %s{%s}, nil\n}\n\n", gen.inBody(t, b.declared()...), strings.Join(vals, ", "))
}

// body renders the statements of the method of m that builds its value,
// inlining up to budget constructor calls of factory dependencies, and the
// closing brace. It reports whether it inlined any.
func (gen *generator) body(m *module, budget int) ([]byte, bool) {
	p := m.p
	var buf bytes.Buffer
	b := gen.newBodyWriter(m, budget, &buf)
	args := b.args(p, false)
	call := fmt.Sprintf("%s(%s)", gen.funcRef(p.Func), strings.Join(args, ", "))
	if p.ReturnsError {
		b.printf("if out, err = %s; err != nil {\n", call)
		b.printf("return out, &%s.BuildError{Constructor: %q, Err: err}\n}\n", gen.newman(), p.Name())
		b.printf("return out, nil\n}\n\n")
	} else {
		b.printf("return %s, nil\n}\n\n", call)
	}
	return buf.Bytes(), b.inlined
}

// inlineBudget is the most constructor calls of factory dependencies that a
// factory method writes inline; past it, it calls their methods. Inlining
// saves a call and the repeated reads of the singletons per dependency, and
// the budget bounds the code when many factories share their dependencies.
const inlineBudget = 16

// bodyWriter writes the statements that obtain the dependencies of a module
// method, each into a local p0, p1, ...
type bodyWriter struct {
	gen *generator
	// m is the module whose method is being written, and w where: the file,
	// or a buffer for a body that is written after its header.
	m      *module
	w      *bytes.Buffer
	locals int
	// singletons maps a singleton or scoped module to the local that holds
	// it: it is read the first time it is needed, in the same order as
	// without inlining, and reused after that, so constructors run in the
	// same order.
	singletons map[*analysis.Provider]string
	// budget is how many more constructor calls can be inlined.
	budget int
	// inlined is set once a constructor call is inlined.
	inlined bool
}

func (gen *generator) newBodyWriter(m *module, budget int, w *bytes.Buffer) *bodyWriter {
	return &bodyWriter{gen: gen, m: m, w: w, singletons: make(map[*analysis.Provider]string), budget: budget}
}

// printf writes to w. Nothing here writes with gen.printf, which would land
// in the file ahead of a buffered body.
func (b *bodyWriter) printf(format string, args ...any) {
	fmt.Fprintf(b.w, format, args...)
}

func (b *bodyWriter) local() string {
	v := localName(b.locals)
	b.locals++
	return v
}

// value writes the code that obtains a value of dep and returns the local
// that holds it. accounted is true inside an inlined subtree, whose size was
// already taken from the budget.
func (b *bodyWriter) value(dep *analysis.Provider, accounted bool) string {
	gen := b.gen
	dm := gen.modules[dep]
	switch {
	case dm.kind == kindInput:
		return "s." + dm.method
	case dep.Scope != newman.ScopeFactory:
		// Cached, or bound to a cached module: read once per method.
		if v, ok := b.singletons[dep]; ok {
			return v
		}
		v := b.call(dep)
		b.singletons[dep] = v
		return v
	case !inlinable(dm):
		return b.call(dep) // replaced on its own, or through its modules
	}
	if !accounted {
		size := gen.inlineSize(dep)
		if size > b.budget {
			return b.call(dep)
		}
		b.budget -= size
	}
	b.inlined = true
	args := b.args(dep, true)
	call := fmt.Sprintf("%s(%s)", gen.funcRef(dep.Func), strings.Join(args, ", "))
	v := b.local()
	if dep.ReturnsError {
		b.printf("%s, err := %s\n", v, call)
		b.printf("if err != nil {\nreturn out, &%s.BuildError{Constructor: %q, Err: err}\n}\n", gen.newman(), dep.Name())
	} else {
		b.printf("%s := %s\n", v, call)
	}
	return v
}

// args writes the code that obtains the arguments of p's constructor and
// returns them. A newman.Provider parameter receives the method of its module,
// which resolves it when called.
func (b *bodyWriter) args(p *analysis.Provider, accounted bool) []string {
	args := make([]string, len(p.Params))
	arg := 0
	var closures []string // the types that the function literals spell
	for i, d := range b.gen.g.Deps[p] {
		q := p.Params[i]
		switch {
		case q.Arg:
			args[i] = argName(arg) // a parameter of the method
			arg++
		case q.Deferred && b.gen.modules[d].kind == kindInput:
			t := b.gen.typ(d.Type)
			closures = append(closures, t)
			args[i] = fmt.Sprintf("func() (%s, error) { return s.%s, nil }", t, b.gen.modules[d].method)
		case q.Deferred:
			args[i] = b.recv(d) + "." + b.gen.modules[d].method
		default:
			args[i] = b.value(d, accounted)
		}
	}
	// The statement that takes the arguments comes after the locals of all
	// of them, and before the local that it may declare.
	for _, t := range closures {
		b.gen.inBody(t, b.declared()...)
	}
	return args
}

// declared returns the variables in scope in the next statement of the
// method: its receiver, its results, its //newman:arg parameters and the
// locals declared so far.
func (b *bodyWriter) declared() []string {
	vars := []string{b.m.recv(), "out", "err"}
	for i := range b.m.p.ArgTypes() {
		vars = append(vars, argName(i))
	}
	for i := range b.locals {
		vars = append(vars, localName(i))
	}
	return vars
}

// recv returns the expression on which to call the method of dep.
func (b *bodyWriter) recv(dep *analysis.Provider) string {
	return b.m.reach(b.gen.modules[dep])
}

// call writes a call to the method of dep.
func (b *bodyWriter) call(dep *analysis.Provider) string {
	v := b.local()
	b.printf("%s, err := %s.%s()\n", v, b.recv(dep), b.gen.modules[dep].method)
	b.printf("if err != nil {\nreturn out, err\n}\n")
	return v
}

// inlineSize is how many constructor calls inlining factory p writes: its
// own plus those of its factory dependencies, recursively. It saturates just
// past inlineBudget, since a factory used along many paths could otherwise
// count an exponential number of calls.
func (gen *generator) inlineSize(p *analysis.Provider) int {
	if n, ok := gen.sizes[p]; ok {
		return n
	}
	n := 1
	for i, d := range gen.g.Deps[p] {
		if d != nil && !p.Params[i].Deferred && inlinable(gen.modules[d]) {
			n += gen.inlineSize(d)
		}
		if n > inlineBudget {
			n = inlineBudget + 1
			break
		}
	}
	gen.sizes[p] = n
	return n
}

// inlinable reports whether the constructor call of m can be written inline
// in the methods that need it: m is a factory.
func inlinable(m *module) bool { return m.kind == kindFactory }
