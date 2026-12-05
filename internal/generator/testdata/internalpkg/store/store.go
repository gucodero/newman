// Package store has a module whose type belongs to its internal package.
package store

import "github.com/gucodero/newman/internal/generator/testdata/internalpkg/store/internal/pg"

type Store struct{}

func NewPoolSingleton() *pg.Pool { return &pg.Pool{} }

func NewStoreSingleton(p *pg.Pool, c *pg.Conn) *Store { return &Store{} }
