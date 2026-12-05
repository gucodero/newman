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
	// ScopeScoped modules build their value lazily, at most once per scope
	// (for example, per HTTP request), and share it within that scope.
	// Constructors named New<Name>Scoped get this scope. Only generated code
	// handles them: a Container cannot hold scoped modules.
	ScopeScoped
)

// String returns "factory", "singleton", "scoped" or "unknown".
func (s Scope) String() string {
	switch s {
	case ScopeFactory:
		return "factory"
	case ScopeSingleton:
		return "singleton"
	case ScopeScoped:
		return "scoped"
	default:
		return "unknown"
	}
}

// ErrNotRegistered is returned (wrapped) by [Resolve] and [ResolveNamed] when
// no module has been registered for the requested type, or for the requested
// type and name. Use [errors.Is] to test for it.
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

// CloseError reports that the Close method of a module returned an error
// while generated code was closing it: a singleton, when runApp returns or in
// newmanClose, or a scoped module, in the End of its scope. Every Close runs
// even if another one fails, and the errors are joined with [errors.Join].
type CloseError struct {
	// Constructor is the qualified name of the constructor that built the
	// closed value, e.g. "database.NewConnectionSingleton".
	Constructor string
	// Err is the error returned by Close.
	Err error
}

// Error implements the error interface.
func (e *CloseError) Error() string {
	return fmt.Sprintf("newman: closing %s: %v", e.Constructor, e.Err)
}

// Unwrap returns the error returned by Close.
func (e *CloseError) Unwrap() error { return e.Err }

// binding is a registered module. provider always has the dynamic type
// func() (T, error), where T is the key the binding is stored under.
type binding struct {
	scope    Scope
	provider any
}

// namedKey identifies a named module: its type and its identifier.
type namedKey struct {
	typ  reflect.Type
	name string
}

// Container maps types to the modules that provide them. It is the registry
// behind [Resolve]. Registering a module never builds it: values are only
// created when they are resolved.
//
// A type has at most one default module, registered with [Bind],
// [RegisterFactory] or [RegisterSingleton] and resolved with [Resolve], plus
// any number of named modules, each with its own identifier, registered with
// [BindNamed], [RegisterFactoryNamed] or [RegisterSingletonNamed] and
// resolved with [ResolveNamed].
//
// Generated code creates a Container automatically (see the newmanContainer
// function in newman_gen.go) with [NewLazyContainer], so its modules are only
// registered before its first lookup; a program that never resolves by type
// never pays for it. A Container can also be used by hand.
//
// A Container is safe for concurrent use. Lookups ([Resolve], [ResolveNamed],
// [Has], [ScopeOf], ...) take no lock once registration is over: they read an
// immutable snapshot of the registry, so they scale across cores.
type Container struct {
	mu       sync.Mutex
	bindings map[reflect.Type]binding // default modules, guarded by mu
	named    map[namedKey]binding     // named modules, guarded by mu; nil until the first one
	// snapshot is an immutable copy of the registry for lock-free lookups.
	// Registering clears it and the next lookup rebuilds it, so registering
	// n modules costs O(n) and not O(n²).
	snapshot atomic.Pointer[registry]
	// load, set by NewLazyContainer, registers the modules before the first
	// lookup; loadOnce makes it run once.
	load     func(*Container)
	loadOnce sync.Once
}

// registry is an immutable snapshot of a Container's modules.
type registry struct {
	bindings map[reflect.Type]binding
	named    map[namedKey]binding
}

// NewContainer returns an empty Container.
func NewContainer() *Container {
	return &Container{bindings: make(map[reflect.Type]binding)}
}

// NewLazyContainer returns a Container whose modules are registered by load,
// which runs once, right before the first lookup ([Resolve], [ResolveNamed],
// [Has], [Names], [Container.Types], ...). Until then the Container costs
// one allocation; if nothing is ever looked up, load never runs. Generated
// code uses it.
//
// load registers modules with [Bind] and the other registration functions.
// It must not look anything up in the Container: that would wait for load
// itself. Modules registered by hand before the first lookup are kept, and
// load panics if it registers one of them again. If load panics, the panic
// reaches the lookup that triggered it and load does not run again.
func NewLazyContainer(load func(c *Container)) *Container {
	return &Container{bindings: make(map[reflect.Type]binding), load: load}
}

