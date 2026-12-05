// Package main has a //newman:inject on NewmanApplication that names a
// parameter it does not have.
package main

type A struct{}
type B struct{}

func NewASingleton() *A { return &A{} }

func NewBSingleton() *B { return &B{} }

//newman:inject q=replica
func NewmanApplication(a *A, _ *B) {}

func main() { _ = runApp(NewmanApplication) }
