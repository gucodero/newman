package main

import "github.com/keltam-labs/newman"

type T struct{}

func NewTFactory() newman.Provider[*T] { return nil }

func NewmanApplication() {}

func main() {}
