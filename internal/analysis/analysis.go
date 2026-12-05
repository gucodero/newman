// Package analysis is the first stage of the newman generator: it loads Go
// packages with golang.org/x/tools/go/packages and discovers constructors
// (New<Name>Factory / New<Name>Singleton / New<Name>Scoped), the
// NewmanApplication entry point and the NewmanScope declaration, validating
// their signatures and their directives (//newman:named, //newman:inject,
// //newman:eager, //newman:bind and //newman:arg).
package analysis

import (
	"fmt"
	"go/token"
	"go/types"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/config"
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

// suffixes are those of the conventions, by the lifetime they give.
var suffixes = map[newman.Scope]string{
	newman.ScopeFactory:   factorySuffix,
	newman.ScopeSingleton: singletonSuffix,
	newman.ScopeScoped:    scopedSuffix,
}

// GeneratedIdents are the package-level identifiers declared by the generated
// file. User code may reference them before the file exists, so "undefined"
// errors about them are tolerated while loading.
var GeneratedIdents = []string{"runApp", "newmanContainer", "newmanClose", "newmanReplace",
	"newmanReplacer", "newmanReplacements", "newmanModules", "newmanInstance",
	"newmanBeginScope", "newmanScope"}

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
	// Rules are those of newman.yaml: other functions that are
	// constructors.
	Rules []*config.Rule
}

// Load loads the packages described by cfg and scans them. Problems in the
// user's code are returned as diagnostics; the error result is reserved for
// failures of the go command itself.
func Load(cfg Config) (*Program, diag.List, error) {
	pkgs, diags, err := loadPackages(cfg)
	if err != nil || diags.HasErrors() {
		return nil, diags, err
	}
	found := declarations{rules: cfg.Rules, used: make(map[*config.Rule]bool)}
	for _, pkg := range pkgs {
		found.scan(pkg, &diags)
	}
	for _, r := range cfg.Rules {
		if !found.used[r] {
			what := "function"
			if r.Structs != "" {
				what = "type"
			}
			diags.Report(diag.UnusedRule, r.Pos, "rule %s of %s matches no %s of the scanned packages", r, config.FileName, what)
		}
	}

	prog := &Program{Packages: pkgs, Providers: found.providers}
	prog.Scope = single(found.scopes, ScopeName, "at most one is allowed", &diags)
	if prog.Scope != nil {
		prog.Providers = append(prog.Providers, prog.Scope.Inputs...)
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
	prog.Application = single(found.apps, ApplicationName, "exactly one is allowed", &diags)
	if !found.appDeclared {
		for _, p := range prog.Providers {
			if p.Eager {
				diags.Report(diag.EagerWithoutApp, p.Pos, "//newman:eager on %s has no effect: runApp builds eager singletons, and there is no %s", p.Name(), ApplicationName)
			}
		}
	}
	return prog, diags, nil
}

// loadPackages runs the go command. Its diagnostics are the errors of the
// user's code that keep it from being scanned.
func loadPackages(cfg Config) ([]*packages.Package, diag.List, error) {
	patterns := cfg.Patterns
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	tags := append([]string{BuildTag}, cfg.Tags...)
	pcfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Dir:        cfg.Dir,
		BuildFlags: []string{"-tags=" + strings.Join(tags, ",")},
	}
	pkgs, err := packages.Load(pcfg, patterns...)
	if err != nil {
		return nil, nil, fmt.Errorf("newman: loading packages: %w", err)
	}
	var diags diag.List
	if len(pkgs) == 0 {
		diags.Report(diag.NoPackages, token.Position{}, "no packages matched %s", strings.Join(patterns, " "))
		return nil, diags, nil
	}
	collectLoadErrors(pkgs, cfg.Rules, &diags)
	return pkgs, diags, nil
}

// declarations are what the packages declare for newman, before checking how
// many entry points and scope declarations there are.
type declarations struct {
	providers []*Provider
	apps      []*Application
	scopes    []*ScopeDecl
	// appDeclared is set once a NewmanApplication is found, valid or not.
	appDeclared bool
	// rules are those of newman.yaml, and used holds the ones that matched a
	// function.
	rules []*config.Rule
	used  map[*config.Rule]bool
}

