// Package order contains the order repository.
package order

import "github.com/gucodero/newman/examples/multipkg/database"

// Repository reads orders.
type Repository struct {
	db database.DB
}

// NewRepositorySingleton provides the order Repository singleton.
func NewRepositorySingleton(db database.DB) *Repository {
	return &Repository{db: db}
}

// IDs returns all order IDs.
func (r *Repository) IDs() []string { return r.db.Query("orders") }
