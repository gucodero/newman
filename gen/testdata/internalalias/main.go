// Package main collects modules whose type belongs to an internal package
// of package store, which names them with aliases that main can use.
package main

import "github.com/keltam-labs/newman/gen/testdata/internalalias/store"

func NewmanApplication(st *store.Stats, s *store.Store) {}

func main() { _ = runApp(NewmanApplication) }
