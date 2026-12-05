// Package main has a scoped module and no NewmanScope.
package main

type Span struct{}

func NewSpanScoped() *Span { return &Span{} }

func NewmanApplication() {}