// scan adds the declarations of pkg: each package-level function is the
// entry point, the scope declaration, a constructor or none of them, in
// which case it cannot have directives.
func (d *declarations) scan(pkg *packages.Package, diags *diag.List) {
	directives := collectDirectives(pkg, diags)
	scope := pkg.Types.Scope()
	for _, name := range scope.Names() {
		if tn, ok := scope.Lookup(name).(*types.TypeName); ok {
			ds := directives.of(tn)
			if s, auto, ok := d.classifyStruct(pkg, tn, diags); ok {
				d.providers = append(d.providers, markAuto(scanStruct(pkg, tn, s, ds, diags), auto)...)
			} else if ds.any() {
				diags.Report(diag.Misplaced, ds.pos, "newman directives are only allowed on the struct types that a structs rule of newman.yaml makes modules; %s is not one", name)
			}
			continue
		}
		fn, ok := scope.Lookup(name).(*types.Func)
		if !ok {
			continue
		}
		ds := directives.of(fn)
		if name == ApplicationName {
			d.appDeclared = true
			if app := scanApplication(pkg, fn, ds, diags); app != nil {
				d.apps = append(d.apps, app)
			}
		} else if name == ScopeName {
			if sd := scanScope(pkg, fn, ds, diags); sd != nil {
				d.scopes = append(d.scopes, sd)
			}
		} else if s, auto, ok := d.classify(pkg, fn, diags); ok {
			d.providers = append(d.providers, markAuto(scanProvider(pkg, fn, s, ds, diags), auto)...)
		} else if ds.any() {
			misplaced(ds.pos, name, diags)
		}
	}
}

// classify says whether fn is a constructor, by the conventions or by a rule
// of newman.yaml, and the lifetime of its module. A function that more than
// one of them match is reported, and is not a constructor.
func (d *declarations) classify(pkg *packages.Package, fn *types.Func, diags *diag.List) (scope newman.Scope, auto, ok bool) {
	var matched []string
	scope, ok = classifyName(fn.Name())
	if ok {
		matched = append(matched, "the convention New<Name>"+suffixes[scope])
	}
	for _, r := range d.rules {
		if r.Match(pkg.PkgPath, fn.Name()) {
			d.used[r] = true
			matched = append(matched, fmt.Sprintf("the rule %s at %s", r, r.Pos))
			scope, auto, ok = r.Lifetime, r.Auto, true
		}
	}
	if len(matched) > 1 {
		e := diags.Report(diag.RuleConflict, pkg.Fset.Position(fn.Pos()), "%s.%s matches %d rules; a constructor must match one", fn.Pkg().Name(), fn.Name(), len(matched))
		e.Details = matched
		return 0, false, false
	}
	return scope, auto, ok
}

// markAuto marks the modules of a constructor, and those of its
// //newman:bind directives, as having the lifetime that newman infers.
func markAuto(mods []*Provider, auto bool) []*Provider {
	for _, p := range mods {
		p.Auto = auto
	}
	return mods
}

// misplaced reports the directives of a function that is neither a
// constructor nor the entry point.
func misplaced(pos token.Position, name string, diags *diag.List) {
	diags.Report(diag.Misplaced, pos, "newman directives are only allowed on constructors (New<Name>Factory, New<Name>Singleton, New<Name>Scoped, or matched by a rule of newman.yaml) and on %s; %s is neither",
		ApplicationName, name)
}

// declared is a declaration that a program has at most one of.
type declared interface {
	where() (token.Position, *packages.Package)
}

func (a *Application) where() (token.Position, *packages.Package) { return a.Pos, a.Package }
func (s *ScopeDecl) where() (token.Position, *packages.Package)   { return s.Pos, s.Package }

// single returns the only declaration of name, or the zero value when there
// is none or, which it reports with rule, more than one.
func single[T declared](decls []T, name, rule string, diags *diag.List) (none T) {
	switch len(decls) {
	case 0:
		return none
	case 1:
		return decls[0]
	}
	first, _ := decls[0].where()
	d := diags.Report(diag.DeclaredTwice, first, "%s is declared in %d packages; %s", name, len(decls), rule)
	for _, decl := range decls {
		pos, pkg := decl.where()
		d.Details = append(d.Details, fmt.Sprintf("declared at %s (package %s)", pos, pkg.PkgPath))
	}
	return none
}
