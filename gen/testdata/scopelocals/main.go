// Package main has types named like variables of the generated code, where
// no variable hides them: the types appear in signatures, or in functions
// that do not declare that variable.
package main

import "github.com/keltam-labs/newman"

type app struct{}

func NewAppSingleton() *app { return &app{} }

type t struct{}

func NewTFactory() t { return t{} }

type r interface{ R() }

type v struct{}

func (v) R() {}

//newman:bind r
func NewVFactory() v { return v{} }

type err struct{}

func NewErrSingleton() err { return err{} }

// A module that needs a scope is not registered in the container.
type m struct{}

type id string

func NewmanScope(i id) {}

func NewMScoped(i id) m { return m{} }

func NewmanApplication(a *app, x t, all newman.All[r], e err) {}

func main() { _ = runApp(NewmanApplication) }

// Collected in a method that declares p0 and p1, but no a0 and no p7.
type a0 struct{}

func NewA0Factory() a0 { return a0{} }

//newman:named other
func NewOtherA0Factory() a0 { return a0{} }

type p7 struct{}

func NewP7Factory() p7 { return p7{} }

type Sizes struct{}

func NewSizesFactory(as newman.All[a0], ps newman.All[p7]) *Sizes { return &Sizes{} }
