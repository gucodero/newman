package newman_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gucodero/newman"
)

func TestLazyBuildsOnceConcurrently(t *testing.T) {
	var l newman.Lazy[*int]
	var calls atomic.Int32
	build := func() (*int, error) {
		calls.Add(1)
		v := 42
		return &v, nil
	}

	const n = 64
	results := make([]*int, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := l.Get(build)
			if err != nil {
				t.Error(err)
			}
			results[i] = v
		}()
	}
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("build called %d times, want 1", calls.Load())
	}
	for _, r := range results {
		if r != results[0] {
			t.Fatal("goroutines got different instances")
		}
	}
}

func TestLazyDoesNotCacheErrors(t *testing.T) {
	var l newman.Lazy[string]
	if _, err := l.Get(func() (string, error) { return "", errors.New("first") }); err == nil {
		t.Fatal("expected error")
	}
	if l.Built() {
		t.Fatal("Built() = true after failure")
	}
	v, err := l.Get(func() (string, error) { return "ok", nil })
	if err != nil || v != "ok" || !l.Built() {
		t.Fatalf("Get = %q, %v, built=%v", v, err, l.Built())
	}
	// The cached value wins over any later build function.
	v, _ = l.Get(func() (string, error) { return "other", nil })
	if v != "ok" {
		t.Fatalf("cached value = %q, want ok", v)
	}
}

func TestLazyRecoversFromPanic(t *testing.T) {
	var l newman.Lazy[int]
	func() {
		defer func() { _ = recover() }()
		_, _ = l.Get(func() (int, error) { panic("boom") })
	}()
	v, err := l.Get(func() (int, error) { return 7, nil })
	if err != nil || v != 7 {
		t.Fatalf("Get after panic = %d, %v", v, err)
	}
}
