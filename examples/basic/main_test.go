package main

import (
	"testing"

	"github.com/keltam-labs/newman"
)

func TestRunAppInjectsDependencies(t *testing.T) {
	var got []string
	err := runApp(func(users *UserService, logger Logger) error {
		if logger == nil {
			t.Error("nil logger")
		}
		got = users.ListNames()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "Ada" {
		t.Errorf("names = %v", got)
	}
}

func TestScopes(t *testing.T) {
	c := newmanContainer()

	// Singletons: same instance everywhere, including inside other modules.
	repo1 := newman.MustResolve[*UserRepository](c)
	repo2 := newman.MustResolve[*UserRepository](c)
	if repo1 != repo2 {
		t.Error("UserRepository singleton resolved to different instances")
	}

	// Factories: a new instance on every resolution, sharing the singletons.
	s1 := newman.MustResolve[*UserService](c)
	s2 := newman.MustResolve[*UserService](c)
	if s1 == s2 {
		t.Error("UserService factory returned the same instance")
	}
	if s1.repo != repo1 || s2.repo != repo1 {
		t.Error("factories must receive the singleton repository")
	}

	if s, _ := newman.ScopeOf[*UserService](c); s != newman.ScopeFactory {
		t.Errorf("scope of *UserService = %v", s)
	}
	if s, _ := newman.ScopeOf[Logger](c); s != newman.ScopeSingleton {
		t.Errorf("scope of Logger = %v", s)
	}
}
