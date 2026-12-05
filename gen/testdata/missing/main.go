package main

type Store interface{ Get() string }

type SQLStore struct{}

func (*SQLStore) Get() string { return "" }

func NewSQLStoreSingleton() *SQLStore { return &SQLStore{} }

type Config struct{}

func NewConfigSingleton() Config { return Config{} }

type Service struct{}

func NewServiceFactory(s Store, c *Config) *Service { return &Service{} }

func NewmanApplication(*Service, int) {}
