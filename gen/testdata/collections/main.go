package main

import (
	"fmt"
	"strings"

	"github.com/keltam-labs/newman"
)

var log []string

func record(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }

type Route interface{ Path() string }

type route string

func (r route) Path() string { return string(r) }

// The default module comes first, then the named ones by identifier,
// whatever the order of the constructors.

//newman:named users
func NewUsersRouteSingleton() Route { record("new users"); return route("/users") }

func NewHomeRouteSingleton() Route { record("new home"); return route("/") }

var requests int

//newman:named admin
func NewAdminRouteFactory() Route { requests++; return route(fmt.Sprintf("/admin#%d", requests)) }

// A module added by //newman:bind is collected too.
type Health struct{}

func (Health) Path() string { return "/health" }

//newman:named health
//newman:bind Route
func NewHealthSingleton() *Health { return &Health{} }

type Router struct{ routes []string }

// NewRouterFactory receives every route, and a provider that collects them
// again on every call.
func NewRouterFactory(routes newman.All[Route], again newman.Provider[newman.All[Route]]) *Router {
	r := &Router{}
	for _, rt := range routes {
		r.routes = append(r.routes, rt.Path())
	}
	more, _ := again()
	r.routes = append(r.routes, more[1].Path())
	return r
}

// Nothing provides Plugin: the collection is empty (a warning).
type Plugin interface{ Name() string }

func NewmanApplication(r *Router, plugins newman.All[Plugin]) {
	record("app: %s; plugins: %d nil: %t", strings.Join(r.routes, " "), len(plugins), plugins == nil)
}

// tb stands in for a *testing.T.
type tb struct{ cleanups []func() }

func (t *tb) Cleanup(f func())                  { t.cleanups = append(t.cleanups, f) }
func (t *tb) Errorf(format string, args ...any) { record("error: "+format, args...) }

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
		all := newman.MustResolve[newman.All[Route]](newmanContainer())
		record("%d routes, last %s", len(all), all[len(all)-1].Path())
	})
	t := &tb{}
	step("replaced", func() {
		newmanReplace(t).AdminRouteFactory(func() (Route, error) { return route("/fake"), nil })
		r, _ := newmanInstance.routerFactory()
		record("%s", strings.Join(r.routes, " "))
	})
	for _, f := range t.cleanups {
		f()
	}
}

// Sitemap keeps the routes it received, the admin factory's among them (a
// warning).
type Sitemap struct{ routes newman.All[Route] }

func NewSitemapSingleton(routes newman.All[Route]) *Sitemap { return &Sitemap{routes: routes} }
