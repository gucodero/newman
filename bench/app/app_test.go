package app

import (
	"testing"

	"github.com/keltam-labs/newman"
)

var benchSink any

// TestWiring checks the graph the benchmarks rely on: singletons are shared
// and factories are rebuilt on every resolution.
func TestWiring(t *testing.T) {
	var first *Handler
	if err := runApp(func(h *Handler) error { first = h; return nil }); err != nil {
		t.Fatal(err)
	}
	var second *Handler
	if err := runApp(func(h *Handler) error { second = h; return nil }); err != nil {
		t.Fatal(err)
	}
	if first == second || first.users == second.users || first.users.req == second.users.req {
		t.Error("factories must build new values on every resolution")
	}
	if first.users.repo != second.orders.users.repo || first.log != second.log {
		t.Error("singletons must be shared")
	}
	if err := runApp(NewmanApplication); err != nil {
		t.Fatal(err)
	}
	h := newman.MustResolve[*Handler](newmanContainer())
	if h.orders.repo != newman.MustResolve[*OrderRepository](newmanContainer()) {
		t.Error("Resolve and runApp must share singletons")
	}
	s := newman.MustResolve[*Server](newmanContainer())
	a, _ := s.Handle()
	b, _ := s.Handle()
	if a == b || a.users.repo != b.users.repo || a.users.repo != h.users.repo {
		t.Error("the provider must build a new handler per call, with the shared singletons")
	}
}

// handwritten wires the same graph by hand, the baseline for the generated code.
type handwritten struct {
	log    Logger
	users  *UserRepository
	orders *OrderRepository
}

func newHandwritten() (*handwritten, error) {
	cfg, err := NewConfigSingleton()
	if err != nil {
		return nil, err
	}
	db, err := NewDBSingleton(cfg)
	if err != nil {
		return nil, err
	}
	return &handwritten{
		log:    NewLoggerSingleton(),
		users:  NewUserRepositorySingleton(db, NewCacheSingleton(cfg)),
		orders: NewOrderRepositorySingleton(db),
	}, nil
}

func (w *handwritten) handler() (*Handler, error) {
	users := NewUserServiceFactory(w.users, w.log, NewRequestContextFactory())
	orders, err := NewOrderServiceFactory(w.orders,
		NewUserServiceFactory(w.users, w.log, NewRequestContextFactory()), w.log, NewRequestContextFactory())
	if err != nil {
		return nil, err
	}
	return NewHandlerFactory(users, orders, w.log), nil
}

// BenchmarkRunApp resolves the handler of a request through runApp, with the
// singletons already built: 6 factories and 4 singleton lookups.
func BenchmarkRunApp(b *testing.B) {
	app := func(h *Handler) error { benchSink = h; return nil }
	if err := runApp(app); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = runApp(app)
	}
}

// BenchmarkHandwritten builds the same handler wired by hand: the lower bound
// for BenchmarkRunApp.
func BenchmarkHandwritten(b *testing.B) {
	w, err := newHandwritten()
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h, _ := w.handler()
		benchSink = h
	}
}

// BenchmarkColdStart builds the whole graph from scratch, singletons included,
// as the first runApp of a process does.
func BenchmarkColdStart(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		resetModules()
		h, _ := newmanInstance.handlerFactory()
		benchSink = h
	}
}

// BenchmarkColdResolve is BenchmarkColdStart through the container: the first
// newman.Resolve of a process, which also registers every module.
func BenchmarkColdResolve(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		resetModules()
		h, _ := newman.Resolve[*Handler](newmanContainer())
		benchSink = h
	}
}

// BenchmarkResolveSingleton resolves a built singleton from the generated
// container.
func BenchmarkResolveSingleton(b *testing.B) {
	c := newmanContainer()
	newman.MustResolve[*UserRepository](c)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := newman.Resolve[*UserRepository](c)
		benchSink = v
	}
}

// BenchmarkResolveSingletonParallel is BenchmarkResolveSingleton from every
// core at once.
func BenchmarkResolveSingletonParallel(b *testing.B) {
	c := newmanContainer()
	newman.MustResolve[*UserRepository](c)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var v *UserRepository
		for pb.Next() {
			v, _ = newman.Resolve[*UserRepository](c)
		}
		_ = v
	})
}

// BenchmarkProvider builds the handler of a request through the
// newman.Provider of a singleton, as a server does per request.
func BenchmarkProvider(b *testing.B) {
	s := newman.MustResolve[*Server](newmanContainer())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h, _ := s.Handle()
		benchSink = h
	}
}

// BenchmarkResolveHandler resolves the handler factory from the generated
// container, as a middleware that resolves per request would.
func BenchmarkResolveHandler(b *testing.B) {
	c := newmanContainer()
	newman.MustResolve[*Handler](c)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := newman.Resolve[*Handler](c)
		benchSink = v
	}
}

// BenchmarkResolveHandlerParallel is BenchmarkResolveHandler from every core
// at once.
func BenchmarkResolveHandlerParallel(b *testing.B) {
	c := newmanContainer()
	newman.MustResolve[*Handler](c)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var v *Handler
		for pb.Next() {
			v, _ = newman.Resolve[*Handler](c)
		}
		_ = v
	})
}
