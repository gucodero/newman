// Package main has more types named like variables of the generated code,
// one for each variable that the fixture hidden does not cover.
package main

import "github.com/keltam-labs/newman"

// Collected in a method whose results are out and err.
type err interface{ E() }

type eimpl struct{}

func (eimpl) E() {}

//newman:bind err
func NewEimplFactory() eimpl { return eimpl{} }

// Collected in the scope, in a method whose receiver is s.
type s interface{ S() }

type simpl struct{}

func (simpl) S() {}

//newman:bind s
func NewSimplScoped() simpl { return simpl{} }

// Values of the scope received through a provider: in a method whose
// results are out and err, in one with a local p0 and in one with a
// parameter a0.
type out string

type p0 int

type a0 bool

func NewmanScope(o out, n p0, k a0) {}

type T struct{}

func NewTScoped(all newman.All[s], o newman.Provider[out]) *T { return &T{} }

type DB struct{}

func NewDBSingleton() *DB { return &DB{} }

type U struct{}

func NewUScoped(db *DB, n newman.Provider[p0]) *U { return &U{} }

type W struct{}

//newman:arg id
func NewWFactory(id int, k newman.Provider[a0]) *W { return &W{} }

// Bound to a singleton: its replacer has the receiver r.
type r interface{ R() }

type rimpl struct{}

func (rimpl) R() {}

//newman:bind r
func NewRimplSingleton() rimpl { return rimpl{} }

func NewmanApplication(all newman.All[err], x r) {}

func main() { _ = runApp(NewmanApplication) }
