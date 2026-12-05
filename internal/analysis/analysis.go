// Package analysis is the first stage of the newman generator: it loads Go
// packages with golang.org/x/tools/go/packages and discovers constructors
// (New<Name>Factory / New<Name>Singleton / New<Name>Scoped), the
// NewmanApplication entry point and the NewmanScope declaration, validating
// their signatures and their directives (//newman:named, //newman:inject,
// //newman:eager, //newman:bind and //newman:arg).
package analysis

import (
	"errors"
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/diag"
)

const (
	// BuildTag is set while loading packages. Generated files carry the
	// constraint //go:build !newmangen so a stale newman_gen.go never takes
	// part in its own regeneration.
	BuildTag = "newmangen"

	// ApplicationName is the name of the entry-point function whose
	// parameters are resolved by the generated runApp function.
	ApplicationName = "NewmanApplication"

	// ScopeName is the name of the function whose parameters are the values
	// that each scope receives when it begins.
	ScopeName = "NewmanScope"

	factorySuffix   = "Factory"
	singletonSuffix = "Singleton"
	scopedSuffix    = "Scoped"

	// RuntimePath is the import path of the newman runtime package.
	RuntimePath = "github.com/gucodero/newman"
)

// providerArity maps the providers of the runtime package to the number of
// arguments they take.
var providerArity = map[string]int{"Provider": 0, "Provider1": 1, "Provider2": 2, "Provider3": 3}

// ProvidedType reports whether t is a provider of the runtime package
// (newman.Provider[T], or newman.Provider1[A, T] and the like for a module
// with arguments) and returns T and the types of the arguments.
func ProvidedType(t types.Type) (types.Type, []types.Type, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, nil, false
	}
	obj := n.Obj()
	if obj.Pkg() == nil || obj.Pkg().Path() != RuntimePath {
		return nil, nil, false
	}
	arity, ok := providerArity[obj.Name()]
	if !ok || n.TypeArgs().Len() != arity+1 {
		return nil, nil, false
	}
	var args []types.Type
	for i := 0; i < arity; i++ {
		args = append(args, n.TypeArgs().At(i))
	}
	return n.TypeArgs().At(arity), args, true
}

// CollectedType reports whether t is newman.All[T] and returns T.
func CollectedType(t types.Type) (types.Type, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.TypeArgs().Len() != 1 {
		return nil, false
	}
	obj := n.Obj()
	if obj.Pkg() == nil || obj.Pkg().Path() != RuntimePath || obj.Name() != "All" {
		return nil, false
	}
	return n.TypeArgs().At(0), true
}

// depTypes returns the module type each parameter needs, which parameters
// are providers, which need T, and the argument types of each provider.
func depTypes(params []*types.Var) (needs []types.Type, deferred []bool, args [][]types.Type) {
	for _, v := range params {
		t, a, ok := ProvidedType(v.Type())
		if !ok {
			t = v.Type()
		}
		needs = append(needs, t)
		deferred = append(deferred, ok)
		args = append(args, a)
	}
	return needs, deferred, args
}

// GeneratedIdents are the package-level identifiers declared by the generated
// file. User code may reference them before the file exists, so "undefined"
// errors about them are tolerated while loading.
var GeneratedIdents = []string{"runApp", "newmanContainer", "newmanClose", "newmanReplace",
	"newmanReplacer", "newmanReplacements", "newmanModules", "newmanInstance",
	"newmanBeginScope", "newmanScope"}

