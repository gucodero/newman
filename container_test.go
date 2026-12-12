package newman_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/keltam-labs/newman"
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
	one := newman.Infallible(func() int { return 1 })
	tests := map[string]struct {
		fn   func(c *newman.Container)
		want string
	}{
		"duplicate": {
			fn: func(c *newman.Container) {
				newman.RegisterFactory(c, one)
				newman.RegisterSingleton(c, newman.Infallible(func() int { return 2 }))
			},
			want: "newman: int is already registered",
		},
		"nil factory": {
			fn:   func(c *newman.Container) { newman.RegisterFactory[int](c, nil) },
			want: "newman: nil provider for int",
		},
		"nil singleton": {
			fn:   func(c *newman.Container) { newman.RegisterSingleton[int](c, nil) },
			want: "newman: nil provider for int",
		},
		"bad scope": {
			fn:   func(c *newman.Container) { newman.Bind(c, newman.Scope(9), one) },
			want: "newman: invalid scope 9 for int",
		},
		"scoped": {
			fn:   func(c *newman.Container) { newman.Bind(c, newman.ScopeScoped, one) },
			want: "newman: a container cannot hold scoped modules (int); they live in the scopes of generated code",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := fmt.Sprint(recover()); got != tt.want {
					t.Fatalf("panic = %q, want %q", got, tt.want)
				}
			}()
			tt.fn(newman.NewContainer())
		})
	}
}

