package b

import "github.com/gucodero/newman/gen/testdata/cycle/c"

type B struct{}

func NewBFactory(*c.C) *B { return &B{} }
