// Command basic is the smallest newman example: one package, singleton and
// factory modules, an interface module and the NewmanApplication entry point.
//
// Regenerate the wiring with:
//
//	go generate ./examples/basic
package main

//go:generate go run github.com/keltam-labs/newman/cmd/newman

import (
	"log"

	"github.com/keltam-labs/newman"
)

// NewmanApplication is the entry point. Its parameters are resolved by the
// generated runApp function, without reflection.
func NewmanApplication(users *UserService, logger Logger) error {
	logger.Printf("users: %v", users.ListNames())
	return nil
}

func main() {
	if err := runApp(NewmanApplication); err != nil {
		log.Fatal(err)
	}

	// Any module can also be resolved by type from the generated container.
	repo := newman.MustResolve[*UserRepository](newmanContainer())
	logger := newman.MustResolve[Logger](newmanContainer())
	logger.Printf("repository has %d users", len(repo.All()))
}
