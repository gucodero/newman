// Package pg is internal to package store.
package pg

type Pool struct{}

type Conn struct{}

func NewConnSingleton() *Conn { return &Conn{} }
