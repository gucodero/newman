// Package config provides application settings.
package config

import (
	"errors"
	"os"
)

// Config holds application settings.
type Config struct {
	DSN  string
	Addr string
}

// NewConfigSingleton reads the configuration from the environment. It returns
// an error, so the generated code propagates it as a *newman.BuildError.
func NewConfigSingleton() (*Config, error) {
	cfg := &Config{DSN: os.Getenv("APP_DSN"), Addr: ":8080"}
	if cfg.DSN == "" {
		cfg.DSN = "memory://demo"
	}
	if cfg.DSN == "invalid" {
		return nil, errors.New("APP_DSN is invalid")
	}
	return cfg, nil
}