// Types returns the types that have at least one module, default or named,
// sorted by their string representation. It is intended for debugging and
// diagnostics; see [Names] for the identifiers of a type.
func (c *Container) Types() []reflect.Type {
	r := c.view()
	seen := make(map[reflect.Type]bool, len(r.bindings)+len(r.named))
	types := make([]reflect.Type, 0, len(r.bindings)+len(r.named))
	for t := range r.bindings {
		seen[t] = true
		types = append(types, t)
	}
	for k := range r.named {
		if !seen[k.typ] {
			seen[k.typ] = true
			types = append(types, k.typ)
		}
	}
	sort.Slice(types, func(i, j int) bool { return types[i].String() < types[j].String() })
	return types
}

// Bind registers provide as the default module for type T exactly as given:
// the container does not add any caching, so provide itself must honor scope.
// Generated code uses Bind because singleton modules are already backed by a
// [Lazy]. Most hand-written code should prefer [RegisterFactory] or
// [RegisterSingleton].
//
// T may be an interface type. Bind panics if provide is nil, if scope is not
// ScopeFactory or ScopeSingleton (a Container cannot hold scoped modules), or
// if T already has a default module: a type has at most one default provider,
// mirroring the generator's rules.
func Bind[T any](c *Container, scope Scope, provide func() (T, error)) {
	c.bind(reflect.TypeFor[T](), "", scope, provide, provide == nil)
}

// BindNamed is like [Bind] for the module of type T identified by name. The
// generated code uses it for constructors marked with //newman:named.
//
// It panics if name is empty, if provide is nil, if scope is not ScopeFactory
// or ScopeSingleton (a Container cannot hold scoped modules), or if T already
// has a module with that name.
func BindNamed[T any](c *Container, name string, scope Scope, provide func() (T, error)) {
	typ := reflect.TypeFor[T]()
	if name == "" {
		panic(fmt.Sprintf("newman: empty name for %v; use Bind for the default module", typ))
	}
	c.bind(typ, name, scope, provide, provide == nil)
}

// bind registers provide, a func() (T, error) for typ, as the module of typ
// identified by name ("" for the default module).
func (c *Container) bind(typ reflect.Type, name string, scope Scope, provide any, nilProvider bool) {
	checkBinding(typ, name, scope, nilProvider)
	b := binding{scope: scope, provider: provide}
	c.mu.Lock()
	defer c.mu.Unlock()
	if name == "" {
		if _, exists := c.bindings[typ]; exists {
			panic(fmt.Sprintf("newman: %v is already registered", typ))
		}
		c.bindings[typ] = b
	} else {
		key := namedKey{typ, name}
		if c.named == nil {
			c.named = make(map[namedKey]binding)
		}
		if _, exists := c.named[key]; exists {
			panic(fmt.Sprintf("newman: %v named %q is already registered", typ, name))
		}
		c.named[key] = b
	}
	c.snapshot.Store(nil)
}

// checkBinding panics on a registration the container cannot hold.
func checkBinding(typ reflect.Type, name string, scope Scope, nilProvider bool) {
	what := typ.String()
	if name != "" {
		what += fmt.Sprintf(" named %q", name)
	}
	if nilProvider {
		panic("newman: nil provider for " + what)
	}
	if scope == ScopeScoped {
		panic("newman: a container cannot hold scoped modules (" + what + "); they live in the scopes of generated code")
	}
	if scope != ScopeFactory && scope != ScopeSingleton {
		panic(fmt.Sprintf("newman: invalid scope %d for %s", scope, what))
	}
}

// view returns the current registry for reading. It must not be modified.
func (c *Container) view() *registry {
	if r := c.snapshot.Load(); r != nil {
		return r
	}
	return c.rebuildSnapshot()
}

