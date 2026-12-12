// Package app is the dependency graph used by newman's benchmarks: a small
// service shaped like a real one (configuration, database, cache,
// repositories, request-scoped services and a handler), wired by the code
// that newman generates in newman_gen.go.
//
// Regenerate the wiring with:
//
//	go generate ./bench/app
package app

//go:generate go run github.com/keltam-labs/newman/cmd/newman

import (
	"errors"
	"sync/atomic"

	"github.com/keltam-labs/newman"
)

// Config is the application configuration.
type Config struct {
	DSN       string
	CacheSize int
}

// NewConfigSingleton loads the configuration.
func NewConfigSingleton() (*Config, error) {
	return &Config{DSN: "memory://bench", CacheSize: 128}, nil
}

// Logger is injected as an interface.
type Logger interface{ Log(msg string) }

type nopLogger struct{}

func (nopLogger) Log(string) {}

// NewLoggerSingleton returns a logger that discards everything.
func NewLoggerSingleton() Logger { return nopLogger{} }

// DB is the database, injected as an interface.
type DB interface{ Query(q string) int }

type memDB struct{ dsn string }

func (d *memDB) Query(q string) int { return len(q) + len(d.dsn) }

// NewDBSingleton opens the database.
func NewDBSingleton(cfg *Config) (DB, error) {
	if cfg.DSN == "" {
		return nil, errors.New("empty DSN")
	}
	return &memDB{dsn: cfg.DSN}, nil
}

// Cache is a shared cache.
type Cache struct{ size int }

// NewCacheSingleton creates the cache.
func NewCacheSingleton(cfg *Config) *Cache { return &Cache{size: cfg.CacheSize} }

// UserRepository reads users.
type UserRepository struct {
	db    DB
	cache *Cache
}

// NewUserRepositorySingleton creates the user repository.
func NewUserRepositorySingleton(db DB, cache *Cache) *UserRepository {
	return &UserRepository{db: db, cache: cache}
}

// OrderRepository reads orders.
type OrderRepository struct{ db DB }

// NewOrderRepositorySingleton creates the order repository.
func NewOrderRepositorySingleton(db DB) *OrderRepository { return &OrderRepository{db: db} }

// RequestContext is created for every resolution, like per-request state.
type RequestContext struct{ ID uint64 }

var requestIDs atomic.Uint64

// NewRequestContextFactory creates the state of a request.
func NewRequestContextFactory() *RequestContext {
	return &RequestContext{ID: requestIDs.Add(1)}
}

// UserService is request scoped.
type UserService struct {
	repo *UserRepository
	log  Logger
	req  *RequestContext
}

// NewUserServiceFactory creates a user service.
func NewUserServiceFactory(repo *UserRepository, log Logger, req *RequestContext) *UserService {
	return &UserService{repo: repo, log: log, req: req}
}

// OrderService is request scoped and can fail to build.
type OrderService struct {
	repo  *OrderRepository
	users *UserService
	log   Logger
	req   *RequestContext
}

// NewOrderServiceFactory creates an order service.
func NewOrderServiceFactory(repo *OrderRepository, users *UserService, log Logger, req *RequestContext) (*OrderService, error) {
	if repo == nil {
		return nil, errors.New("nil repository")
	}
	return &OrderService{repo: repo, users: users, log: log, req: req}, nil
}

// Handler serves a request.
type Handler struct {
	users  *UserService
	orders *OrderService
	log    Logger
}

// NewHandlerFactory creates the handler of a request.
func NewHandlerFactory(users *UserService, orders *OrderService, log Logger) *Handler {
	return &Handler{users: users, orders: orders, log: log}
}

// Server is a singleton that builds a Handler per request through a
// newman.Provider, without a container.
type Server struct {
	newHandler newman.Provider[*Handler]
}

// NewServerSingleton creates the server.
func NewServerSingleton(newHandler newman.Provider[*Handler]) *Server {
	return &Server{newHandler: newHandler}
}

// Handle builds the handler of a request.
func (s *Server) Handle() (*Handler, error) { return s.newHandler() }

// NewmanApplication is the entry point resolved by the generated runApp.
func NewmanApplication(h *Handler) error {
	if h == nil {
		return errors.New("nil handler")
	}
	return nil
}
