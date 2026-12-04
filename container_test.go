package newman_test

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/gucodero/newman"
)

type database interface{ Query() string }

type postgres struct{ id int }

func (p *postgres) Query() string { return "SELECT 1" }

func TestResolveUnregistered(t *testing.T) {
	c := newman.NewContainer()
	_, err := newman.Resolve[*postgres](c)
	if !errors.Is(err, newman.ErrNotRegistered) {
		t.Fatalf("err = %v, want ErrNotRegistered", err)
	}
	if !strings.Contains(err.Error(), "*newman_test.postgres") {
		t.Errorf("error %q does not name the type", err)
	}
}

func TestFactoryBuildsEveryTime(t *testing.T) {
	c := newman.NewContainer()
	calls := 0
	newman.RegisterFactory(c, func() (*postgres, error) {
		calls++
		return &postgres{id: calls}, nil
	})
	a := newman.MustResolve[*postgres](c)
	b := newman.MustResolve[*postgres](c)
	if a == b || calls != 2 {
		t.Fatalf("factory returned same instance or wrong call count: %p %p calls=%d", a, b, calls)
	}
}

func TestSingletonIsLazyAndShared(t *testing.T) {
	c := newman.NewContainer()
	calls := 0
	newman.RegisterSingleton(c, func() (*postgres, error) {
		calls++
		return &postgres{}, nil
	})
	if calls != 0 {
		t.Fatalf("singleton built at registration time")
	}
	a := newman.MustResolve[*postgres](c)
	b := newman.MustResolve[*postgres](c)
	if a != b || calls != 1 {
		t.Fatalf("singleton not shared: %p %p calls=%d", a, b, calls)
	}
}

func TestSingletonRetriesAfterError(t *testing.T) {
	c := newman.NewContainer()
	fail := true
	newman.RegisterSingleton(c, func() (*postgres, error) {
		if fail {
			return nil, errors.New("down")
		}
		return &postgres{}, nil
	})
	if _, err := newman.Resolve[*postgres](c); err == nil {
		t.Fatal("expected error")
	}
	fail = false
	if _, err := newman.Resolve[*postgres](c); err != nil {
		t.Fatalf("second resolve: %v", err)
	}
}

func TestInterfaceKey(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterSingleton[database](c, newman.Infallible(func() database { return &postgres{} }))
	db, err := newman.Resolve[database](c)
	if err != nil || db.Query() != "SELECT 1" {
		t.Fatalf("Resolve[database] = %v, %v", db, err)
	}
	if newman.Has[*postgres](c) {
		t.Error("concrete type must not be registered when the interface is")
	}
}

func TestScopeOfAndHas(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterFactory(c, newman.Infallible(func() int { return 1 }))
	newman.RegisterSingleton(c, newman.Infallible(func() string { return "s" }))

	if s, ok := newman.ScopeOf[int](c); !ok || s != newman.ScopeFactory {
		t.Errorf("ScopeOf[int] = %v, %v", s, ok)
	}
	if s, ok := newman.ScopeOf[string](c); !ok || s != newman.ScopeSingleton {
		t.Errorf("ScopeOf[string] = %v, %v", s, ok)
	}
	if newman.Has[bool](c) {
		t.Error("Has[bool] = true")
	}
	got := c.Types()
	want := []reflect.Type{reflect.TypeFor[int](), reflect.TypeFor[string]()}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Types() = %v, want %v", got, want)
	}
}

func TestBindPanics(t *testing.T) {
	tests := map[string]func(c *newman.Container){
		"duplicate": func(c *newman.Container) {
			newman.RegisterFactory(c, newman.Infallible(func() int { return 1 }))
			newman.RegisterSingleton(c, newman.Infallible(func() int { return 2 }))
		},
		"nil factory":   func(c *newman.Container) { newman.RegisterFactory[int](c, nil) },
		"nil singleton": func(c *newman.Container) { newman.RegisterSingleton[int](c, nil) },
		"bad scope":     func(c *newman.Container) { newman.Bind(c, newman.Scope(9), newman.Infallible(func() int { return 1 })) },
	}
	for name, fn := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected panic")
				}
			}()
			fn(newman.NewContainer())
		})
	}
}

func TestMustResolvePanics(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic")
		}
	}()
	newman.MustResolve[int](newman.NewContainer())
}

func TestBuildError(t *testing.T) {
	cause := errors.New("boom")
	var err error = &newman.BuildError{Constructor: "db.NewDBSingleton", Err: cause}
	if !errors.Is(err, cause) {
		t.Error("BuildError does not unwrap")
	}
	var be *newman.BuildError
	if !errors.As(err, &be) || be.Constructor != "db.NewDBSingleton" {
		t.Error("errors.As failed")
	}
	if err.Error() != "newman: db.NewDBSingleton: boom" {
		t.Errorf("Error() = %q", err)
	}
}

func TestScopeString(t *testing.T) {
	for s, want := range map[newman.Scope]string{
		newman.ScopeFactory: "factory", newman.ScopeSingleton: "singleton", 0: "unknown",
	} {
		if s.String() != want {
			t.Errorf("%d.String() = %q, want %q", s, s.String(), want)
		}
	}
}

// TestBindAfterResolve checks that a module registered after the container was
// used is visible to later lookups.
func TestBindAfterResolve(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterSingleton(c, newman.Infallible(func() *postgres { return &postgres{id: 1} }))
	newman.MustResolve[*postgres](c)
	if newman.Has[database](c) {
		t.Fatal("database registered before Bind")
	}
	newman.RegisterFactory(c, newman.Infallible(func() database { return &postgres{id: 2} }))
	if got := newman.MustResolve[database](c).(*postgres).id; got != 2 {
		t.Errorf("database id = %d, want 2", got)
	}
	if n := len(c.Types()); n != 2 {
		t.Errorf("Types() has %d entries, want 2", n)
	}
}

// TestConcurrentBindAndResolve runs registrations and lookups at once; run
// it with -race.
func TestConcurrentBindAndResolve(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterSingleton(c, newman.Infallible(func() *postgres { return &postgres{} }))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 1000; j++ {
				if _, err := newman.Resolve[*postgres](c); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	newman.RegisterFactory(c, newman.Infallible(func() database { return &postgres{} }))
	newman.RegisterFactory(c, newman.Infallible(func() string { return "x" }))
	wg.Wait()
	if !newman.Has[database](c) || !newman.Has[string](c) {
		t.Error("modules registered during lookups are missing")
	}
}
