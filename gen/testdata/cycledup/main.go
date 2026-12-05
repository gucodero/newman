package main

type A struct{}

type B struct{}

func NewASingleton(b *B) *A { return &A{} }

// NewBSingleton takes *A twice: the same cycle is reachable through two
// parallel edges and must be reported once.
func NewBSingleton(a *A, a2 *A) *B { return &B{} }

func NewmanApplication(a *A) {}

func main() { _ = runApp(NewmanApplication) }
