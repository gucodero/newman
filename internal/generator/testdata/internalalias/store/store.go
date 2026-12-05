// Package store has modules of a type of its internal package.
package store

import (
	"github.com/gucodero/newman"
	"github.com/gucodero/newman/internal/generator/testdata/internalalias/store/internal/pg"
)

type Pool = pg.Pool

// Pools is how other packages can write the collection.
type Pools = newman.All[*pg.Pool]

func NewPoolSingleton() *Pool { return &Pool{} }

type Stats struct{ N int }

// The first parameter that needs the collection: generated code writes it
// like this one, as store.Pools.
func NewStatsSingleton(pools Pools) *Stats { return &Stats{N: len(pools)} }

type Store struct{ N int }

// This one writes the same type in a way that only this package can.
func NewStoreSingleton(pools newman.All[*pg.Pool]) *Store { return &Store{N: len(pools)} }
