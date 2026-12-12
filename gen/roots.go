package gen

import (
	"strings"

	"github.com/keltam-labs/newman/internal/depgraph"
)

// ModuleKey identifies a module by its fully qualified Go type and Newman identifier.
type ModuleKey = depgraph.ModuleKey

// NamedTypeKey returns the key for a named Go type or a pointer to it.
// typeName is the name with an optional leading "*", and name is the
// Newman identifier, or empty for the default module.
func NamedTypeKey(importPath, typeName, name string) ModuleKey {
	pointer := ""
	if elem, ok := strings.CutPrefix(typeName, "*"); ok {
		pointer, typeName = "*", elem
	}
	return ModuleKey{Type: pointer + importPath + "." + typeName, Name: name}
}