// Provider is a constructor discovered by its name, or a parameter of
// NewmanScope: a scoped module whose value each scope receives when it begins.
type Provider struct {
	Func    *types.Func
	Package *packages.Package
	Scope   newman.Scope
	// Type is the first result of the constructor: the key of the module.
	Type types.Type
	// Params are the constructor's parameters: its dependencies.
	Params []*types.Var
	// DepTypes has one entry per parameter: the type of the module it needs,
	// which is T for a parameter of type newman.Provider[T].
	DepTypes []types.Type
	// Deferred has one entry per parameter: true when it is a
	// newman.Provider[T] (or Provider1 and the like), which receives a
	// function that resolves the module instead of the module's value.
	Deferred []bool
	// DeferredArgs has one entry per parameter: for a provider of a module
	// with arguments, such as newman.Provider1[A, T], the types of the
	// arguments; nil otherwise.
	DeferredArgs [][]types.Type
	// Args has one entry per parameter, or is nil: true for the parameters
	// marked with //newman:arg, which are not dependencies but arguments of
	// the providers of this factory. Their DepTypes entry is nil.
	Args []bool
	// ArgTypes are the types of the Args parameters, in order: a module with
	// arguments is only received through a provider that takes them.
	ArgTypes []types.Type
	// Named is the identifier given with //newman:named, or "" for the
	// default module of Type.
	Named string
	// Inject has one entry per parameter: the identifier of the module the
	// parameter receives (from //newman:inject), or "" for the default one.
	Inject []string
	// ReturnsError is true for constructors returning (T, error).
	ReturnsError bool
	// Closer says how generated code closes a singleton or a scoped module:
	// CloseNone, or which Close method its type has. Always CloseNone for
	// factories and scope inputs.
	Closer Closer
	// Input is the parameter of NewmanScope that provides this module, or nil
	// for a constructor. Func is then NewmanScope, and Params is empty.
	Input *types.Var
	// Eager is set by //newman:eager on a singleton: runApp builds it before
	// calling NewmanApplication.
	Eager bool
	// Elem is set on the module that collects every module of type Elem, a
	// newman.All[Elem], which the dependency graph adds when a parameter
	// needs it. Func and Package are then nil, and Scope is ScopeFactory.
	Elem types.Type
	// Bound is set on a module that //newman:bind adds: the module of the
	// constructor, whose value this one provides as an interface. Type is
	// then the interface; Func, Scope and Named are those of Bound, and Bound
	// is the only dependency (DepTypes, Deferred and Inject have one entry;
	// Params is empty). Pos is that of the directive.
	Bound *Provider
	Pos   token.Position
}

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

