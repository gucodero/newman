// Package store has the dependencies of the struct modules.
package store

import "context"

type DB struct{ DSN string }

func NewDBSingleton() *DB { return &DB{DSN: "memory://"} }

//newman:named replica
func NewReplicaDBSingleton() *DB { return &DB{DSN: "replica://"} }

type Clock struct{}

func NewClockFactory() Clock { return Clock{} }

// Plugin is collected with newman.All.
type Plugin interface{ Name() string }

type Audit struct{}

func (Audit) Name() string { return "audit" }

//newman:bind Plugin
func NewAuditSingleton() *Audit { return &Audit{} }

// Tx is per scope; Close receives the error of the scope.
type Tx struct{ ctx context.Context }

func NewTxScoped(ctx context.Context, db *DB) *Tx { return &Tx{ctx: ctx} }

func (*Tx) Close(error) error { return nil }
