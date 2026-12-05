package analysis

import (
	"go/types"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/diag"
)

// CheckAccess verifies that the generated file, which will live in package
// out, can legally call every constructor and spell every type involved.
// It reports unexported constructors or types from other packages and
// constructors declared in a different main package.
func CheckAccess(prog *Program, out *types.Package) (diags diag.List) {
	if s := prog.Scope; s != nil && s.Func.Pkg().Path() != out.Path() {
		diags.Errorf(s.Pos, "%s must be declared in package %s, which receives the generated file; it is in %s",
			ScopeName, out.Path(), s.Func.Pkg().Path())
	}
	for _, p := range prog.Providers {
		if p.Input != nil {
			continue // NewmanScope is in package out, checked above
		}
		if p.Bound != nil {
			// The constructor is checked with its own module.
			if tn := inaccessible(p.Type, out); tn != nil {
				diags.Errorf(p.Pos, "//newman:bind on %s names %s, which uses %s.%s, unexported in package %s",
					p.Name(), p.TypeString(), tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
			}
			continue
		}
		fpkg := p.Func.Pkg()
		if fpkg.Path() != out.Path() {
			if fpkg.Name() == "main" {
				diags.Errorf(p.Pos, "constructor %s is declared in another main package (%s) and cannot be imported by %s",
					p.Name(), fpkg.Path(), out.Path())
				continue
			}
			if !p.Func.Exported() {
				diags.Errorf(p.Pos, "constructor %s is unexported and cannot be called from package %s; export it or move it to that package",
					p.Name(), out.Path())
				continue
			}
		}
		if tn := inaccessible(p.Type, out); tn != nil {
			diags.Errorf(p.Pos, "constructor %s returns %s, which uses %s.%s, unexported in package %s",
				p.Name(), p.TypeString(), tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
		}
		checkCollections(p.Package, p.Params, p.DepTypes, p.Name(), out, &diags)
		for i, v := range p.Params {
			if p.Args == nil || !p.Args[i] {
				continue
			}
			if tn := inaccessible(v.Type(), out); tn != nil {
				diags.Errorf(p.Package.Fset.Position(v.Pos()), "parameter %s of %s, marked with //newman:arg, has type %s, which uses %s.%s, unexported in package %s",
					v.Name(), p.Name(), TypeString(v.Type()), tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
			}
		}
	}
	if app := prog.Application; app != nil {
		checkCollections(app.Package, app.Params, app.DepTypes, ApplicationName, out, &diags)
		for _, v := range app.Params {
			if tn := inaccessible(v.Type(), out); tn != nil {
				diags.Errorf(app.Package.Fset.Position(v.Pos()), "parameter %s of %s has type %s, which uses %s.%s, unexported in package %s",
					v.Name(), ApplicationName, TypeString(v.Type()), tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
			}
		}
	}
	return diags
}

// checkCollections reports parameters that collect every module of a type
// that package out cannot spell: generated code writes newman.All[T] for them.
// Other parameters need a module, whose type is checked with it.
func checkCollections(pkg *packages.Package, params []*types.Var, needs []types.Type, consumer string, out *types.Package, diags *diag.List) {
	for i, v := range params {
		if _, isAll := CollectedType(needs[i]); !isAll {
			continue
		}
		if tn := inaccessible(needs[i], out); tn != nil {
			diags.Errorf(pkg.Fset.Position(v.Pos()), "parameter %s of %s needs %s, which uses %s.%s, unexported in package %s",
				v.Name(), consumer, TypeString(needs[i]), tn.Pkg().Name(), tn.Name(), tn.Pkg().Path())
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
