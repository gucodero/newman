package codegen

import (
	"go/types"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/depgraph"
)

// nameModules picks a unique method name for each provider, derived from its
// constructor name: NewUserRepositorySingleton -> userRepositorySingleton.
// Clashes are resolved by prefixing the feature or package name, then by a number.
func (gen *generator) nameModules() {
	// The fixed members of newmanModules and newmanScope and their
	// receivers. Module methods cannot take these names, because of how they
	// are derived; the values of NewmanScope, named after its parameters, can.
	used := map[string]bool{"container": true, "containerOnce": true, "setup": true, "register": true,
		"close": true, "replacements": true, "End": true, "s": true, "m": true}
	for _, id := range analysis.GeneratedIdents {
		used[id] = true
	}
	// Two passes so that a clash renames every clashing module the same way,
	// independently of order.
	count := make(map[string]int)
	for _, p := range gen.g.Order {
		if p.Kind() != analysis.KindInput {
			count[baseName(p)]++
		}
	}
	qualified := make(map[*analysis.Provider]string)
	// Assign legacy names first so a feature prefix cannot rename a module
	// that keeps its name, even when the legacy name already has a suffix.
	for _, p := range gen.g.Order {
		if p.Kind() == analysis.KindInput {
			gen.modules[p] = &module{p: p, kind: kindOf(p), inScope: gen.g.InScope[p]}
			continue // named by nameInputs
		}
		name := baseName(p)
		if count[name] > 1 && p.Kind() != analysis.KindCollection {
			if prefix := featurePrefix(p); prefix != "" {
				qualified[p] = lowerCamel(prefix + upperFirst(name))
			}
			name = lowerCamel(upperFirst(p.Func.Pkg().Name()) + upperFirst(name))
		}
		gen.assignModuleName(p, name, used)
	}
	gen.nameInputs(used)
	for p := range qualified {
		m := gen.modules[p]
		delete(used, m.method)
		delete(used, m.build)
		if m.field != "" {
			delete(used, m.field)
		}
	}
	for _, p := range gen.g.Order {
		if name, ok := qualified[p]; ok {
			gen.assignModuleName(p, name, used)
		}
		gen.order = append(gen.order, gen.modules[p])
	}
}

func (gen *generator) assignModuleName(p *analysis.Provider, name string, used map[string]bool) {
	unique := name
	for i := 2; used[unique] || used["build"+upperFirst(unique)] || used[unique+"Lazy"]; i++ {
		unique = name + strconv.Itoa(i)
	}
	m := &module{p: p, kind: kindOf(p), inScope: gen.g.InScope[p], method: unique,
		build: "build" + upperFirst(unique), replacer: replacerName(p, unique)}
	used[unique], used[m.build] = true, true
	if m.cached() {
		m.field = unique + "Lazy"
		used[m.field] = true
	}
	gen.modules[p] = m
}

// featurePrefix identifies a layer relative to the constructor's own module.
func featurePrefix(p *analysis.Provider) string {
	if p.Package == nil || p.Package.Module == nil {
		return ""
	}
	rel, ok := strings.CutPrefix(p.Func.Pkg().Path(), p.Package.Module.Path+"/internal/")
	if !ok {
		return ""
	}
	feature, layer, _ := strings.Cut(rel, "/")
	switch layer {
	case "domain", "usecase", "data", "data/datasource", "api":
	default:
		return ""
	}
	var prefix strings.Builder
	for _, word := range strings.FieldsFunc(feature, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		prefix.WriteString(upperFirst(word))
	}
	name := prefix.String()
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsDigit(r) {
		return "Module" + name
	}
	return name
}

// nameInputs names the values of NewmanScope after its parameters, as fields
// of newmanScope and parameters of newmanBeginScope, unless a name is taken.
func (gen *generator) nameInputs(used map[string]bool) {
	if gen.g.Scope == nil {
		return
	}
	for i, p := range gen.g.Scope.Inputs {
		name := p.Input.Name()
		if name == "" || name == "_" || isLocalParam(name) || used[name] {
			name = "input" + strconv.Itoa(i)
		}
		for j := 2; used[name]; j++ {
			name = "input" + strconv.Itoa(i) + "_" + strconv.Itoa(j)
		}
		gen.modules[p].method, used[name] = name, true
	}
}

// kindOf says what the module of p is in generated code.
func kindOf(p *analysis.Provider) kind {
	switch p.Kind() {
	case analysis.KindInput:
		return kindInput
	case analysis.KindBound:
		return kindBound
	case analysis.KindCollection:
		return kindCollection
	}
	switch p.Scope {
	case newman.ScopeSingleton:
		return kindSingleton
	case newman.ScopeScoped:
		return kindScoped
	}
	return kindFactory
}

