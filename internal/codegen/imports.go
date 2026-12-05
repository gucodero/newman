package codegen

import (
	"bytes"
	"fmt"
	"go/types"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/gucodero/newman/internal/analysis"
)

// importSet assigns collision-free names to the packages referenced by the
// generated code.
type importSet struct {
	out    *types.Package
	byPath map[string]string
	pkgs   map[string]string // path -> real package name
	taken  map[string]bool
}

func newImportSet(out *types.Package) *importSet {
	s := &importSet{
		out:    out,
		byPath: make(map[string]string),
		pkgs:   make(map[string]string),
		taken:  make(map[string]bool),
	}
	// Identifiers of the output package, universe identifiers, generated
	// declarations and local variables of generated functions cannot be
	// used as import names.
	for _, n := range out.Scope().Names() {
		s.taken[n] = true
	}
	for _, n := range types.Universe.Names() {
		s.taken[n] = true
	}
	for _, n := range analysis.GeneratedIdents {
		s.taken[n] = true
	}
	for _, n := range []string{"m", "app", "err", "out", "r", "s", "t", "v"} {
		s.taken[n] = true
	}
	return s
}

// qualifier is a types.Qualifier that registers every package it sees.
func (s *importSet) qualifier(p *types.Package) string {
	if p == nil || p.Path() == s.out.Path() {
		return ""
	}
	return s.name(p.Path(), p.Name())
}

// name returns the import name for path, registering it on first use.
func (s *importSet) name(path, pkgName string) string {
	if n, ok := s.byPath[path]; ok {
		return n
	}
	base := pkgName
	if isLocalParam(base) {
		base += "pkg" // p0, p1... are locals in generated functions
	}
	n := base
	for i := 2; s.taken[n]; i++ {
		n = base + strconv.Itoa(i)
	}
	s.taken[n] = true
	s.byPath[path] = n
	s.pkgs[path] = pkgName
	return n
}

// isLocalParam matches the p0, p1, ... locals and the a0, a1, ... parameters
// used in generated functions.
func isLocalParam(n string) bool {
	if len(n) < 2 || (n[0] != 'p' && n[0] != 'a') {
		return false
	}
	_, err := strconv.Atoi(n[1:])
	return err == nil
}

func (s *importSet) write(w *bytes.Buffer) {
	paths := make([]string, 0, len(s.byPath))
	for p := range s.byPath {
		paths = append(paths, p)
	}
	// Standard library first, then everything else, like goimports.
	isStd := func(p string) bool { return !strings.Contains(strings.SplitN(p, "/", 2)[0], ".") }
	sort.Slice(paths, func(i, j int) bool {
		if isStd(paths[i]) != isStd(paths[j]) {
			return isStd(paths[i])
		}
		return paths[i] < paths[j]
	})
	w.WriteString("import (\n")
	for i, p := range paths {
		if i > 0 && isStd(paths[i-1]) && !isStd(p) {
			w.WriteString("\n")
		}
		alias := s.byPath[p]
		if alias == s.pkgs[p] && alias == path.Base(p) {
			fmt.Fprintf(w, "%q\n", p)
		} else {
			fmt.Fprintf(w, "%s %q\n", alias, p)
		}
	}
	w.WriteString(")\n\n")
}
