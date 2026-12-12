package analysis

import (
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keltam-labs/newman/internal/diag"
)

func TestReportCompilerOutput(t *testing.T) {
	tests := []struct {
		name string
		msg  string
		// want are the diagnostics, formatted like the compiler does, with
		// the code of compile errors.
		want []string
	}{
		{
			name: "generated identifier filtered",
			msg:  "# pkg\nf.go:3:5: undefined: runApp\nf.go:4:1: something else",
			want: []string{"f.go:4:1: newman: something else (NM001)"},
		},
		{
			name: "qualified generated identifier filtered",
			msg:  "# pkg\nf.go:1:1: undefined: pkg.newmanContainer",
		},
		{
			name: "other undefined identifier kept",
			msg:  "# pkg\nf.go:2:3: undefined: other",
			want: []string{"f.go:2:3: newman: undefined: other (NM001)"},
		},
		{
			name: "line without separator",
			msg:  "# pkg\nlink failed",
			want: []string{"newman: link failed (NM001)"},
		},
		{
			name: "position without column",
			msg:  "# pkg\nf.go:9: too many errors",
			want: []string{"f.go:9: newman: too many errors (NM001)"},
		},
		{
			name: "message split at the first separator",
			msg:  "# pkg\nf.go:7:2: cannot use x: wrong type",
			want: []string{"f.go:7:2: newman: cannot use x: wrong type (NM001)"},
		},
		{
			name: "headers and blank lines skipped",
			msg:  "# pkg\n\nf.go:1:1: first\n# pkg [pkg.test]\ng.go:2:2: undefined: newmanScope\ng.go:3:3: second\n",
			want: []string{"f.go:1:1: newman: first (NM001)", "g.go:3:3: newman: second (NM001)"},
		},
		{
			name: "only a header",
			msg:  "# pkg",
		},
		{
			name: "empty",
			msg:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var diags diag.List
			reportCompilerOutput(tt.msg, nil, &diags)
			var got []string
			for _, d := range diags {
				if d.Severity != diag.Error {
					t.Errorf("%s: severity %d, want an error", d, d.Severity)
				}
				got = append(got, d.String())
			}
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") || len(got) != len(tt.want) {
				t.Errorf("got %d diagnostics:\n%s\nwant %d:\n%s",
					len(got), strings.Join(got, "\n"), len(tt.want), strings.Join(tt.want, "\n"))
			}
		})
	}

	t.Run("position and text", func(t *testing.T) {
		var diags diag.List
		reportCompilerOutput("# pkg\nf.go:3:5: undefined: runApp\nf.go:4:1: something else", nil, &diags)
		if len(diags) != 1 {
			t.Fatalf("got %d diagnostics, want 1:\n%s", len(diags), diags)
		}
		if want := (token.Position{Filename: "f.go", Line: 4, Column: 1}); diags[0].Pos != want {
			t.Errorf("position %+v, want %+v", diags[0].Pos, want)
		}
		if diags[0].Message != "something else" {
			t.Errorf("message %q, want %q", diags[0].Message, "something else")
		}
	})

	t.Run("appends", func(t *testing.T) {
		var diags diag.List
		diags.Report(diag.CompileError, token.Position{}, "earlier")
		reportCompilerOutput("# pkg\nf.go:4:1: later", nil, &diags)
		if len(diags) != 2 || diags[0].Message != "earlier" || diags[1].Message != "later" {
			t.Errorf("got:\n%s", diags)
		}
	})
}

// TestParsePosStopsAtNonNumeric complements TestParsePos: only the trailing
// numeric parts are a line and a column.
func TestParsePosStopsAtNonNumeric(t *testing.T) {
	tests := map[string]token.Position{
		"a.go:x:3":   {Filename: "a.go:x", Line: 3},
		"a.go:x":     {Filename: "a.go:x"},
		"a.go:1:2:3": {Filename: "a.go:1", Line: 2, Column: 3},
		"7":          {Filename: "7"},
	}
	for in, want := range tests {
		if got := ParsePos(in); got != want {
			t.Errorf("ParsePos(%q) = %+v, want %+v", in, got, want)
		}
	}
}

// TestLoadReportsBrokenImport loads a valid main package that imports one
// with a type error: the error of the imported package, which is not among
// the roots, must be reported once and at its own position.
func TestLoadReportsBrokenImport(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("brokenimport"), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	if prog != nil {
		t.Error("Load returned a program for code that does not compile")
	}
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1:\n%s", len(diags), diags)
	}
	d := diags[0]
	if d.Code != diag.CompileError {
		t.Errorf("code %s, want %s", d.Code, diag.CompileError)
	}
	if file := filepath.ToSlash(d.Pos.Filename); !strings.HasSuffix(file, "/testdata/brokenimport/broken/broken.go") {
		t.Errorf("reported in %s, want broken/broken.go", file)
	}
	if d.Pos.Line != 7 || d.Pos.Column != 17 {
		t.Errorf("reported at %d:%d, want 7:17", d.Pos.Line, d.Pos.Column)
	}
	const want = `cannot use "s" (untyped string constant) as int value in variable declaration`
	if d.Message != want {
		t.Errorf("message %q, want %q", d.Message, want)
	}
}

// TestLoadReportsUnmatchedDirectory covers a pattern that names a directory
// which does not exist: the go command reports it itself, unlike a pattern
// that matches nothing (TestLoadNoPackages).
func TestLoadReportsUnmatchedDirectory(t *testing.T) {
	prog, diags, err := Load(Config{Dir: fixture("ok"), Patterns: []string{"./nothing/..."}})
	if err != nil {
		t.Fatal(err)
	}
	if prog != nil {
		t.Error("Load returned a program")
	}
	if len(diags) != 1 || !diags.HasErrors() {
		t.Fatalf("got %d diagnostics, want 1 error:\n%s", len(diags), diags)
	}
	if msg := diags[0].Message; !strings.HasPrefix(msg, "pattern ./nothing/...: ") {
		t.Errorf("message %q, want it to name the pattern ./nothing/...", msg)
	}
}
