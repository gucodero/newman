package analysis

import (
	"go/types"

	"github.com/keltam-labs/newman"
)

// Closer is the Close method of a module's type.
type Closer int

const (
	// CloseNone: the type has no Close method that newman calls, or the
	// module is a factory, whose values belong to whoever receives them.
	CloseNone Closer = iota
	// CloseError: the type has Close() error, like io.Closer.
	CloseError
	// CloseVoid: the type has Close() with no results.
	CloseVoid
	// CloseResultError: scoped modules only; the type has Close(error) error,
	// which receives the result of the scope (nil on success), so that a
	// transaction can commit or roll back.
	CloseResultError
	// CloseResultVoid: scoped modules only; the type has Close(error).
	CloseResultVoid
)

// TakesResult reports whether Close receives the result of the scope.
func (c Closer) TakesResult() bool { return c == CloseResultError || c == CloseResultVoid }

// ReturnsError reports whether Close returns an error.
func (c Closer) ReturnsError() bool { return c == CloseError || c == CloseResultError }

// ownMethod returns the method name of t, declared by t itself (or by the
// type it points to, or listed by the interface t), or nil: methods promoted
// from embedded fields are left out.
func ownMethod(t types.Type, pkg *types.Package, name string) *types.Func {
	obj, index, _ := types.LookupFieldOrMethod(t, true, pkg, name)
	fn, ok := obj.(*types.Func)
	if !ok || len(index) > 1 {
		return nil
	}
	return fn
}

// SetScoped makes p scoped, for depgraph.Build when it infers the lifetime of
// an auto module: a scoped module may also be closed with the error of its
// scope.
func (p *Provider) SetScoped() {
	p.Scope = newman.ScopeScoped
	if p.Bound == nil && p.Elem == nil {
		p.Closer = closerOf(p.Type, true)
	}
}

// closerOf returns how a value of type t is closed: by an exported method
// Close callable on a local variable of type t (so pointer methods of a
// non-pointer t count), with no parameters or, if result is true, a single
// error parameter, that returns nothing or only an error. A Close promoted
// from an embedded field does not count: it closes the embedded value, which
// may be a module that newman closes too.
func closerOf(t types.Type, result bool) Closer {
	fn := ownMethod(t, nil, "Close")
	if fn == nil {
		return CloseNone
	}
	sig := fn.Type().(*types.Signature)
	if sig.Variadic() {
		return CloseNone
	}
	params, res := sig.Params(), sig.Results()
	takes := params.Len() == 1 && isError(params.At(0).Type())
	if params.Len() != 0 && !(result && takes) {
		return CloseNone
	}
	switch {
	case res.Len() == 0 && takes:
		return CloseResultVoid
	case res.Len() == 0:
		return CloseVoid
	case res.Len() == 1 && isError(res.At(0).Type()) && takes:
		return CloseResultError
	case res.Len() == 1 && isError(res.At(0).Type()):
		return CloseError
	}
	return CloseNone
}
