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

// More malformed directives. They go after everything else, because the
// tests check the positions of the ones above.

type G struct{}
type H struct{}
type I struct{}
type J struct{}
type K struct{}
type L struct{}
type M struct{}
type N struct{}
type O struct{}

//newman:named method
func (G) NewGFactory() *G { return &G{} }

//newman:named
func NewHFactory() *H { return &H{} }

//newman:named one
//newman:named two
func NewIFactory() *I { return &I{} }

//newman:inject
func NewJFactory(a *A) *J { return &J{} }

//newman:inject a=one a=two
func NewKFactory(a *A) *K { return &K{} }

//newman:bind
func NewLFactory() *L { return &L{} }

//newman:arg
func NewMFactory(n int) *M { return &M{} }

//newman:eager
//newman:eager
func NewNSingleton() *N { return &N{} }

//newman:frobnicate
func NewOFactory() *O { return &O{} }

// Functions that are not in the scope of the package.

//newman:named setup
func init() {}

//newman:eager
func _() {}
