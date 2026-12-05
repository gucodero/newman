// Package main has an eager singleton and a NewmanApplication that is not
// valid: the only problem to report is that of NewmanApplication.
package main

type Config struct{}

//newman:eager
func NewConfigSingleton() *Config { return &Config{} }

func NewmanApplication(c *Config) int { return 0 }

func main() { _ = runApp(NewmanApplication) }
