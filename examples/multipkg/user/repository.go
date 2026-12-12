// Package user contains the user repository.
package user

import "github.com/keltam-labs/newman/examples/multipkg/database"

// Repository reads users.
type Repository struct {
	db database.DB
}

// NewRepositorySingleton has the same name as order.NewRepositorySingleton;
// newman disambiguates the generated module names with the package name.
func NewRepositorySingleton(db database.DB) *Repository {
	return &Repository{db: db}
}

// Names returns all user names.
func (r *Repository) Names() []string { return r.db.Query("users") }
