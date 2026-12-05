// Package main has functions that more than one rule matches.
package main

type HTTPClient struct{}

// Both rules match it.
func NewHTTPClient() *HTTPClient { return &HTTPClient{} }

type DB struct{}

// The convention and a rule match it.
func NewDBSingleton() *DB { return &DB{} }

func NewmanApplication() {}

func main() { _ = runApp(NewmanApplication) }
