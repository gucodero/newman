package codegen

import (
	"bytes"
	"fmt"
	"go/format"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/packages"

	"github.com/gucodero/newman/internal/analysis"
	"github.com/gucodero/newman/internal/depgraph"
)

// StructFile is the source of analysis.StructsFilename for a package: the
// constructors of its struct modules.
type StructFile struct {
	Package *packages.Package
	Source  []byte
}

// Structs renders the constructors of the struct modules of g, one file per
// package, sorted by import path.
func Structs(g *depgraph.Graph) ([]StructFile, error) {
	byPkg := make(map[*packages.Package][]*analysis.Provider)
	for _, p := range g.Order {
		if p.Struct != nil && p.Bound == nil {
			byPkg[p.Package] = append(byPkg[p.Package], p)
		}
	}
	var out []StructFile
	for pkg, mods := range byPkg {
		slices.SortFunc(mods, func(a, b *analysis.Provider) int { return strings.Compare(a.Struct.Name(), b.Struct.Name()) })
		src, err := structFile(pkg, mods)
		if err != nil {
			return nil, err
		}
		out = append(out, StructFile{Package: pkg, Source: src})
	}
	slices.SortFunc(out, func(a, b StructFile) int { return strings.Compare(a.Package.PkgPath, b.Package.PkgPath) })
	return out, nil
}

func structFile(pkg *packages.Package, mods []*analysis.Provider) ([]byte, error) {
	imports := newImportSet(pkg.Types)
	typ := func(t types.Type) string { return types.TypeString(t, imports.qualifier) }
	var body bytes.Buffer
	for _, p := range mods {
		sig := p.Func.Type().(*types.Signature)
		name, ctor := p.Struct.Name(), p.Func.Name()
		var params, fields []string
		taken := map[string]bool{name: true} // the body refers to the type
		for v := range sig.Params().Variables() {
			taken[v.Name()] = true
		}
		for v := range sig.Params().Variables() {
			// A parameter named like the struct, as an embedded field of a
			// type with the same name, would hide the type in the body.
			param := v.Name()
			if param == name {
				base := lowerCamel(param)
				param = base
				for i := 2; taken[param]; i++ {
					param = fmt.Sprintf("%s%d", base, i)
				}
				taken[param] = true
			}
			params = append(params, param+" "+typ(v.Type()))
			fields = append(fields, v.Name()+": "+param)
		}
		// The value under construction, in a local that no parameter hides.
		local := "v"
		for i := 2; taken[local]; i++ {
			local = fmt.Sprintf("v%d", i)
		}
		result := "*" + name
		if p.Init == analysis.InitReturned {
			result = "(*" + name + ", error)"
		}
		fmt.Fprintf(&body, "// %s returns a new %s with its fields set. newman generates it\n", ctor, name)
		switch p.Init {
		case analysis.InitNone:
			fmt.Fprintf(&body, "// for the struct module %s.\n", name)
		case analysis.InitPlain:
			fmt.Fprintf(&body, "// for the struct module %s, and it calls Init before returning it.\n", name)
		case analysis.InitReturned:
			fmt.Fprintf(&body, "// for the struct module %s, and it returns the error of Init.\n", name)
		}
		fmt.Fprintf(&body, "func %s(%s) %s {\n", ctor, strings.Join(params, ", "), result)
		lit := fmt.Sprintf("&%s{%s}", name, strings.Join(fields, ", "))
		switch p.Init {
		case analysis.InitNone:
			fmt.Fprintf(&body, "return %s\n", lit)
		case analysis.InitPlain:
			fmt.Fprintf(&body, "%s := %s\n%s.Init()\nreturn %s\n", local, lit, local, local)
		case analysis.InitReturned:
			fmt.Fprintf(&body, "%s := %s\nif err := %s.Init(); err != nil {\nreturn nil, err\n}\nreturn %s, nil\n", local, lit, local, local)
		}
		body.WriteString("}\n\n")
	}

	var src bytes.Buffer
	src.WriteString(header + "\n\n")
	fmt.Fprintf(&src, "//go:build !%s\n\n", analysis.BuildTag)
	fmt.Fprintf(&src, "package %s\n\n", pkg.Types.Name())
	if len(imports.byPath) > 0 {
		imports.write(&src)
	}
	src.Write(body.Bytes())
	formatted, err := format.Source(src.Bytes())
	if err != nil {
		return src.Bytes(), fmt.Errorf("newman: formatting generated code: %w", err)
	}
	return formatted, nil
}

// IsGenerated reports whether src is a file that newman generated, which it
// may then overwrite or remove.
func IsGenerated(src []byte) bool { return bytes.HasPrefix(src, []byte(header+"\n")) }
