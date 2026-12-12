package main

import "github.com/keltam-labs/newman"

type RequestID string

func NewmanScope(id RequestID) {}

type Tx struct{}

func NewTxScoped(id RequestID) *Tx { return &Tx{} }

type Repo struct{}

func NewRepoFactory(tx *Tx) *Repo { return &Repo{} }

type Cache struct{}

// Through a factory that needs a scope.
func NewCacheSingleton(r *Repo) *Cache { return &Cache{} }

type Pool struct{}

// Even through a provider.
func NewPoolSingleton(tx newman.Provider[*Tx]) *Pool { return &Pool{} }

func NewmanApplication(c *Cache, id RequestID) {}

// Through a collection with a scoped module, bound to the interface.
type Step interface{ Run() }

func (*Tx) Run() {}

//newman:named tx
//newman:bind Step
func NewTxStepScoped() *Tx { return &Tx{} }

type Pipeline struct{}

func NewPipelineSingleton(steps newman.All[Step]) *Pipeline { return &Pipeline{} }
