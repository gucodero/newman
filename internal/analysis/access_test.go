package analysis

import (
	"go/token"
	"go/types"
	"reflect"
	"testing"
)

// objName names what inaccessible returned, or is empty when it returned
// nothing. It takes a types.Object so that it accepts any object type, and
// treats a nil pointer inside the interface as nothing.
func objName(o types.Object) string {
	if o == nil {
		return ""
	}
	if v := reflect.ValueOf(o); v.Kind() == reflect.Pointer && v.IsNil() {
		return ""
	}
	if o.Pkg() == nil {
		return o.Name()
	}
	return o.Pkg().Name() + "." + o.Name()
}

func TestInaccessible(t *testing.T) {
	a := types.NewPackage("example.com/a", "a")
	out := types.NewPackage("example.com/out", "out")

	named := func(pkg *types.Package, name string, underlying types.Type) *types.Named {
		return types.NewNamed(types.NewTypeName(token.NoPos, pkg, name, nil), underlying, nil)
	}
	alias := func(name string, rhs types.Type) *types.Alias {
		return types.NewAlias(types.NewTypeName(token.NoPos, a, name, nil), rhs)
	}
	tuple := func(ts ...types.Type) *types.Tuple {
		vars := make([]*types.Var, len(ts))
		for i, typ := range ts {
			vars[i] = types.NewParam(token.NoPos, a, "", typ)
		}
		return types.NewTuple(vars...)
	}
	fn := func(params, results *types.Tuple) *types.Signature {
		return types.NewSignatureType(nil, nil, nil, params, results, false)
	}
	// Field and method names are exported: the types below are hidden only
	// by the type names that they use.
	strct := func(ts ...types.Type) *types.Struct {
		fields := make([]*types.Var, len(ts))
		for i, typ := range ts {
			fields[i] = types.NewField(token.NoPos, a, string(rune('A'+i)), typ, false)
		}
		return types.NewStruct(fields, nil)
	}
	iface := func(methods []*types.Func, embeddeds ...types.Type) *types.Interface {
		return types.NewInterfaceType(methods, embeddeds).Complete()
	}
	methodNamed := func(name string, sig *types.Signature) []*types.Func {
		return []*types.Func{types.NewFunc(token.NoPos, a, name, sig)}
	}
	method := func(sig *types.Signature) []*types.Func { return methodNamed("M", sig) }
	// generic declares type name[T any] struct{ V T } in package a.
	generic := func(name string) *types.Named {
		g := named(a, name, nil)
		tp := types.NewTypeParam(types.NewTypeName(token.NoPos, a, "T", nil), iface(nil))
		g.SetTypeParams([]*types.TypeParam{tp})
		g.SetUnderlying(types.NewStruct([]*types.Var{types.NewField(token.NoPos, a, "V", tp, false)}, nil))
		return g
	}
	inst := func(g *types.Named, args ...types.Type) types.Type {
		t.Helper()
		typ, err := types.Instantiate(nil, g, args, true)
		if err != nil {
			t.Fatal(err)
		}
		return typ
	}

	var (
		intT      = types.Typ[types.Int]
		hidden    = named(a, "hidden", types.NewStruct(nil, nil))
		other     = named(a, "other", types.NewStruct(nil, nil))
		shown     = named(a, "Shown", types.NewStruct(nil, nil))
		reader    = named(a, "reader", iface(methodNamed("Read", fn(nil, nil))))
		g         = generic("G")
		lowerG    = generic("g")
		errorT    = types.Universe.Lookup("error").Type()
		anyT      = types.Universe.Lookup("any").Type()
		typeParam = g.TypeParams().At(0)
	)

	tests := []struct {
		name string
		typ  types.Type
		// want is what inaccessible finds from package out; from package a,
		// which declares every type here, it must find nothing.
		want string
	}{
		{"hidden", hidden, "a.hidden"},
		{"*hidden", types.NewPointer(hidden), "a.hidden"},
		{"**hidden", types.NewPointer(types.NewPointer(hidden)), "a.hidden"},
		{"[]hidden", types.NewSlice(hidden), "a.hidden"},
		{"[2]hidden", types.NewArray(hidden, 2), "a.hidden"},
		{"chan hidden", types.NewChan(types.SendRecv, hidden), "a.hidden"},
		{"<-chan *hidden", types.NewChan(types.RecvOnly, types.NewPointer(hidden)), "a.hidden"},
		{"map[hidden]int", types.NewMap(hidden, intT), "a.hidden"},
		{"map[int]hidden", types.NewMap(intT, hidden), "a.hidden"},
		{"map[int][]hidden", types.NewMap(intT, types.NewSlice(hidden)), "a.hidden"},
		{"func(hidden)", fn(tuple(hidden), nil), "a.hidden"},
		{"func(int, hidden)", fn(tuple(intT, hidden), nil), "a.hidden"},
		{"func(...hidden)", types.NewSignatureType(nil, nil, nil, tuple(types.NewSlice(hidden)), nil, true), "a.hidden"},
		{"func() hidden", fn(nil, tuple(hidden)), "a.hidden"},
		{"func() (int, *hidden)", fn(nil, tuple(intT, types.NewPointer(hidden))), "a.hidden"},
		{"struct{ A hidden }", strct(hidden), "a.hidden"},
		{"struct{ A int; B []hidden }", strct(intT, types.NewSlice(hidden)), "a.hidden"},
		{"interface{ M(hidden) }", iface(method(fn(tuple(hidden), nil))), "a.hidden"},
		{"interface{ M() hidden }", iface(method(fn(nil, tuple(hidden)))), "a.hidden"},
		{"G[hidden]", inst(g, hidden), "a.hidden"},
		{"G[[]hidden]", inst(g, types.NewSlice(hidden)), "a.hidden"},
		{"G[G[hidden]]", inst(g, inst(g, hidden)), "a.hidden"},
		{"[]G[hidden]", types.NewSlice(inst(g, hidden)), "a.hidden"},

		// The name reported is the one that cannot be written, which is not
		// always hidden.
		{"interface{ reader }", iface(nil, reader), "a.reader"},
		{"interface{ M(); reader }", iface(method(fn(nil, nil)), reader), "a.reader"},
		{"g[int]", inst(lowerG, intT), "a.g"},
		{"g[hidden]", inst(lowerG, hidden), "a.g"},
		{"secret = Shown", alias("secret", shown), "a.secret"},
		{"secret = hidden", alias("secret", hidden), "a.secret"},
		{"[]secret", types.NewSlice(alias("secret", shown)), "a.secret"},

		// The first one in source order is reported.
		{"map[hidden]other", types.NewMap(hidden, other), "a.hidden"},
		{"map[other]hidden", types.NewMap(other, hidden), "a.other"},
		{"func(other) hidden", fn(tuple(other), tuple(hidden)), "a.other"},
		{"struct{ A other; B hidden }", strct(other, hidden), "a.other"},
		{"interface{ M(other); reader }", iface(method(fn(tuple(other), nil)), reader), "a.other"},

		// A type without a name is another type when a different package
		// writes it with an unexported field or method.
		{"struct{ f int }", types.NewStruct([]*types.Var{types.NewField(token.NoPos, a, "f", intT, false)}, nil), "a.f"},
		{"*struct{ f Shown }", types.NewPointer(types.NewStruct([]*types.Var{types.NewField(token.NoPos, a, "f", shown, false)}, nil)), "a.f"},
		{"struct{ hidden }", types.NewStruct([]*types.Var{types.NewField(token.NoPos, a, "hidden", hidden, true)}, nil), "a.hidden"},
		{"struct{ Shown }", types.NewStruct([]*types.Var{types.NewField(token.NoPos, a, "Shown", shown, true)}, nil), ""},
		{"interface{ m() }", iface(methodNamed("m", fn(nil, nil))), "a.m"},
		{"[]interface{ M(); m() }", types.NewSlice(iface(append(method(fn(nil, nil)), methodNamed("m", fn(nil, nil))...))), "a.m"},
		{"Shown", shown, ""},
		{"*Shown", types.NewPointer(shown), ""},
		{"[]Shown", types.NewSlice(shown), ""},
		{"[2]Shown", types.NewArray(shown, 2), ""},
		{"chan Shown", types.NewChan(types.SendRecv, shown), ""},
		{"map[Shown]*Shown", types.NewMap(shown, types.NewPointer(shown)), ""},
		{"func(Shown) (int, Shown)", fn(tuple(shown), tuple(intT, shown)), ""},
		{"struct{ A Shown; B int }", strct(shown, intT), ""},
		{"interface{ M(Shown) }", iface(method(fn(tuple(shown), nil))), ""},
		{"interface{ error }", iface(nil, errorT), ""},
		{"G[int]", inst(g, intT), ""},
		{"G[Shown]", inst(g, shown), ""},
		{"G", g, ""},
		{"T", typeParam, ""},
		// An exported alias can be written from anywhere, whatever it
		// stands for.
		{"Public = hidden", alias("Public", hidden), ""},
		{"Public = []hidden", alias("Public", types.NewSlice(hidden)), ""},
		{"*Public", types.NewPointer(alias("Public", hidden)), ""},
		{"int", intT, ""},
		{"string", types.Typ[types.String], ""},
		{"unsafe.Pointer", types.Typ[types.UnsafePointer], ""},
		{"error", errorT, ""},
		{"[]error", types.NewSlice(errorT), ""},
		{"any", anyT, ""},
		{"struct{}", types.NewStruct(nil, nil), ""},
		{"interface{}", iface(nil), ""},
		{"func()", fn(nil, nil), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := objName(inaccessible(tt.typ, out)); got != tt.want {
				t.Errorf("from out: got %q, want %q", got, tt.want)
			}
			if got := objName(inaccessible(tt.typ, a)); got != "" {
				t.Errorf("from a: got %q, want nothing", got)
			}
		})
	}

	// Packages are compared by path: the declaring package may be another
	// *types.Package for the same path, as when one comes from export data.
	t.Run("same path", func(t *testing.T) {
		twin := types.NewPackage(a.Path(), a.Name())
		if got := objName(inaccessible(types.NewPointer(hidden), twin)); got != "" {
			t.Errorf("got %q, want nothing", got)
		}
	})

	// An exported type of an internal package can only be written where
	// the package can be imported.
	t.Run("internal package", func(t *testing.T) {
		pg := types.NewPackage("example.com/a/internal/pg", "pg")
		pool := types.NewSlice(named(pg, "Pool", types.NewStruct(nil, nil)))
		for from, want := range map[string]string{
			"example.com/out":           "pg.Pool",
			"example.com/ab":            "pg.Pool",
			"example.com/a":             "",
			"example.com/a/store":       "",
			"example.com/a/internal/pg": "",
		} {
			if got := objName(inaccessible(pool, types.NewPackage(from, "p"))); got != want {
				t.Errorf("from %s: got %q, want %q", from, got, want)
			}
		}
	})

	// The unexported types of out are its own.
	t.Run("declared in out", func(t *testing.T) {
		local := types.NewMap(intT, named(out, "local", types.NewStruct(nil, nil)))
		if got := objName(inaccessible(local, out)); got != "" {
			t.Errorf("from out: got %q, want nothing", got)
		}
		if got, want := objName(inaccessible(local, a)), "out.local"; got != want {
			t.Errorf("from a: got %q, want %q", got, want)
		}
	})
}

