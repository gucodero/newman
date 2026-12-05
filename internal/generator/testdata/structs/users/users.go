// Package users declares struct modules: newman.yaml makes modules of its
// *Controller, *Service and *Repo types, and newman generates their
// constructors in newman_structs_gen.go.
package users

import (
	"log/slog"

	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/generator/testdata/structs/store"
)

// Handler is bound to UsersController.
type Handler interface{ Handle() string }

// UsersRepo is scoped: one per scope. Embedded fields are injected too.
type UsersRepo struct {
	tx *store.Tx
	store.Clock
	*store.DB `newman:"replica"`
}

// UsersService is a singleton. Every field is injected, except log.
//
//newman:named main
type UsersService struct {
	db      *store.DB
	replica *store.DB `newman:"replica"`
	plugins newman.All[store.Plugin]
	log     *slog.Logger `newman:"-"`
	_       int
	ready   bool `newman:"-"`
}

// Init runs once the fields are set.
func (s *UsersService) Init() error {
	s.ready = s.db != nil
	return nil
}

// UsersController is a factory that depends on the service and, through a
// provider, on the scoped repository.
//
//newman:bind Handler
type UsersController struct {
	Service *UsersService `newman:"main"`
	repos   newman.Provider[*UsersRepo]
	clock   store.Clock
	calls   int `newman:"-"`
}

func (c *UsersController) Init() { c.calls = 0 }

func (c *UsersController) Handle() string { return "users" }
