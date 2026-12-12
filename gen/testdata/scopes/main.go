// Package main uses scopes; TestScopesRun runs its main with the generated
// file overlaid.
package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/keltam-labs/newman"
)

// log records constructor calls and Close calls.
var log []string

func record(format string, args ...any) { log = append(log, fmt.Sprintf(format, args...)) }

// RequestID is a value of each scope.
type RequestID string

// NewmanScope declares the values that each scope receives.
func NewmanScope(ctx context.Context, id RequestID) {}

type DB struct{}

func NewDBSingleton() *DB { record("new db"); return &DB{} }

// Tx is one per scope; Close receives the result of the scope.
type Tx struct{ id RequestID }

func NewTxScoped(ctx context.Context, db *DB, id RequestID) (*Tx, error) {
	if id == "bad" {
		return nil, errors.New("no tx")
	}
	record("begin %s", id)
	return &Tx{id}, nil
}

func (tx *Tx) Close(err error) error {
	if err != nil {
		record("rollback %s", tx.id)
		return errors.New("rollback failed")
	}
	record("commit %s", tx.id)
	return nil
}

// Repo is a factory that needs a scope: it shares the scope's Tx.
type Repo struct{ tx *Tx }

func NewRepoFactory(tx *Tx) *Repo { return &Repo{tx} }

// Audit is scoped and closed without the result.
type Audit struct{ id RequestID }

func NewAuditScoped(id RequestID) *Audit { return &Audit{id} }
func (a *Audit) Close()                  { record("audit %s", a.id) }

// Clock is a plain factory, inlined into Service.
type Clock struct{}

func NewClockFactory() Clock { return Clock{} }

// Service is scoped and gets repos lazily.
type Service struct {
	users, orders *Repo
	more          newman.Provider[*Repo]
	audit         *Audit
	id            newman.Provider[RequestID]
}

func NewServiceScoped(users, orders *Repo, more newman.Provider[*Repo], audit *Audit, id newman.Provider[RequestID], _ Clock) *Service {
	return &Service{users, orders, more, audit, id}
}

// Handler is a factory that needs a scope through Service.
type Handler struct{ svc *Service }

func NewHandlerFactory(svc *Service) *Handler { return &Handler{svc} }

func NewmanApplication(db *DB) { record("app") }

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
	step("app", func() { _ = runApp(NewmanApplication) })
	step("request a", func() {
		s := newmanBeginScope(context.Background(), "a")
		h, err := s.handlerFactory()
		more, _ := h.svc.more()
		id, _ := h.svc.id()
		h2, _ := s.handlerFactory()
		record("same tx: %v, same service: %v, id: %s", h.svc.users.tx == h.svc.orders.tx && more.tx == h.svc.users.tx, h.svc == h2.svc, id)
		record("end: %v", s.End(err))
		record("end again: %v", s.End(nil))
	})
	step("request b fails", func() {
		s := newmanBeginScope(context.Background(), "b")
		_, _ = s.serviceScoped()
		record("end: %v", s.End(errors.New("handler failed")))
	})
	step("request bad", func() {
		s := newmanBeginScope(context.Background(), "bad")
		_, err := s.handlerFactory()
		record("resolve: %v", err)
		record("end: %v", s.End(err))
	})
	step("unused scope", func() {
		s := newmanBeginScope(context.Background(), "c")
		record("end: %v", s.End(nil))
	})
	t := &tb{}
	step("replaced tx", func() {
		newmanReplace(t).TxScoped(func() (*Tx, error) { record("fake tx"); return &Tx{"fake"}, nil })
		s := newmanBeginScope(context.Background(), "d")
		h, _ := s.handlerFactory()
		record("tx: %s", h.svc.users.tx.id)
		record("end: %v", s.End(nil))
	})
	step("restored", func() {
		t.cleanups[0]()
		s := newmanBeginScope(context.Background(), "e")
		_, _ = s.repoFactory()
		record("end: %v", s.End(nil))
	})
}
