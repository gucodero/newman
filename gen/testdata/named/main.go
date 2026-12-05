package main

import "fmt"

type DB struct{ Name string }

// NewDBSingleton provides the default *DB.
func NewDBSingleton() *DB { return &DB{Name: "primary"} }

//newman:named replica
func NewReplicaDBSingleton() *DB { return &DB{Name: "replica"} }

// NewAnalyticsDBFactory has documentation before its directive.
//
//newman:named analytics
func NewAnalyticsDBFactory(primary *DB) (*DB, error) {
	return &DB{Name: "analytics of " + primary.Name}, nil
}

type Report struct{ Main, Read *DB }

//newman:inject read=replica
func NewReportFactory(main *DB, read *DB) *Report { return &Report{Main: main, Read: read} }

//newman:inject a=analytics
//newman:inject r=replica
func NewmanApplication(rep *Report, a *DB, r *DB) { fmt.Println(rep, a, r) }
