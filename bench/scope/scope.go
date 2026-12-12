// Package scope is the graph of newman's request-scope benchmarks: each
// request begins a scope with its context and ID, resolves a handler whose two
// repositories share the request's transaction, and ends the scope, which
// commits the transaction.
//
// Regenerate the wiring with:
//
//	go generate ./bench/scope
package scope

//go:generate go run github.com/keltam-labs/newman/cmd/newman

import (
	"context"
	"errors"
)

// RequestID identifies a request.
type RequestID uint64

// NewmanScope declares the values of each request.
func NewmanScope(ctx context.Context, id RequestID) {}

// DB is shared by every request.
type DB struct{ commits int }

// NewDBSingleton opens the database.
func NewDBSingleton() *DB { return &DB{} }

// Tx is the transaction of a request.
type Tx struct {
	ctx  context.Context
	db   *DB
	done bool
}

// NewTxScoped begins the request's transaction.
func NewTxScoped(ctx context.Context, db *DB) (*Tx, error) {
	if ctx == nil {
		return nil, errors.New("no context")
	}
	return &Tx{ctx: ctx, db: db}, nil
}

// Close commits the transaction, or rolls it back if the request failed.
func (tx *Tx) Close(err error) error {
	if tx.done {
		return errors.New("transaction already closed")
	}
	tx.done = true
	return nil
}

// UserRepository and OrderRepository work in the request's transaction.
type UserRepository struct{ tx *Tx }

// NewUserRepositoryFactory builds a UserRepository.
func NewUserRepositoryFactory(tx *Tx) *UserRepository { return &UserRepository{tx: tx} }

// OrderRepository works in the request's transaction.
type OrderRepository struct {
	tx *Tx
	db *DB
}

// NewOrderRepositoryFactory builds an OrderRepository.
func NewOrderRepositoryFactory(tx *Tx, db *DB) *OrderRepository {
	return &OrderRepository{tx: tx, db: db}
}

// Handler serves one request.
type Handler struct {
	Users  *UserRepository
	Orders *OrderRepository
	ID     RequestID
}

// NewHandlerFactory builds the request's handler.
func NewHandlerFactory(users *UserRepository, orders *OrderRepository, id RequestID) *Handler {
	return &Handler{Users: users, Orders: orders, ID: id}
}

// NewmanApplication receives the database; requests begin scopes.
func NewmanApplication(db *DB) {}
