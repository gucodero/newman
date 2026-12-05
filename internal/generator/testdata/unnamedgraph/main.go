// Package main depends, outside a scope, on a value of NewmanScope whose
// parameter has no name.
package main

type RequestID string

func NewmanScope(_ RequestID) {}

func NewmanApplication(id RequestID) {}

func main() { _ = runApp(NewmanApplication) }
