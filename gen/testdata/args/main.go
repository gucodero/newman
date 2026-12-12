package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/keltam-labs/newman"
)

var log []string

func record(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }

type DB struct{ name string }

func NewDBSingleton() *DB { record("new db"); return &DB{name: "db"} }

type UserID string

type Region string

type Clock struct{ n int }

var ticks int

func NewClockFactory() *Clock { ticks++; return &Clock{n: ticks} }

// Report takes two values known only at run time, between its dependencies.
type Report struct {
	db     *DB
	user   UserID
	clock  *Clock
	region Region
}

//newman:arg user region
func NewReportFactory(db *DB, user UserID, clock *Clock, region Region) (*Report, error) {
	if user == "" {
		return nil, errors.New("no user")
	}
	return &Report{db: db, user: user, clock: clock, region: region}, nil
}

func (r *Report) String() string {
	return fmt.Sprintf("%s/%s@%s#%d", r.db.name, r.user, r.region, r.clock.n)
}

// A named module with one argument.
type Greeting string

//newman:named formal
//newman:arg name
func NewFormalGreetingFactory(name string) Greeting { return Greeting("Dear " + name) }

// Handler is a singleton: it keeps the providers, not the values.
type Handler struct {
	newReport   newman.Provider2[UserID, Region, *Report]
	newGreeting newman.Provider1[string, Greeting]
}

//newman:inject greet=formal
func NewHandlerSingleton(report newman.Provider2[UserID, Region, *Report], greet newman.Provider1[string, Greeting]) *Handler {
	return &Handler{newReport: report, newGreeting: greet}
}

func NewmanApplication(h *Handler, report newman.Provider2[UserID, Region, *Report]) error {
	a, err := h.newReport("ana", "eu")
	if err != nil {
		return err
	}
	b, _ := report("bob", "us")
	g, _ := h.newGreeting("Ana")
	record("app: %s %s %s", a, b, g)
	_, err = report("", "eu")
	return err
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
		record("error: %v", runApp(NewmanApplication))
	})
	step("container", func() {
		p := newman.MustResolve[newman.Provider2[UserID, Region, *Report]](newmanContainer())
		g := newman.MustResolveNamed[newman.Provider1[string, Greeting]](newmanContainer(), "formal")
		r, _ := p("cy", "ap")
		s, _ := g("Cy")
		record("%s %s has report: %t", r, s, newman.Has[*Report](newmanContainer()))
	})
	t := &tb{}
	step("replaced", func() {
		newmanReplace(t).ReportFactory(func(u UserID, r Region) (*Report, error) {
			return &Report{db: &DB{name: "fake"}, user: u, clock: &Clock{}, region: r}, nil
		})
		h, _ := newmanInstance.handlerSingleton()
		r, _ := h.newReport("dan", "eu")
		record("%s", r)
	})
	for _, f := range t.cleanups {
		f()
	}
	step("restored", func() {
		h, _ := newmanInstance.handlerSingleton()
		r, _ := h.newReport("eve", "eu")
		record("%s", r)
	})
}
