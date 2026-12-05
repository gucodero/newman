// Package cfg is internal to the package that receives the generated file.
package cfg

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }
