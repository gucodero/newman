// Command newman generates dependency-injection code for Go programs that
// follow the newman naming conventions.
//
// Usage:
//
//	newman [flags] [packages]
//
// It scans the packages (default ".") for constructors named
// New<Name>Factory, New<Name>Singleton and New<Name>Scoped, their //newman:
// directives (named, inject, eager, bind, arg), a NewmanApplication function
// and a NewmanScope declaration, validates the dependency graph and writes
// newman_gen.go next to NewmanApplication. Problems are reported
// compiler-style and make the command exit with status 1. The README
// describes the conventions in full.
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
//	-check      write nothing; exit with status 1 if the generated file is
//	            missing or differs from what newman would write (for CI)
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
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
	check := fs.Bool("check", false, "write nothing; exit with status 1 if the generated file is missing or out of date")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: newman [flags] [packages]\n\nflags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *check && *dryRun {
		fmt.Fprintln(stderr, "newman: -check and -dry-run cannot be used together")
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
		if err := writeDOT(res, *dot); err != nil {
			fmt.Fprintln(stderr, "newman: writing DOT graph:", err)
			return 1
		}
	}

	rel, err := filepath.Rel(cwd, res.Path)
	if err != nil {
		rel = res.Path
	}
	switch {
	case *dryRun:
		_, _ = stdout.Write(res.Source)
		return 0
	case *check:
		return checkUpToDate(res, rel, stderr)
	}
	if err := res.Write(); err != nil {
		fmt.Fprintln(stderr, "newman:", err)
		return 1
	}
	fmt.Fprintf(stderr, "newman: wrote %s (%d modules)\n", rel, len(res.Graph.Order))
	return 0
}

// writeDOT writes the dependency graph to path in Graphviz DOT format.
func writeDOT(res *generator.Result, path string) error {
	var buf bytes.Buffer
	if err := res.Graph.WriteDOT(&buf); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// checkUpToDate implements -check: it returns the exit status, 0 if the
// generated file, shown as rel, holds what newman would write.
func checkUpToDate(res *generator.Result, rel string, stderr io.Writer) int {
	current, err := os.ReadFile(res.Path)
	switch {
	case errors.Is(err, iofs.ErrNotExist):
		fmt.Fprintf(stderr, "newman: %s does not exist; run go generate\n", rel)
		return 1
	case err != nil:
		fmt.Fprintln(stderr, "newman:", err)
		return 1
	case !bytes.Equal(current, res.Source):
		fmt.Fprintf(stderr, "newman: %s is out of date; run go generate\n", rel)
		return 1
	}
	fmt.Fprintf(stderr, "newman: %s is up to date (%d modules)\n", rel, len(res.Graph.Order))
	return 0
}
