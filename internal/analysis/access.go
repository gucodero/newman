package analysis

import (
	"go/token"
	"go/types"
	"strings"

	"github.com/keltam-labs/newman/internal/diag"
)

// CheckAccess verifies that the generated file, which will live in package
// out, can legally call every constructor and spell every type involved.
// It reports unexported constructors or types from other packages, those of
// internal packages that out cannot import and constructors declared in a
// different main package.
func CheckAccess(prog *Program, out *types.Package) (diags diag.List) {
	a := &accessChecker{out: out, diags: &diags}
	if s := prog.Scope; s != nil && s.Func.Pkg().Path() != out.Path() {
		diags.Report(diag.ScopeElsewhere, s.Pos, "%s must be declared in package %s, which receives the generated file; it is in %s",
			ScopeName, out.Path(), s.Func.Pkg().Path())
	}
	for _, p := range prog.Providers {
		switch p.Kind() {
		case KindInput:
			// NewmanScope is in package out, checked above.
		case KindBound:
			// The constructor is checked with its own module.
			a.checkType(p.Pos, p.Type, "//newman:bind on %s names %s", p.Name(), p.TypeString())
		default:
			a.checkConstructor(p)
		}
	}
	if app := prog.Application; app != nil {
		a.checkParams(app.Params, ApplicationName, true)
	}
	return diags
}

// accessChecker reports what generated code in package out cannot use.
type accessChecker struct {
	out   *types.Package
	diags *diag.List
	// collections are the newman.All types found so far, each as the first
	// parameter that needs it writes it, which is how generated code does.
	collections []types.Type
}

// written reports whether generated code writes the collection all, which a
// parameter needs, in another way that out can use: that of an earlier
// parameter, such as an alias of an element that out cannot name. The first
// time, and when the first one cannot be used either, it is false: the
// caller checks all.
func (a *accessChecker) written(all types.Type) bool {
	for _, t := range a.collections {
		if types.Identical(t, all) {
			return inaccessible(t, a.out) == nil
		}
	}
	a.collections = append(a.collections, all)
	return false
}

// checkType reports that out cannot spell t. The message, which says where t
// is needed, is completed with the name that t uses and out cannot.
func (a *accessChecker) checkType(pos token.Position, t types.Type, format string, args ...any) {
	obj := inaccessible(t, a.out)
	if obj == nil {
		return
	}
	args = append(args, obj.Pkg().Name(), obj.Name(), obj.Pkg().Path())
	if !obj.Exported() {
		a.diags.Report(diag.UnexportedType, pos, format+", which uses %s.%s, unexported in package %s", args...)
		return
	}
	args = append(args, a.out.Path())
	a.diags.Report(diag.InternalType, pos, format+", which uses %s.%s, of internal package %s, which package %s cannot import", args...)
}

// checkConstructor reports a constructor that out cannot call, or whose
// types it cannot spell.
func (a *accessChecker) checkConstructor(p *Provider) {
	if fpkg := p.Func.Pkg(); fpkg.Path() != a.out.Path() {
		if fpkg.Name() == "main" {
			a.diags.Report(diag.MainConstructor, p.Pos, "constructor %s is declared in another main package (%s) and cannot be imported by %s",
				p.Name(), fpkg.Path(), a.out.Path())
			return
		}
		if !importable(fpkg.Path(), a.out.Path()) {
			a.diags.Report(diag.InternalFunc, p.Pos, "constructor %s is declared in internal package %s, which package %s cannot import",
				p.Name(), fpkg.Path(), a.out.Path())
			return
		}
		if !p.Func.Exported() && p.Struct != nil {
			a.diags.Report(diag.UnexportedFunc, p.Pos, "struct module %s is unexported, so is its constructor %s, which package %s cannot call; export the type or generate in its package",
				p.Struct.Name(), p.Func.Name(), a.out.Path())
			return
		}
		if !p.Func.Exported() {
			a.diags.Report(diag.UnexportedFunc, p.Pos, "constructor %s is unexported and cannot be called from package %s; export it or move it to that package",
				p.Name(), a.out.Path())
			return
		}
	}
	a.checkType(p.Pos, p.Type, "constructor %s returns %s", p.Name(), p.TypeString())
	a.checkParams(p.Params, p.Name(), false)
}

