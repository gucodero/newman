// Package main calls runApp with a function that does not take the modules,
// and the constructor of a struct module that does not exist, which a structs
// rule matches: newman reports both, with the generated code in place, as the
// build would.
package main

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

func NewmanApplication(c *Config) {}

func main() {
	_ = runApp(func() {})
	_ = NewTypoService()
}
