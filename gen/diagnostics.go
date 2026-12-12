package gen

import (
	"bytes"
	"errors"
	"go/token"
	"io/fs"
	"os"

	"github.com/keltam-labs/newman/internal/diag"
)

// Diagnostic is a problem in the code, with a stable code such as NM401
// that `newman -explain` documents. Its JSON form is the one of `newman
// -json`, which tagman shares, so that a tool that runs both reads them
// alike.
type Diagnostic struct {
	// File is an absolute path for Run and the supplied path for ParseConfig.
	// File, Line and Column are empty when the problem has no position.
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	Severity string   `json:"severity"` // "error" or "warning"
	Code     string   `json:"code"`
	Message  string   `json:"message"`
	Details  []string `json:"details,omitempty"`
	// Doc is the address of the documentation of Code.
	Doc string `json:"doc"`
}

// IsError reports whether d stops generation.
func (d Diagnostic) IsError() bool { return d.Severity == "error" }

// String formats d as the Go compiler does, with the code at the end of the
// first line.
func (d Diagnostic) String() string { return toList(Diagnostics{d}).Format("") }

// Diagnostics are the diagnostics of a run.
type Diagnostics []Diagnostic

// HasErrors reports whether one of ds stops generation.
func (ds Diagnostics) HasErrors() bool {
	for _, d := range ds {
		if d.IsError() {
			return true
		}
	}
	return false
}

// Format formats ds one after another, as String does, with the paths under
// dir relative to it.
func (ds Diagnostics) Format(dir string) string { return toList(ds).Format(dir) }

func fromList(l diag.List) Diagnostics {
	out := make(Diagnostics, len(l))
	for i, d := range l {
		info, _ := diag.Explain(d.Code)
		out[i] = Diagnostic{
			File: d.Pos.Filename, Line: d.Pos.Line, Column: d.Pos.Column,
			Severity: d.Severity.String(), Code: string(d.Code), Message: d.Message, Details: d.Details, Doc: info.URL(),
		}
	}
	return out
}

func toList(ds Diagnostics) diag.List {
	out := make(diag.List, len(ds))
	for i, d := range ds {
		sev := diag.Error
		if !d.IsError() {
			sev = diag.Warning
		}
		out[i] = diag.Diagnostic{
			Pos:      token.Position{Filename: d.File, Line: d.Line, Column: d.Column},
			Severity: sev, Code: diag.Code(d.Code), Message: d.Message, Details: d.Details,
		}
	}
	return out
}

// Status is what Check finds for a file.
type Status string

const (
	UpToDate  Status = "up-to-date"
	OutOfDate Status = "out-of-date"
	Missing   Status = "missing"
	Stale     Status = "stale" // no longer generated, and it still exists
)

// FileStatus is the status of a generated file.
type FileStatus struct {
	Path   string
	Status Status
}

// Check compares the files of r with those on disk, without writing: the
// status of newman_gen.go first, and then of the other files that are not
// up to date.
func (r *Result) Check() ([]FileStatus, error) {
	if !r.OK() {
		return nil, errNotGenerated
	}
	main, err := status(r.Path, r.Source)
	if err != nil {
		return nil, err
	}
	out := []FileStatus{{r.Path, main}}
	for _, f := range r.Files {
		st, err := status(f.Path, f.Source)
		if err != nil {
			return nil, err
		}
		if st != UpToDate {
			out = append(out, FileStatus{f.Path, st})
		}
	}
	return out, nil
}

func status(path string, want []byte) (Status, error) {
	current, err := os.ReadFile(path)
	switch {
	case want == nil && errors.Is(err, fs.ErrNotExist):
		return UpToDate, nil
	case want == nil && err == nil:
		return Stale, nil
	case errors.Is(err, fs.ErrNotExist):
		return Missing, nil
	case err != nil:
		return "", err
	case !bytes.Equal(current, want):
		return OutOfDate, nil
	}
	return UpToDate, nil
}
