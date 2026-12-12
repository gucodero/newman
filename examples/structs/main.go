// Command structs shows struct modules: newman.yaml makes modules of the
// struct types of package users by their names, and newman generates their
// constructors, so the feature has no wiring code at all.
//
// Regenerate the wiring with:
//
//	go generate ./examples/structs
package main

//go:generate go run github.com/keltam-labs/newman/cmd/newman ./...

import (
	"fmt"
	"log"

	"github.com/keltam-labs/newman/examples/structs/users"
)

// NewmanApplication receives a controller, built with its service, store and
// clock.
func NewmanApplication(c *users.UsersController) {
	fmt.Println(c.List())
}

func main() {
	if err := runApp(NewmanApplication); err != nil {
		log.Fatal(err)
	}
}
