package gen

import "github.com/keltam-labs/newman/internal/config"

// ConfigFile is a parsed newman.yaml. Rules are in file order.
type ConfigFile struct {
	Rules []Rule
}

// Rule describes a newman.yaml rule. Exactly one of Structs and Funcs is set
// in a parsed rule. Packages is empty when the rule applies to all packages.
type Rule struct {
	Structs, Funcs, Packages string
	// Lifetime is "auto", "singleton", "factory", or "scoped".
	Lifetime string
	// Position is the start of the rule in the YAML file.
	Position Position
}

// MatchesStruct reports whether the rule's patterns match the struct name
// and package import path. Funcs rules never match a struct.
func (r Rule) MatchesStruct(name, pkgPath string) bool {
	rule := config.Rule{Structs: r.Structs, Packages: r.Packages}
	return rule.MatchStruct(pkgPath, name)
}

// ParseConfig validates data as newman.yaml using the same parser as Run.
// It uses path in source positions and returns nil for a file with errors.
// It does not read or write files or load Go packages.
func ParseConfig(path string, data []byte) (*ConfigFile, Diagnostics) {
	file, list := config.Parse(path, data)
	diags := fromList(sorted(list))
	if file == nil {
		return nil, diags
	}
	out := &ConfigFile{Rules: make([]Rule, len(file.Rules))}
	for i, rule := range file.Rules {
		lifetime := rule.Lifetime.String()
		if rule.Auto {
			lifetime = "auto"
		}
		out.Rules[i] = Rule{
			Structs: rule.Structs, Funcs: rule.Funcs, Packages: rule.Packages,
			Lifetime: lifetime, Position: position(rule.Pos),
		}
	}
	return out, diags
}

// FindConfig returns the absolute path of the newman.yaml that Run would
// use for dir, or an empty path if none applies. It searches dir and its
// parents up to the Go module root, the first one with a go.mod; without
// one, up to the root of the file system. An empty dir means the current
// directory.
func FindConfig(dir string) (string, error) {
	return config.Find(orDot(dir))
}
