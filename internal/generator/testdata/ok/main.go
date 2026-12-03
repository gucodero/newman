package main

import "github.com/gucodero/newman/internal/generator/testdata/ok/store"

type Clock struct{ Now string }

func newClockSingleton() *Clock { return &Clock{Now: "noon"} }

type Greeter struct {
	S store.Store
	C *Clock
}

func NewGreeterFactory(s store.Store, c *Clock) *Greeter { return &Greeter{S: s, C: c} }

func NewmanApplication(g *Greeter) {}

func main() { _ = runApp(NewmanApplication) }
