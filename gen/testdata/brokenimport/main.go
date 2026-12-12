package main

import "github.com/keltam-labs/newman/gen/testdata/brokenimport/broken"

func NewGreeterFactory() *broken.Greeter { return &broken.Greeter{} }

func NewmanApplication(g *broken.Greeter) {}

func main() { _ = runApp(NewmanApplication) }
