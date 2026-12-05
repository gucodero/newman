// Package main is the program whose code newman generates. The patterns
// also scan another program, whose constructor no package can import.
package main

func NewmanApplication() {}

func main() { _ = runApp(NewmanApplication) }
