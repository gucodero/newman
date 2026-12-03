package main

import (
	stdsync "sync"

	"github.com/gucodero/newman/internal/generator/testdata/aliases/newman"
	"github.com/gucodero/newman/internal/generator/testdata/aliases/p0"
	"github.com/gucodero/newman/internal/generator/testdata/aliases/sync"
)

var mu stdsync.Mutex

func NewMutexSingleton() *stdsync.Mutex { return &mu }

func NewmanApplication(*sync.Group, *newman.Engine, p0.Value, *stdsync.Mutex) {}

func main() { _ = runApp(NewmanApplication) }
