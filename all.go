package newman

// All holds every module of type T: a constructor or NewmanApplication that
// declares a parameter of type All[T] receives the default module of T, if
// there is one, followed by the named ones in the order of their identifiers.
// Factories build a new value and singletons give their instance, as when
// they are received one by one:
//
//	//newman:named users
//	func NewUsersRouteSingleton(db *sql.DB) Route
//
//	//newman:named orders
//	func NewOrdersRouteSingleton(db *sql.DB) Route
//
//	func NewRouterSingleton(routes newman.All[Route]) *Router
//
// Modules added with //newman:bind count, so All[Store] collects the stores
// that return a concrete type too. A collection with no module is empty, and
// the generator warns about it. All[T] can also be received through a
// [Provider], to collect the modules again on every call, and resolved from a
// [Container], as long as some constructor or NewmanApplication receives an
// All[T], directly or as a Provider[All[T]]: the generator only adds the
// collection when a parameter needs it; otherwise Resolve returns
// [ErrNotRegistered].
//
// Constructors cannot return an All: newman builds it.
type All[T any] []T
