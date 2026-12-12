package newman_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keltam-labs/newman"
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

// TestLazyWaitersShareFailure checks that callers waiting for a build that
// fails get its error instead of retrying one after another, and that a later
// call retries.
func TestLazyWaitersShareFailure(t *testing.T) {
	const waiters = 20
	var l newman.Lazy[int]
	var builds atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	errDown := errors.New("db down")
	failing := func() (int, error) {
		if builds.Add(1) == 1 {
			close(started)
			<-release // hold the lock until every waiter is queued
		}
		return 0, errDown
	}

	var wg sync.WaitGroup
	errs := make(chan error, waiters)
	wg.Add(1)
	go func() { defer wg.Done(); _, err := l.Get(failing); errs <- err }()
	<-started
	for i := 1; i < waiters; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := l.Get(failing); errs <- err }()
	}
	time.Sleep(50 * time.Millisecond) // let the waiters block on the lock
	close(release)
	wg.Wait()
	close(errs)

	for err := range errs {
		if !errors.Is(err, errDown) {
			t.Fatalf("err = %v, want %v", err, errDown)
		}
	}
	if n := builds.Load(); n != 1 {
		t.Errorf("build ran %d times for %d concurrent callers, want 1", n, waiters)
	}

	// The failure is not cached: the next call builds again.
	v, err := l.Get(func() (int, error) { builds.Add(1); return 42, nil })
	if err != nil || v != 42 || builds.Load() != 2 {
		t.Fatalf("retry after failure: v=%d err=%v builds=%d", v, err, builds.Load())
	}
	if !l.Built() {
		t.Error("Built() = false after a successful build")
	}
}

func TestLazyReset(t *testing.T) {
	var l newman.Lazy[int]
	if _, ok := l.Reset(); ok {
		t.Fatal("Reset of an empty Lazy must report false")
	}
	builds := 0
	build := func() (int, error) { builds++; return builds, nil }
	if v, _ := l.Get(build); v != 1 {
		t.Fatalf("Get = %d, want 1", v)
	}
	if v, ok := l.Reset(); !ok || v != 1 {
		t.Fatalf("Reset = %d, %v; want 1, true", v, ok)
	}
	if l.Built() {
		t.Fatal("Built must be false after Reset")
	}
	if v, _ := l.Get(build); v != 2 {
		t.Fatalf("Get after Reset = %d, want a new value 2", v)
	}
}

func TestLazySet(t *testing.T) {
	var l newman.Lazy[int]
	l.Set(7)
	v, err := l.Get(func() (int, error) { t.Fatal("Get must not build a value set with Set"); return 0, nil })
	if v != 7 || err != nil || !l.Built() {
		t.Fatalf("Get after Set = %d, %v", v, err)
	}
	if v, ok := l.Reset(); !ok || v != 7 {
		t.Fatalf("Reset after Set = %d, %v", v, ok)
	}
}
