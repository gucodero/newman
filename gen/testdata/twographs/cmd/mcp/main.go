package main

import (
	"context"

	"example.com/twographs/api"
	"github.com/keltam-labs/newman"
)

func NewmanScope(ctx context.Context) {}

func hook(*api.Hook) {}
func main() {
	_ = newmanStart()
	_ = newmanBeginScope(context.Background())
	hook(newman.MustResolve[*api.Hook](newmanContainer()))
}
