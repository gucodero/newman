package main

import (
	"testing"
	"time"

	"github.com/keltam-labs/newman/examples/structs/users"
)

type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 1, 1, 9, 30, 0, 0, time.UTC) }

// TestReplaceClock replaces a module in a test, like any other.
func TestReplaceClock(t *testing.T) {
	newmanReplace(t).SystemClock(fixedClock{})
	var got string
	if err := runApp(func(c *users.UsersController) { got = c.List() }); err != nil {
		t.Fatal(err)
	}
	if want := "[Ada Grace] at 9:30AM"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
