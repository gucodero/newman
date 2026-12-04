package newman

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"sort"
	"sync"
	"sync/atomic"
)

// Scope describes the lifetime of the values produced by a module.
type Scope uint8

const (
	// ScopeFactory modules build a new value every time they are resolved.
	// Constructors named New<Name>Factory get this scope.
	ScopeFactory Scope = iota + 1
	// ScopeSingleton modules build their value lazily, on first resolution,
	// and return the same value afterwards. Constructors named
	// New<Name>Singleton get this scope.
	ScopeSingleton
)

// String returns "factory", "singleton" or "unknown".
func (s Scope) String() string {
	switch s {
	case ScopeFactory:
		return "factory"
	case ScopeSingleton:
		return "singleton"
	default:
		return "unknown"
	}
}

// ErrNotRegistered is returned (wrapped) by [Resolve] when no module has been
// registered for the requested type. Use [errors.Is] to test for it.
var ErrNotRegistered = errors.New("newman: no module registered for type")

// BuildError reports that a constructor returned an error while a module was
// being built. Generated code wraps every constructor error in a BuildError so
// the failing constructor can be identified with [errors.As].
type BuildError struct {
	// Constructor is the qualified name of the constructor that failed,
	// e.g. "database.NewConnectionSingleton".
	Constructor string
	// Err is the error returned by the constructor.
	Err error
}

// Error implements the error interface.
func (e *BuildError) Error() string {
	return fmt.Sprintf("newman: %s: %v", e.Constructor, e.Err)
}

// Unwrap returns the constructor's original error.
func (e *BuildError) Unwrap() error { return e.Err }

// binding is a registered module. provider always has the dynamic type
// func() (T, error), where T is the key the binding is stored under.
type binding struct {
	scope    Scope
	provider any
}

// Container maps types to the modules that provide them. It is the registry
// behind [Resolve]. Registering a module never builds it: values are only
// created when they are resolved.
//
// Generated code creates and fills a Container automatically (see the
// newmanContainer function in newman_gen.go), but a Container can also be
// used by hand with [RegisterFactory], [RegisterSingleton] and [Bind].
//
// A Container is safe for concurrent use. Lookups ([Resolve], [Has],
// [ScopeOf]) take no lock once registration is over: they read an immutable
// snapshot of the registry, so they scale across cores.
type Container struct {
	mu       sync.Mutex
	bindings map[reflect.Type]binding // guarded by mu
	// snapshot is an immutable copy of bindings for lock-free lookups. Bind
	// clears it and the next lookup rebuilds it, so registering n modules
	// costs O(n) and not O(n²).
	snapshot atomic.Pointer[registry]
}

// registry is an immutable snapshot of a Container's bindings.
type registry struct {
	bindings map[reflect.Type]binding
}

// NewContainer returns an empty Container.
func NewContainer() *Container {
	return &Container{bindings: make(map[reflect.Type]binding)}
}

// Types returns the registered types sorted by their string representation.
// It is intended for debugging and diagnostics.
func (c *Container) Types() []reflect.Type {
	bindings := c.view().bindings
	types := make([]reflect.Type, 0, len(bindings))
	for t := range bindings {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool { return types[i].String() < types[j].String() })
	return types
}

// Bind registers provide as the module for type T exactly as given: the
// container does not add any caching, so provide itself must honor scope.
// Generated code uses Bind because singleton modules are already backed by a
// [Lazy]. Most hand-written code should prefer [RegisterFactory] or
// [RegisterSingleton].
//
// T may be an interface type. Bind panics if provide is nil, if scope is not
// a known Scope, or if T is already registered: a type has exactly one
// provider, mirroring the generator's rules.
func Bind[T any](c *Container, scope Scope, provide func() (T, error)) {
	typ := reflect.TypeFor[T]()
	if provide == nil {
		panic(fmt.Sprintf("newman: nil provider for %v", typ))
	}
	if scope != ScopeFactory && scope != ScopeSingleton {
		panic(fmt.Sprintf("newman: invalid scope %d for %v", scope, typ))
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.bindings[typ]; exists {
		panic(fmt.Sprintf("newman: %v is already registered", typ))
	}
	c.bindings[typ] = binding{scope: scope, provider: provide}
	c.snapshot.Store(nil)
}

// view returns the current registry for reading. It must not be modified.
func (c *Container) view() *registry {
	if r := c.snapshot.Load(); r != nil {
		return r
	}
	return c.rebuildSnapshot()
}

// rebuildSnapshot is the slow path of view, kept apart so view is inlined.
func (c *Container) rebuildSnapshot() *registry {
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.snapshot.Load(); r != nil {
		return r
	}
	r := &registry{bindings: maps.Clone(c.bindings)}
	c.snapshot.Store(r)
	return r
}

// RegisterFactory registers constructor as a factory module for T: every call
// to [Resolve] invokes constructor again. It panics under the same conditions
// as [Bind].
func RegisterFactory[T any](c *Container, constructor func() (T, error)) {
	Bind(c, ScopeFactory, constructor)
}

// RegisterSingleton registers constructor as a lazy singleton module for T:
// constructor runs on the first successful [Resolve] and its result is reused
// afterwards. It panics under the same conditions as [Bind].
func RegisterSingleton[T any](c *Container, constructor func() (T, error)) {
	if constructor == nil {
		Bind[T](c, ScopeSingleton, nil) // panics with a descriptive message
	}
	lazy := new(Lazy[T])
	Bind(c, ScopeSingleton, func() (T, error) { return lazy.Get(constructor) })
}

// Infallible adapts a constructor that cannot fail to the func() (T, error)
// shape expected by [Bind], [RegisterFactory] and [RegisterSingleton]:
//
//	newman.RegisterSingleton(c, newman.Infallible(NewPostgresDB))
func Infallible[T any](constructor func() T) func() (T, error) {
	return func() (T, error) { return constructor(), nil }
}

// Resolve returns the value of the module registered for T, building it (and,
// transitively, its dependencies) if needed. T must match the registered type
// exactly; for interface modules use the interface type:
//
//	db, err := newman.Resolve[Database](c)
//
// If T is not registered, the returned error wraps [ErrNotRegistered].
// Constructor failures are returned as *[BuildError] when the module was
// produced by generated code.
//
// Reflection is used only to look the type up; the provider is invoked through
// a typed function value.
func Resolve[T any](c *Container) (T, error) {
	typ := reflect.TypeFor[T]()
	b, ok := c.view().bindings[typ]
	if !ok {
		var zero T
		return zero, fmt.Errorf("%w: %v", ErrNotRegistered, typ)
	}
	return b.provider.(func() (T, error))()
}

// MustResolve is like [Resolve] but panics on error. It is convenient in
// main functions and tests.
func MustResolve[T any](c *Container) T {
	v, err := Resolve[T](c)
	if err != nil {
		panic(err)
	}
	return v
}

// Has reports whether a module is registered for T. It never builds anything.
func Has[T any](c *Container) bool {
	_, ok := ScopeOf[T](c)
	return ok
}

// ScopeOf returns the scope of the module registered for T and whether such a
// module exists. It never builds anything.
func ScopeOf[T any](c *Container) (Scope, bool) {
	b, ok := c.view().bindings[reflect.TypeFor[T]()]
	return b.scope, ok
}
