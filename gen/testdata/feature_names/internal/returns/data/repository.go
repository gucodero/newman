package data

import "example.com/features/internal/returns/data/datasource"

type Store interface {
	Find()
}

type Repository struct {
	Source *datasource.Source
}

func (*Repository) Find() {}

//newman:bind Store
func NewRepositorySingleton(source *datasource.Source) *Repository {
	return &Repository{Source: source}
}
