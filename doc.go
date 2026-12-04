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
//     thread-safe lazy holder ([Lazy]) and a typed service container
//     ([Container], [Resolve]).
//
// # Conventions
//
// A top-level function is a constructor when its name starts with "New"
// (or "new" for constructors that live in the generated package) and ends with
// one of these suffixes:
//
//	func NewUserRepositorySingleton(db *sql.DB) *UserRepository  // one lazy instance
//	func NewUserServiceFactory(r *UserRepository) *UserService   // new instance per resolution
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
// At run time, named modules are resolved with [ResolveNamed].
//
// # Providers
//
// A parameter of type [Provider][T] depends on T but receives a function that
// resolves the module when called: a new value per call for a factory, the
// same instance for a singleton. It lets a singleton create per-request values
// without a container:
//
//	func NewHandlerSingleton(newReport newman.Provider[*Report]) *Handler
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
// # Resolving by type
//
// Besides runApp, the generated newmanContainer function returns a
// [*Container] where every module is registered lazily, so any module can be
// resolved by type:
//
//	svc, err := newman.Resolve[*UserService](newmanContainer())
package newman
