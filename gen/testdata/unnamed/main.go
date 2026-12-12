// Package main has a NewmanScope whose parameters have no name: the
// diagnostics name them by their position.
package main

import (
	"context"

	"github.com/keltam-labs/newman"
)

type T struct{}

func NewmanScope(_ context.Context, _ context.Context, _ newman.Provider[*T]) {}

func NewmanApplication() {}

func main() { _ = runApp(NewmanApplication) }
