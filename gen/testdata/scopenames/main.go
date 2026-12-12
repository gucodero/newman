// Package main has scope values whose names cannot be used as they are, and
// factories that need a scope inlined into each other.
package main

import "github.com/keltam-labs/newman"

type Token string
type Mode int
type Level int
type Shard int

func NewmanScope(_ Token, m Mode, p0 Level, s Shard) {}

type Clock struct{}

func NewClockFactory() *Clock { return &Clock{} }

type A struct{}

func NewAFactory(t Token, c *Clock) *A { return &A{} }

type B struct{}

func NewBFactory(a *A, m Mode, lvl newman.Provider[Level], clock newman.Provider[*Clock]) *B {
	return &B{}
}

func NewmanApplication(c *Clock) {}
