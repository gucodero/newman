package main

import (
	"fmt"
	"io"
	"os"
)

// Logger is an interface module: constructors return the interface, so
// consumers depend on Logger rather than on a concrete type.
type Logger interface {
	Printf(format string, args ...any)
}

type writerLogger struct {
	w      io.Writer
	prefix string
}

func (l *writerLogger) Printf(format string, args ...any) {
	fmt.Fprintf(l.w, l.prefix+format+"\n", args...)
}

// NewLoggerSingleton provides the Logger singleton.
func NewLoggerSingleton(cfg *Config) Logger {
	return &writerLogger{w: os.Stdout, prefix: "[" + cfg.AppName + "] "}
}

// Config holds application settings.
type Config struct {
	AppName string
}

// NewConfigSingleton provides the Config singleton.
func NewConfigSingleton() *Config {
	return &Config{AppName: "basic"}
}

// User is a domain entity.
type User struct {
	ID   int
	Name string
}

// UserRepository stores users. It is a singleton: the whole program shares
// one repository.
type UserRepository struct {
	users []User
}

// NewUserRepositorySingleton provides the UserRepository singleton.
func NewUserRepositorySingleton(log Logger) *UserRepository {
	log.Printf("building UserRepository (runs once)")
	return &UserRepository{users: []User{{1, "Ada"}, {2, "Grace"}}}
}

// All returns every stored user.
func (r *UserRepository) All() []User { return r.users }

// UserService holds per-use state, so it is a factory: every resolution gets a
// fresh instance.
type UserService struct {
	repo  *UserRepository
	log   Logger
	calls int
}

// NewUserServiceFactory provides a new UserService on every resolution.
func NewUserServiceFactory(repo *UserRepository, log Logger) *UserService {
	return &UserService{repo: repo, log: log}
}

// ListNames returns the names of all users.
func (s *UserService) ListNames() []string {
	s.calls++
	names := make([]string, 0, len(s.repo.All()))
	for _, u := range s.repo.All() {
		names = append(names, u.Name)
	}
	return names
}
