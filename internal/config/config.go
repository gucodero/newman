// Package config reads newman.yaml, which adds rules to the naming
// conventions: which other functions are constructors, which struct types
// are modules, and the lifetime of their modules.
//
//	version: 1
//	rules:
//	  - funcs: "New*Client"
//	    packages: "example.com/app/..."
//	    lifetime: singleton
//	  - structs: "*Controller"
//	    lifetime: auto
//
// newman looks for the file in the directory where it runs and in its
// parents, up to the one with go.mod; the first one found applies.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"go/token"
	"io"
	iofs "io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/internal/diag"
)

// FileName is the name of the configuration file.
const FileName = "newman.yaml"

// Version is the version of the format that this newman reads.
const Version = 1

// File is a configuration file.
type File struct {
	Path  string
	Rules []*Rule
}

// Rule makes constructors of the functions whose name matches Funcs, a
// pattern of path.Match such as "New*Client", or modules of the struct types
// whose name matches Structs, such as "*Controller": a rule has one of them.
// It applies in the packages that Packages matches, if set: an import path,
// a pattern of path.Match, or a path ending in /... for it and the packages
// below it.
type Rule struct {
	Funcs    string
	Structs  string
	Packages string
	Lifetime newman.Scope
	// Auto is set for lifetime: auto. Lifetime is then ScopeSingleton, which
	// newman changes to ScopeScoped if the module depends on a module that
	// needs a scope.
	Auto bool
	// Pos is where the rule is written in the file.
	Pos token.Position
}

// String spells the rule as in the file, for diagnostics.
func (r *Rule) String() string {
	if r.Structs != "" {
		return fmt.Sprintf("structs: %q", r.Structs)
	}
	return fmt.Sprintf("funcs: %q", r.Funcs)
}

// Match reports whether the rule makes a constructor of the function named
// name in the package with import path pkg. Like the conventions, it needs
// New and an upper-case letter, a digit or _ after it: NewsClient is not a
// constructor.
func (r *Rule) Match(pkg, name string) bool {
	if r.Funcs == "" {
		return false
	}
	rest, ok := strings.CutPrefix(name, "New")
	if !ok || rest == "" || !(rest[0] >= 'A' && rest[0] <= 'Z' || rest[0] >= '0' && rest[0] <= '9' || rest[0] == '_') {
		return false
	}
	if ok, _ = path.Match(r.Funcs, name); !ok {
		return false
	}
	return r.Packages == "" || matchPackage(r.Packages, pkg)
}

// MatchStruct reports whether the rule makes a module of the type named name
// in the package with import path pkg.
func (r *Rule) MatchStruct(pkg, name string) bool {
	if r.Structs == "" {
		return false
	}
	if ok, _ := path.Match(r.Structs, name); !ok {
		return false
	}
	return r.Packages == "" || matchPackage(r.Packages, pkg)
}

// matchPackage reports whether the import path pkg matches pattern.
func matchPackage(pattern, pkg string) bool {
	if dir, ok := strings.CutSuffix(pattern, "/..."); ok {
		return pkg == dir || strings.HasPrefix(pkg, dir+"/")
	}
	ok, _ := path.Match(pattern, pkg)
	return ok
}

// Load finds and reads the configuration file of dir. It returns nil when
// there is none, and the problems of the file as diagnostics.
func Load(dir string) (*File, diag.List, error) {
	p, err := Find(dir)
	if err != nil || p == "" {
		return nil, nil, err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, nil, err
	}
	f, diags := Parse(p, data)
	return f, diags, nil
}

// Find returns the path of the file that applies to dir, or "".
func Find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(dir, FileName)
		if _, err := os.Stat(p); err == nil {
			return p, nil
		} else if !errors.Is(err, iofs.ErrNotExist) {
			return "", err
		}
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return "", nil // the root of the module
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// lifetimes are the values of lifetime, but auto.
var lifetimes = map[string]newman.Scope{
	"singleton": newman.ScopeSingleton,
	"factory":   newman.ScopeFactory,
	"scoped":    newman.ScopeScoped,
}

// auto is the lifetime that newman infers: singleton, or scoped when the
// module depends on a module that needs a scope.
const auto = "auto"

// Parse reads the file at path whose content is data. A file with errors
// returns nil.
func Parse(path string, data []byte) (*File, diag.List) {
	p := &parser{path: path}
	f := p.file(data)
	if p.diags.HasErrors() {
		return nil, p.diags
	}
	return f, p.diags
}

type parser struct {
	path  string
	diags diag.List
}

func (p *parser) pos(n *yaml.Node) token.Position {
	return token.Position{Filename: p.path, Line: n.Line, Column: n.Column}
}

func (p *parser) errorf(n *yaml.Node, format string, args ...any) {
	pos := token.Position{Filename: p.path, Line: 1, Column: 1}
	if n != nil {
		pos = p.pos(n)
	}
	p.diags.Report(diag.BadConfig, pos, format, args...)
}

