// Package main uses modules of internal packages: its own, which it can
// import, and those of package store, which only store can.
package main

import (
	"github.com/gucodero/newman/internal/generator/testdata/internalpkg/internal/cfg"
	"github.com/gucodero/newman/internal/generator/testdata/internalpkg/store"
)

func NewmanApplication(c *cfg.Config, s *store.Store) {}

func main() { _ = runApp(NewmanApplication) }
