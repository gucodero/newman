package analysis

import (
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/config"
	"github.com/gucodero/newman/internal/diag"
)

// collectLoadErrors converts go list, parse and type errors into diagnostics,
// skipping "undefined" errors about identifiers that the generator itself
// will declare: those of newman_gen.go and the constructors of the struct
// modules that rules make.
func collectLoadErrors(pkgs []*packages.Package, rules []*config.Rule, diags *diag.List) {
	packages.Visit(pkgs, nil, func(pkg *packages.Package) {
		hasTypeErrors := false
		for _, e := range pkg.Errors {
			hasTypeErrors = hasTypeErrors || e.Kind == packages.TypeError
		}
		for _, e := range pkg.Errors {
			switch {
			case e.Kind == packages.TypeError && refersToGenerated(e.Msg, rules):
			case e.Kind == packages.ListError && strings.HasPrefix(e.Msg, "# "):
				// Compiler output from go list: it repeats the type errors,
				// so only report it when type checking found nothing.
				if !hasTypeErrors {
					reportCompilerOutput(e.Msg, rules, diags)
				}
			default:
				diags.Report(diag.CompileError, parsePos(e.Pos), "%s", e.Msg)
			}
		}
	})
}

// reportCompilerOutput reports the lines of a "# pkg\nfile:line:col: msg"
// block, minus those about generated identifiers.
func reportCompilerOutput(msg string, rules []*config.Rule, diags *diag.List) {
	for _, line := range strings.Split(msg, "\n") {
		if line == "" || strings.HasPrefix(line, "# ") {
			continue
		}
		pos, text := line, line
		if i := strings.Index(line, ": "); i >= 0 {
			pos, text = line[:i], line[i+2:]
		}
		if refersToGenerated(text, rules) {
			continue
		}
		diags.Report(diag.CompileError, parsePos(pos), "%s", text)
	}
}

func refersToGenerated(msg string, rules []*config.Rule) bool {
	name, ok := strings.CutPrefix(msg, "undefined: ")
	if !ok {
		return false
	}
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	if slices.Contains(GeneratedIdents, name) {
		return true
	}
	// New<T>, or new<T> for an unexported type t<...>, where a structs rule
	// matches the type, in any package: the error names only the package.
	var names []string
	if rest, ok := strings.CutPrefix(name, "New"); ok && rest != "" {
		names = append(names, rest)
	}
	if rest, ok := strings.CutPrefix(name, "new"); ok && rest != "" {
		r, size := utf8.DecodeRuneInString(rest)
		names = append(names, string(unicode.ToLower(r))+rest[size:])
	}
	for _, r := range rules {
		for _, t := range names {
			if StructConstructorName(t) == name && r.Structs != "" {
				if ok, _ := path.Match(r.Structs, t); ok {
					return true
				}
			}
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
