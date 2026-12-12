package main

import "github.com/keltam-labs/newman"

type T struct{}

func (T) Get() string { return "" }

type Getter interface{ Get() string }

type Putter interface{ Put(string) }

//newman:eager
func NewAFactory() T { return T{} }

//newman:eager now
func NewBSingleton() *T { return &T{} }

//newman:bind Missing
func NewCSingleton() T { return T{} }

//newman:bind T
func NewDSingleton() *T { return &T{} }

//newman:bind Putter
func NewESingleton() T { return T{} }

//newman:bind Getter Getter
func NewFSingleton() T { return T{} }

//newman:arg x
func NewGSingleton(x int) T { return T{} }

//newman:arg y
func NewHFactory(x int) T { return T{} }

//newman:arg a b c d
func NewIFactory(a, b, c, d int) T { return T{} }

//newman:inject x=n
//newman:arg x
func NewJFactory(x int) T { return T{} }

//newman:arg x
//newman:bind Getter
func NewKFactory(x int) T { return T{} }

func NewLFactory() newman.All[T] { return nil }

//newman:inject all=n
func NewMFactory(all newman.All[T]) int { return 0 }

func NewNFactory() newman.Provider1[int, T] { return nil }

//newman:eager
//newman:bind Getter
//newman:arg x
func NewmanApplication(x int) {}

//newman:bind Getter
func NewOSingleton() Getter { return T{} }

// More misuses of //newman:arg and //newman:bind. They go after everything
// else, because the tests check the positions of the ones above.

type P struct{}
type Q struct{}
type R struct{}
type S struct{}

//newman:arg x x
func NewPFactory(x int) P { return P{} }

type Box[X any] interface{ Get() X }

//newman:bind Box
func NewQSingleton() Q { return Q{} }

//newman:bind NewPFactory
func NewRSingleton() R { return R{} }

func (*S) Get() string { return "" }

//newman:bind Getter
func NewSSingleton() S { return S{} }

// Type constraints are interfaces that no value can have.

type U struct{}
type V struct{}

type Number interface{ ~int | ~float64 }

//newman:bind comparable
func NewUSingleton() U { return U{} }

//newman:bind Number
func NewVSingleton() V { return V{} }
