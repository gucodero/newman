// Package newman is a compile-time dependency injector for Go driven by naming
// conventions.
//
// newman has two halves:
//
//   - A code generator (cmd/newman) that scans your packages, discovers
//     constructors by their name suffix, builds a directed acyclic graph of
//     their dependencies and writes a newman_gen.go file that wires everything
//     together without reflection.
//   - This small runtime package, used by the generated code, which provides a
//     thread-safe lazy holder ([Lazy]), [Provider] and a typed service
//     container ([Container], [Resolve]) for lookups decided at run time.
//
// # Conventions
//
// A top-level function is a constructor when its name starts with "New"
// (or "new" for constructors that live in the generated package) and ends with
// one of these suffixes:
//
//	func NewUserRepositorySingleton(db *sql.DB) *UserRepository  // one lazy instance
//	func NewUserServiceFactory(r *UserRepository) *UserService   // new instance per resolution
//	func NewTxScoped(db *sql.DB) (*Tx, error)                    // one instance per scope
//
// The returned type is the key of the module, and the parameters are its
// dependencies. Constructors may also return (T, error).
//
// The application entry point is a function named NewmanApplication. Its
// parameters are resolved by the generated runApp function:
//
//	func NewmanApplication(svc *UserService, log Logger) error { ... }
//
//	func main() {
//		if err := runApp(NewmanApplication); err != nil {
//			log.Fatal(err)
//		}
//	}
//
// # Providers
//
// A parameter of type [Provider][T] depends on T but receives a function that
// resolves the module when called: a new value per call for a factory, the
// same instance for a singleton. It lets a singleton create per-request values
// without a container, and is the preferred way to get values after start-up:
//
//	func NewHandlerSingleton(newReport newman.Provider[*Report]) *Handler
//
// # Several instances of a type
//
// A type has at most one default constructor plus any number of named ones,
// marked with the //newman:named directive right above the constructor.
// Consumers receive the default module unless they choose a named one with
// //newman:inject <parameter>=<name>:
//
//	//newman:named replica
//	func NewReplicaDBSingleton(cfg *Config) (*sql.DB, error)
//
//	//newman:inject db=replica
//	func NewReportFactory(db *sql.DB) *Report
//
// When the name is only known at run time, resolve it with [ResolveNamed].
//
// # Closing
//
// When runApp returns, generated code closes the singletons that were built
// and whose type has Close() error or Close(), dependents first, and joins
// their errors, as [*CloseError], to runApp's result. Code that only uses the
// container calls the generated newmanClose instead.
//
// # Replacing modules in tests
//
// The generated newmanReplace(t) replaces any module until the test ends, for
// runApp, providers, the container and every module that depends on it:
//
//	newmanReplace(t).DBSingleton(fakeDB)
//
// # Scopes
//
// A scoped module has one value per scope, such as an HTTP request, shared
// within it. The parameters of an optional NewmanScope function are the values
// each scope receives; the generated newmanBeginScope takes them, and End
// closes the scoped modules that were built, passing the result of the scope
// to a Close(error) method, so that a transaction can commit or roll back:
//
//	func NewmanScope(ctx context.Context, r *http.Request) {}
//
//	s := newmanBeginScope(ctx, r)
//	h, err := s.checkoutFactory()
//	...
//	err = s.End(err)
//
// A singleton or NewmanApplication cannot depend on a scoped module: the
// generator reports it, with the path. A [Container] holds no scoped modules.
//
// # Generating
//
// Add a go:generate directive to the package that declares NewmanApplication:
//
//	//go:generate go run github.com/gucodero/newman/cmd/newman ./...
//
// Errors such as circular dependencies, missing providers or duplicated
// providers are reported with file:line:column positions when the generator
// runs, before the program is ever compiled.
//
// # Resolving at run time
//
// For what is only known when the program runs (choosing a named instance
// from configuration, introspection, a framework that asks for values by
// type), the generated newmanContainer function returns a [*Container] where
// every module is registered lazily:
//
//	db, err := newman.ResolveNamed[*sql.DB](newmanContainer(), cfg.Region)
//
// A program that never calls newmanContainer does not link the container.
package newman
