package newman

// Provider is a function that resolves a module of type T. A constructor
// that declares a parameter of type Provider[T] receives one instead of a T:
// calling it resolves the module then, as often as needed, following the
// module's scope. A factory builds a new value on every call; a singleton
// returns the same value every time, built on the first call.
//
// Providers let a long-lived value create short-lived ones without a
// container or a lookup by type. For example, a singleton server that needs a
// new handler per request:
//
//	func NewServerSingleton(newHandler newman.Provider[*Handler]) *Server {
//		return &Server{newHandler: newHandler}
//	}
//
//	func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
//		h, err := s.newHandler()
//		...
//	}
//
// Without the provider, the server would keep a single handler for its whole
// life (newman warns about that captive dependency). The generated code passes
// the module's method directly, so calling a provider costs the same as
// building the module, with no reflection. //newman:inject chooses named
// modules for provider parameters too.
//
// Constructors cannot return a Provider: newman creates them. A provider still
// takes part in cycle detection, because calling it from the constructor that
// receives it would recurse.
type Provider[T any] func() (T, error)

// Provider1 resolves a module whose constructor takes a value known only at
// run time: a factory with one parameter marked with //newman:arg. Calling it
// builds a new value with the argument given, and with the other parameters
// resolved as usual (assisted injection):
//
//	//newman:arg user
//	func NewReportFactory(db *sql.DB, user UserID) *Report
//
//	func NewHandlerSingleton(newReport newman.Provider1[UserID, *Report]) *Handler {
//		...
//		r, err := h.newReport(userID)
//	}
//
// A module with arguments can only be received through a provider with the
// same argument types, in the order of the constructor's parameters. The
// container holds the provider: resolve newman.Provider1[UserID, *Report]
// instead of *Report.
type Provider1[A, T any] func(A) (T, error)

// Provider2 is [Provider1] for a factory with two parameters marked with
// //newman:arg, in the order of the constructor's parameters.
type Provider2[A, B, T any] func(A, B) (T, error)

// Provider3 is [Provider1] for a factory with three parameters marked with
// //newman:arg, in the order of the constructor's parameters. For more, group
// them in a struct.
type Provider3[A, B, C, T any] func(A, B, C) (T, error)