func TestImportable(t *testing.T) {
	for _, tt := range []struct {
		path, from string
		want       bool
	}{
		{"example.com/a/b", "example.com/x", true},
		{"example.com/a/internal/b", "example.com/a", true},
		{"example.com/a/internal/b", "example.com/a/c/d", true},
		{"example.com/a/internal/b", "example.com/a/internal/b", true},
		{"example.com/a/internal/b", "example.com/ab", false},
		{"example.com/a/internal/b", "example.com", false},
		{"example.com/a/internal", "example.com/a", true},
		{"example.com/a/internal", "example.com/x", false},
		// The last internal element is the one that restricts the most.
		{"example.com/a/internal/b/internal/c", "example.com/a", false},
		{"example.com/a/internal/b/internal/c", "example.com/a/internal/b/d", true},
		// Not an element named internal.
		{"example.com/a/internals/b", "example.com/x", true},
		{"example.com/internalx", "example.com/x", true},
		// The internal packages of the standard library.
		{"internal/abi", "example.com/a", false},
		{"internal", "example.com/a", false},
		// A package given as files has no path to compare.
		{"example.com/a/internal/b", "command-line-arguments", true},
	} {
		if got := importable(tt.path, tt.from); got != tt.want {
			t.Errorf("importable(%q, %q) = %v, want %v", tt.path, tt.from, got, tt.want)
		}
	}
}