// closerOf returns how a value of type t is closed: by an exported method
// Close callable on a local variable of type t (so pointer methods of a
// non-pointer t count), with no parameters or, if result is true, a single
// error parameter, that returns nothing or only an error.
func closerOf(t types.Type, result bool) Closer {
	obj, _, _ := types.LookupFieldOrMethod(t, true, nil, "Close")
	fn, ok := obj.(*types.Func)
	if !ok {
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

// Name returns the package-qualified constructor name, e.g.
// "repository.NewUserRepositorySingleton", or "main.NewmanScope" for a
// scope input.
func (p *Provider) Name() string {
	if p.Elem != nil {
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
	if p.Input != nil {
		return fmt.Sprintf("%s (parameter %s of %s)", p.KeyString(), p.Input.Name(), p.Name())
	}
	if p.Bound != nil {
		return fmt.Sprintf("%s (%s, %s, //newman:bind)", p.KeyString(), p.Name(), p.Scope)
	}
	if p.Elem != nil {
		return fmt.Sprintf("%s (every module of %s)", p.KeyString(), TypeString(p.Elem))
	}
	return fmt.Sprintf("%s (%s, %s)", p.KeyString(), p.Name(), p.Scope)
}

// Application is the NewmanApplication entry point.
type Application struct {
	Func    *types.Func
	Package *packages.Package
	Params  []*types.Var
	// DepTypes, Deferred and DeferredArgs are as in Provider.
	DepTypes     []types.Type
	Deferred     []bool
	DeferredArgs [][]types.Type
	// Inject has one entry per parameter, as in Provider.Inject.
	Inject       []string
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

// Program is the result of loading and scanning the requested packages.
type Program struct {
	// Packages are the root packages matched by the patterns.
	Packages []*packages.Package
	// Providers are sorted by package path and constructor name, which makes
	// every later stage deterministic.
	Providers []*Provider
	// Application is nil when no NewmanApplication was found.
	Application *Application
	// Scope is nil when no NewmanScope was found.
	Scope *ScopeDecl
}

// Config controls how packages are loaded.
type Config struct {
	// Dir is the directory in which patterns are resolved. Empty means the
	// current directory.
	Dir string
	// Patterns are go list patterns such as "./...". Empty means ".".
	Patterns []string
	// Tags are extra build tags; BuildTag is always added.
	Tags []string
	// Env overrides the environment of the underlying go command.
	Env []string
	// Overlay replaces file contents, as in packages.Config.Overlay.
	Overlay map[string][]byte
}

// Load loads the packages described by cfg and scans them. Problems in the
// user's code are returned as diagnostics; the error result is reserved for
// failures of the go command itself.
func Load(cfg Config) (*Program, diag.List, error) {
	patterns := cfg.Patterns
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	tags := append([]string{BuildTag}, cfg.Tags...)
	pcfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Dir:        cfg.Dir,
		Env:        cfg.Env,
		BuildFlags: []string{"-tags=" + strings.Join(tags, ",")},
		Overlay:    cfg.Overlay,
	}
	pkgs, err := packages.Load(pcfg, patterns...)
	if err != nil {
		return nil, nil, fmt.Errorf("newman: loading packages: %w", err)
	}

	var diags diag.List
	if len(pkgs) == 0 {
		diags.Errorf(token.Position{}, "no packages matched %s", strings.Join(patterns, " "))
		return nil, diags, nil
	}
	collectLoadErrors(pkgs, &diags)
	if diags.HasErrors() {
		return nil, diags, nil
	}

	prog := &Program{Packages: pkgs}
	var apps []*Application
	var scopes []*ScopeDecl
	for _, pkg := range pkgs {
		directives := collectDirectives(pkg, &diags)
		scope := pkg.Types.Scope()
		for _, name := range scope.Names() {
			fn, ok := scope.Lookup(name).(*types.Func)
			if !ok {
				continue
			}
			ds := directives[fn]
			if name == ApplicationName {
				if app := scanApplication(pkg, fn, ds, &diags); app != nil {
					apps = append(apps, app)
				}
				continue
			}
			if name == ScopeName {
				if sd := scanScope(pkg, fn, ds, &diags); sd != nil {
					scopes = append(scopes, sd)
				}
				continue
			}
			if s, ok := ClassifyName(name); ok {
				prog.Providers = append(prog.Providers, scanProvider(pkg, fn, s, ds, &diags)...)
				continue
			}
			if ds != nil {
				diags.Errorf(ds.pos, "newman directives are only allowed on constructors (New<Name>Factory, New<Name>Singleton, New<Name>Scoped) and on %s; %s is neither",
					ApplicationName, name)
			}
		}
	}

	switch len(scopes) {
	case 0:
	case 1:
		prog.Scope = scopes[0]
		prog.Providers = append(prog.Providers, scopes[0].Inputs...)
	default:
		d := diags.Errorf(scopes[0].Pos, "%s is declared in %d packages; at most one is allowed", ScopeName, len(scopes))
		for _, s := range scopes {
			d.Details = append(d.Details, fmt.Sprintf("declared at %s (package %s)", s.Pos, s.Package.PkgPath))
		}
	}
	// Stable, so that the inputs of NewmanScope keep the order of its
	// parameters.
	sort.SliceStable(prog.Providers, func(i, j int) bool {
		a, b := prog.Providers[i].Func, prog.Providers[j].Func
		if a.Pkg().Path() != b.Pkg().Path() {
			return a.Pkg().Path() < b.Pkg().Path()
		}
		return a.Name() < b.Name()
	})

	switch len(apps) {
	case 0:
		for _, p := range prog.Providers {
			if p.Eager {
				diags.Warnf(p.Pos, "//newman:eager on %s has no effect: runApp builds eager singletons, and there is no %s", p.Name(), ApplicationName)
			}
		}
	case 1:
		prog.Application = apps[0]
	default:
		d := diags.Errorf(apps[0].Pos, "%s is declared in %d packages; exactly one is allowed", ApplicationName, len(apps))
		for _, a := range apps {
			d.Details = append(d.Details, fmt.Sprintf("declared at %s (package %s)", a.Pos, a.Package.PkgPath))
		}
	}
	return prog, diags, nil
}

// collectLoadErrors converts go list, parse and type errors into diagnostics,
// skipping "undefined" errors about identifiers that the generator itself
// will declare.
func collectLoadErrors(pkgs []*packages.Package, diags *diag.List) {
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		hasTypeErrors := false
		for _, e := range pkg.Errors {
			hasTypeErrors = hasTypeErrors || e.Kind == packages.TypeError
		}
		for _, e := range pkg.Errors {
			switch {
			case e.Kind == packages.TypeError && refersToGenerated(e.Msg):
			case e.Kind == packages.ListError && strings.HasPrefix(e.Msg, "# "):
				// Compiler output from go list: it repeats the type errors,
				// so only report it when type checking found nothing.
				if !hasTypeErrors {
					reportCompilerOutput(e.Msg, diags)
				}
			default:
				diags.Errorf(parsePos(e.Pos), "%s", e.Msg)
			}
		}
	})
}

// reportCompilerOutput reports the lines of a "# pkg\nfile:line:col: msg"
// block, minus those about generated identifiers.
func reportCompilerOutput(msg string, diags *diag.List) {
	for _, line := range strings.Split(msg, "\n") {
		if line == "" || strings.HasPrefix(line, "# ") {
			continue
		}
		pos, text := line, line
		if i := strings.Index(line, ": "); i >= 0 {
			pos, text = line[:i], line[i+2:]
		}
		if refersToGenerated(text) {
			continue
		}
		diags.Errorf(parsePos(pos), "%s", text)
	}
}

func refersToGenerated(msg string) bool {
	name, ok := strings.CutPrefix(msg, "undefined: ")
	if !ok {
		return false
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	for _, g := range GeneratedIdents {
		if name == g {
			return true
		}
	}
	return false
}

// parsePos parses positions of the form file:line:col or file:line.
func parsePos(s string) token.Position {
	var pos token.Position
	if s == "" || s == "-" {
		return pos
	}
	parts := strings.Split(s, ":")
	nums := 0
	for i := len(parts) - 1; i > 0 && nums < 2; i-- {
		if _, err := strconv.Atoi(parts[i]); err != nil {
			break
		}
		nums++
	}
	pos.Filename = strings.Join(parts[:len(parts)-nums], ":")
	if nums >= 1 {
		pos.Line, _ = strconv.Atoi(parts[len(parts)-nums])
	}
	if nums == 2 {
		pos.Column, _ = strconv.Atoi(parts[len(parts)-1])
	}
	return pos
}

// ClassifyName reports whether name follows the constructor naming convention
// and, if so, which scope it declares. The part between the "New" (or "new")
// prefix and the suffix must be non-empty and start with an upper-case
// letter, a digit or an underscore, so NewsletterFactory is not a
// constructor while NewNewsletterFactory is.
func ClassifyName(name string) (newman.Scope, bool) {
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
	pos := pkg.Fset.Position(fn.Pos())
	qname := pkg.Name + "." + fn.Name()
	sig := fn.Type().(*types.Signature)
	ok := checkCommon(sig, pos, "constructor "+qname, diags)

	res := sig.Results()
	p := &Provider{Func: fn, Package: pkg, Scope: scope, Pos: pos}
	switch {
	case res.Len() == 1 && !isError(res.At(0).Type()):
		p.Type = res.At(0).Type()
	case res.Len() == 2 && !isError(res.At(0).Type()) && isError(res.At(1).Type()):
		p.Type, p.ReturnsError = res.At(0).Type(), true
	default:
		diags.Errorf(pos, "constructor %s must return T or (T, error); it returns %s", qname, tupleString(res))
		ok = false
	}
	if t, _, isProvider := ProvidedType(p.Type); isProvider {
		d := diags.Errorf(pos, "constructor %s must not return %s: newman creates providers", qname, TypeString(p.Type))
		d.Details = append(d.Details, fmt.Sprintf("return %s, and declare a parameter of type %s where it is needed", TypeString(t), TypeString(p.Type)))
		ok = false
	}
	if _, isAll := CollectedType(p.Type); isAll {
		diags.Errorf(pos, "constructor %s must not return %s: newman collects the modules of a type", qname, TypeString(p.Type))
		ok = false
	}
	if !ok {
		return nil
	}
	for i := 0; i < sig.Params().Len(); i++ {
		p.Params = append(p.Params, sig.Params().At(i))
	}
	p.DepTypes, p.Deferred, p.DeferredArgs = depTypes(p.Params)
	if scope != newman.ScopeFactory {
		p.Closer = closerOf(p.Type, scope == newman.ScopeScoped)
	}
	if ds != nil {
		p.Named = ds.named
		p.Eager = ds.eager
		if ds.eager && scope != newman.ScopeSingleton {
			diags.Errorf(ds.eagerPos, "//newman:eager is only allowed on singletons; %s is a %s, which has no single value to build at start-up", qname, scope)
			return nil
		}
	}
	if p.Inject, ok = resolveInject(ds, p.Params, "constructor "+qname, diags); !ok {
		return nil
	}
	if !checkCollectionInject(p.Params, p.DepTypes, p.Inject, ds, diags) {
		return nil
	}
	if ds != nil && len(ds.args) > 0 && !resolveArgs(p, ds, diags) {
		return nil
	}
	out := []*Provider{p}
	if ds != nil {
		for _, b := range ds.binds {
			t, ok := evalBind(pkg, p, b, out[1:], diags)
			if !ok {
				return nil
			}
			out = append(out, &Provider{Func: fn, Package: pkg, Scope: scope, Type: t, Named: p.Named,
				DepTypes: []types.Type{p.Type}, Deferred: []bool{false}, Inject: []string{p.Named}, Bound: p, Pos: b.pos})
		}
	}
	return out
}

// checkCollectionInject reports //newman:inject on parameters that collect
// every module of a type: there is no single module to choose.
func checkCollectionInject(params []*types.Var, needs []types.Type, inject []string, ds *funcDirectives, diags *diag.List) bool {
	ok := true
	for i, v := range params {
		if _, isAll := CollectedType(needs[i]); isAll && inject[i] != "" {
			diags.Errorf(ds.injectPos[v.Name()], "//newman:inject %s=%s: parameter %s has type %s, which receives every module of the type, named or not",
				v.Name(), inject[i], v.Name(), TypeString(v.Type()))
			ok = false
		}
	}
	return ok
}

// maxArgs is the most //newman:arg parameters of a factory: the largest
// newman.ProviderN.
const maxArgs = 3

// resolveArgs marks the parameters of p named by //newman:arg as arguments.
func resolveArgs(p *Provider, ds *funcDirectives, diags *diag.List) bool {
	pos := ds.args[0].pos
	switch {
	case p.Scope != newman.ScopeFactory:
		diags.Errorf(pos, "//newman:arg is only allowed on factories; %s is a %s, whose value is built once and cannot take arguments per call", p.Name(), p.Scope)
		return false
	case len(ds.binds) > 0:
		diags.Errorf(pos, "//newman:arg and //newman:bind cannot be used together on %s; bind the interface in the constructor's result instead", p.Name())
		return false
	case len(ds.args) > maxArgs:
		diags.Errorf(pos, "%s has %d //newman:arg parameters; at most %d are allowed: group them in a struct", p.Name(), len(ds.args), maxArgs)
		return false
	}
	p.Args = make([]bool, len(p.Params))
	ok := true
	for _, a := range ds.args {
		i := slices.IndexFunc(p.Params, func(v *types.Var) bool { return v.Name() == a.name && a.name != "_" })
		switch {
		case i < 0:
			diags.Errorf(a.pos, "//newman:arg refers to parameter %s; constructor %s has no parameter with that name", a.name, p.Name())
			ok = false
		case p.Args[i]:
			diags.Errorf(a.pos, "parameter %s appears twice in //newman:arg", a.name)
			ok = false
		case p.Inject[i] != "":
			diags.Errorf(a.pos, "parameter %s is in //newman:arg and in //newman:inject; an argument is not resolved", a.name)
			ok = false
		default:
			p.Args[i] = true
		}
	}
	if !ok {
		return false
	}
	for i, v := range p.Params {
		if p.Args[i] {
			p.ArgTypes = append(p.ArgTypes, v.Type())
			p.DepTypes[i], p.Deferred[i], p.DeferredArgs[i] = nil, false, nil
		}
	}
	return true
}

// evalBind evaluates a type of //newman:bind on constructor p, in the scope
// of the file of the directive, and checks that the module's type implements
// it. bound are the modules already added by p's directives.
func evalBind(pkg *packages.Package, p *Provider, b bindExpr, bound []*Provider, diags *diag.List) (types.Type, bool) {
	tv, err := types.Eval(pkg.Fset, pkg.Types, b.at, b.expr)
	switch {
	case err != nil:
		msg := err.Error()
		var terr types.Error
		if errors.As(err, &terr) {
			msg = terr.Msg
		}
		diags.Errorf(b.pos, "//newman:bind %s: %s", b.expr, msg)
		return nil, false
	case !tv.IsType():
		diags.Errorf(b.pos, "//newman:bind %s: %s is not a type", b.expr, b.expr)
		return nil, false
	}
	t := tv.Type
	if n, ok := types.Unalias(t).(*types.Named); ok && n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0 {
		diags.Errorf(b.pos, "//newman:bind %s: generic type without instantiation; write its type arguments, with no spaces", b.expr)
		return nil, false
	}
	if !types.IsInterface(t) {
		diags.Errorf(b.pos, "//newman:bind takes interface types; %s is not an interface", TypeString(t))
		return nil, false
	}
	if types.Identical(t, p.Type) {
		diags.Errorf(b.pos, "//newman:bind %s: %s already returns %s", b.expr, p.Name(), TypeString(t))
		return nil, false
	}
	if !types.AssignableTo(p.Type, t) {
		d := diags.Errorf(b.pos, "//newman:bind %s: %s returns %s, which does not implement %s", b.expr, p.Name(), p.TypeString(), TypeString(t))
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
			diags.Errorf(b.pos, "//newman:bind %s: %s is already bound to %s", b.expr, p.Name(), TypeString(t))
			return nil, false
		}
	}
	return t, true
}

func scanApplication(pkg *packages.Package, fn *types.Func, ds *funcDirectives, diags *diag.List) *Application {
	pos := pkg.Fset.Position(fn.Pos())
	sig := fn.Type().(*types.Signature)
	ok := checkCommon(sig, pos, ApplicationName, diags)
	if ds != nil && ds.named != "" {
		diags.Errorf(ds.namedPos, "//newman:named is not allowed on %s: it is not a module; use //newman:inject to choose the modules it receives", ApplicationName)
		ok = false
	}
	if ds != nil && ds.eager {
		diags.Errorf(ds.eagerPos, "//newman:eager is not allowed on %s: put it on the singletons to build at start-up", ApplicationName)
		ok = false
	}
	if ds != nil && len(ds.binds) > 0 {
		diags.Errorf(ds.binds[0].pos, "//newman:bind is not allowed on %s: it is not a module", ApplicationName)
		ok = false
	}
	if ds != nil && len(ds.args) > 0 {
		diags.Errorf(ds.args[0].pos, "//newman:arg is not allowed on %s: runApp resolves all its parameters", ApplicationName)
		ok = false
	}

	app := &Application{Func: fn, Package: pkg, Pos: pos}
	res := sig.Results()
	switch {
	case res.Len() == 0:
	case res.Len() == 1 && isError(res.At(0).Type()):
		app.ReturnsError = true
	default:
		diags.Errorf(pos, "%s must return nothing or error; it returns %s", ApplicationName, tupleString(res))
		ok = false
	}
	if !ok {
		return nil
	}
	for i := 0; i < sig.Params().Len(); i++ {
		app.Params = append(app.Params, sig.Params().At(i))
	}
	app.DepTypes, app.Deferred, app.DeferredArgs = depTypes(app.Params)
	if app.Inject, ok = resolveInject(ds, app.Params, ApplicationName, diags); !ok {
		return nil
	}
	if !checkCollectionInject(app.Params, app.DepTypes, app.Inject, ds, diags) {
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
	if ds != nil {
		diags.Errorf(ds.pos, "newman directives are not allowed on %s: its parameters are the default modules of their types", ScopeName)
		ok = false
	}
	if res := sig.Results(); res.Len() != 0 {
		diags.Errorf(pos, "%s must return nothing; it returns %s", ScopeName, tupleString(res))
		ok = false
	}
	sd := &ScopeDecl{Func: fn, Package: pkg, Pos: pos}
	for i := 0; i < sig.Params().Len(); i++ {
		v := sig.Params().At(i)
		vpos := pkg.Fset.Position(v.Pos())
		_, isAll := CollectedType(v.Type())
		if _, _, isProvider := ProvidedType(v.Type()); isProvider || isAll {
			diags.Errorf(vpos, "parameter %s of %s must not be %s: it is a value that the scope receives", v.Name(), ScopeName, TypeString(v.Type()))
			ok = false
			continue
		}
		for _, q := range sd.Inputs {
			if types.Identical(q.Type, v.Type()) {
				diags.Errorf(vpos, "parameters %s and %s of %s have the same type %s; give each value its own type (type RequestID string)",
					q.Input.Name(), v.Name(), ScopeName, TypeString(v.Type()))
				ok = false
			}
		}
		sd.Inputs = append(sd.Inputs, &Provider{Func: fn, Package: pkg, Scope: newman.ScopeScoped, Type: v.Type(), Input: v, Pos: vpos})
	}
	if !ok {
		return nil
	}
	return sd
}

func checkCommon(sig *types.Signature, pos token.Position, what string, diags *diag.List) bool {
	ok := true
	if sig.TypeParams().Len() > 0 {
		diags.Errorf(pos, "%s must not be generic", what)
		ok = false
	}
	if sig.Variadic() {
		diags.Errorf(pos, "%s must not be variadic", what)
		ok = false
	}
	return ok
}

var errorType = types.Universe.Lookup("error").Type()

func isError(t types.Type) bool { return types.Identical(t, errorType) }

func tupleString(t *types.Tuple) string {
	if t.Len() == 0 {
		return "nothing"
	}
	parts := make([]string, t.Len())
	for i := range parts {
		parts[i] = TypeString(t.At(i).Type())
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return "(" + strings.Join(parts, ", ") + ")"
}

// TypeString formats t qualifying named types with their package name, which
// is how types read in diagnostics.
func TypeString(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}
