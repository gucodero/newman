// Package logging provides a factory logger.
package logging

import (
	"fmt"
	"sync/atomic"
)

var created atomic.Int32

// Logger prefixes messages with a sequence number that identifies the
// instance, which makes the factory scope visible.
type Logger struct {
	id int32
}

// NewLoggerFactory returns a new Logger on every resolution.
func NewLoggerFactory() *Logger {
	return &Logger{id: created.Add(1)}
}

// ID identifies the instance.
func (l *Logger) ID() int32 { return l.id }

// Printf prints a formatted line.
func (l *Logger) Printf(format string, args ...any) {
	fmt.Printf("[logger#%d] %s\n", l.id, fmt.Sprintf(format, args...))
}
