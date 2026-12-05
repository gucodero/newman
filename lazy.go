package newman

import (
	"sync"
	"sync/atomic"
)

// Lazy holds a value that is built on first use and then cached until
// [Lazy.Reset]. It backs every singleton module in generated code and, in
// each scope, every scoped module.
//
// The zero value is ready to use. A Lazy must not be copied after first use.
//
// Unlike [sync.Once], a failed build is not cached: if the build function
// returns an error (or panics), a later call to [Lazy.Get] tries again. This
// lets transient failures, such as an unreachable database, recover.
//
// Callers that were already waiting for a build that fails receive that
// build's error instead of retrying one after another, so a slow failure
// (say, a connection timeout) under concurrent load costs one timeout, not
// one per waiting caller.
type Lazy[T any] struct {
	done atomic.Bool
	// failures counts failed builds. A caller reads it before waiting for
	// the lock; if it changed meanwhile, a build failed while the caller was
	// waiting and the caller returns that build's error.
	failures atomic.Uint64
	mu       sync.Mutex
	value    T
	err      error // error of the last failed build, guarded by mu
}

// Get returns the cached value, calling build to create it if this is the
// first successful call. Concurrent callers block until the build in
// progress finishes: they share its value or, if it fails, its error. build
// runs at most once successfully.
//
// Once the value is built, Get is a single atomic load with no lock and no
// deferred call.
//
// build must not call Get on the same Lazy, directly or indirectly; doing so
// deadlocks. Generated code can never do this because newman rejects
// circular dependencies at generation time.
func (l *Lazy[T]) Get(build func() (T, error)) (T, error) {
	if l.done.Load() {
		return l.value, nil
	}
	return l.getSlow(build)
}

// getSlow builds the value. It is kept apart so the fast path of Get does not
// pay for the lock and the deferred unlock.
func (l *Lazy[T]) getSlow(build func() (T, error)) (T, error) {
	seen := l.failures.Load()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done.Load() {
		return l.value, nil
	}
	if l.failures.Load() != seen {
		// A build failed while this caller was waiting: share its error.
		var zero T
		return zero, l.err
	}
	v, err := build()
	if err != nil {
		l.err = err
		l.failures.Add(1)
		var zero T
		return zero, err
	}
	l.value, l.err = v, nil
	l.done.Store(true)
	return v, nil
}

// Reset empties the holder and returns the value it held, if any, so that the
// next [Lazy.Get] builds a new one. Generated code uses it to close singletons
// once runApp returns and scoped modules in End, and to drop a replaced
// singleton and the singletons that kept its value when a test replaces a
// module or ends.
//
// Reset must not run while other goroutines call Get on the same Lazy: a Get
// already past its fast path could read the value while Reset clears it.
func (l *Lazy[T]) Reset() (T, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	var zero T
	if !l.done.Load() {
		return zero, false
	}
	v := l.value
	l.value, l.err = zero, nil
	l.done.Store(false)
	return v, true
}

// Set stores v as the built value, as if a build had returned it. Generated
// code uses it to replace singletons in tests. Like Reset, it must not run
// while other goroutines call Get on the same Lazy.
func (l *Lazy[T]) Set(v T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.value, l.err = v, nil
	l.done.Store(true)
}

// Built reports whether the value has already been created successfully.
// It never triggers a build, which makes it useful to observe laziness.
func (l *Lazy[T]) Built() bool {
	return l.done.Load()
}
