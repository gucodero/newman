package analysis

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/diag"
)

// classifyName reports whether name follows the constructor naming convention
// and, if so, which scope it declares. The part between the "New" (or "new")
// prefix and the suffix must be non-empty and start with an upper-case
// letter, a digit or an underscore, so NewsletterFactory is not a
// constructor while NewNewsletterFactory is.
func classifyName(name string) (newman.Scope, bool) {
	rest, ok := strings.CutPrefix(name, "New")
	if !ok {
		if rest, ok = strings.CutPrefix(name, "new"); !ok {
			return 0, false
		}
	}
	var scope newman.Scope
	switch {
	case strings.HasSuffix(rest, factorySuffix):
		scope, rest = newman.ScopeFactory, strings.TrimSuffix(rest, factorySuffix)
	case strings.HasSuffix(rest, singletonSuffix):
		scope, rest = newman.ScopeSingleton, strings.TrimSuffix(rest, singletonSuffix)
	case strings.HasSuffix(rest, scopedSuffix):
		scope, rest = newman.ScopeScoped, strings.TrimSuffix(rest, scopedSuffix)
	default:
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	if rest == "" || !(unicode.IsUpper(r) || unicode.IsDigit(r) || r == '_') {
		return 0, false
	}
	return scope, true
}

// scanProvider returns the module of a constructor followed by those that
// its //newman:bind directives add, or nothing if it is invalid.
func scanProvider(pkg *packages.Package, fn *types.Func, scope newman.Scope, ds *funcDirectives, diags *diag.List) []*Provider {
	sig := fn.Type().(*types.Signature)
	p := &Provider{Func: fn, Package: pkg, Scope: scope, Named: ds.named, Eager: ds.eager, Pos: pkg.Fset.Position(fn.Pos())}
	ok := checkCommon(sig, p.Pos, "constructor "+p.Name(), diags)
	if !p.setResult(sig.Results(), diags) || !ok {
		return nil
	}
	p.Params = newParams(pkg.Fset, sig)
	if scope != newman.ScopeFactory {
		p.Closer = closerOf(p.Type, scope == newman.ScopeScoped)
	}
	bound, ok := applyDirectives(p, ds, diags)
	if !ok {
		return nil
	}
	return append([]*Provider{p}, bound...)
}

// setResult sets the type of the module from the results of its constructor,
// T or (T, error), and reports the types that a constructor cannot return.
func (p *Provider) setResult(res *types.Tuple, diags *diag.List) bool {
	ok := true
	switch {
	case res.Len() == 1 && !isError(res.At(0).Type()):
		p.Type = res.At(0).Type()
	case res.Len() == 2 && !isError(res.At(0).Type()) && isError(res.At(1).Type()):
		p.Type, p.ReturnsError = res.At(0).Type(), true
	default:
		diags.Report(diag.BadResult, p.Pos, "constructor %s must return T or (T, error); it returns %s", p.Name(), tupleString(res))
		ok = false
	}
	if t, _, isProvider := providedType(p.Type); isProvider {
		d := diags.Report(diag.ReturnsProvider, p.Pos, "constructor %s must not return %s: newman creates providers", p.Name(), TypeString(p.Type))
		d.Details = append(d.Details, fmt.Sprintf("return %s, and declare a parameter of type %s where it is needed", TypeString(t), TypeString(p.Type)))
		ok = false
	}
	if _, isAll := CollectedType(p.Type); isAll {
		diags.Report(diag.ReturnsAll, p.Pos, "constructor %s must not return %s: newman collects the modules of a type", p.Name(), TypeString(p.Type))
		ok = false
	}
	return ok
}

// applyDirectives applies the directives of constructor p to its module and
// returns the modules that its //newman:bind directives add.
func applyDirectives(p *Provider, ds *funcDirectives, diags *diag.List) ([]*Provider, bool) {
	if ds.eager && p.Scope != newman.ScopeSingleton {
		diags.Report(diag.BadEager, ds.eagerPos, "//newman:eager is only allowed on singletons; %s is a %s, which has no single value to build at start-up", p.Name(), p.Scope)
		return nil, false
	}
	if !applyInject(ds, p.Params, "constructor "+p.Name(), diags) {
		return nil, false
	}
	if len(ds.args) > 0 && !resolveArgs(p, ds, diags) {
		return nil, false
	}
	var bound []*Provider
	for _, b := range ds.binds {
		t, ok := evalBind(p, b, bound, diags)
		if !ok {
			return nil, false
		}
		bound = append(bound, &Provider{Func: p.Func, Package: p.Package, Scope: p.Scope, Type: t, Named: p.Named,
			Params: []Param{{Need: p.Type, Inject: p.Named}}, Bound: p, Pos: b.pos})
	}
	return bound, true
}

// maxArgs is the most //newman:arg parameters of a factory: the largest
// newman.ProviderN.
const maxArgs = 3

// resolveArgs marks the parameters of p named by //newman:arg as arguments.
func resolveArgs(p *Provider, ds *funcDirectives, diags *diag.List) bool {
	pos := ds.args[0].pos
	switch {
	case p.Scope != newman.ScopeFactory:
		diags.Report(diag.BadArg, pos, "//newman:arg is only allowed on factories; %s is a %s, whose value is built once and cannot take arguments per call", p.Name(), p.Scope)
		return false
	case len(ds.binds) > 0:
		diags.Report(diag.BadArg, pos, "//newman:arg and //newman:bind cannot be used together on %s; bind the interface in the constructor's result instead", p.Name())
		return false
	case len(ds.args) > maxArgs:
		diags.Report(diag.BadArg, pos, "%s has %d //newman:arg parameters; at most %d are allowed: group them in a struct", p.Name(), len(ds.args), maxArgs)
		return false
	}
	ok := true
	for _, a := range ds.args {
		i := slices.IndexFunc(p.Params, func(q Param) bool { return q.name() == a.name && a.name != "_" })
		switch {
		case i < 0:
			diags.Report(diag.BadArg, a.pos, "//newman:arg refers to parameter %s; constructor %s has no parameter with that name", a.name, p.Name())
			ok = false
		case p.Params[i].Arg:
			diags.Report(diag.BadArg, a.pos, "parameter %s appears twice in //newman:arg", a.name)
			ok = false
		case p.Params[i].Inject != "":
			diags.Report(diag.BadArg, a.pos, "parameter %s is in //newman:arg and in //newman:inject; an argument is not resolved", a.name)
			ok = false
		default:
			// An argument needs nothing: it is given to the provider.
			q := &p.Params[i]
			q.Arg, q.Need, q.Deferred, q.ProviderArgs = true, nil, false, nil
		}
	}
	return ok
}

// evalBind evaluates a type of //newman:bind on constructor p and checks
// that the module's type implements it. bound are the modules already added
// by p's directives.
func evalBind(p *Provider, b bindExpr, bound []*Provider, diags *diag.List) (types.Type, bool) {
	t, ok := evalType(p.Package, b, diags)
	if !ok {
		return nil, false
	}
	if !types.IsInterface(t) {
		diags.Report(diag.BadBind, b.pos, "//newman:bind takes interface types; %s is not an interface", TypeString(t))
		return nil, false
	}
	if !t.Underlying().(*types.Interface).IsMethodSet() {
		// comparable, or an interface with a union or a ~T: generated code
		// could not declare a value of it.
		diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s is a type constraint, which cannot be the type of a value", b.expr, TypeString(t))
		return nil, false
	}
	if types.Identical(t, p.Type) {
		diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s already returns %s", b.expr, p.Name(), TypeString(t))
		return nil, false
	}
	if !types.AssignableTo(p.Type, t) {
		d := diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s returns %s, which does not implement %s", b.expr, p.Name(), p.TypeString(), TypeString(t))
		if m, wrong := types.MissingMethod(p.Type, t.Underlying().(*types.Interface), true); m != nil {
			if wrong {
				d.Details = append(d.Details, fmt.Sprintf("method %s has the wrong signature or a pointer receiver", m.Name()))
			} else {
				d.Details = append(d.Details, fmt.Sprintf("missing method %s", m.Name()))
			}
		}
		return nil, false
	}
	for _, q := range bound {
		if types.Identical(q.Type, t) {
			diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s is already bound to %s", b.expr, p.Name(), TypeString(t))
			return nil, false
		}
	}
	return t, true
}

// evalType evaluates the type expression of a //newman:bind in the scope of
// the file that holds the directive.
func evalType(pkg *packages.Package, b bindExpr, diags *diag.List) (types.Type, bool) {
	tv, err := types.Eval(pkg.Fset, pkg.Types, b.at, b.expr)
	switch {
	case err != nil:
		msg := err.Error()
		var terr types.Error
		if errors.As(err, &terr) {
			msg = terr.Msg
		}
		diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s", b.expr, msg)
		return nil, false
	case !tv.IsType():
		diags.Report(diag.BadBind, b.pos, "//newman:bind %s: %s is not a type", b.expr, b.expr)
		return nil, false
	}
	if n, ok := types.Unalias(tv.Type).(*types.Named); ok && n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0 {
		diags.Report(diag.BadBind, b.pos, "//newman:bind %s: generic type without instantiation; write its type arguments, with no spaces", b.expr)
		return nil, false
	}
	return tv.Type, true
}

// scanApplication validates NewmanApplication: its results and the
// directives that apply to it.
func scanApplication(pkg *packages.Package, fn *types.Func, ds *funcDirectives, diags *diag.List) *Application {
	pos := pkg.Fset.Position(fn.Pos())
	sig := fn.Type().(*types.Signature)
	ok := checkCommon(sig, pos, ApplicationName, diags)
	// Only //newman:inject applies to NewmanApplication.
	for _, r := range []struct {
		found bool
		pos   token.Position
		msg   string
	}{
		{ds.named != "", ds.namedPos, "//newman:named is not allowed on %s: it is not a module; use //newman:inject to choose the modules it receives"},
		{ds.eager, ds.eagerPos, "//newman:eager is not allowed on %s: put it on the singletons to build at start-up"},
		{len(ds.binds) > 0, ds.firstBindPos(), "//newman:bind is not allowed on %s: it is not a module"},
		{len(ds.args) > 0, ds.firstArgPos(), "//newman:arg is not allowed on %s: runApp resolves all its parameters"},
	} {
		if r.found {
			diags.Report(diag.Misplaced, r.pos, r.msg, ApplicationName)
			ok = false
		}
	}

	app := &Application{Package: pkg, Pos: pos}
	res := sig.Results()
	switch {
	case res.Len() == 0:
	case res.Len() == 1 && isError(res.At(0).Type()):
		app.ReturnsError = true
	default:
		diags.Report(diag.BadApplication, pos, "%s must return nothing or error; it returns %s", ApplicationName, tupleString(res))
		ok = false
	}
	if !ok {
		return nil
	}
	app.Params = newParams(pkg.Fset, sig)
	if !applyInject(ds, app.Params, ApplicationName, diags) {
		return nil
	}
	return app
}

// scanScope validates NewmanScope and turns each of its parameters into a
// scope input: a scoped module of the parameter's type.
func scanScope(pkg *packages.Package, fn *types.Func, ds *funcDirectives, diags *diag.List) *ScopeDecl {
	pos := pkg.Fset.Position(fn.Pos())
	sig := fn.Type().(*types.Signature)
	ok := checkCommon(sig, pos, ScopeName, diags)
	if ds.any() {
		diags.Report(diag.Misplaced, ds.pos, "newman directives are not allowed on %s: its parameters are the default modules of their types", ScopeName)
		ok = false
	}
	if res := sig.Results(); res.Len() != 0 {
		diags.Report(diag.BadScopeDecl, pos, "%s must return nothing; it returns %s", ScopeName, tupleString(res))
		ok = false
	}
	sd := &ScopeDecl{Func: fn, Package: pkg, Pos: pos}
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		vpos := pkg.Fset.Position(v.Pos())
		_, isAll := CollectedType(v.Type())
		if _, _, isProvider := providedType(v.Type()); isProvider || isAll {
			diags.Report(diag.BadScopeDecl, vpos, "parameter %s of %s must not be %s: it is a value that the scope receives", varLabel(v, i), ScopeName, TypeString(v.Type()))
			ok = false
			continue
		}
		for _, q := range sd.Inputs {
			if types.Identical(q.Type, v.Type()) {
				diags.Report(diag.BadScopeDecl, vpos, "parameters %s and %s of %s have the same type %s; give each value its own type (type RequestID string)",
					q.InputLabel(), varLabel(v, i), ScopeName, TypeString(v.Type()))
				ok = false
			}
		}
		sd.Inputs = append(sd.Inputs, &Provider{Func: fn, Package: pkg, Scope: newman.ScopeScoped, Type: v.Type(), Input: v, InputIndex: i, Pos: vpos})
	}
	if !ok {
		return nil
	}
	return sd
}

// checkCommon reports what no function that newman calls can be: generic or
// variadic.
func checkCommon(sig *types.Signature, pos token.Position, what string, diags *diag.List) bool {
	ok := true
	if sig.TypeParams().Len() > 0 {
		diags.Report(diag.GenericFunc, pos, "%s must not be generic", what)
		ok = false
	}
	if sig.Variadic() {
		diags.Report(diag.GenericFunc, pos, "%s must not be variadic", what)
		ok = false
	}
	return ok
}
