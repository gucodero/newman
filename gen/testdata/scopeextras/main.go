// Package main uses //newman:bind, //newman:arg and newman.All on modules
// that need a scope.
package main

import (
	"fmt"
	"strings"

	"github.com/keltam-labs/newman"
)

type RequestID string

func NewmanScope(id RequestID) {}

type Step interface{ Name() string }

type Tx struct{ id RequestID }

func (tx *Tx) Name() string { return "tx " + string(tx.id) }

// A scoped module bound to an interface.
//
//newman:bind Step
func NewTxScoped(id RequestID) *Tx { return &Tx{id} }

type Audit struct{ tx *Tx }

func (a Audit) Name() string { return "audit of " + a.tx.Name() }

// A factory that needs a scope, bound to the interface.
//
//newman:named audit
//newman:bind Step
func NewAuditFactory(tx *Tx) Audit { return Audit{tx} }

type Report struct {
	tx   *Tx
	page int
}

// A factory with an argument that needs a scope.
//
//newman:arg page
func NewReportFactory(tx *Tx, page int) *Report { return &Report{tx, page} }

type Handler struct {
	steps  newman.All[Step]
	report newman.Provider1[int, *Report]
	step   Step
}

func NewHandlerFactory(steps newman.All[Step], report newman.Provider1[int, *Report], step Step) *Handler {
	return &Handler{steps, report, step}
}

func NewmanApplication() {}

func main() {
	s := newmanBeginScope("a")
	h, err := s.handlerFactory()
	if err != nil {
		panic(err)
	}
	var names []string
	for _, st := range h.steps {
		names = append(names, st.Name())
	}
	r, _ := h.report(2)
	fmt.Printf("steps: %s; report page %d of %s; same tx: %t\n", strings.Join(names, ", "), r.page, r.tx.Name(), h.step.(*Tx) == r.tx)
	fmt.Printf("end: %v\n", s.End(nil))
}
