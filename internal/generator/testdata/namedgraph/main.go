package main

type DB struct{}

type Cache struct{}

type Service struct{}

type Worker struct{}

//newman:named replica
func NewReplicaDBSingleton() *DB { return &DB{} }

//newman:named replica
func NewOtherReplicaDBFactory() *DB { return &DB{} }

func NewCacheSingleton() *Cache { return &Cache{} }

func NewServiceFactory(db *DB) *Service { return &Service{} }

//newman:inject c=hot
func NewWorkerFactory(c *Cache) *Worker { return &Worker{} }

func NewmanApplication(s *Service, w *Worker) {}
