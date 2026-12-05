// Package main has modules whose method names clash with each other or
// cannot be derived from their constructors as they are.
package main

import (
	"github.com/gucodero/newman"
	ra "github.com/gucodero/newman/internal/generator/testdata/names/a/route"
	rb "github.com/gucodero/newman/internal/generator/testdata/names/b/route"
)

// The build method of infoSingleton is buildInfoSingleton too.
type BuildInfo struct{}

func NewBuildInfoSingleton() *BuildInfo { return &BuildInfo{} }

type Info struct{}

func NewInfoSingleton() *Info { return &Info{} }

// The name without New does not start with a letter.
type TwoFA struct{}

func New2FAFactory() *TwoFA { return &TwoFA{} }

// Collections of types without a name are all called allType.
func NewHookFactory() func() { return func() {} }

func NewMFactory() map[string]int { return nil }

func NewmanApplication(a newman.All[*ra.Route], b newman.All[*rb.Route], bi *BuildInfo, i *Info,
	t *TwoFA, h newman.All[func()], m newman.All[map[string]int]) {
}

func main() { _ = runApp(NewmanApplication) }
