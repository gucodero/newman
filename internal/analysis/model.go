package analysis

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"golang.org/x/tools/go/packages"

	"github.com/keltam-labs/newman"
)

// Provider is a module: what provides the values of a type. There are four
// kinds, told apart by Kind: a constructor discovered by its name, a
// parameter of NewmanScope (a scoped module whose value each scope receives
// when it begins), an interface added by //newman:bind and a newman.All
// collection.
type Provider struct {
	// Func is the constructor: NewmanScope for a scope input, the
	// constructor of Bound for a module added by //newman:bind, and nil,
	// like Package, for a collection.
	Func    *types.Func
	Package *packages.Package
	Scope   newman.Scope
	// Type is the key of the module: the first result of the constructor.
	Type types.Type
	// Params has one entry per dependency, parallel to depgraph.Graph.Deps,
	// which generated code reads side by side: the parameters of a
	// constructor; the module of its constructor, for a module added by
	// //newman:bind; each module it holds, for a collection. The last two
	// have no Var. Scope inputs have none.
	Params []Param
	// Named is the identifier given with //newman:named, or "" for the
	// default module of Type.
	Named string
	// ReturnsError is true for constructors returning (T, error).
	ReturnsError bool
	// Closer says how generated code closes the value of a singleton or
	// scoped constructor: which Close method its type has. It is CloseNone
	// for everything else.
	Closer Closer
	// Input is the parameter of NewmanScope that provides this module, or nil
	// for a constructor. Func is then NewmanScope, and InputIndex the position
	// of the parameter.
	Input      *types.Var
	InputIndex int
	// Eager is set by //newman:eager on a singleton: runApp builds it before
	// calling NewmanApplication.
	Eager bool
	// Elem is set on the module that collects every module of type Elem, a
	// newman.All[Elem], which the dependency graph adds when a parameter
	// needs it. Func and Package are then nil, and Scope is ScopeFactory.
	Elem types.Type
	// Bound is set on a module that //newman:bind adds: the module of the
	// constructor, whose value this one provides as an interface. Type is
	// then the interface; Func, Scope and Named are those of Bound, and its
	// only parameter needs Bound. Pos is that of the directive.
	Bound *Provider
	// Struct is set on a struct module: the struct type, whose constructor
	// Func newman generates; see StructsFilename. Init says whether it calls
	// the Init method of the type.
	Struct *types.TypeName
	Init   InitKind
	// Auto is set when a rule of newman.yaml gives the module lifetime: auto.
	// Scope is then ScopeSingleton until depgraph.Build makes it
	// ScopeScoped, with SetScoped, because the module depends on a module
	// that needs a scope.
	Auto bool
	// Pos is where diagnostics about the module point: its constructor, its
	// parameter of NewmanScope, its //newman:bind directive or, for a
	// collection, the first parameter that needs it.
	Pos token.Position
}

// NewCollection returns the module of type all, a newman.All[elem], that
// holds elems in that order. pos is that of the first parameter that needs
// it.
func NewCollection(all, elem types.Type, elems []*Provider, pos token.Position) *Provider {
	p := &Provider{Scope: newman.ScopeFactory, Type: all, Elem: elem, Pos: pos}
	for _, q := range elems {
		p.Params = append(p.Params, Param{Need: q.Type, Inject: q.Named})
	}
	return p
}

// Kind says where a module comes from.
type Kind uint8

const (
	// KindConstructor: a constructor New<Name>Factory, Singleton or Scoped.
	KindConstructor Kind = iota
	// KindInput: a parameter of NewmanScope (Provider.Input).
	KindInput
	// KindBound: an interface added by //newman:bind (Provider.Bound).
	KindBound
	// KindCollection: a newman.All[T], added by the dependency graph
	// (Provider.Elem).
	KindCollection
)

// Kind tells the kinds of modules apart by the field that only each has.
func (p *Provider) Kind() Kind {
	switch {
	case p.Input != nil:
		return KindInput
	case p.Bound != nil:
		return KindBound
	case p.Elem != nil:
		return KindCollection
	}
	return KindConstructor
}

// ArgTypes are the types of the //newman:arg parameters, in order: a module
// with arguments is only received through a provider that takes them, such
// as newman.Provider1[A, T].
func (p *Provider) ArgTypes() []types.Type {
	var out []types.Type
	for _, q := range p.Params {
		if q.Arg {
			out = append(out, q.Var.Type())
		}
	}
	return out
}

// TakesArgs reports whether the constructor has //newman:arg parameters.
func (p *Provider) TakesArgs() bool {
	return slices.ContainsFunc(p.Params, func(q Param) bool { return q.Arg })
}

// Name returns the package-qualified constructor name, e.g.
// "repository.NewUserRepositorySingleton"; "main.NewmanScope" for a scope
// input and "newman.All" for a collection, which has no constructor.
func (p *Provider) Name() string {
	if p.Kind() == KindCollection {
		return "newman.All"
	}
	return p.Func.Pkg().Name() + "." + p.Func.Name()
}

// TypeString returns the module type qualified by package names, e.g.
// "*repository.UserRepository".
func (p *Provider) TypeString() string { return TypeString(p.Type) }

// KeyString describes the module key: its type and, for named modules, its
// identifier, e.g. `*sql.DB named "replica"`.
func (p *Provider) KeyString() string {
	if p.Named == "" {
		return p.TypeString()
	}
	return fmt.Sprintf("%s named %q", p.TypeString(), p.Named)
}

// Describe describes the module for diagnostics: its key and where it comes
// from, e.g. "*sql.Tx (main.NewTxScoped, scoped)" or
// "*http.Request (parameter r of main.NewmanScope)".
func (p *Provider) Describe() string {
	switch p.Kind() {
	case KindInput:
		return fmt.Sprintf("%s (parameter %s of %s)", p.KeyString(), p.InputLabel(), p.Name())
	case KindBound:
		return fmt.Sprintf("%s (%s, %s, //newman:bind)", p.KeyString(), p.Name(), p.Scope)
	case KindCollection:
		return fmt.Sprintf("%s (every module of %s)", p.KeyString(), TypeString(p.Elem))
	}
	return fmt.Sprintf("%s (%s, %s)", p.KeyString(), p.Name(), p.Scope)
}

// InputLabel names the parameter of NewmanScope of a scope input in
// diagnostics, like Param.Label.
func (p *Provider) InputLabel() string { return varLabel(p.Input, p.InputIndex) }

// Application is the NewmanApplication entry point.
type Application struct {
	Package *packages.Package
	// Params are as in Provider; none is an argument.
	Params       []Param
	ReturnsError bool
	Pos          token.Position
}

// ScopeDecl is the NewmanScope declaration: its parameters are the values
// that each scope receives when it begins. Its body is not used.
type ScopeDecl struct {
	Func    *types.Func
	Package *packages.Package
	// Inputs has one scope input per parameter. They are in
	// Program.Providers too.
	Inputs []*Provider
	Pos    token.Position
}

// Param is a parameter of a constructor or of NewmanApplication: what it
// needs and how it receives it.
type Param struct {
	// Var is the parameter; nil for the dependency of a module added by
	// //newman:bind and for those of a collection.
	Var *types.Var
	// Index is the position of the parameter in the signature, and Pos where
	// it is declared.
	Index int
	Pos   token.Position
	// Need is the type of the module the parameter needs: its own type, or T
	// for a provider such as newman.Provider[T]. Nil for an argument.
	Need types.Type
	// Deferred is true for a provider (newman.Provider[T], Provider1[A, T]
	// and the like), which receives a function that resolves the module
	// instead of the module's value.
	Deferred bool
	// ProviderArgs are the argument types of a provider of a module with
	// arguments, such as newman.Provider1[A, T]; nil otherwise.
	ProviderArgs []types.Type
	// Inject is the identifier of the module the parameter receives, from
	// //newman:inject, or "" for the default one.
	Inject string
	// Arg is true for a parameter marked with //newman:arg: not a dependency
	// but an argument of the providers of the factory.
	Arg bool
}

// name is the name of the parameter, or "" when it has none.
func (q Param) name() string {
	if q.Var == nil {
		return ""
	}
	return q.Var.Name()
}

// Label names the parameter in diagnostics: its name, or #<index> when it has
// none.
func (q Param) Label() string { return varLabel(q.Var, q.Index) }

// varLabel names a parameter in diagnostics: its name or, when it has none
// or it is _, # and its position in the signature.
func varLabel(v *types.Var, index int) string {
	if v != nil && v.Name() != "" && v.Name() != "_" {
		return v.Name()
	}
	return "#" + strconv.Itoa(index)
}

// newParams describes the parameters of a signature: each needs the module of
// its type, or T for a provider.
func newParams(fset *token.FileSet, sig *types.Signature) []Param {
	out := make([]Param, sig.Params().Len())
	for i := range out {
		v := sig.Params().At(i)
		out[i] = Param{Var: v, Index: i, Pos: fset.Position(v.Pos()), Need: v.Type()}
		if t, args, ok := providedType(v.Type()); ok {
			out[i].Need, out[i].Deferred, out[i].ProviderArgs = t, true, args
		}
	}
	return out
}
