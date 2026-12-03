package diag

import (
	"go/token"
	"path/filepath"
	"testing"
)

func TestFormatAndSort(t *testing.T) {
	base := filepath.FromSlash("/work/app")
	var l List
	l.Warnf(token.Position{Filename: filepath.Join(base, "b.go"), Line: 2, Column: 1}, "careful")
	d := l.Errorf(token.Position{Filename: filepath.Join(base, "a.go"), Line: 9, Column: 3}, "broken %d", 1)
	d.Details = []string{"see " + filepath.Join(base, "c.go") + ":1:1"}
	l.Errorf(token.Position{}, "global")
	l.Errorf(token.Position{Filename: filepath.Join(base, "a.go"), Line: 1, Column: 5}, "first")

	if !l.HasErrors() || len(l.Errors()) != 3 || len(l.Warnings()) != 1 {
		t.Fatalf("counts: errors=%d warnings=%d", len(l.Errors()), len(l.Warnings()))
	}
	l.Sort()
	want := "a.go:1:5: newman: first\n" +
		"a.go:9:3: newman: broken 1\n\tsee c.go:1:1\n" +
		"b.go:2:1: newman: warning: careful\n" +
		"newman: global"
	if got := l.Format(base); got != filepath.FromSlash(want) {
		t.Errorf("Format =\n%s\nwant\n%s", got, want)
	}
	if l.Warnings().HasErrors() {
		t.Error("warnings only list must not have errors")
	}
}
