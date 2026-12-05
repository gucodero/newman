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
	if *check && *dot != "" {
		fmt.Fprintln(stderr, "newman: -check writes nothing, so it cannot be used with -dot")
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
	for t := range strings.SplitSeq(*tags, ",") {
		if t = strings.TrimSpace(t); t != "" {
			cfg.Tags = append(cfg.Tags, t)
		}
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
	// files are the other generated files: the constructors of struct
	// modules.
	files   []fileOutcome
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
	// For a file that newman no longer generates:
	fileRemoved fileStatus = "removed"
	fileStale   fileStatus = "stale" // -check: it still exists
)

// fileOutcome is what happened to one of the other generated files.
type fileOutcome struct {
	path   string
	status fileStatus
}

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
		for _, f := range res.Files {
			if f.Source != nil {
				fmt.Fprintf(stdout, "\n// newman: %s\n\n", f.Path)
				_, _ = stdout.Write(f.Source)
				o.files = append(o.files, fileOutcome{f.Path, filePrinted})
			}
		}
	case check:
		o.file = o.checkFile(res.Path, res.Source)
		for _, f := range res.Files {
			if st := o.checkFile(f.Path, f.Source); st != fileUpToDate {
				o.files = append(o.files, fileOutcome{f.Path, st})
			}
		}
	default:
		if err := res.Write(); err != nil {
			o.err, o.status = err.Error(), 1
			return o
		}
		o.file = fileWritten
		for _, f := range res.Files {
			st := fileWritten
			if f.Source == nil {
				st = fileRemoved
			}
			o.files = append(o.files, fileOutcome{f.Path, st})
		}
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

// checkFile implements -check for one file: it must hold what newman would
// write, or not exist when want is nil.
func (o *outcome) checkFile(path string, want []byte) fileStatus {
	current, err := os.ReadFile(path)
	switch {
	case want == nil && errors.Is(err, iofs.ErrNotExist):
		return fileUpToDate
	case want == nil && err == nil:
		o.status = 1
		return fileStale
	case errors.Is(err, iofs.ErrNotExist):
		o.status = 1
		return fileMissing
	case err != nil:
		o.err, o.status = err.Error(), 1
		return fileNone
	case !bytes.Equal(current, want):
		o.status = 1
		return fileOutOfDate
	}
	return fileUpToDate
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
	for _, f := range o.files {
		rel, err := filepath.Rel(cwd, f.path)
		if err != nil {
			rel = f.path
		}
		switch f.status {
		case fileWritten:
			fmt.Fprintf(w, "newman: wrote %s\n", rel)
		case fileRemoved:
			fmt.Fprintf(w, "newman: removed %s, which has no struct modules now\n", rel)
		case fileOutOfDate:
			fmt.Fprintf(w, "newman: %s is out of date; run go generate\n", rel)
		case fileMissing:
			fmt.Fprintf(w, "newman: %s does not exist; run go generate\n", rel)
		case fileStale:
			fmt.Fprintf(w, "newman: %s is no longer generated; run go generate to remove it\n", rel)
		}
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
	// Files are the other generated files whose status is not up-to-date.
	Files []jsonFile `json:"files,omitempty"`
}

type jsonFile struct {
	File   string     `json:"file"`
	Status fileStatus `json:"status"`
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
		for _, f := range o.files {
			j.Output.Files = append(j.Output.Files, jsonFile{File: f.path, Status: f.status})
		}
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
