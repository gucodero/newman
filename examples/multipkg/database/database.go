// Package database provides the DB interface module.
package database

import (
	"fmt"
	"sync/atomic"

	"github.com/keltam-labs/newman/examples/multipkg/config"
)

// DB is the storage abstraction consumed by repositories.
type DB interface {
	Query(table string) []string
}

type memoryDB struct {
	tables map[string][]string
}

func (db *memoryDB) Query(table string) []string { return db.tables[table] }

var connections, replicaConnections atomic.Int32

// Connections reports how many times NewDBSingleton ran. Because the DB is a
// lazy singleton it stays 0 until something needs it, and never exceeds 1.
func Connections() int { return int(connections.Load()) }

// ReplicaConnections reports how many times NewReplicaDBSingleton ran.
func ReplicaConnections() int { return int(replicaConnections.Load()) }

// NewDBSingleton opens the database. It returns the DB interface, so the
// module key is database.DB.
func NewDBSingleton(cfg *config.Config) (DB, error) {
	connections.Add(1)
	if cfg.DSN != "memory://demo" {
		return nil, fmt.Errorf("unsupported DSN %q", cfg.DSN)
	}
	return &memoryDB{tables: sampleTables()}, nil
}

// NewReplicaDBSingleton opens a read replica. It returns the same type as
// NewDBSingleton, database.DB, so it carries an identifier: consumers ask for
// it with //newman:inject <parameter>=replica and code resolves it with
// newman.ResolveNamed[database.DB](c, "replica").
//
//newman:named replica
func NewReplicaDBSingleton(cfg *config.Config) (DB, error) {
	replicaConnections.Add(1)
	if cfg.DSN != "memory://demo" {
		return nil, fmt.Errorf("unsupported DSN %q", cfg.DSN)
	}
	return &memoryDB{tables: sampleTables()}, nil
}

func sampleTables() map[string][]string {
	return map[string][]string{
		"users":  {"ada", "grace"},
		"orders": {"#1001", "#1002", "#1003"},
	}
}
