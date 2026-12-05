package analysis

import (
	"go/ast"
	"go/token"
	"go/types"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/diag"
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

// ValidIdentifier reports whether s can identify a named module: a letter
// followed by letters, digits, '_', '-' or '.'.
func ValidIdentifier(s string) bool { return identRE.MatchString(s) }

// funcDirectives are the directives found above one function.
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

// collectDirectives parses the newman directives of every function in pkg. It
// reports malformed directives and directives that are not attached to a
// top-level function.
func collectDirectives(pkg *packages.Package, diags *diag.List) map[*types.Func]*funcDirectives {
	out := make(map[*types.Func]*funcDirectives)
	for _, file := range pkg.Syntax {
		attached := make(map[*ast.Comment]bool)
		for _, decl := range file.Decls {
			fd, ok := decl.(*ast.FuncDecl)
			if !ok || fd.Doc == nil {
				continue
			}
			var list []*ast.Comment
			for _, c := range fd.Doc.List {
				if isDirective(c.Text) {
					attached[c] = true
					list = append(list, c)
				}
			}
			if len(list) == 0 {
				continue
			}
			if fd.Recv != nil {
				diags.Errorf(pkg.Fset.Position(list[0].Pos()), "newman directives are not allowed on methods (%s)", fd.Name.Name)
				continue
			}
			fn, ok := pkg.TypesInfo.Defs[fd.Name].(*types.Func)
			if !ok {
				continue
			}
			if ds := parseDirectives(pkg.Fset, list, diags); ds != nil {
				out[fn] = ds
			}
		}
		for _, group := range file.Comments {
			for _, c := range group.List {
				pos := pkg.Fset.Position(c.Pos())
				switch {
				case isDirective(c.Text) && !attached[c]:
					diags.Errorf(pos, "%s must be in the doc comment of a function, right above it (no blank line in between)", firstField(c.Text))
				case isSpacedDirective(c.Text):
					diags.Errorf(pos, "%q is not a newman directive: write it with no space after //, as %s", c.Text,
						"//"+strings.TrimLeft(strings.TrimPrefix(c.Text, "//"), " \t"))
				}
			}
		}
	}
	return out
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

func parseDirectives(fset *token.FileSet, list []*ast.Comment, diags *diag.List) *funcDirectives {
	ds := &funcDirectives{
		pos:       fset.Position(list[0].Pos()),
		inject:    make(map[string]string),
		injectPos: make(map[string]token.Position),
	}
	ok := true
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
			switch {
			case len(args) != 1:
				diags.Errorf(pos, "//newman:named takes exactly one identifier: //newman:named <name>")
				ok = false
			case !ValidIdentifier(args[0]):
				diags.Errorf(pos, "invalid identifier %q in //newman:named: use a letter followed by letters, digits, '_', '-' or '.'", args[0])
				ok = false
			case ds.named != "":
				diags.Errorf(pos, "duplicate //newman:named; a constructor provides a single module (already named %q)", ds.named)
				ok = false
			default:
				ds.named, ds.namedPos = args[0], pos
			}
		case verbInject:
			if len(args) == 0 {
				diags.Errorf(pos, "//newman:inject needs at least one <parameter>=<name> pair")
				ok = false
			}
			for _, arg := range args {
				param, name, found := strings.Cut(arg, "=")
				switch {
				case !found || param == "" || name == "":
					diags.Errorf(pos, "malformed %q in //newman:inject: use <parameter>=<name>", arg)
					ok = false
				case !ValidIdentifier(name):
					diags.Errorf(pos, "invalid identifier %q in //newman:inject: use a letter followed by letters, digits, '_', '-' or '.'", name)
					ok = false
				case ds.inject[param] != "":
					diags.Errorf(pos, "parameter %s appears twice in //newman:inject", param)
					ok = false
				default:
					ds.inject[param], ds.injectPos[param] = name, pos
				}
			}
		case verbBind:
			if len(args) == 0 {
				diags.Errorf(pos, "//newman:bind needs at least one interface type: //newman:bind <Interface>")
				ok = false
			}
			for _, arg := range args {
				ds.binds = append(ds.binds, bindExpr{expr: arg, pos: pos, at: c.Pos()})
			}
		case verbArg:
			if len(args) == 0 {
				diags.Errorf(pos, "//newman:arg needs at least one parameter: //newman:arg <parameter>")
				ok = false
			}
			for _, arg := range args {
				ds.args = append(ds.args, argName{name: arg, pos: pos})
			}
		case verbEager:
			switch {
			case len(args) != 0:
				diags.Errorf(pos, "//newman:eager takes no arguments")
				ok = false
			case ds.eager:
				diags.Errorf(pos, "duplicate //newman:eager")
				ok = false
			default:
				ds.eager, ds.eagerPos = true, pos
			}
		default:
			msg := "unknown directive //newman:" + verb
			if s := suggestVerb(verb); s != "" {
				msg += "; did you mean //newman:" + s + "?"
			} else {
				msg += "; the directives are //newman:" + strings.Join(verbs, ", //newman:")
			}
			diags.Errorf(pos, "%s", msg)
			ok = false
		}
	}
	if !ok {
		return nil
	}
	return ds
}

// resolveInject maps //newman:inject onto the parameters of a function: the
// result has one identifier per parameter, "" for the default module. Unknown
// parameter names are reported.
func resolveInject(ds *funcDirectives, params []*types.Var, what string, diags *diag.List) ([]string, bool) {
	names := make([]string, len(params))
	if ds == nil || len(ds.inject) == 0 {
		return names, true
	}
	index := make(map[string]int, len(params))
	var paramNames []string
	for i, v := range params {
		if v.Name() != "" && v.Name() != "_" {
			index[v.Name()] = i
			paramNames = append(paramNames, v.Name())
		}
	}
	ok := true
	params2 := make([]string, 0, len(ds.inject))
	for p := range ds.inject {
		params2 = append(params2, p)
	}
	sort.Strings(params2)
	for _, p := range params2 {
		i, found := index[p]
		if !found {
			has := "no named parameters"
			if len(paramNames) > 0 {
				has = "parameters " + strings.Join(paramNames, ", ")
			}
			diags.Errorf(ds.injectPos[p], "//newman:inject refers to parameter %s; %s has %s", p, what, has)
			ok = false
			continue
		}
		names[i] = ds.inject[p]
	}
	return names, ok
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
