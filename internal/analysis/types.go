package analysis

import (
	"go/types"
	"strings"
)

// providerArity maps the providers of the runtime package to the number of
// arguments they take.
var providerArity = map[string]int{"Provider": 0, "Provider1": 1, "Provider2": 2, "Provider3": 3}

// providedType reports whether t is a provider of the runtime package
// (newman.Provider[T], or newman.Provider1[A, T] and the like for a module
// with arguments) and returns T and the types of the arguments. Other stages
// read them from Param.
func providedType(t types.Type) (types.Type, []types.Type, bool) {
	name, targs := runtimeGeneric(t)
	arity, ok := providerArity[name]
	if !ok || targs.Len() != arity+1 {
		return nil, nil, false
	}
	var args []types.Type
	for i := 0; i < arity; i++ {
		args = append(args, targs.At(i))
	}
	return targs.At(arity), args, true
}

// CollectedType reports whether t is newman.All[T] and returns T.
func CollectedType(t types.Type) (types.Type, bool) {
	name, targs := runtimeGeneric(t)
	if name != "All" || targs.Len() != 1 {
		return nil, false
	}
	return targs.At(0), true
}

// runtimeGeneric returns the name and the type arguments of t when it is an
// instance of a generic type of the runtime package, or "" otherwise.
func runtimeGeneric(t types.Type) (string, *types.TypeList) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.TypeArgs().Len() == 0 {
		return "", nil
	}
	if obj := n.Obj(); obj.Pkg() != nil && obj.Pkg().Path() == RuntimePath {
		return obj.Name(), n.TypeArgs()
	}
	return "", nil
}

var errorType = types.Universe.Lookup("error").Type()

func isError(t types.Type) bool { return types.Identical(t, errorType) }

func tupleString(t *types.Tuple) string {
	ts := make([]types.Type, t.Len())
	for i := range ts {
		ts[i] = t.At(i).Type()
	}
	switch len(ts) {
	case 0:
		return "nothing"
	case 1:
		return TypeString(ts[0])
	}
	return "(" + TypeList(ts) + ")"
}

// TypeList formats types with TypeString, separated by commas.
func TypeList(ts []types.Type) string {
	parts := make([]string, len(ts))
	for i, t := range ts {
		parts[i] = TypeString(t)
	}
	return strings.Join(parts, ", ")
}

// TypeString formats t qualifying named types with their package name, which
// is how types read in diagnostics.
func TypeString(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}
