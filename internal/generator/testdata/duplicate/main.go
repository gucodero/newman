package main

type DB struct{}

func NewDBSingleton() *DB { return &DB{} }

func NewDatabaseFactory() *DB { return &DB{} }

func NewmanApplication(*DB) {}