func TestMustResolvePanics(t *testing.T) {
	defer func() {
		err, ok := recover().(error)
		if !ok || !errors.Is(err, newman.ErrNotRegistered) {
			t.Fatalf("panic = %v, want an error wrapping ErrNotRegistered", err)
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

func TestCloseError(t *testing.T) {
	cause := errors.New("boom")
	var err error = &newman.CloseError{Constructor: "db.NewDBSingleton", Err: cause}
	var ce *newman.CloseError
	if !errors.Is(err, cause) || !errors.As(err, &ce) || ce.Constructor != "db.NewDBSingleton" {
		t.Error("CloseError does not unwrap")
	}
	if err.Error() != "newman: closing db.NewDBSingleton: boom" {
		t.Errorf("Error() = %q", err)
	}
}

func TestScopeString(t *testing.T) {
	for s, want := range map[newman.Scope]string{
		newman.ScopeFactory: "factory", newman.ScopeSingleton: "singleton", newman.ScopeScoped: "scoped", 0: "unknown",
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

// TestNamedModules checks a type with a default module and two named ones.
func TestNamedModules(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterSingleton(c, newman.Infallible(func() *postgres { return &postgres{id: 1} }))
	newman.RegisterSingletonNamed(c, "replica", newman.Infallible(func() *postgres { return &postgres{id: 2} }))
	builds := 0
	newman.RegisterFactoryNamed(c, "analytics", newman.Infallible(func() *postgres { builds++; return &postgres{id: 3} }))

	if got := newman.MustResolve[*postgres](c).id; got != 1 {
		t.Errorf("default id = %d, want 1", got)
	}
	replica := newman.MustResolveNamed[*postgres](c, "replica")
	if replica.id != 2 || newman.MustResolveNamed[*postgres](c, "replica") != replica {
		t.Error("named singleton must be built once and shared")
	}
	a1 := newman.MustResolveNamed[*postgres](c, "analytics")
	a2 := newman.MustResolveNamed[*postgres](c, "analytics")
	if a1.id != 3 || a1 == a2 || builds != 2 {
		t.Error("named factory must build on every resolution")
	}

	if names := newman.Names[*postgres](c); strings.Join(names, ",") != "analytics,replica" {
		t.Errorf("Names = %v", names)
	}
	if s, ok := newman.ScopeOfNamed[*postgres](c, "replica"); !ok || s != newman.ScopeSingleton {
		t.Errorf("ScopeOfNamed(replica) = %v, %v", s, ok)
	}
	if !newman.HasNamed[*postgres](c, "analytics") || newman.HasNamed[*postgres](c, "missing") {
		t.Error("HasNamed is wrong")
	}

	_, err := newman.ResolveNamed[*postgres](c, "missing")
	if !errors.Is(err, newman.ErrNotRegistered) || !strings.Contains(err.Error(), `named "missing"`) {
		t.Errorf("ResolveNamed(missing) err = %v", err)
	}
}

// TestNamedOnlyType checks a type that has named modules and no default one.
func TestNamedOnlyType(t *testing.T) {
	c := newman.NewContainer()
	newman.RegisterFactoryNamed(c, "a", newman.Infallible(func() database { return &postgres{} }))
	if newman.Has[database](c) {
		t.Error("Has must only see the default module")
	}
	if _, err := newman.Resolve[database](c); !errors.Is(err, newman.ErrNotRegistered) {
		t.Errorf("Resolve err = %v, want ErrNotRegistered", err)
	}
	if types := c.Types(); len(types) != 1 || types[0] != reflect.TypeFor[database]() {
		t.Errorf("Types = %v", types)
	}
}

func TestBindNamedPanics(t *testing.T) {
	one := newman.Infallible(func() int { return 1 })
	tests := map[string]struct {
		fn   func(c *newman.Container)
		want string
	}{
		"duplicate name": {
			fn: func(c *newman.Container) {
				newman.RegisterFactoryNamed(c, "x", one)
				newman.RegisterSingletonNamed(c, "x", one)
			},
			want: `newman: int named "x" is already registered`,
		},
		"empty name": {
			fn:   func(c *newman.Container) { newman.BindNamed(c, "", newman.ScopeFactory, one) },
			want: "newman: empty name for int; use Bind for the default module",
		},
		"nil singleton": {
			fn:   func(c *newman.Container) { newman.RegisterSingletonNamed[int](c, "x", nil) },
			want: `newman: nil provider for int named "x"`,
		},
		"bad scope": {
			fn:   func(c *newman.Container) { newman.BindNamed(c, "x", newman.Scope(9), one) },
			want: `newman: invalid scope 9 for int named "x"`,
		},
		"scoped": {
			fn:   func(c *newman.Container) { newman.BindNamed(c, "x", newman.ScopeScoped, one) },
			want: `newman: a container cannot hold scoped modules (int named "x"); they live in the scopes of generated code`,
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := fmt.Sprint(recover()); got != tt.want {
					t.Fatalf("panic = %q, want %q", got, tt.want)
				}
			}()
			tt.fn(newman.NewContainer())
		})
	}
	// The same name for different types, and a default plus a named module of
	// the same type, are both fine.
	c := newman.NewContainer()
	newman.RegisterFactoryNamed(c, "x", one)
	newman.RegisterFactoryNamed(c, "x", newman.Infallible(func() string { return "" }))
	newman.RegisterFactory(c, one)
}

func TestMustResolveNamedPanics(t *testing.T) {
	defer func() {
		err, ok := recover().(error)
		if !ok || !errors.Is(err, newman.ErrNotRegistered) {
			t.Fatalf("panic = %v, want an error wrapping ErrNotRegistered", err)
		}
	}()
	newman.MustResolveNamed[int](newman.NewContainer(), "x")
}

type (
	testDB      struct{ n int }
	testService struct{ n int }
)

func TestLazyContainer(t *testing.T) {
	var loads atomic.Int32
	c := newman.NewLazyContainer(func(c *newman.Container) {
		loads.Add(1)
		newman.RegisterSingleton(c, func() (*testDB, error) { return &testDB{}, nil })
		newman.RegisterFactoryNamed(c, "tmp", func() (*testDB, error) { return &testDB{}, nil })
	})
	if loads.Load() != 0 {
		t.Fatal("load ran before the first lookup")
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := newman.Resolve[*testDB](c); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if !newman.Has[*testDB](c) || !newman.HasNamed[*testDB](c, "tmp") || len(c.Types()) != 1 {
		t.Error("modules registered by load are missing")
	}
	if n := loads.Load(); n != 1 {
		t.Errorf("load ran %d times, want 1", n)
	}
}

func TestLazyContainerKeepsManualModules(t *testing.T) {
	c := newman.NewLazyContainer(func(c *newman.Container) {
		newman.RegisterSingleton(c, func() (*testDB, error) { return &testDB{}, nil })
	})
	newman.RegisterFactory(c, func() (*testService, error) { return &testService{}, nil })
	if !newman.Has[*testService](c) || !newman.Has[*testDB](c) {
		t.Error("both the manual and the loaded module must be registered")
	}
}

func TestLazyContainerLoadPanics(t *testing.T) {
	var loads int
	c := newman.NewLazyContainer(func(c *newman.Container) {
		loads++
		newman.RegisterSingleton(c, func() (*testDB, error) { return &testDB{}, nil })
	})
	newman.RegisterSingleton(c, func() (*testDB, error) { return &testDB{}, nil })
	func() {
		defer func() {
			const want = "newman: *newman_test.testDB is already registered"
			if got := fmt.Sprint(recover()); got != want {
				t.Errorf("registering *testDB twice: panic on the first lookup = %q, want %q", got, want)
			}
		}()
		newman.Has[*testDB](c)
	}()
	if !newman.Has[*testDB](c) || loads != 1 {
		t.Errorf("after the panic: loads = %d, want 1, and the manual module must stay", loads)
	}
}
