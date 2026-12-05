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
//	-json       print the outcome as JSON on stdout instead of text on stderr
//	-inspect    like -json, and also describe the program: its modules, how
//	            they depend on each other and how generated code reaches them
//	-explain NM401
//	            print the documentation of a diagnostic code and exit
//
// Every diagnostic ends with a stable code, like (NM401); doc/diagnostics.md
// documents them all.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	iofs "io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/gucodero/newman/internal/diag"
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
	asJSON := fs.Bool("json", false, "print the outcome as JSON on stdout instead of text on stderr")
	inspect := fs.Bool("inspect", false, "like -json, and also describe the modules of the program")
	explain := fs.String("explain", "", "print the documentation of a diagnostic code, such as NM401, and exit")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "usage: newman [flags] [packages]\n\nflags:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *explain != "" {
		return explainCode(*explain, stdout, stderr)
	}
	if *check && *dryRun {
		fmt.Fprintln(stderr, "newman: -check and -dry-run cannot be used together")
		return 2
	}
	if *inspect {
		*asJSON = true
	}
	if *asJSON && *dryRun {
		fmt.Fprintln(stderr, "newman: -json and -inspect cannot be used with -dry-run: they all write to stdout")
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
	o := generate(cfg, *dot, *dryRun, *check, stdout)
	if *inspect && o.res != nil {
		o.program = o.res.Describe()
	}
	if *asJSON {
		o.writeJSON(stdout)
	} else {
		o.writeText(stderr, cwd)
	}
	return o.status
}

// outcome is what a run did, written as text or as JSON.
type outcome struct {
	status int // exit status
	diags  diag.List
	err    string // a failure that is not a diagnostic, without "newman: "
	// path and modules describe the generated file, when there is one.
	path    string
	modules int
	file    fileStatus
	res     *generator.Result // nil when generation failed
	program *generator.Program
}

// fileStatus is what happened to the generated file.
type fileStatus string

const (
	fileNone      fileStatus = ""
	fileWritten   fileStatus = "written"
	filePrinted   fileStatus = "printed" // -dry-run
	fileUpToDate  fileStatus = "up-to-date"
	fileOutOfDate fileStatus = "out-of-date"
	fileMissing   fileStatus = "missing"
)

// generate runs the generator and does what the flags ask with the result.
func generate(cfg generator.Config, dot string, dryRun, check bool, stdout io.Writer) *outcome {
	o := &outcome{}
	res, err := generator.Run(cfg)
	if err != nil {
		if diags, ok := generator.AsDiagnostics(err); ok {
			o.diags = diags
		} else {
			o.err = strings.TrimPrefix(err.Error(), "newman: ")
		}
		o.status = 1
		return o
	}
	o.res, o.diags, o.path, o.modules = res, res.Warnings, res.Path, len(res.Graph.Order)
	if dot != "" {
		if err := writeDOT(res, dot); err != nil {
			o.err, o.status = "writing DOT graph: "+err.Error(), 1
			return o
		}
	}
	switch {
	case dryRun:
		_, _ = stdout.Write(res.Source)
		o.file = filePrinted
	case check:
		o.checkUpToDate(res)
	default:
		if err := res.Write(); err != nil {
			o.err, o.status = err.Error(), 1
			return o
		}
		o.file = fileWritten
	}
	return o
}

// writeDOT writes the dependency graph to path in Graphviz DOT format.
func writeDOT(res *generator.Result, path string) error {
	var buf bytes.Buffer
	if err := res.Graph.WriteDOT(&buf); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// checkUpToDate implements -check: the generated file must hold what newman
// would write.
func (o *outcome) checkUpToDate(res *generator.Result) {
	current, err := os.ReadFile(res.Path)
	switch {
	case errors.Is(err, iofs.ErrNotExist):
		o.file, o.status = fileMissing, 1
	case err != nil:
		o.err, o.status = err.Error(), 1
	case !bytes.Equal(current, res.Source):
		o.file, o.status = fileOutOfDate, 1
	default:
		o.file = fileUpToDate
	}
}

// writeText writes the outcome for people, compiler-style, with paths
// relative to cwd.
func (o *outcome) writeText(w io.Writer, cwd string) {
	if len(o.diags) > 0 {
		fmt.Fprintln(w, o.diags.Format(cwd))
	}
	if o.err != "" {
		fmt.Fprintln(w, "newman:", o.err)
	}
	rel, err := filepath.Rel(cwd, o.path)
	if err != nil {
		rel = o.path
	}
	switch o.file {
	case fileWritten:
		fmt.Fprintf(w, "newman: wrote %s (%d modules)\n", rel, o.modules)
	case fileUpToDate:
		fmt.Fprintf(w, "newman: %s is up to date (%d modules)\n", rel, o.modules)
	case fileOutOfDate:
		fmt.Fprintf(w, "newman: %s is out of date; run go generate\n", rel)
	case fileMissing:
		fmt.Fprintf(w, "newman: %s does not exist; run go generate\n", rel)
	}
}

// jsonVersion is the version of the JSON format: a change that could break
// a reader increments it.
const jsonVersion = 1

type jsonOutcome struct {
	Version     int              `json:"version"`
	OK          bool             `json:"ok"`
	Error       string           `json:"error,omitempty"`
	Diagnostics []jsonDiagnostic `json:"diagnostics"`
	Output      *jsonOutput      `json:"output,omitempty"`
	// Program is there with -inspect, when generation succeeds.
	Program *generator.Program `json:"program,omitempty"`
}

type jsonDiagnostic struct {
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Severity string   `json:"severity"`
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Details  []string `json:"details,omitempty"`
	Doc      string   `json:"doc"`
}

type jsonOutput struct {
	File    string     `json:"file"`
	Status  fileStatus `json:"status"`
	Modules int        `json:"modules"`
}

// writeJSON writes the outcome for programs: absolute paths, and every
// diagnostic with its code and the address of its documentation.
func (o *outcome) writeJSON(w io.Writer) {
	j := jsonOutcome{Version: jsonVersion, OK: o.status == 0, Error: o.err, Diagnostics: []jsonDiagnostic{}, Program: o.program}
	for _, d := range o.diags {
		info, _ := diag.Explain(d.Code)
		j.Diagnostics = append(j.Diagnostics, jsonDiagnostic{
			File: d.Pos.Filename, Line: d.Pos.Line, Column: d.Pos.Column,
			Severity: d.Severity.String(), Code: string(d.Code), Message: d.Message, Details: d.Details,
			Doc: info.URL(),
		})
	}
	if o.file != fileNone {
		j.Output = &jsonOutput{File: o.path, Status: o.file, Modules: o.modules}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	_ = enc.Encode(j)
}

// explainCode implements -explain.
func explainCode(code string, stdout, stderr io.Writer) int {
	info, ok := diag.Explain(diag.Code(strings.ToUpper(code)))
	if !ok {
		fmt.Fprintf(stderr, "newman: unknown diagnostic code %s; the codes are listed in %s\n", code, diag.DocURL)
		return 2
	}
	fmt.Fprintf(stdout, "%s (%s): %s\n\n%s\n\n%s\n", info.Code, info.Severity, info.Title, strings.TrimSpace(info.Text), info.URL())
	return 0
}
