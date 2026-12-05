package codegen

import (
	"go/types"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/analysis"
)

// nameModules picks a unique method name for each provider, derived from its
// constructor name: NewUserRepositorySingleton -> userRepositorySingleton.
// Clashes are resolved by prefixing the package name, then by a number.
func (gen *generator) nameModules() {
	used := map[string]bool{"container": true, "containerOnce": true, "setup": true, "register": true,
		"replacements": true, "End": true, "s": true, "m": true}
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
	for _, p := range gen.g.Order {
		if p.Kind() == analysis.KindInput {
			gen.modules[p] = &module{p: p, kind: kindInput, inScope: true}
			continue
		}
		name := baseName(p)
		if count[name] > 1 && p.Kind() != analysis.KindCollection {
			name = lowerCamel(upperFirst(p.Func.Pkg().Name()) + upperFirst(name))
		}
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
	gen.nameInputs(used)
	for _, p := range gen.g.Order {
		gen.order = append(gen.order, gen.modules[p])
	}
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
