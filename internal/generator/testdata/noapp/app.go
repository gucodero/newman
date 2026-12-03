package app

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }
