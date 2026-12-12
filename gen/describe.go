package gen

import (
	"bytes"
	"go/token"
	"go/types"

	"github.com/keltam-labs/newman/internal/analysis"
	"github.com/keltam-labs/newman/internal/codegen"
)

// Program describes the program that newman generated code for: its modules,
// how they depend on each other and how code in the output package reaches
// them. It is what newman -inspect prints, for tools and agents; a change
// that could break a reader increments the version of the JSON output.
type Program struct {
	// Package is the import path of the package that receives the
	// generated file.
	Package string `json:"package"`
	// Application is NewmanApplication, and Scope NewmanScope, if declared.
	Application *Function `json:"application,omitempty"`
	Scope       *Function `json:"scope,omitempty"`
	// Start and Close are the functions of the output package that build the
	// eager singletons and close the singletons, when they exist: without
	// Application both do, for another entry point to call; with it, runApp
	// starts, and newmanClose exists if a singleton has a Close method.
	Start string `json:"start,omitempty"`
	Close string `json:"close,omitempty"`
	// Modules are in initialization order: dependencies first. A module's
	// id is its index.
	Modules []Module `json:"modules"`
}

// Function is NewmanApplication or NewmanScope.
type Function struct {
	Func string `json:"func"`
	Position
	// Params are the parameters of NewmanApplication, with the modules they
	// receive. Those of NewmanScope are modules themselves, of kind
	// "input", and have no dependencies.
	Params []Dependency `json:"params"`
}

// Module is a module of the dependency graph.
type Module struct {
	ID int `json:"id"`
	// Type is the type of the module, with full package paths.
	Type string `json:"type"`
	// Name is the identifier of //newman:named, empty for the default module
	// of the type.
	Name string `json:"name,omitempty"`
	// Kind is where the module comes from: "constructor", "input" (a
	// parameter of NewmanScope), "bound" (an interface of //newman:bind) or
	// "collection" (a newman.All[T]).
	Kind string `json:"kind"`
	// Lifetime is "singleton", "factory" or "scoped".
	Lifetime string `json:"lifetime"`
	// Auto is set when newman inferred Lifetime: a rule of newman.yaml
	// gives the module lifetime: auto.
	Auto bool `json:"auto,omitempty"`
	// InScope is set for the modules that need a scope: scoped modules,
	// values of NewmanScope and the factories that depend on them.
	InScope bool `json:"inScope"`
	Eager   bool `json:"eager,omitempty"`
	// Closes is set for the singletons and scoped modules that newman closes.
	Closes bool `json:"closes,omitempty"`
	// Func is the constructor, with its full package path: NewmanScope for an
	// input, the constructor of the module for a bound interface, empty for
	// a collection.
	Func string `json:"func,omitempty"`
	// Struct is set on a struct module: its type, with its full package
	// path. Func is then the constructor that newman generates for it.
	Struct string `json:"struct,omitempty"`
	Position
	// Args are the types of the //newman:arg parameters: the module is then
	// received only through a provider that takes them.
	Args []string `json:"args,omitempty"`
	// Dependencies are parallel to the parameters of the constructor; for a
	// bound interface, the module of its constructor; for a collection, the
	// modules it holds.
	Dependencies []Dependency `json:"dependencies"`
	// Method returns the module as (T, error) in the output package:
	// newmanInstance.<method>() when InScope is false, and
	// s.<method>() on the scope that newmanBeginScope returns otherwise. A
	// module with Args takes them: newmanInstance.<method>(a, b). A value of
	// NewmanScope has instead a Field of the scope.
	Method string `json:"method,omitempty"`
	Field  string `json:"field,omitempty"`
	// Replacer is the method of newmanReplace(t) that replaces the module in
	// tests, if it can be replaced.
	Replacer string `json:"replacer,omitempty"`
}

// Dependency is a parameter and the module it receives.
type Dependency struct {
	// Param is the name of the parameter, or #<index> when it has none;
	// empty for the dependencies of bound interfaces and collections.
	Param string `json:"param,omitempty"`
	// Module is the id of the module, or nil for a //newman:arg parameter.
	Module *int `json:"module"`
	// Via is "value", "provider" (a newman.Provider of the module) or
	// "argument".
	Via string `json:"via"`
}

// Position is where something is declared; empty when it has no place in
// the source, like a collection.
type Position struct {
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

func position(p token.Position) Position {
	return Position{File: p.Filename, Line: p.Line, Column: p.Column}
}

var kinds = map[analysis.Kind]string{
	analysis.KindConstructor: "constructor",
	analysis.KindInput:       "input",
	analysis.KindBound:       "bound",
	analysis.KindCollection:  "collection",
}

// describe returns the description of the program of r.
func (r *Result) describe() *Program {
	g := r.graph
	access := codegen.Accesses(g)
	ids := make(map[*analysis.Provider]int, len(g.Order))
	for i, p := range g.Order {
		ids[p] = i
	}
	deps := func(params []analysis.Param, mods []*analysis.Provider) []Dependency {
		out := make([]Dependency, len(params))
		for i, q := range params {
			d := Dependency{Via: "value"}
			if q.Var != nil {
				d.Param = q.Label()
			}
			switch {
			case q.Arg:
				d.Via = "argument"
			case q.Deferred:
				d.Via = "provider"
			}
			if dep := mods[i]; dep != nil {
				id := ids[dep]
				d.Module = &id
			}
			out[i] = d
		}
		return out
	}

	prog := &Program{Package: r.out.Path(), Modules: make([]Module, len(g.Order))}
	switch {
	case g.Application == nil:
		prog.Start, prog.Close = "newmanStart", "newmanClose"
	case bytes.Contains(r.Source, []byte("\nfunc newmanClose() error")):
		prog.Close = "newmanClose"
	}
	if app := g.Application; app != nil {
		prog.Application = &Function{Func: app.Package.PkgPath + "." + analysis.ApplicationName, Position: position(app.Pos),
			Params: deps(app.Params, g.AppDeps)}
	}
	if s := g.Scope; s != nil {
		prog.Scope = &Function{Func: s.Func.Pkg().Path() + "." + s.Func.Name(), Position: position(s.Pos), Params: []Dependency{}}
		for _, in := range s.Inputs {
			id := ids[in]
			prog.Scope.Params = append(prog.Scope.Params, Dependency{Param: in.InputLabel(), Module: &id, Via: "value"})
		}
	}
	for i, p := range g.Order {
		a := access[p]
		m := Module{
			ID: i, Type: types.TypeString(p.Type, nil), Name: p.Named, Kind: kinds[p.Kind()],
			Lifetime: p.Scope.String(), Auto: p.Auto, InScope: g.InScope[p], Eager: p.Eager, Closes: p.Closer != analysis.CloseNone,
			Position: position(p.Pos), Dependencies: deps(p.Params, g.Deps[p]),
			Method: a.Method, Field: a.Field, Replacer: a.Replacer,
		}
		if p.Func != nil {
			m.Func = p.Func.Pkg().Path() + "." + p.Func.Name()
		}
		if p.Struct != nil && p.Bound == nil {
			m.Struct = p.Struct.Pkg().Path() + "." + p.Struct.Name()
		}
		for _, t := range p.ArgTypes() {
			m.Args = append(m.Args, types.TypeString(t, nil))
		}
		prog.Modules[i] = m
	}
	return prog
}
