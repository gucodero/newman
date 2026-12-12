// Package main has parameters that need a module with an identifier, for
// which the hints of the diagnostics say what to write in //newman:inject.
package main

import "github.com/keltam-labs/newman"

type Queue struct{}

//newman:named fast
func NewFastQueueSingleton() *Queue { return &Queue{} }

type Cache struct{}

func NewCacheSingleton() *Cache { return &Cache{} }

// A parameter without a name cannot be chosen with //newman:inject.
type Job struct{}

func NewJobFactory(_ *Queue) *Job { return &Job{} }

// The directive takes the name of the parameter, without its type.
type Sink struct{}

func NewSinkFactory(q newman.Provider[*Queue]) *Sink { return &Sink{} }

type Worker struct{}

//newman:inject c=hot
func NewWorkerFactory(c newman.Provider[*Cache]) *Worker { return &Worker{} }

func NewmanApplication(j *Job, s *Sink, w *Worker) {}

func main() { _ = runApp(NewmanApplication) }
