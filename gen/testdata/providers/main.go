// Package main uses newman.Provider: of a factory, of a named factory, of a
// singleton, in a factory that another factory inlines and in
// NewmanApplication.
package main

import "github.com/keltam-labs/newman"

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

type Request struct{ cfg *Config }

func NewRequestFactory(cfg *Config) *Request { return &Request{cfg} }

//newman:named admin
func NewAdminRequestFactory(cfg *Config) (*Request, error) { return &Request{cfg}, nil }

// Server is a singleton that creates requests when it needs them: receiving
// providers, it is not a captive dependency.
type Server struct {
	newRequest, newAdmin newman.Provider[*Request]
	config               newman.Provider[*Config]
}

//newman:inject admin=admin
func NewServerSingleton(newRequest, admin newman.Provider[*Request], config newman.Provider[*Config]) *Server {
	return &Server{newRequest, admin, config}
}

type Job struct{ next newman.Provider[*Request] }

func NewJobFactory(next newman.Provider[*Request]) *Job { return &Job{next} }

type Batch struct{ job *Job }

func NewBatchFactory(job *Job) *Batch { return &Batch{job} }

func NewmanApplication(s *Server, b *Batch, newRequest newman.Provider[*Request]) {}

func main() {}
