package analysis

import (
	"go/token"
	"go/types"

	"github.com/gucodero/newman/internal/diag"
)

// CheckAccess verifies that the generated file, which will live in package
// out, can legally call every constructor and spell every type involved.
// It reports unexported constructors or types from other packages and
// constructors declared in a different main package.
func CheckAccess(prog *Program, out *types.Package) (diags diag.List) {
	a := &accessChecker{out: out, diags: &diags}
	if s := prog.Scope; s != nil && s.Func.Pkg().Path() != out.Path() {
		diags.Errorf(s.Pos, "%s must be declared in package %s, which receives the generated file; it is in %s",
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
}

// checkType reports that out cannot spell t. The message, which says where t
// is needed, is completed with the unexported type that t uses.
func (a *accessChecker) checkType(pos token.Position, t types.Type, format string, args ...any) {
	if tn := inaccessible(t, a.out); tn != nil {
		args = append(args, tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
		a.diags.Errorf(pos, format+", which uses %s.%s, unexported in package %s", args...)
	}
}

// checkConstructor reports a constructor that out cannot call, or whose
// types it cannot spell.
func (a *accessChecker) checkConstructor(p *Provider) {
	if fpkg := p.Func.Pkg(); fpkg.Path() != a.out.Path() {
		if fpkg.Name() == "main" {
			a.diags.Errorf(p.Pos, "constructor %s is declared in another main package (%s) and cannot be imported by %s",
				p.Name(), fpkg.Path(), a.out.Path())
			return
		}
		if !p.Func.Exported() {
			a.diags.Errorf(p.Pos, "constructor %s is unexported and cannot be called from package %s; export it or move it to that package",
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
		if _, isAll := CollectedType(q.Need); isAll {
			a.checkType(q.Pos, q.Need, "parameter %s of %s needs %s", q.Name(), consumer, TypeString(q.Need))
		}
		typ := q.Var.Type()
		switch {
		case everyType:
			a.checkType(q.Pos, typ, "parameter %s of %s has type %s", q.Name(), consumer, TypeString(typ))
		case q.Arg:
			a.checkType(q.Pos, typ, "parameter %s of %s, marked with //newman:arg, has type %s", q.Name(), consumer, TypeString(typ))
		}
	}
}

// inaccessible returns the first type name inside t that cannot be referred
// to from package from, or nil if t can be written there.
func inaccessible(t types.Type, from *types.Package) *types.TypeName {
	visible := func(obj types.Object) bool {
		return obj.Pkg() == nil || obj.Exported() || obj.Pkg().Path() == from.Path()
	}
	switch t := t.(type) {
	case *types.Alias:
		if !visible(t.Obj()) {
			return t.Obj()
		}
		return firstInaccessible(t.TypeArgs(), from)
	case *types.Named:
		if !visible(t.Obj()) {
			return t.Obj()
		}
		return firstInaccessible(t.TypeArgs(), from)
	case *types.Pointer:
		return inaccessible(t.Elem(), from)
	case *types.Slice:
		return inaccessible(t.Elem(), from)
	case *types.Array:
		return inaccessible(t.Elem(), from)
	case *types.Chan:
		return inaccessible(t.Elem(), from)
	case *types.Map:
		if tn := inaccessible(t.Key(), from); tn != nil {
			return tn
		}
		return inaccessible(t.Elem(), from)
	case *types.Signature:
		for _, tup := range []*types.Tuple{t.Params(), t.Results()} {
			for i := 0; i < tup.Len(); i++ {
				if tn := inaccessible(tup.At(i).Type(), from); tn != nil {
					return tn
				}
			}
		}
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if tn := inaccessible(t.Field(i).Type(), from); tn != nil {
				return tn
			}
		}
	case *types.Interface:
		for i := 0; i < t.NumExplicitMethods(); i++ {
			if tn := inaccessible(t.ExplicitMethod(i).Type(), from); tn != nil {
				return tn
			}
		}
		for i := 0; i < t.NumEmbeddeds(); i++ {
			if tn := inaccessible(t.EmbeddedType(i), from); tn != nil {
				return tn
			}
		}
	}
	return nil
}

func firstInaccessible(args *types.TypeList, from *types.Package) *types.TypeName {
	for i := 0; i < args.Len(); i++ {
		if tn := inaccessible(args.At(i), from); tn != nil {
			return tn
		}
	}
	return nil
}
