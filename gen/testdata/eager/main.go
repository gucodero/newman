package main

import (
	"errors"
	"fmt"
	"strings"
)

var log []string

func record(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }

type Config struct{}

//newman:eager
func NewConfigSingleton() *Config { record("new config"); return &Config{} }

var failDB bool

type DB struct{}

func (*DB) Close() error { record("close db"); return nil }

// NewDBSingleton is eager and depends on another eager singleton, built
// first whatever the order of the constructors.
//
//newman:eager
func NewDBSingleton(cfg *Config) (*DB, error) {
	if failDB {
		return nil, errors.New("unreachable")
	}
	record("new db")
	return &DB{}, nil
}

// Metrics is eager though NewmanApplication does not use it.
type Metrics struct{}

//newman:eager
func NewAMetricsSingleton() *Metrics { record("new metrics"); return &Metrics{} }

// Cache stays lazy: nothing uses it.
type Cache struct{}

func NewCacheSingleton() *Cache { record("new cache"); return &Cache{} }

func NewmanApplication(cfg *Config) { record("app") }

func step(name string, f func()) {
	log = nil
	f()
	fmt.Printf("%s: %s\n", name, strings.Join(log, "; "))
}

func main() {
	step("run", func() { record("err: %v", runApp(NewmanApplication)) })
	failDB = true
	step("db fails", func() { record("err: %v", runApp(NewmanApplication)) })
}
