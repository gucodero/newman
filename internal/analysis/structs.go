package analysis

import (
	"fmt"
	"go/types"
	"reflect"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/diag"
)

// A struct module is a struct type that a rule of newman.yaml matches
// (structs: "*Controller"). Its module is *T, and its dependencies are the
// fields of T: every field is injected, except those tagged newman:"-", and a
// field tagged newman:"<id>" receives the module named id. newman generates
// its constructor in the package of T, in StructsFilename:
//
//	func NewUsersController(users *UsersService, log *slog.Logger) *UsersController
//
// which the rest of newman treats as any other constructor. If *T has a
// method Init() or Init() error, the constructor calls it once the fields are
// set, and returns its error.

// StructsFilename is the name of the file with the constructors of the struct
// modules of a package.
const StructsFilename = "newman_structs_gen.go"

// tagKey is the key of the struct tag of an injected field.
const tagKey = "newman"

// InitKind says whether the constructor of a struct module calls Init.
type InitKind uint8

const (
	InitNone     InitKind = iota
	InitPlain             // Init()
	InitReturned          // Init() error
)

// StructConstructorName is the name of the constructor that newman generates
// for the struct type named name: New<Name>, or new<Name> for an unexported
// type, which only the package that receives newman_gen.go can then call.
func StructConstructorName(name string) string {
	r, size := utf8.DecodeRuneInString(name)
	if unicode.IsUpper(r) {
		return "New" + name
	}
	return "new" + string(unicode.ToUpper(r)) + name[size:]
}

// classifyStruct says whether the type named by tn is a struct module, by a
// rule of newman.yaml, and the lifetime of its module. A type that more than
// one rule matches is reported, and is not a module.
func (d *declarations) classifyStruct(pkg *packages.Package, tn *types.TypeName, diags *diag.List) (scope newman.Scope, auto, ok bool) {
	var matched []string
	for _, r := range d.rules {
		if r.MatchStruct(pkg.PkgPath, tn.Name()) {
			d.used[r] = true
			matched = append(matched, fmt.Sprintf("the rule %s at %s", r, r.Pos))
			scope, auto = r.Lifetime, r.Auto
		}
	}
	switch len(matched) {
	case 0:
		return 0, false, false
	case 1:
		return scope, auto, true
	}
	e := diags.Report(diag.RuleConflict, pkg.Fset.Position(tn.Pos()), "%s.%s matches %d rules; a struct module must match one", pkg.Types.Name(), tn.Name(), len(matched))
	e.Details = matched
	return 0, false, false
}

// scanStruct returns the module of the struct type tn followed by those that
// its //newman:bind directives add, or nothing if it is invalid.
func scanStruct(pkg *packages.Package, tn *types.TypeName, scope newman.Scope, ds *funcDirectives, diags *diag.List) []*Provider {
	pos := pkg.Fset.Position(tn.Pos())
	name := pkg.Types.Name() + "." + tn.Name()
	named, _ := tn.Type().(*types.Named)
	switch {
	case tn.IsAlias():
		diags.Report(diag.BadStruct, pos, "%s is an alias; a struct module is the struct type it names, declared with type %s struct", name, tn.Name())
		return nil
	case named.TypeParams().Len() > 0:
		diags.Report(diag.BadStruct, pos, "struct module %s must not be generic", name)
		return nil
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok {
		d := diags.Report(diag.BadStruct, pos, "a rule of newman.yaml makes %s a struct module, but it is not a struct type", name)
		d.Details = []string{"narrow the pattern of the rule, or add packages to it, so that it only matches struct types"}
		return nil
	}
	ctor := StructConstructorName(tn.Name())
	if obj := pkg.Types.Scope().Lookup(ctor); obj != nil {
		d := diags.Report(diag.ConstructorTaken, pkg.Fset.Position(obj.Pos()), "%s.%s is declared, but newman generates it as the constructor of the struct module %s", pkg.Types.Name(), ctor, name)
		d.Details = []string{fmt.Sprintf("remove %s, or narrow the rule of newman.yaml so that it does not match %s", ctor, tn.Name())}
		return nil
	}
	ok = true
	if len(ds.inject) > 0 {
		diags.Report(diag.Misplaced, ds.pos, "//newman:inject is not allowed on struct module %s; tag the field instead: `newman:\"<name>\"`", name)
		ok = false
	}
	if len(ds.args) > 0 {
		diags.Report(diag.Misplaced, ds.pos, "//newman:arg is not allowed on struct module %s: every field is a dependency; write a factory function to take arguments", name)
		ok = false
	}

	var (
		params []*types.Var
		inject []string
	)
	for i := range st.NumFields() {
		f := st.Field(i)
		if f.Name() == "_" {
			continue
		}
		tag, tagged := reflect.StructTag(st.Tag(i)).Lookup(tagKey)
		switch {
		case tag == "-":
			continue
		case tagged && !validIdentifier(tag):
			diags.Report(diag.BadField, pkg.Fset.Position(f.Pos()), "invalid tag newman:%q on field %s of %s: use newman:\"-\" to leave the field out, or newman:\"<name>\" to receive a named module; %s",
				tag, f.Name(), name, identifierRule)
			ok = false
			continue
		case tagged:
			if _, isAll := CollectedType(f.Type()); isAll {
				diags.Report(diag.BadField, pkg.Fset.Position(f.Pos()), "field %s of %s has type %s, which receives every module of the type, named or not; remove its tag newman:%q",
					f.Name(), name, TypeString(f.Type()), tag)
				ok = false
				continue
			}
		}
		params = append(params, types.NewParam(f.Pos(), pkg.Types, f.Name(), f.Type()))
		inject = append(inject, tag)
	}

	ptr := types.NewPointer(named)
	results := []*types.Var{types.NewParam(tn.Pos(), pkg.Types, "", ptr)}
	init, initOK := initOf(pkg, ptr, name, diags)
	if init == InitReturned {
		results = append(results, types.NewParam(tn.Pos(), pkg.Types, "", types.Universe.Lookup("error").Type()))
	}
	if !ok || !initOK {
		return nil
	}
	sig := types.NewSignatureType(nil, nil, nil, types.NewTuple(params...), types.NewTuple(results...), false)
	fn := types.NewFunc(tn.Pos(), pkg.Types, ctor, sig)
	mods := scanProvider(pkg, fn, scope, ds, diags)
	if len(mods) == 0 {
		return nil
	}
	p := mods[0]
	p.Struct, p.Init = tn, init
	for i := range p.Params {
		p.Params[i].Inject = inject[i]
	}
	return mods
}

// initOf returns how the constructor of a struct module of type ptr calls its
// Init method, and reports an Init with another signature.
func initOf(pkg *packages.Package, ptr types.Type, name string, diags *diag.List) (InitKind, bool) {
	obj, _, _ := types.LookupFieldOrMethod(ptr, true, pkg.Types, "Init")
	fn, ok := obj.(*types.Func)
	if !ok {
		return InitNone, true
	}
	sig := fn.Type().(*types.Signature)
	switch {
	case sig.Params().Len() == 0 && sig.Results().Len() == 0:
		return InitPlain, true
	case sig.Params().Len() == 0 && sig.Results().Len() == 1 && isError(sig.Results().At(0).Type()):
		return InitReturned, true
	}
	d := diags.Report(diag.BadInit, pkg.Fset.Position(fn.Pos()), "method Init of struct module %s must be Init() or Init() error; it is Init%s",
		name, strings.TrimPrefix(types.TypeString(sig, types.RelativeTo(pkg.Types)), "func"))
	d.Details = []string{"newman calls Init once the fields are set; rename the method if it is not that"}
	return InitNone, false
}
