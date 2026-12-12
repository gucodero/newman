package a

import "github.com/keltam-labs/newman/gen/testdata/cycle/b"

type A struct{}

func NewASingleton(*b.B) *A { return &A{} }
