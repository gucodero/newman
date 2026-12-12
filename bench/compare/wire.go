//go:build wireinject

package compare

// Regenerate wire_gen.go with `go tool wire` (or go generate, through the
// directive wire writes in wire_gen.go).

import (
	"github.com/google/wire"
	"github.com/keltam-labs/newman/bench/app"
)

var wireSingletonSet = wire.NewSet(
	app.NewConfigSingleton, app.NewLoggerSingleton, app.NewDBSingleton,
	app.NewCacheSingleton, app.NewUserRepositorySingleton, app.NewOrderRepositorySingleton,
)

var wireFactorySet = wire.NewSet(
	app.NewRequestContextFactory, app.NewUserServiceFactory,
	app.NewOrderServiceFactory, app.NewHandlerFactory,
)

// wireColdStart builds the whole graph.
func wireColdStart() (*app.Handler, error) {
	wire.Build(wireSingletonSet, wireFactorySet)
	return nil, nil
}

// wireNewSingletons builds the singletons once, at start-up.
func wireNewSingletons() (*wireSingletons, error) {
	wire.Build(wireSingletonSet, wire.Struct(new(wireSingletons), "*"))
	return nil, nil
}

// wireRequest builds the request-scoped part. Wire builds every type once per
// injector call, so the handler and the order service share one user service.
func wireRequest(s *wireSingletons) (*app.Handler, error) {
	wire.Build(wire.FieldsOf(new(*wireSingletons), "Log", "Users", "Orders"), wireFactorySet)
	return nil, nil
}
