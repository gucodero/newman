package main

import (
	"github.com/gucodero/newman/internal/generator/testdata/cycle/a"
	"github.com/gucodero/newman/internal/generator/testdata/cycle/c"
)

type pinger struct{ a *a.A }

func (pinger) Ping() {}

func NewPingerFactory(x *a.A) c.Pinger { return pinger{x} }

func NewmanApplication(*a.A) {}