// checkParams reports the types that generated code spells for the
// parameters of a consumer: the collections and the //newman:arg parameters
// or, with everyType, which is the case of NewmanApplication, all of them.
// Other parameters need a module, whose type is checked with it.
func (a *accessChecker) checkParams(params []Param, consumer string, everyType bool) {
	for _, q := range params {
		if _, isAll := CollectedType(q.Need); isAll && !a.written(q.Need) {
			a.checkType(q.Pos, q.Need, "parameter %s of %s needs %s", q.Label(), consumer, TypeString(q.Need))
		}
		typ := q.Var.Type()
		switch {
		case everyType:
			a.checkType(q.Pos, typ, "parameter %s of %s has type %s", q.Label(), consumer, TypeString(typ))
		case q.Arg:
			a.checkType(q.Pos, typ, "parameter %s of %s, marked with //newman:arg, has type %s", q.Label(), consumer, TypeString(typ))
		}
	}
}

// inaccessible returns the first name inside t that package from cannot
// use, or nil if t can be written there: a type that is unexported or that
// belongs to an internal package that from cannot import, or an unexported
// field or method of a type without a name, which is a different type when
// another package writes it.
func inaccessible(t types.Type, from *types.Package) types.Object {
	local := func(obj types.Object) bool { return obj.Pkg() == nil || obj.Pkg().Path() == from.Path() }
	named := func(obj *types.TypeName, args *types.TypeList) types.Object {
		if !local(obj) && (!obj.Exported() || !importable(obj.Pkg().Path(), from.Path())) {
			return obj
		}
		return firstInaccessible(args, from)
	}
	switch t := t.(type) {
	case *types.Alias:
		return named(t.Obj(), t.TypeArgs())
	case *types.Named:
		return named(t.Obj(), t.TypeArgs())
	case *types.Pointer:
		return inaccessible(t.Elem(), from)
	case *types.Slice:
		return inaccessible(t.Elem(), from)
	case *types.Array:
		return inaccessible(t.Elem(), from)
	case *types.Chan:
		return inaccessible(t.Elem(), from)
	case *types.Map:
		if obj := inaccessible(t.Key(), from); obj != nil {
			return obj
		}
		return inaccessible(t.Elem(), from)
	case *types.Signature:
		for _, tup := range []*types.Tuple{t.Params(), t.Results()} {
			for i := 0; i < tup.Len(); i++ {
				if obj := inaccessible(tup.At(i).Type(), from); obj != nil {
					return obj
				}
			}
		}
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			f := t.Field(i)
			if !f.Exported() && !local(f) {
				return f
			}
			if obj := inaccessible(f.Type(), from); obj != nil {
				return obj
			}
		}
	case *types.Interface:
		for i := 0; i < t.NumExplicitMethods(); i++ {
			m := t.ExplicitMethod(i)
			if !m.Exported() && !local(m) {
				return m
			}
			if obj := inaccessible(m.Type(), from); obj != nil {
				return obj
			}
		}
		for i := 0; i < t.NumEmbeddeds(); i++ {
			if obj := inaccessible(t.EmbeddedType(i), from); obj != nil {
				return obj
			}
		}
	}
	return nil
}

func firstInaccessible(args *types.TypeList, from *types.Package) types.Object {
	for i := 0; i < args.Len(); i++ {
		if obj := inaccessible(args.At(i), from); obj != nil {
			return obj
		}
	}
	return nil
}

// importable reports whether the package with path from can import path, by
// the rule of internal directories that the go command applies to modules:
// a package under a/b/internal can only be imported from a/b and below.
func importable(path, from string) bool {
	var parent string
	switch {
	case from == "command-line-arguments":
		// A package given as a list of files: its path says nothing about
		// where it is. The compiler reports what it cannot import.
		return true
	case strings.HasSuffix(path, "/internal"):
		parent = strings.TrimSuffix(path, "/internal")
	case strings.Contains(path, "/internal/"):
		// The last one, which is the most restrictive.
		parent = path[:strings.LastIndex(path, "/internal/")]
	case path == "internal", strings.HasPrefix(path, "internal/"):
		return false // of the standard library
	default:
		return true
	}
	return from == parent || strings.HasPrefix(from, parent+"/")
}
