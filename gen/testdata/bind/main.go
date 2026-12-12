package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/keltam-labs/newman"
)

var log []string

func record(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }

type Store interface{ Get(k string) string }

type DB struct{}

func NewDBSingleton() *DB { return &DB{} }

// SQLStore is bound to Store and io.Closer: the three modules share the
// singleton, which is closed once.
type SQLStore struct{ name string }

func (s *SQLStore) Get(k string) string { return s.name + ":" + k }
func (s *SQLStore) Close() error        { record("close %s", s.name); return nil }

//newman:bind Store
//newman:bind io.Closer
func NewSQLStoreSingleton(db *DB) *SQLStore { record("new sql"); return &SQLStore{name: "sql"} }

// A named module binds the interface with the same name.
type MemStore struct{}

func (MemStore) Get(k string) string { return "mem:" + k }

//newman:named cache
//newman:bind Store
func NewMemStoreFactory() MemStore { record("new mem"); return MemStore{} }

type Clock interface{ Now() int }

type fixed struct{ n int }

func (f fixed) Now() int { return f.n }

var ticks int

//newman:bind Clock
func NewFixedFactory() fixed { ticks++; return fixed{n: ticks} }

type Service struct {
	store, cache Store
	clock        Clock
}

// NewServiceFactory inlines nothing bound: each bound module may be replaced
// on its own.
//
//newman:inject cache=cache
func NewServiceFactory(store Store, cache Store, clock Clock) *Service {
	return &Service{store: store, cache: cache, clock: clock}
}

type Report struct{ clock Clock }

func NewReportSingleton(clock newman.Provider[Clock]) *Report {
	c, _ := clock()
	return &Report{clock: c}
}

func NewmanApplication(svc *Service, closer io.Closer, sql *SQLStore) {
	record("app: %s %s %d same: %t", svc.store.Get("a"), svc.cache.Get("b"), svc.clock.Now(), closer == io.Closer(sql))
}

// tb stands in for a *testing.T.
type tb struct{ cleanups []func() }

func (t *tb) Cleanup(f func())                  { t.cleanups = append(t.cleanups, f) }
func (t *tb) Errorf(format string, args ...any) { record("error: "+format, args...) }

type fakeStore struct{}

func (fakeStore) Get(k string) string { return "fake:" + k }

func step(name string, f func()) {
	log = nil
	f()
	fmt.Printf("%s: %s\n", name, strings.Join(log, "; "))
}

func main() {
	step("run", func() {
		if err := runApp(NewmanApplication); err != nil {
			record("error: %v", err)
		}
	})
	step("container", func() {
		c := newmanContainer()
		s, _ := newman.Resolve[Store](c)
		m, _ := newman.ResolveNamed[Store](c, "cache")
		scope, _ := newman.ScopeOf[Store](c)
		cs, _ := newman.ScopeOfNamed[Store](c, "cache")
		record("%s %s %s %s", s.Get("x"), m.Get("y"), scope, cs)
	})
	t := &tb{}
	step("replaced", func() {
		newmanReplace(t).SQLStoreSingletonAsStore(fakeStore{})
		newmanReplace(t).FixedFactoryAsClock(func() (Clock, error) { return fixed{n: 99}, nil })
		svc, _ := newmanInstance.serviceFactory()
		r, _ := newmanInstance.reportSingleton()
		sql, _ := newmanInstance.sqlStoreSingleton()
		record("%s %d report %d %s", svc.store.Get("a"), svc.clock.Now(), r.clock.Now(), sql.Get("z"))
	})
	for _, f := range t.cleanups {
		f()
	}
	step("restored", func() {
		svc, _ := newmanInstance.serviceFactory()
		record("%s", svc.store.Get("a"))
		_ = newmanClose()
	})
}
