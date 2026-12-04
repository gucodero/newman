package main

type A struct{}
type B struct{}
type C struct{}
type D struct{}
type E struct{}
type F struct{}

//newman:nmed replica
func NewASingleton() *A { return &A{} }

//newman:named Bad!
func NewBSingleton() *B { return &B{} }

// newman:named spaced
func NewCSingleton() *C { return &C{} }

//newman:named floating

func NewDSingleton() *D { return &D{} }

//newman:named helper
func helper() {}

//newman:inject x=replica
func NewEFactory(a *A) *E { return &E{} }

//newman:inject broken
func NewFFactory(b *B) *F { return &F{} }

//newman:named app
func NewmanApplication(e *E, f *F, c *C, d *D) { helper() }
