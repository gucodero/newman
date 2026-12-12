package main

import (
	"errors"
	nethttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/examples/multipkg/database"
	"github.com/keltam-labs/newman/examples/multipkg/order"
	"github.com/keltam-labs/newman/examples/multipkg/service"
	"github.com/keltam-labs/newman/examples/multipkg/transport/http"
	"github.com/keltam-labs/newman/examples/multipkg/user"
)

// The modules are process-wide, so this single test checks laziness first,
// before anything else resolves the database.
func TestLazySingletonsAndFactories(t *testing.T) {
	if n := database.Connections(); n != 0 {
		t.Fatalf("database built before first use: %d connections", n)
	}

	// Building the container registers modules but builds nothing.
	c := newmanContainer()
	if !newman.Has[database.DB](c) || database.Connections() != 0 {
		t.Fatal("container creation must not build singletons")
	}

	var report *service.Report
	err := runApp(func(srv *nethttp.Server, r *service.Report) error {
		report = r
		if srv.Addr != ":8080" {
			t.Errorf("Addr = %q", srv.Addr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if database.Connections() != 1 {
		t.Fatalf("connections = %d, want 1", database.Connections())
	}
	// order.Repository asks for the replica with //newman:inject.
	if database.ReplicaConnections() != 1 {
		t.Fatalf("replica connections = %d, want 1", database.ReplicaConnections())
	}
	replica := newman.MustResolveNamed[database.DB](c, "replica")
	if replica == newman.MustResolve[database.DB](c) {
		t.Error("the replica and the default database must be different instances")
	}
	if names := newman.Names[database.DB](c); len(names) != 1 || names[0] != "replica" {
		t.Errorf("Names[database.DB] = %v", names)
	}
	if database.ReplicaConnections() != 1 {
		t.Errorf("replica singleton rebuilt: %d connections", database.ReplicaConnections())
	}

	// Same-named constructors in different packages are distinct modules.
	if newman.MustResolve[*user.Repository](c) == nil || newman.MustResolve[*order.Repository](c) == nil {
		t.Fatal("repositories not resolvable")
	}

	r2 := newman.MustResolve[*service.Report](c)
	if r2 == report || r2.Log == report.Log {
		t.Error("factory modules must produce new instances (including their factory dependencies)")
	}
	_ = newman.MustResolve[database.DB](c)
	if database.Connections() != 1 {
		t.Errorf("singleton rebuilt: %d connections", database.Connections())
	}
}

// TestProvider checks that the singleton handler gets a new report, with a
// new logger, on every request through its newman.Provider.
func TestProvider(t *testing.T) {
	err := runApp(func(srv *nethttp.Server, _ *service.Report) error {
		get := func() string {
			rec := httptest.NewRecorder()
			srv.Handler.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/", nil))
			if rec.Code != nethttp.StatusOK || !strings.HasPrefix(rec.Body.String(), "users: [ada grace]") {
				t.Errorf("GET / -> %d %q", rec.Code, rec.Body.String())
			}
			return rec.Body.String()
		}
		if a, b := get(), get(); a == b {
			t.Errorf("two requests used the same report: %q", a)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplicationErrorIsReturned(t *testing.T) {
	want := errors.New("app failed")
	err := runApp(func(*nethttp.Server, *service.Report) error { return want })
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

// TestRunAppClosesServer checks that runApp closes the *http.Server singleton,
// which has Close() error, and that the next runApp builds a new one while
// the database, which has no Close, stays the same.
func TestRunAppClosesServer(t *testing.T) {
	var first *nethttp.Server
	if err := runApp(func(srv *nethttp.Server, _ *service.Report) error { first = srv; return nil }); err != nil {
		t.Fatal(err)
	}
	// A closed server refuses to serve, without opening a port.
	if err := first.ListenAndServe(); !errors.Is(err, nethttp.ErrServerClosed) {
		t.Errorf("ListenAndServe after runApp = %v, want http.ErrServerClosed", err)
	}
	connections := database.Connections()
	var second *nethttp.Server
	if err := runApp(func(srv *nethttp.Server, _ *service.Report) error { second = srv; return nil }); err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Error("runApp must build a new server after closing the previous one")
	}
	if database.Connections() != connections {
		t.Error("the database has no Close: it must stay built")
	}
}

// fakeDB is a database.DB for tests.
type fakeDB map[string][]string

func (db fakeDB) Query(table string) []string { return db[table] }

// TestReplace replaces the default and the "replica" databases for a subtest:
// runApp, the handler (a singleton with a newman.Provider) and Resolve see the
// fakes, and the real databases come back when the subtest ends.
func TestReplace(t *testing.T) {
	summary := func(t *testing.T) (got string) {
		t.Helper()
		if err := runApp(func(_ *nethttp.Server, r *service.Report) error { got = r.Summary(); return nil }); err != nil {
			t.Fatal(err)
		}
		return got
	}
	t.Run("fakes", func(t *testing.T) {
		newmanReplace(t).DBSingleton(fakeDB{"users": {"test"}})
		newmanReplace(t).ReplicaDBSingleton(fakeDB{"orders": {"#1"}})
		if got := summary(t); got != "users=test orders=#1" {
			t.Errorf("summary with fakes = %q", got)
		}
		rec := httptest.NewRecorder()
		newman.MustResolve[*http.Handler](newmanContainer()).ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/", nil))
		if !strings.Contains(rec.Body.String(), "users: [test]") {
			t.Errorf("handler with fakes: %q", rec.Body.String())
		}
	})
	if got := summary(t); got != "users=ada,grace orders=#1001,#1002,#1003" {
		t.Errorf("summary after the subtest = %q, want the real databases", got)
	}
}
