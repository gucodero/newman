package dep

import "github.com/keltam-labs/newman"

type hidden struct{}

type Visible struct{}

func newVisibleSingleton() *Visible { return &Visible{} }

func NewHiddenFactory() *hidden { return &hidden{} }

var _ = newVisibleSingleton

type getter interface{ Get() string }

type Getter interface{ Get() string }

type Store struct{}

func (Store) Get() string { return "" }

// The interface is unexported: generated code cannot spell it.
//
//newman:bind getter
func NewStoreSingleton() Store { return Store{} }

type key string

type Report struct{}

// The argument's type is unexported.
//
//newman:arg k
func NewReportFactory(k key) *Report { return &Report{} }

type Router struct{}

// The collection's type is unexported.
func NewRouterSingleton(all newman.All[getter]) *Router { return &Router{} }

type Index struct{}

// The parameter has no name.
func NewIndexSingleton(newman.All[getter]) *Index { return &Index{} }

// A type without a name with an unexported field or method is another type
// when the generated file writes it.
func NewAnonFactory() struct{ f int } { return struct{ f int }{} }

func NewDoerFactory() interface{ do() } { return nil }

// An unexported struct module: its constructor newWorker is unexported too.
type worker struct{}
