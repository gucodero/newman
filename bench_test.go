package newman_test

// Benchmarks of the runtime package. Run them with history and comparison
// against previous runs through `go run ./bench` (see bench/README.md).

import (
	"testing"

	"github.com/keltam-labs/newman"
)

type benchDB struct{ dsn string }

type benchService struct{ db *benchDB }

type benchUnregistered struct{}

// benchSink keeps results alive so the compiler cannot drop the work.
var benchSink any

func newBenchDB() (*benchDB, error) { return &benchDB{dsn: "memory://bench"}, nil }

// benchContainer returns a container with a built default singleton
// (*benchDB), a built named one ("replica") and a factory (*benchService) that
// depends on the default singleton.
func benchContainer() *newman.Container {
	c := newman.NewContainer()
	newman.RegisterSingleton(c, newBenchDB)
	newman.RegisterFactory(c, func() (*benchService, error) {
		db, err := newman.Resolve[*benchDB](c)
		if err != nil {
			return nil, err
		}
		return &benchService{db: db}, nil
	})
	newman.RegisterSingletonNamed(c, "replica", newBenchDB)
	newman.MustResolve[*benchDB](c)
	newman.MustResolveNamed[*benchDB](c, "replica")
	return c
}

// BenchmarkLazyGet measures the hot path of a singleton: the value is built.
func BenchmarkLazyGet(b *testing.B) {
	var l newman.Lazy[*benchDB]
	_, _ = l.Get(newBenchDB)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := l.Get(newBenchDB)
		benchSink = v
	}
}

// BenchmarkLazyGetParallel is BenchmarkLazyGet from every core at once.
func BenchmarkLazyGetParallel(b *testing.B) {
	var l newman.Lazy[*benchDB]
	_, _ = l.Get(newBenchDB)
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var v *benchDB
		for pb.Next() {
			v, _ = l.Get(newBenchDB)
		}
		_ = v
	})
}

// BenchmarkLazyFirstBuild measures the first, building, call of a singleton.
func BenchmarkLazyFirstBuild(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var l newman.Lazy[*benchDB]
		v, _ := l.Get(newBenchDB)
		benchSink = v
	}
}

// BenchmarkResolveSingleton resolves an already built singleton by type.
func BenchmarkResolveSingleton(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := newman.Resolve[*benchDB](c)
		benchSink = v
	}
}

// BenchmarkResolveSingletonParallel is BenchmarkResolveSingleton from every
// core at once: it exposes lock contention in the container.
func BenchmarkResolveSingletonParallel(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var v *benchDB
		for pb.Next() {
			v, _ = newman.Resolve[*benchDB](c)
		}
		_ = v
	})
}

// BenchmarkResolveNamed resolves an already built named singleton.
func BenchmarkResolveNamed(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := newman.ResolveNamed[*benchDB](c, "replica")
		benchSink = v
	}
}

// BenchmarkResolveNamedParallel is BenchmarkResolveNamed from every core at
// once.
func BenchmarkResolveNamedParallel(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		var v *benchDB
		for pb.Next() {
			v, _ = newman.ResolveNamed[*benchDB](c, "replica")
		}
		_ = v
	})
}

// BenchmarkResolveFactory resolves a factory that depends on a singleton.
func BenchmarkResolveFactory(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, _ := newman.Resolve[*benchService](c)
		benchSink = v
	}
}

// BenchmarkResolveNotRegistered measures the error path of Resolve.
func BenchmarkResolveNotRegistered(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := newman.Resolve[*benchUnregistered](c)
		benchSink = err
	}
}

// BenchmarkHas measures the registration lookup without building anything.
func BenchmarkHas(b *testing.B) {
	c := benchContainer()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchSink = newman.Has[*benchService](c)
	}
}

// BenchmarkRegister measures creating a container and registering two modules.
func BenchmarkRegister(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		c := newman.NewContainer()
		newman.RegisterSingleton(c, newBenchDB)
		newman.RegisterFactory(c, newman.Infallible(func() *benchService { return &benchService{} }))
		benchSink = c
	}
}