// rebuildSnapshot is the slow path of view, kept apart so view is inlined.
// It runs the lazy load first, outside mu because load registers modules.
func (c *Container) rebuildSnapshot() *registry {
	if c.load != nil {
		c.loadOnce.Do(func() { c.load(c) })
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if r := c.snapshot.Load(); r != nil {
		return r
	}
	r := &registry{bindings: maps.Clone(c.bindings), named: maps.Clone(c.named)}
	c.snapshot.Store(r)
	return r
}

// RegisterFactory registers constructor as the default factory module for T:
// every call to [Resolve] invokes constructor again. It panics under the same
// conditions as [Bind].
func RegisterFactory[T any](c *Container, constructor func() (T, error)) {
	Bind(c, ScopeFactory, constructor)
}

// RegisterFactoryNamed is like [RegisterFactory] for the module of type T
// identified by name. It panics under the same conditions as [BindNamed].
func RegisterFactoryNamed[T any](c *Container, name string, constructor func() (T, error)) {
	BindNamed(c, name, ScopeFactory, constructor)
}

// RegisterSingleton registers constructor as the default lazy singleton
// module for T: constructor runs on the first successful [Resolve] and its
// result is reused afterwards. It panics under the same conditions as [Bind].
func RegisterSingleton[T any](c *Container, constructor func() (T, error)) {
	Bind(c, ScopeSingleton, lazily(constructor))
}

// RegisterSingletonNamed is like [RegisterSingleton] for the module of type T
// identified by name. It panics under the same conditions as [BindNamed].
func RegisterSingletonNamed[T any](c *Container, name string, constructor func() (T, error)) {
	BindNamed(c, name, ScopeSingleton, lazily(constructor))
}

// lazily returns a provider that calls constructor until it succeeds and then
// returns its value; nil for a nil constructor, which Bind reports.
func lazily[T any](constructor func() (T, error)) func() (T, error) {
	if constructor == nil {
		return nil
	}
	lazy := new(Lazy[T])
	return func() (T, error) { return lazy.Get(constructor) }
}

// Infallible adapts a constructor that cannot fail to the func() (T, error)
// shape expected by [Bind], [RegisterFactory] and [RegisterSingleton]:
//
//	newman.RegisterSingleton(c, newman.Infallible(NewPostgresDB))
func Infallible[T any](constructor func() T) func() (T, error) {
	return func() (T, error) { return constructor(), nil }
}

// Resolve returns the value of the default module registered for T, building
// it (and, transitively, its dependencies) if needed. T must match the
// registered type exactly; for interface modules use the interface type:
//
//	db, err := newman.Resolve[Database](c)
//
// Named modules are not considered: use [ResolveNamed] for them. If T has no
// default module, the returned error wraps [ErrNotRegistered].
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

// ResolveNamed returns the value of the module of type T identified by name,
// building it if needed:
//
//	replica, err := newman.ResolveNamed[*sql.DB](c, "replica")
//
// If there is no such module, the returned error wraps [ErrNotRegistered].
func ResolveNamed[T any](c *Container, name string) (T, error) {
	typ := reflect.TypeFor[T]()
	b, ok := c.view().named[namedKey{typ, name}]
	if !ok {
		var zero T
		return zero, fmt.Errorf("%w: %v named %q", ErrNotRegistered, typ, name)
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

// MustResolveNamed is like [ResolveNamed] but panics on error.
func MustResolveNamed[T any](c *Container, name string) T {
	v, err := ResolveNamed[T](c, name)
	if err != nil {
		panic(err)
	}
	return v
}

// Has reports whether T has a default module. It never builds anything.
func Has[T any](c *Container) bool {
	_, ok := ScopeOf[T](c)
	return ok
}

// HasNamed reports whether T has a module identified by name. It never builds
// anything.
func HasNamed[T any](c *Container, name string) bool {
	_, ok := ScopeOfNamed[T](c, name)
	return ok
}

// ScopeOf returns the scope of the default module of T and whether such a
// module exists. It never builds anything.
func ScopeOf[T any](c *Container) (Scope, bool) {
	b, ok := c.view().bindings[reflect.TypeFor[T]()]
	return b.scope, ok
}

// ScopeOfNamed returns the scope of the module of T identified by name and
// whether such a module exists. It never builds anything.
func ScopeOfNamed[T any](c *Container, name string) (Scope, bool) {
	b, ok := c.view().named[namedKey{reflect.TypeFor[T](), name}]
	return b.scope, ok
}

// Names returns the identifiers of the named modules of T, sorted. The
// default module, if any, is not included. It never builds anything.
func Names[T any](c *Container) []string {
	typ := reflect.TypeFor[T]()
	var names []string
	for k := range c.view().named {
		if k.typ == typ {
			names = append(names, k.name)
		}
	}
	sort.Strings(names)
	return names
}
