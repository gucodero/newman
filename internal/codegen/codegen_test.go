package codegen

import (
	"bytes"
	"go/types"
	"strings"
	"testing"
)

func TestLowerCamel(t *testing.T) {
	for in, want := range map[string]string{
		"UserRepositorySingleton": "userRepositorySingleton",
		"HTTPServerFactory":       "httpServerFactory",
		"DBSingleton":             "dbSingleton",
		"IOFactory":               "ioFactory",
		"already":                 "already",
		"_privateFactory":         "_privateFactory",
	} {
		if got := lowerCamel(in); got != want {
			t.Errorf("lowerCamel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsLocalParam(t *testing.T) {
	for in, want := range map[string]bool{
		"p0": true, "p12": true, "p": false, "pkg": false, "px1": false,
		"a0": true, "a12": true, "a": false, "ax1": false, "b0": false, "p-1": false,
	} {
		if got := isLocalParam(in); got != want {
			t.Errorf("isLocalParam(%q) = %v", in, got)
		}
	}
}

func TestImportSetAvoidsCollisions(t *testing.T) {
	out := types.NewPackage("example.com/app", "main")
	out.Scope().Insert(types.NewVar(0, out, "config", types.Typ[types.Int]))
	s := newImportSet(out)

	cases := []struct{ path, name, want string }{
		{"sync", "sync", "sync"},
		{"example.com/app/sync", "sync", "sync2"},
		{"sync", "sync", "sync"}, // same path, same name
		{"example.com/app/config", "config", "config2"},
		{"example.com/app/p0", "p0", "p0pkg"},
		{"example.com/app/m", "m", "m2"},
		{"example.com/app/errors", "error", "error2"},
		{"gopkg.in/yaml.v3", "yaml", "yaml"},
	}
	for _, c := range cases {
		if got := s.name(c.path, c.name); got != c.want {
			t.Errorf("name(%q, %q) = %q, want %q", c.path, c.name, got, c.want)
		}
	}
	if s.qualifier(out) != "" {
		t.Error("output package must not be qualified")
	}

	var buf bytes.Buffer
	s.write(&buf)
	src := buf.String()
	for _, want := range []string{
		"\"sync\"\n",
		"sync2 \"example.com/app/sync\"",
		"yaml \"gopkg.in/yaml.v3\"", // package name differs from the last path element
	} {
		if !strings.Contains(src, want) {
			t.Errorf("imports miss %q:\n%s", want, src)
		}
	}
	if strings.Index(src, `"sync"`) > strings.Index(src, `"example.com/`) {
		t.Errorf("standard library imports must come first:\n%s", src)
	}
}
