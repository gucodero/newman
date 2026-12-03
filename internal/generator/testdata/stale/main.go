package main

type Config struct{}

func NewConfigSingleton() *Config { return &Config{} }

func NewmanApplication(*Config) {}

func main() { _ = runApp(NewmanApplication) }
