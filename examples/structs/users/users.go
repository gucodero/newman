// Package users is the feature of the example: a store, a service and a
// controller, written as plain structs. newman.yaml makes them modules; there
// are no constructors to write.
package users

import (
	"fmt"
	"log/slog"
	"sort"
	"time"
)

// Clock tells the time; NewSystemClock is a constructor by the rule
// New*Clock.
type Clock interface{ Now() time.Time }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC) }

func NewSystemClock() Clock { return systemClock{} }

// UsersStore keeps the users in memory. Init fills it.
type UsersStore struct {
	names map[int]string `newman:"-"`
}

func (s *UsersStore) Init() {
	s.names = map[int]string{1: "Ada", 2: "Grace"}
}

// UsersService has the logic. Its logger is not a module: the tag leaves it
// out, and Init sets it.
type UsersService struct {
	store *UsersStore
	clock Clock
	log   *slog.Logger `newman:"-"`
}

func (s *UsersService) Init() error {
	if s.store == nil || s.clock == nil {
		return fmt.Errorf("users: service without a store or a clock")
	}
	s.log = slog.Default()
	return nil
}

func (s *UsersService) Names() []string {
	var names []string
	for _, n := range s.store.names {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// UsersController is a factory: a new one per resolution.
type UsersController struct {
	service *UsersService
	clock   Clock
}

func (c *UsersController) List() string {
	return fmt.Sprintf("%v at %s", c.service.Names(), c.clock.Now().Format(time.Kitchen))
}
