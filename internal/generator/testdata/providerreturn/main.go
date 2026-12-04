package main

import "github.com/gucodero/newman"

type T struct{}

func NewTFactory() newman.Provider[*T] { return nil }

func NewmanApplication() {}

func main() {}
