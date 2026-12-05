// Package main has scope values whose names are taken by other scope values
// once newman renames them, or by members of the scope.
package main

type A int
type B int
type C int
type D int

type Tx struct{}

func NewTxScoped(a A) *Tx { return &Tx{} }

func NewmanScope(input1 A, _ B, txScoped C, End D) {}

func NewmanApplication() {}

func main() { _ = runApp(NewmanApplication) }
