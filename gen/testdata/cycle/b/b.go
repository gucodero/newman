package b

import "github.com/keltam-labs/newman/gen/testdata/cycle/c"

type B struct{}

func NewBFactory(*c.C) *B { return &B{} }
