// Package main has types named like variables of the generated code, in the
// places where the variable would hide the type.
package main

import "github.com/keltam-labs/newman"

// The container registers it in a method whose receiver is m.
type m struct{}

func NewMFactory() m { return m{} }

// Collected in a method whose results are out and err.
type out interface{ Do() }

type impl struct{}

func (impl) Do() {}

//newman:bind out
func NewImplFactory() impl { return impl{} }

// Collected in a method that names its locals p0, p1...
type p0 int

func NewP0Factory() p0 { return 0 }

// A value of the scope received through a provider, in a method whose
// receiver is s.
type s string

func NewmanScope(id s) {}

type T struct{}

func NewTScoped(id newman.Provider[s]) *T { return &T{} }

// Bound to a singleton: its replacer has the parameter v.
type v interface{ V() }

type vimpl struct{}

func (vimpl) V() {}

//newman:bind v
func NewVimplSingleton() vimpl { return vimpl{} }

func NewmanApplication(a m, all newman.All[out], ps newman.All[p0], b v) {}

func main() { _ = runApp(NewmanApplication) }
