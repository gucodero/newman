// Package main has what the DOT graph must draw with care: a type whose
// name has quotes and backslashes, and modules received both directly and
// through a provider.
package main

import "github.com/keltam-labs/newman"

type A struct{}

func NewASingleton() *A { return &A{} }

// The provider comes first: the dependency is still a direct one.
type B struct{}

func NewBFactory(p newman.Provider[*A], a *A) *B { return &B{} }

type C struct{}

func NewCFactory(a *A, p newman.Provider[*A]) *C { return &C{} }

// Only through a provider.
type D struct{}

func NewDFactory(p newman.Provider[*A]) *D { return &D{} }

func NewSettingsSingleton() struct {
	Port int `json:"port"`
} {
	return struct {
		Port int `json:"port"`
	}{}
}

func NewmanApplication(b *B, c *C, d *D, s struct {
	Port int `json:"port"`
}) {
}

func main() { _ = runApp(NewmanApplication) }
