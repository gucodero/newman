// Command multipkg shows newman across several packages: interface modules,
// constructors returning errors, name clashes between packages and with the
// standard library, lazy singletons, factories, two instances of the same
// type (a default database and a "replica" one), a newman.Provider that gives
// a singleton a new factory value per request, newman.Resolve, and the
// *http.Server singleton, which runApp closes when it returns. main_test.go
// replaces the databases with fakes using newmanReplace.
//
// Regenerate the wiring with:
//
//	go generate ./examples/multipkg
package main

//go:generate go run github.com/keltam-labs/newman/cmd/newman ./...

import (
	"fmt"
	"log"
	nethttp "net/http"
	"net/http/httptest"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/examples/multipkg/database"
	"github.com/keltam-labs/newman/examples/multipkg/service"
)

// NewmanApplication receives fully built dependencies from runApp.
func NewmanApplication(srv *nethttp.Server, report *service.Report) error {
	report.Log.Printf("summary: %s", report.Summary())

	// Exercise the server handler without opening a port.
	rec := httptest.NewRecorder()
	srv.Handler.ServeHTTP(rec, httptest.NewRequest(nethttp.MethodGet, "/", nil))
	report.Log.Printf("GET / on %s -> %d %q", srv.Addr, rec.Code, rec.Body.String())
	return nil
}

func main() {
	fmt.Println("db connections before runApp:", database.Connections())
	if err := runApp(NewmanApplication); err != nil {
		log.Fatal(err)
	}
	fmt.Println("db connections after runApp:", database.Connections())

	// Resolve by type: the DB singleton is reused, Report is a new factory value.
	c := newmanContainer()
	db := newman.MustResolve[database.DB](c)
	r1 := newman.MustResolve[*service.Report](c)
	r2 := newman.MustResolve[*service.Report](c)
	fmt.Println("users via Resolve:", db.Query("users"))
	fmt.Println("same report instance:", r1 == r2, "- logger ids:", r1.Log.ID(), r2.Log.ID())
	fmt.Println("db connections at the end:", database.Connections())

	// Named modules: the replica is another database.DB, chosen by identifier.
	replica := newman.MustResolveNamed[database.DB](c, "replica")
	fmt.Println("named database.DB modules:", newman.Names[database.DB](c), "- orders via replica:", replica.Query("orders"))
	fmt.Println("replica connections:", database.ReplicaConnections())
}
