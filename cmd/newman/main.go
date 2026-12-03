// Command newman generates dependency-injection code for Go programs that
// follow the newman naming conventions.
//
// Usage:
//
//	newman [flags] [packages]
//
// It scans the packages (default ".") for constructors named
// New<Name>Factory and New<Name>Singleton and for a NewmanApplication
// function, validates the dependency graph and writes newman_gen.go next to
// NewmanApplication. Problems are reported compiler-style and make the
// command exit with status 1.
//
// The usual way to run it is a go:generate directive in the main package:
//
//	//go:generate go run github.com/gucodero/newman/cmd/newman ./...
//
// Flags:
//
//	-out file   output file (default: newman_gen.go next to NewmanApplication)
//	-tags list  comma-separated extra build tags used while loading
//	-dot file   also write the dependency graph in Graphviz DOT format
//	-dry-run    print the generated code to stdout instead of writing it
package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/gucodero/newman/internal/generator"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("newman", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "output file (default: "+generator.DefaultFilename+" next to NewmanApplication)")
	tags := fs.String("tags", "", "comma-separated extra build tags")
	dot := fs.String("dot", "", "write the dependency graph in Graphviz DOT format to this file")
	dryRun := fs.Bool("dry-run", false, "print the generated code instead of writing it")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: newman [flags] [packages]\n\nflags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(stderr, "newman:", err)
		return 1
	}
	cfg := generator.Config{Dir: cwd, Patterns: fs.Args(), Output: *out}
	if *tags != "" {
		cfg.Tags = strings.Split(*tags, ",")
	}

	res, err := generator.Run(cfg)
	if err != nil {
		if diags, ok := generator.AsDiagnostics(err); ok {
			fmt.Fprintln(stderr, diags.Format(cwd))
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintln(stderr, res.Warnings.Format(cwd))
	}

	if *dot != "" {
		var buf bytes.Buffer
		if err := res.Graph.WriteDOT(&buf); err == nil {
			err = os.WriteFile(*dot, buf.Bytes(), 0o644)
		}
		if err != nil {
			fmt.Fprintln(stderr, "newman: writing DOT graph:", err)
			return 1
		}
	}

	if *dryRun {
		_, _ = stdout.Write(res.Source)
		return 0
	}
	if err := res.Write(); err != nil {
		fmt.Fprintln(stderr, "newman:", err)
		return 1
	}
	rel, err := filepath.Rel(cwd, res.Path)
	if err != nil {
		rel = res.Path
	}
	fmt.Fprintf(stderr, "newman: wrote %s (%d modules)\n", rel, len(res.Graph.Order))
	return 0
}
