package app

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

type Pool struct{}

// Without NewmanApplication there is no runApp to build it (a warning).
//
//newman:eager
func NewPoolSingleton() *Pool { return &Pool{} }
