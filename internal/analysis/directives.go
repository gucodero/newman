package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/keltam-labs/newman/internal/diag"
)

// Directives are comments of the form //newman:<verb> <args> placed in the
// doc comment of a function, right above it, like //go:generate:
//
//	//newman:named replica
//	func NewReplicaDBSingleton(cfg *Config) (*sql.DB, error)
//
//	//newman:inject db=replica
//	func NewReportFactory(db *sql.DB, log Logger) *Report
//
//	//newman:eager
//	func NewConfigSingleton() (*Config, error)
//
//	//newman:bind Store
//	func NewSQLStoreSingleton(db *sql.DB) *SQLStore
//
//	//newman:arg user
//	func NewReportFactory(db *sql.DB, user UserID) *Report
const (
	directivePrefix = "//newman:"
	verbNamed       = "named"
	verbInject      = "inject"
	verbEager       = "eager"
	verbBind        = "bind"
	verbArg         = "arg"
)

// verbs lists the directives, for suggestions and error messages.
var verbs = []string{verbNamed, verbInject, verbEager, verbBind, verbArg}

var identRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]*$`)

// validIdentifier reports whether s can identify a named module: a letter
// followed by letters, digits, '_', '-' or '.'.
func validIdentifier(s string) bool { return identRE.MatchString(s) }

// funcDirectives are the directives found above one function. The zero value
// is a function without directives.
type funcDirectives struct {
	pos token.Position // first directive, for diagnostics
	// named is the identifier given by //newman:named, or "".
	named    string
	namedPos token.Position
	// inject maps a parameter name to the identifier of the module it
	// receives, from //newman:inject.
	inject    map[string]string
	injectPos map[string]token.Position
	// eager is set by //newman:eager.
	eager    bool
	eagerPos token.Position
	// binds are the types listed by //newman:bind, in order.
	binds []bindExpr
	// args are the parameters listed by //newman:arg, in order.
	args []argName
}

// argName is a parameter named by //newman:arg.
type argName struct {
	name string
	pos  token.Position
}

// bindExpr is a type expression of //newman:bind, evaluated later in the
// scope of the file that holds it.
type bindExpr struct {
	expr string
	pos  token.Position
	at   token.Pos // inside the file, for types.Eval
}

// any reports whether the function has directives.
func (ds *funcDirectives) any() bool { return ds.pos.IsValid() }

// directiveSet holds the directives of the functions and types of a
// package. A type has directives when it is a struct module.
type directiveSet map[types.Object]*funcDirectives

// noDirectives is what of returns for a function without directives.
var noDirectives = new(funcDirectives)

// of returns the directives of a function or type, never nil.
func (s directiveSet) of(obj types.Object) *funcDirectives {
	if ds := s[obj]; ds != nil {
		return ds
	}
	return noDirectives
}

// collectDirectives parses the newman directives of every function in pkg. It
// reports malformed directives and directives that are not attached to a
// top-level function. The entry declarations are ignored outside the target.
func collectDirectives(pkg *packages.Package, entry bool, diags *diag.List) directiveSet {
	out := make(directiveSet)
	for _, file := range pkg.Syntax {
		attached := make(map[*ast.Comment]bool)
		directivesOf := func(doc *ast.CommentGroup) []*ast.Comment {
			if doc == nil {
				return nil
			}
			var list []*ast.Comment
			for _, c := range doc.List {
				if isDirective(c.Text) {
					attached[c] = true
					list = append(list, c)
				}
			}
			return list
		}
		for _, decl := range file.Decls {
			if gd, ok := decl.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
				collectTypeDirectives(pkg, gd, directivesOf, out, diags)
				continue
			}
			fd, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			if !entry && fd.Recv == nil && (fd.Name.Name == ApplicationName || fd.Name.Name == ScopeName) {
				if fd.Doc != nil {
					for _, c := range fd.Doc.List {
						attached[c] = true
					}
				}
				continue
			}
			list := directivesOf(fd.Doc)
			if len(list) == 0 {
				continue
			}
			if fd.Recv != nil {
				diags.Report(diag.Misplaced, pkg.Fset.Position(list[0].Pos()), "newman directives are not allowed on methods (%s)", fd.Name.Name)
				continue
			}
			fn, ok := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			ds := parseDirectives(pkg.Fset, list, diags)
			if ds == nil {
				continue
			}
			if pkg.Types.Scope().Lookup(fn.Name()) != fn {
				// init and _ are not in the scope of the package, where
				// declarations.scan looks for functions.
				misplaced(ds.pos, fn.Name(), diags)
				continue
			}
			out[fn] = ds
		}
		for _, group := range file.Comments {
			for _, c := range group.List {
				pos := pkg.Fset.Position(c.Pos())
				switch {
				case isDirective(c.Text) && !attached[c]:
					diags.Report(diag.Misplaced, pos, "%s must be in the doc comment of a function or a struct type, right above it (no blank line in between)", firstField(c.Text))
				case isSpacedDirective(c.Text) && !attached[c]:
					diags.Report(diag.Malformed, pos, "%q is not a newman directive: write it with no space after //, as %s", c.Text,
						"//"+strings.TrimLeft(strings.TrimPrefix(c.Text, "//"), " \t"))
				}
			}
		}
	}
	return out
}

// collectTypeDirectives adds the directives of the types that gd declares:
// those in the doc comment of the declaration, when it declares one type,
// or of each type in a group.
func collectTypeDirectives(pkg *packages.Package, gd *ast.GenDecl, directivesOf func(*ast.CommentGroup) []*ast.Comment, out directiveSet, diags *diag.List) {
	for _, spec := range gd.Specs {
		ts := spec.(*ast.TypeSpec)
		list := directivesOf(ts.Doc)
		if len(gd.Specs) == 1 && !gd.Lparen.IsValid() {
			list = append(directivesOf(gd.Doc), list...)
		}
		if len(list) == 0 {
			continue
		}
		obj := pkg.TypesInfo.Defs[ts.Name]
		if ds := parseDirectives(pkg.Fset, list, diags); ds != nil && obj != nil {
			out[obj] = ds
		}
	}
}

func isDirective(text string) bool { return strings.HasPrefix(text, directivePrefix) }

// isSpacedDirective matches "// newman:named x", a likely attempt at a
// directive that Go tooling would not treat as one.
func isSpacedDirective(text string) bool {
	rest, ok := strings.CutPrefix(text, "//")
	return ok && rest != strings.TrimLeft(rest, " \t") && strings.HasPrefix(strings.TrimLeft(rest, " \t"), "newman:")
}

func firstField(text string) string {
	if f := strings.Fields(text); len(f) > 0 {
		return f[0]
	}
	return text
}

// parseDirectives parses the directives above one function, or returns nil
// if any is malformed.
func parseDirectives(fset *token.FileSet, list []*ast.Comment, diags *diag.List) *funcDirectives {
	p := &directiveParser{diags: diags, ok: true, ds: &funcDirectives{
		pos:       fset.Position(list[0].Pos()),
		inject:    make(map[string]string),
		injectPos: make(map[string]token.Position),
	}}
	for _, c := range list {
		pos := fset.Position(c.Pos())
		fields := strings.Fields(strings.TrimPrefix(c.Text, directivePrefix))
		verb := ""
		if len(fields) > 0 {
			verb = fields[0]
		}
		args := fields[min(1, len(fields)):]
		switch verb {
		case verbNamed:
			p.named(pos, args)
		case verbInject:
			p.inject(pos, args)
		case verbBind:
			p.bind(pos, c.Pos(), args)
		case verbArg:
			p.arg(pos, args)
		case verbEager:
			p.eager(pos, args)
		default:
			p.unknown(pos, verb)
		}
	}
	if !p.ok {
		return nil
	}
	return p.ds
}

// directiveParser fills ds with the directives above one function, one
// method per verb. ok is cleared by the first malformed one.
type directiveParser struct {
	ds    *funcDirectives
	diags *diag.List
	ok    bool
}

func (p *directiveParser) errorf(code diag.Code, pos token.Position, format string, args ...any) {
	p.diags.Report(code, pos, format, args...)
	p.ok = false
}

// identifierRule ends the messages about an invalid identifier.
const identifierRule = "use a letter followed by letters, digits, '_', '-' or '.'"

func (p *directiveParser) named(pos token.Position, args []string) {
	switch {
	case len(args) != 1:
		p.errorf(diag.Malformed, pos, "//newman:named takes exactly one identifier: //newman:named <name>")
	case !validIdentifier(args[0]):
		p.errorf(diag.Malformed, pos, "invalid identifier %q in //newman:named: %s", args[0], identifierRule)
	case p.ds.named != "":
		p.errorf(diag.Malformed, pos, "duplicate //newman:named; a constructor provides a single module (already named %q)", p.ds.named)
	default:
		p.ds.named, p.ds.namedPos = args[0], pos
	}
}

func (p *directiveParser) inject(pos token.Position, args []string) {
	if len(args) == 0 {
		p.errorf(diag.Malformed, pos, "//newman:inject needs at least one <parameter>=<name> pair")
	}
	for _, arg := range args {
		param, name, found := strings.Cut(arg, "=")
		switch {
		case !found || param == "" || name == "":
			p.errorf(diag.Malformed, pos, "malformed %q in //newman:inject: use <parameter>=<name>", arg)
		case !validIdentifier(name):
			p.errorf(diag.Malformed, pos, "invalid identifier %q in //newman:inject: %s", name, identifierRule)
		case p.ds.inject[param] != "":
			p.errorf(diag.Malformed, pos, "parameter %s appears twice in //newman:inject", param)
		default:
			p.ds.inject[param], p.ds.injectPos[param] = name, pos
		}
	}
}

// bind keeps the type expressions: they are evaluated once the constructor
// is known, in the scope of the file, at the position at.
func (p *directiveParser) bind(pos token.Position, at token.Pos, args []string) {
	if len(args) == 0 {
		p.errorf(diag.Malformed, pos, "//newman:bind needs at least one interface type: //newman:bind <Interface>")
	}
	for _, arg := range args {
		p.ds.binds = append(p.ds.binds, bindExpr{expr: arg, pos: pos, at: at})
	}
}

func (p *directiveParser) arg(pos token.Position, args []string) {
	if len(args) == 0 {
		p.errorf(diag.Malformed, pos, "//newman:arg needs at least one parameter: //newman:arg <parameter>")
	}
	for _, arg := range args {
		p.ds.args = append(p.ds.args, argName{name: arg, pos: pos})
	}
}

func (p *directiveParser) eager(pos token.Position, args []string) {
	switch {
	case len(args) != 0:
		p.errorf(diag.Malformed, pos, "//newman:eager takes no arguments")
	case p.ds.eager:
		p.errorf(diag.Malformed, pos, "duplicate //newman:eager")
	default:
		p.ds.eager, p.ds.eagerPos = true, pos
	}
}

func (p *directiveParser) unknown(pos token.Position, verb string) {
	msg := "unknown directive //newman:" + verb
	if s := suggestVerb(verb); s != "" {
		msg += "; did you mean //newman:" + s + "?"
	} else {
		msg += "; the directives are //newman:" + strings.Join(verbs, ", //newman:")
	}
	p.errorf(diag.UnknownDirective, pos, "%s", msg)
}

// applyInject sets the Inject field of the parameters named by
// //newman:inject. It reports unknown parameter names and parameters that
// collect every module of a type, which have no single module to choose.
func applyInject(ds *funcDirectives, params []Param, what string, diags *diag.List) bool {
	if len(ds.inject) == 0 {
		return true
	}
	index := make(map[string]int, len(params))
	var paramNames []string
	for i, q := range params {
		if name := q.name(); name != "" && name != "_" {
			index[name] = i
			paramNames = append(paramNames, name)
		}
	}
	ok := true
	for _, name := range slices.Sorted(maps.Keys(ds.inject)) {
		i, found := index[name]
		if !found {
			has := "no named parameters"
			if len(paramNames) > 0 {
				has = "parameters " + strings.Join(paramNames, ", ")
			}
			diags.Report(diag.BadInject, ds.injectPos[name], "//newman:inject refers to parameter %s; %s has %s", name, what, has)
			ok = false
			continue
		}
		params[i].Inject = ds.inject[name]
	}
	if !ok {
		return false
	}
	for _, q := range params {
		if _, isAll := CollectedType(q.Need); isAll && q.Inject != "" {
			diags.Report(diag.BadInject, ds.injectPos[q.name()], "//newman:inject %s=%s: parameter %s has type %s, which receives every module of the type, named or not",
				q.name(), q.Inject, q.name(), TypeString(q.Var.Type()))
			ok = false
		}
	}
	return ok
}

// firstBindPos is the position of the first //newman:bind.
func (ds *funcDirectives) firstBindPos() token.Position {
	if len(ds.binds) == 0 {
		return token.Position{}
	}
	return ds.binds[0].pos
}

// firstArgPos is the position of the first //newman:arg.
func (ds *funcDirectives) firstArgPos() token.Position {
	if len(ds.args) == 0 {
		return token.Position{}
	}
	return ds.args[0].pos
}

func suggestVerb(verb string) string {
	for _, v := range verbs {
		if editDistance(verb, v) <= 2 {
			return v
		}
	}
	return ""
}

func editDistance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}
