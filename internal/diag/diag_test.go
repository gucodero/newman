package diag

import (
	"flag"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite doc/diagnostics.md")

func TestFormatAndSort(t *testing.T) {
	base := filepath.FromSlash("/work/app")
	var l List
	l.Report(EmptyCollection, token.Position{Filename: filepath.Join(base, "b.go"), Line: 2, Column: 1}, "careful")
	d := l.Report(NoProvider, token.Position{Filename: filepath.Join(base, "a.go"), Line: 9, Column: 3}, "broken %d", 1)
	d.Details = []string{"see " + filepath.Join(base, "c.go") + ":1:1"}
	l.Report(NoPackages, token.Position{}, "global")
	l.Report(Cycle, token.Position{Filename: filepath.Join(base, "a.go"), Line: 1, Column: 5}, "first")

	if !l.HasErrors() || len(l.Errors()) != 3 || len(l.Warnings()) != 1 {
		t.Fatalf("counts: errors=%d warnings=%d", len(l.Errors()), len(l.Warnings()))
	}
	l.Sort()
	want := "a.go:1:5: newman: first (NM405)\n" +
		"a.go:9:3: newman: broken 1 (NM401)\n\tsee c.go:1:1\n" +
		"b.go:2:1: newman: warning: careful (NM408)\n" +
		"newman: global (NM002)"
	if got := l.Format(base); got != filepath.FromSlash(want) {
		t.Errorf("Format =\n%s\nwant\n%s", got, want)
	}
	if l.Warnings().HasErrors() {
		t.Error("warnings only list must not have errors")
	}
}

func TestReportUnregisteredPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("Report with an unregistered code did not panic")
		}
	}()
	var l List
	l.Report("NM999", token.Position{}, "x")
}

// TestCodes checks the registry: codes well formed, in order, unique, with a
// title and a text, and the constants of codes.go all registered.
func TestCodes(t *testing.T) {
	format := regexp.MustCompile(`^NM\d{3}$`)
	seen := make(map[Code]bool)
	var prev Code
	for _, i := range Codes() {
		switch {
		case !format.MatchString(string(i.Code)):
			t.Errorf("%s: malformed code", i.Code)
		case seen[i.Code]:
			t.Errorf("%s: registered twice", i.Code)
		case i.Code < prev:
			t.Errorf("%s: comes after %s", i.Code, prev)
		case i.Title == "" || strings.TrimSpace(i.Text) == "":
			t.Errorf("%s: no title or text", i.Code)
		case strings.HasSuffix(i.Title, "."):
			t.Errorf("%s: title ends with a period", i.Code)
		}
		seen[i.Code], prev = true, i.Code
	}
	src, err := os.ReadFile("codes.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`Code = "(NM\d+)"`).FindAllStringSubmatch(string(src), -1) {
		if !seen[Code(m[1])] {
			t.Errorf("%s: declared but not registered", m[1])
		}
	}
}

// TestDoc checks that doc/diagnostics.md is the output of Markdown.
func TestDoc(t *testing.T) {
	path := filepath.Join("..", "..", "doc", "diagnostics.md")
	if *update {
		if err := os.WriteFile(path, []byte(Markdown()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != Markdown() {
		t.Errorf("%s is out of date; run go test ./internal/diag -update", path)
	}
}

// TestEveryCodeIsTested checks that some test of the repository produces
// each code: a golden file shows it, or a test names its constant. Only
// Internal, for states that should not happen, needs no test.
func TestEveryCodeIsTested(t *testing.T) {
	src, err := os.ReadFile("codes.go")
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Code)
	for _, m := range regexp.MustCompile(`(\w+)\s+Code = "(NM\d+)"`).FindAllStringSubmatch(string(src), -1) {
		byName[m[1]] = Code(m[2])
	}
	tested := map[Code]bool{Internal: true}
	literal := regexp.MustCompile(`\((NM\d{3})\)`)
	constant := regexp.MustCompile(`diag\.(\w+)`)
	root := filepath.Join("..", "..")
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".golden") && !strings.HasSuffix(name, "_test.go") || path == "diag_test.go" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range literal.FindAllStringSubmatch(string(b), -1) {
			tested[Code(m[1])] = true
		}
		for _, m := range constant.FindAllStringSubmatch(string(b), -1) {
			if c, ok := byName[m[1]]; ok {
				tested[c] = true
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Retired codes stay documented, but nothing reports them.
	retired := map[Code]bool{EagerWithoutApp: true}
	for _, i := range Codes() {
		if !tested[i.Code] && !retired[i.Code] {
			t.Errorf("%s (%s): no test produces it", i.Code, i.Title)
		}
	}
}
