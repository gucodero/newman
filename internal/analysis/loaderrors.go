package analysis

import (
	"go/token"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/diag"
)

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
				diags.Report(diag.CompileError, parsePos(e.Pos), "%s", e.Msg)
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
		diags.Report(diag.CompileError, parsePos(pos), "%s", text)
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
	return slices.Contains(GeneratedIdents, name)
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
