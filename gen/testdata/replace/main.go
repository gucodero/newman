// Package main replaces modules with newmanReplace; TestReplaceRuns runs its
// main with the generated file overlaid.
package main

import (
	"fmt"
	"strings"

	"github.com/keltam-labs/newman"
)

// log records constructor calls and Close calls.
var log []string

type DB struct{ name string }

func NewDBSingleton() *DB  { log = append(log, "new db"); return &DB{"real db"} }
func (d *DB) Close() error { log = append(log, "close "+d.name); return nil }

// Repo keeps the DB: replacing the DB builds it again.
type Repo struct{ db *DB }

func NewRepoSingleton(db *DB) *Repo { return &Repo{db} }

// A, B and C are factories; C inlines B and A.
type A struct{ name string }

func NewAFactory() *A { return &A{"real a"} }

type B struct{ a *A }

func NewBFactory(a *A) *B { return &B{a} }

type C struct {
	b    *B
	repo *Repo
}

func NewCFactory(b *B, repo *Repo) *C { return &C{b, repo} }

// Svc keeps a C, which keeps an A: replacing A builds it again.
type Svc struct{ c *C }

func NewSvcSingleton(c *C) *Svc { return &Svc{c} }

// Pool calls its provider while it is built and keeps the DB: replacing the
// DB builds it again too.
type Pool struct{ db *DB }

func NewPoolSingleton(db newman.Provider[*DB]) (*Pool, error) {
	d, err := db()
	return &Pool{d}, err
}

func NewmanApplication(c *C, svc *Svc, pool *Pool) {
	log = append(log, fmt.Sprintf("app: c=%s/%s svc=%s pool=%s", c.b.a.name, c.repo.db.name, svc.c.b.a.name, pool.db.name))
}

// tb stands in for a *testing.T.
type tb struct{ cleanups []func() }

func (t *tb) Cleanup(f func()) { t.cleanups = append(t.cleanups, f) }
func (t *tb) Errorf(format string, args ...any) {
	log = append(log, "error: "+fmt.Sprintf(format, args...))
}
func (t *tb) end() {
	for i := len(t.cleanups) - 1; i >= 0; i-- {
		t.cleanups[i]()
	}
}

func step(name string, f func()) {
	log = nil
	f()
	fmt.Printf("%s: %s\n", name, strings.Join(log, "; "))
}

func main() {
	step("real", func() { _ = runApp(NewmanApplication) })
	t := &tb{}
	step("replace", func() {
		_, _ = newmanInstance.repoSingleton() // built with the real DB
		_, _ = newmanInstance.poolSingleton() // and so is this one
		newmanReplace(t).DBSingleton(&DB{"fake db"})
		newmanReplace(t).AFactory(func() (*A, error) { return &A{"fake a"}, nil })
	})
	step("run twice", func() { _ = runApp(NewmanApplication); _ = runApp(NewmanApplication) })
	step("end", t.end)
	step("restored", func() { _ = runApp(NewmanApplication) })
}
