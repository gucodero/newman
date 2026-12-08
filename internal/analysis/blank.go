package analysis

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/tools/go/packages"
)

// blankGenerated returns the overlay of cfg with the files that newman
// generated in the packages of the patterns, and in the packages of their
// main module that they import, replaced by their package clause: newman
// regenerates them, so a stale one must not take part. Generated files of
// other modules stay. With a target, only the target graph and scanned
// constructor files are blanked. This lists packages without type-checking.
func blankGenerated(cfg Config, tags string, patterns []string) (map[string][]byte, error) {
	overlay := maps.Clone(cfg.Overlay)
	if overlay == nil {
		overlay = make(map[string][]byte)
	}
	names := map[string]bool{"newman_gen.go": true, StructsFilename: true}
	if cfg.Output != "" {
		names[filepath.Base(cfg.Output)] = true
	}
	pkgs, err := packages.Load(&packages.Config{
		Context:    cfg.Context,
		Mode:       packages.NeedName | packages.NeedFiles | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:        cfg.Dir,
		BuildFlags: []string{tags},
		Overlay:    cfg.Overlay,
	}, patterns...)
	if err != nil {
		return nil, fmt.Errorf("newman: loading packages: %w", err)
	}
	roots := make(map[*packages.Package]bool)
	for _, p := range pkgs {
		roots[p] = true
	}
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		if !roots[p] && (p.Module == nil || !p.Module.Main) {
			return
		}
		for _, f := range slices.Concat(p.GoFiles, p.IgnoredFiles) {
			name := filepath.Base(f)
			if !names[name] {
				continue
			}
			// With a target, preserve other graphs and constructors that
			// this run will not regenerate.
			if cfg.TargetPackage != "" && p.PkgPath != cfg.TargetPackage &&
				(name != StructsFilename || !roots[p]) {
				continue
			}
			src, ok := cfg.Overlay[f]
			if !ok {
				src, _ = os.ReadFile(f)
			}
			if IsGenerated(src) {
				overlay[f] = fmt.Appendf(nil, "package %s\n", p.Name)
			}
		}
	})
	return overlay, nil
}

// IsGenerated reports whether src is a file that newman generated, which it
// may then overwrite, remove or leave out while loading.
func IsGenerated(src []byte) bool { return bytes.HasPrefix(src, []byte(Header+"\n")) }
