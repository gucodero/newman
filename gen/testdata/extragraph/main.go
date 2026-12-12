package main

import "github.com/keltam-labs/newman"

type ID string

type Report struct{}

//newman:arg id
func NewReportFactory(id ID) *Report { return &Report{} }

type Clock struct{}

func NewClockFactory() *Clock { return &Clock{} }

type A struct{}

func NewASingleton(r *Report) *A { return &A{} }

type B struct{}

func NewBSingleton(r newman.Provider[*Report]) *B { return &B{} }

type C struct{}

func NewCSingleton(r newman.Provider1[string, *Report]) *C { return &C{} }

type D struct{}

func NewDSingleton(c newman.Provider1[ID, *Clock]) *D { return &D{} }

type E struct{}

func NewESingleton(all newman.All[*Report]) *E { return &E{} }

// A route that collects every route: a cycle.
type Route interface{ Path() string }

type route struct{}

func (route) Path() string { return "" }

func NewRouteSingleton(all newman.All[Route]) Route { return route{} }

// Store is not bound: the hint says how.
type Store interface{ Get() string }

type SQLStore struct{}

func (*SQLStore) Get() string { return "" }

func NewSQLStoreSingleton() *SQLStore { return &SQLStore{} }

type F struct{}

func NewFSingleton(s Store) *F { return &F{} }

// A singleton keeps the factories of a collection.
type Plugin interface{ Name() string }

type plugin struct{}

func (plugin) Name() string { return "" }

func NewPluginFactory() Plugin { return plugin{} }

// A missing empty interface: only constructors are hinted, not the
// collections, which have no constructor to bind.
type G struct{}

func NewGSingleton(x any) *G { return &G{} }

func NewmanApplication(a *A, b *B, c *C, d *D, e *E, f *F, g *G, r Route, p newman.All[Plugin]) {}