// replacerName is the name of the newmanReplacer method for a module: the
// constructor name without New (DBSingleton), or the method name with an
// upper-case first letter when the method had to be renamed.
func replacerName(p *analysis.Provider, method string) string {
	if p.Kind() == analysis.KindCollection {
		return "" // replaced through its modules
	}
	if method == baseName(p) {
		name := p.Func.Name()[len("New"):]
		if r, _ := utf8.DecodeRuneInString(name); unicode.IsLetter(r) {
			return upperFirst(name) + bindSuffix(p)
		}
	}
	return upperFirst(method)
}

// bindSuffix is "As" and the name of the interface for a module added by
// //newman:bind, whose names are those of its constructor's module plus the
// suffix (sqlStoreSingletonAsStore), and "" for others.
func bindSuffix(p *analysis.Provider) string {
	if p.Kind() != analysis.KindBound {
		return ""
	}
	return "As" + typeName(p.Type)
}

// typeName is the name of a named type, or of the type a pointer points to,
// or "Type" for others, with an upper-case first letter.
func typeName(t types.Type) string {
	if ptr, ok := t.(*types.Pointer); ok {
		t = ptr.Elem()
	}
	switch t := t.(type) {
	case *types.Named:
		return upperFirst(t.Obj().Name())
	case *types.Alias:
		return upperFirst(t.Obj().Name())
	}
	return "Type"
}

func baseName(p *analysis.Provider) string {
	if p.Kind() == analysis.KindCollection {
		return "all" + typeName(p.Elem) // allRoute
	}
	name := lowerCamel(p.Func.Name()[len("New"):])
	if r, _ := utf8.DecodeRuneInString(name); !unicode.IsLetter(r) && r != '_' {
		name = "module" + name // e.g. New2FAFactory
	}
	return name + bindSuffix(p)
}

// lowerCamel lower-cases the leading upper-case run of s, keeping the last
// letter of an acronym that starts a new word: HTTPServer -> httpServer.
func lowerCamel(s string) string {
	runes := []rune(s)
	i := 0
	for i < len(runes) && unicode.IsUpper(runes[i]) {
		i++
	}
	if i > 1 && i < len(runes) && unicode.IsLower(runes[i]) {
		i--
	}
	for j := 0; j < i; j++ {
		runes[j] = unicode.ToLower(runes[j])
	}
	return string(runes)
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[size:]
}

// The variables that generated functions declare are fixedLocals and the
// names of localName and argName, besides the values of NewmanScope, which
// are the parameters of newmanBeginScope. An import cannot take any of those
// names (see importSet); TestLocalsAreReserved checks that the list is
// complete.

// fixedLocals are the receivers (m of *newmanModules, s of *newmanScope, r of
// newmanReplacer), the named results (out, err) and the parameters and
// variables of runApp, newmanReplace and the replacers (app, t, v).
var fixedLocals = []string{"m", "app", "err", "out", "r", "s", "t", "v"}

// localName is the i-th local of a generated function: p0, p1, ...
func localName(i int) string { return "p" + strconv.Itoa(i) }

// argName is the name of the i-th //newman:arg parameter in generated
// methods: a0, a1, ...
func argName(i int) string { return "a" + strconv.Itoa(i) }

// isLocalParam matches the names of localName and argName, which neither an
// import nor a value of NewmanScope can take.
func isLocalParam(n string) bool {
	if len(n) < 2 || (n[0] != 'p' && n[0] != 'a') {
		return false
	}
	for _, c := range n[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Access says how code in the output package reaches a module that newman
// generated.
type Access struct {
	// InScope is set for the modules that live in a scope: they are reached
	// through the *newmanScope that newmanBeginScope returns, and the others
	// through newmanInstance.
	InScope bool
	// Method is the method that returns the module, as (T, error); empty for
	// a value of NewmanScope, which Field holds instead.
	Method string
	Field  string
	// Replacer is the method of newmanReplacer that replaces the module in
	// tests, or empty for a module that cannot be replaced.
	Replacer string
}

// Accesses returns how code in the output package reaches each module of g,
// with the names that Generate gives them.
func Accesses(g *depgraph.Graph) map[*analysis.Provider]Access {
	gen := &generator{g: g, modules: make(map[*analysis.Provider]*module)}
	gen.nameModules()
	out := make(map[*analysis.Provider]Access, len(gen.modules))
	for p, m := range gen.modules {
		a := Access{InScope: m.inScope, Method: m.method, Replacer: m.replacer}
		if m.kind == kindInput {
			a.Method, a.Field = "", m.method
		}
		out[p] = a
	}
	return out
}
