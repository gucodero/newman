package main

import "github.com/keltam-labs/newman"

type A struct{ b newman.Provider[*B] }

func NewAFactory(b newman.Provider[*B]) *A { return &A{b} }

type B struct{ a *A }

func NewBFactory(a *A) *B { return &B{a} }

type Missing struct{}

type C struct{}

func NewCFactory(missing newman.Provider[*Missing]) *C { return &C{} }

func NewmanApplication(a *A, c *C) {}

func main() {}