func (p *parser) file(data []byte) *File {
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	err := dec.Decode(&doc)
	if err != nil && !errors.Is(err, io.EOF) {
		p.syntax(err)
		return nil
	}
	f := &File{Path: p.path}
	if len(doc.Content) == 0 {
		p.errorf(nil, "%s is empty; it needs version: %d", FileName, Version)
		return nil
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err == nil {
		p.errorf(&extra, "%s holds one YAML document; remove the --- and what follows", FileName)
	} else if !errors.Is(err, io.EOF) {
		p.syntax(err)
	}
	root := doc.Content[0]
	fields := p.mapping(root, FileName, "version", "rules")
	if fields == nil {
		return nil
	}
	switch v := fields["version"]; {
	case v == nil:
		p.errorf(root, "%s needs version: %d", FileName, Version)
	case v.Kind != yaml.ScalarNode || v.Tag != "!!int" || v.Value != fmt.Sprint(Version):
		p.errorf(v, "unsupported version %s; this newman reads version: %d, a number", v.Value, Version)
	}
	if rules := fields["rules"]; rules != nil {
		if rules.Kind != yaml.SequenceNode {
			p.errorf(rules, "rules must be a list")
			return f
		}
		for _, n := range rules.Content {
			if r := p.rule(n); r != nil {
				f.Rules = append(f.Rules, r)
			}
		}
	}
	return f
}

// syntax reports an error of the YAML decoder, which knows the line.
func (p *parser) syntax(err error) {
	var line int
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	if _, scanErr := fmt.Sscanf(msg, "line %d:", &line); scanErr == nil {
		msg = strings.TrimSpace(msg[strings.Index(msg, ":")+1:])
	}
	p.diags.Report(diag.BadConfig, token.Position{Filename: p.path, Line: max(line, 1)}, "invalid YAML: %s", msg)
}

// mapping returns the values of the mapping n by key, reporting keys that
// are not in keys and keys written twice. It returns nil if n is not a
// mapping.
func (p *parser) mapping(n *yaml.Node, what string, keys ...string) map[string]*yaml.Node {
	if n.Kind != yaml.MappingNode {
		p.errorf(n, "%s must be a mapping with the keys %s", what, strings.Join(keys, ", "))
		return nil
	}
	out := make(map[string]*yaml.Node)
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		switch {
		case !slices.Contains(keys, k.Value):
			p.errorf(k, "unknown key %q in %s; the keys are %s", k.Value, what, strings.Join(keys, ", "))
		case out[k.Value] != nil:
			p.errorf(k, "key %q appears twice in %s", k.Value, what)
		default:
			out[k.Value] = v
		}
	}
	return out
}

func (p *parser) rule(n *yaml.Node) *Rule {
	fields := p.mapping(n, "a rule", "funcs", "structs", "packages", "lifetime")
	if fields == nil {
		return nil
	}
	ok := true
	r := &Rule{Pos: p.pos(n)}
	f, st := fields["funcs"], fields["structs"]
	switch {
	case f != nil && st != nil:
		p.errorf(st, "a rule has funcs or structs, not both; write two rules")
		ok = false
	case f == nil && st == nil:
		p.errorf(n, "a rule needs funcs, the pattern of the names of its constructors (\"New*Client\"), or structs, the pattern of the names of its struct types (\"*Controller\")")
		ok = false
	case st != nil:
		if _, err := path.Match(st.Value, ""); st.Kind != yaml.ScalarNode || st.Value == "" || err != nil {
			p.errorf(st, "structs %q is not a valid pattern: use * for any text, ? for one character and [...] for a class", st.Value)
			ok = false
		}
		r.Structs = st.Value
	case f.Kind != yaml.ScalarNode || f.Value == "":
		p.errorf(f, "funcs must be a pattern such as \"New*Client\"")
		ok = false
	case !strings.HasPrefix(f.Value, "New"):
		p.errorf(f, "funcs %q must start with New, like the name of every constructor", f.Value)
		ok = false
	default:
		if _, err := path.Match(f.Value, ""); err != nil {
			p.errorf(f, "funcs %q is not a valid pattern: use * for any text, ? for one character and [...] for a class", f.Value)
			ok = false
		}
		r.Funcs = f.Value
	}
	if pk := fields["packages"]; pk != nil {
		pattern := strings.TrimSuffix(pk.Value, "/...")
		if _, err := path.Match(pattern, ""); pk.Kind != yaml.ScalarNode || pattern == "" || err != nil || strings.Contains(pattern, "...") {
			p.errorf(pk, "packages %q must be an import path, a pattern such as \"example.com/app/*\", or a path ending in /...", pk.Value)
			ok = false
		}
		r.Packages = pk.Value
	}
	if l := fields["lifetime"]; l == nil {
		p.errorf(n, "a rule needs lifetime: auto, singleton, factory or scoped")
		ok = false
	} else if s, known := lifetimes[l.Value]; l.Kind == yaml.ScalarNode && l.Value == auto {
		r.Lifetime, r.Auto = newman.ScopeSingleton, true
	} else if !known || l.Kind != yaml.ScalarNode {
		p.errorf(l, "unknown lifetime %q; it is auto, singleton, factory or scoped", l.Value)
		ok = false
	} else {
		r.Lifetime = s
	}
	if !ok {
		return nil
	}
	return r
}
