package main

import (
	"github.com/keltam-labs/newman/gen/testdata/cycle/a"
	"github.com/keltam-labs/newman/gen/testdata/cycle/c"
)

type pinger struct{ a *a.A }

func (pinger) Ping() {}

func NewPingerFactory(x *a.A) c.Pinger { return pinger{x} }

func NewmanApplication(*a.A) {}
