package b

import "github.com/gucodero/newman/internal/generator/testdata/cycle/c"

type B struct{}

func NewBFactory(*c.C) *B { return &B{} }
