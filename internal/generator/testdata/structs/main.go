// Package main uses struct modules of another package, and one of its own:
// healthController is unexported, so its constructor is too.
package main

import (
	"context"

	"github.com/gucodero/newman/internal/generator/testdata/structs/users"
)

type healthController struct {
	users *users.UsersService `newman:"main"`
}

func NewmanScope(ctx context.Context) {}

func NewmanApplication(h *healthController) {}

func main() {
	_ = runApp(NewmanApplication)
	s := newmanBeginScope(context.Background())
	_, _ = s.usersController()
	_ = s.End(nil)
}
