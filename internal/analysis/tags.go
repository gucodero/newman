package analysis

import (
	"os/exec"
	"strings"
)

// TagsFlag returns the -tags flag of the go command with tags and those that
// GOFLAGS sets (in the environment or with go env -w), which a -tags flag
// would otherwise replace.
func TagsFlag(dir string, tags []string) string {
	all := append([]string(nil), tags...)
	cmd := exec.Command("go", "env", "GOFLAGS")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		all = append(all, goflagsTags(string(out))...)
	}
	return "-tags=" + strings.Join(all, ",")
}

// goflagsTags returns the build tags of a GOFLAGS value: -tags=a,b or
// --tags=a,b (GOFLAGS takes no separate values).
func goflagsTags(goflags string) []string {
	var tags []string
	for _, f := range strings.Fields(goflags) {
		value, ok := strings.CutPrefix(strings.TrimLeft(f, "-"), "tags=")
		if !ok {
			continue
		}
		for t := range strings.SplitSeq(value, ",") {
			if t = strings.TrimSpace(t); t != "" {
				tags = append(tags, t)
			}
		}
	}
	return tags
}
