package main

import (
	"context"

	"github.com/keltam-labs/newman"
)

type T struct{}

func NewTSingleton() *T { return &T{} }

//newman:named x
func NewmanScope(a, b context.Context, p newman.Provider[*T]) int { return 0 }

func NewmanApplication(t *T) {}
