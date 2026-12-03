// Package database provides the DB interface module.
package database

import (
	"fmt"
	"sync/atomic"

	"github.com/gucodero/newman/examples/multipkg/config"
)

// DB is the storage abstraction consumed by repositories.
type DB interface {
	Query(table string) []string
}

type memoryDB struct {
	tables map[string][]string
}

func (db *memoryDB) Query(table string) []string { return db.tables[table] }

var connections atomic.Int32

// Connections reports how many times NewDBSingleton ran. Because the DB is a
// lazy singleton it stays 0 until something needs it, and never exceeds 1.
func Connections() int { return int(connections.Load()) }

// NewDBSingleton opens the database. It returns the DB interface, so the
// module key is database.DB.
func NewDBSingleton(cfg *config.Config) (DB, error) {
	connections.Add(1)
	if cfg.DSN != "memory://demo" {
		return nil, fmt.Errorf("unsupported DSN %q", cfg.DSN)
	}
	return &memoryDB{tables: map[string][]string{
		"users":  {"ada", "grace"},
		"orders": {"#1001", "#1002", "#1003"},
	}}, nil
}
