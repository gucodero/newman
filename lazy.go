package newman

import (
	"sync"
	"sync/atomic"
)

// Lazy holds a value that is built on first use and then cached for the rest
// of the program's life. It backs every singleton module in generated code.
//
// The zero value is ready to use. A Lazy must not be copied after first use.
//
// Unlike [sync.Once], a failed build is not cached: if the build function
// returns an error (or panics), the next call to [Lazy.Get] tries again. This
// lets transient failures, such as an unreachable database, recover.
type Lazy[T any] struct {
	mu    sync.Mutex
	done  atomic.Bool
	value T
}

// Get returns the cached value, calling build to create it if this is the
// first successful call. Concurrent callers block until the first build
// finishes, so build runs at most once successfully.
//
// build must not call Get on the same Lazy, directly or indirectly; doing so
// deadlocks. Generated code can never do this because newman rejects
// circular dependencies at generation time.
func (l *Lazy[T]) Get(build func() (T, error)) (T, error) {
	if l.done.Load() {
		return l.value, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.done.Load() {
		return l.value, nil
	}
	v, err := build()
	if err != nil {
		var zero T
		return zero, err
	}
	l.value = v
	l.done.Store(true)
	return v, nil
}

// Built reports whether the value has already been created successfully.
// It never triggers a build, which makes it useful to observe laziness.
func (l *Lazy[T]) Built() bool {
	return l.done.Load()
}
