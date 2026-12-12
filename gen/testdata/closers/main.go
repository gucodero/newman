// Package main has singletons with Close methods, and others that depend on
// them, for the generated close and newmanClose.
package main

import (
	"errors"
	"fmt"

	"github.com/keltam-labs/newman"
)

// closed records the Close calls, in order.
var closed []string

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

// DB has Close() error.
type DB struct{ cfg *Config }

func NewDBSingleton(cfg *Config) (*DB, error) { return &DB{cfg}, nil }
func (*DB) Close() error                      { closed = append(closed, "db"); return errors.New("db already closed") }

// Repo has Close() error and depends on DB: it is closed first.
type Repo struct{ db *DB }

func NewRepoSingleton(db *DB) *Repo { return &Repo{db} }
func (*Repo) Close() error          { closed = append(closed, "repo"); return nil }

// Users has no Close but keeps the DB: it is reset, not closed.
type Users struct{ db *DB }

func NewUsersSingleton(db *DB) *Users { return &Users{db} }

// Cache is a value whose Close has a pointer receiver and no result.
type Cache struct{ n int }

func NewCacheSingleton() Cache { return Cache{} }
func (c *Cache) Close()        { closed = append(closed, "cache") }

// Session is a factory with Close: newman never closes factory values.
type Session struct{ db *DB }

func NewSessionFactory(db *DB) *Session { return &Session{db} }
func (*Session) Close() error           { closed = append(closed, "session"); return nil }

// Worker keeps a Session, which keeps the DB: it is reset.
type Worker struct{ s *Session }

func NewWorkerSingleton(s *Session) *Worker { return &Worker{s} }

// Odd and Counter have methods called Close that newman does not call.
type Odd struct{}

func NewOddSingleton() *Odd { return &Odd{} }
func (*Odd) Close(int)      {}

type Counter struct{}

func NewCounterSingleton() *Counter { return &Counter{} }
func (*Counter) Close() int         { return 0 }

func NewmanApplication(r *Repo, u *Users, c Cache, w *Worker, o *Odd, n *Counter, cfg *Config) {}

// main is run by TestCloseRuns with the generated file overlaid.
func main() {
	cfg, _ := newmanInstance.configSingleton()
	users, _ := newmanInstance.usersSingleton()
	err := runApp(NewmanApplication)
	var ce *newman.CloseError
	fmt.Println("closed:", closed)
	fmt.Println("error:", err, errors.As(err, &ce) && ce.Constructor == "main.NewDBSingleton")
	cfg2, _ := newmanInstance.configSingleton()
	users2, _ := newmanInstance.usersSingleton()
	fmt.Println("config kept:", cfg == cfg2, "users rebuilt:", users != users2)
	closed = nil
	fmt.Println("second close:", newmanClose(), closed)
}
