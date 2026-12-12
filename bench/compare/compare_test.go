package compare

import (
	"testing"

	"github.com/keltam-labs/newman"
	"github.com/keltam-labs/newman/bench/app"
	"github.com/samber/do/v2"
)

// sink keeps results alive so the compiler cannot drop the work.
var sink any

type builder struct {
	name  string
	build func() (*app.Handler, error)
}

// coldStarts build the whole graph from nothing: what the first request of a
// process pays. Every library creates its container, registers the graph if
// it has one, and builds the singletons and the handler.
func coldStarts() []builder {
	return []builder{
		{"newman", app.ColdStart},
		{"handwritten", handwrittenColdStart},
		{"wire", wireColdStart},
		{"dig", digColdStart},
		{"fx", fxColdStart},
		{"do", doColdStart},
	}
}

// requests build the request-scoped part of the graph (6 factories in newman)
// with the singletons already built: what every request pays. dig and fx are
// missing because they have no factories; every value is a singleton.
func requests(tb testing.TB) []builder {
	srv, err := app.GetServer()
	if err != nil {
		tb.Fatal(err)
	}
	if _, err := srv.Handle(); err != nil {
		tb.Fatal(err)
	}
	w, err := newHandwritten()
	if err != nil {
		tb.Fatal(err)
	}
	ws, err := wireNewSingletons()
	if err != nil {
		tb.Fatal(err)
	}
	i := newDo()
	if _, err := do.Invoke[*app.Handler](i); err != nil {
		tb.Fatal(err)
	}
	return []builder{
		// A singleton server builds each request's handler through a
		// newman.Provider: no container, no lookup.
		{"newman", srv.Handle},
		{"handwritten", w.handler},
		{"wire", func() (*app.Handler, error) { return wireRequest(ws) }},
		{"do", func() (*app.Handler, error) { return do.Invoke[*app.Handler](i) }},
	}
}

type lookup struct {
	name    string
	resolve func() (*app.UserRepository, error)
}

// lookups resolve an already built singleton from a container. wire and the
// handwritten graph have no container, and fx only populates values at start.
func lookups(tb testing.TB) []lookup {
	c := app.Container()
	dc, err := newDig()
	if err != nil {
		tb.Fatal(err)
	}
	i := newDo()
	ls := []lookup{
		{"newman", func() (*app.UserRepository, error) { return newman.Resolve[*app.UserRepository](c) }},
		{"dig", func() (*app.UserRepository, error) {
			var r *app.UserRepository
			err := dc.Invoke(func(x *app.UserRepository) { r = x })
			return r, err
		}},
		{"do", func() (*app.UserRepository, error) { return do.Invoke[*app.UserRepository](i) }},
	}
	for _, l := range ls {
		if _, err := l.resolve(); err != nil {
			tb.Fatalf("%s: %v", l.name, err)
		}
	}
	return ls
}

func TestColdStart(t *testing.T) {
	for _, l := range coldStarts() {
		h, err := l.build()
		if err != nil {
			t.Errorf("%s: %v", l.name, err)
			continue
		}
		if err := app.Check(h); err != nil {
			t.Errorf("%s: %v", l.name, err)
		}
		h2, _ := l.build()
		if app.SharesSingletons(h, h2) {
			t.Errorf("%s: two cold starts share singletons; each must build the graph from nothing", l.name)
		}
	}
}

func TestRequest(t *testing.T) {
	for _, l := range requests(t) {
		a, err := l.build()
		if err != nil {
			t.Errorf("%s: %v", l.name, err)
			continue
		}
		b, _ := l.build()
		if err := app.Check(a); err != nil {
			t.Errorf("%s: %v", l.name, err)
		}
		if !app.SharesSingletons(a, b) {
			t.Errorf("%s: requests must share the singletons", l.name)
		}
		if app.SameRequest(a, b) {
			t.Errorf("%s: requests must not share the request-scoped services", l.name)
		}
	}
}

func TestResolveSingleton(t *testing.T) {
	for _, l := range lookups(t) {
		a, _ := l.resolve()
		b, err := l.resolve()
		if err != nil || a == nil || a != b {
			t.Errorf("%s: got %p and %p (%v), want the same singleton", l.name, a, b, err)
		}
	}
}

func benchBuilders(b *testing.B, ls []builder) {
	for _, l := range ls {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				h, err := l.build()
				if err != nil {
					b.Fatal(err)
				}
				sink = h
			}
		})
	}
}

func benchBuildersParallel(b *testing.B, ls []builder) {
	for _, l := range ls {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				var h *app.Handler
				for pb.Next() {
					h, _ = l.build()
				}
				_ = h
			})
		})
	}
}

// BenchmarkColdStart builds the whole graph from nothing.
func BenchmarkColdStart(b *testing.B) { benchBuilders(b, coldStarts()) }

// BenchmarkRequest builds the request-scoped part with built singletons.
func BenchmarkRequest(b *testing.B) { benchBuilders(b, requests(b)) }

// BenchmarkRequestParallel is BenchmarkRequest from every core at once.
func BenchmarkRequestParallel(b *testing.B) { benchBuildersParallel(b, requests(b)) }

// BenchmarkResolveSingleton resolves a built singleton from the container.
func BenchmarkResolveSingleton(b *testing.B) {
	for _, l := range lookups(b) {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				r, err := l.resolve()
				if err != nil {
					b.Fatal(err)
				}
				sink = r
			}
		})
	}
}

// BenchmarkResolveSingletonParallel is BenchmarkResolveSingleton from every
// core at once.
func BenchmarkResolveSingletonParallel(b *testing.B) {
	for _, l := range lookups(b) {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				var r *app.UserRepository
				for pb.Next() {
					r, _ = l.resolve()
				}
				_ = r
			})
		})
	}
}
