// Package log defines the logging interface used by the scheduler.
package log

// Logger is the minimal logging interface required by cron.
type Logger interface {
	Warn(msg string)
	Info(msg string)
	Errorf(msg string, args ...any)
	Debugf(msg string, args ...any)
}

// Nop is a Logger that discards every message.
type Nop struct{}

func (Nop) Warn(string)           {}
func (Nop) Info(string)           {}
func (Nop) Errorf(string, ...any) {}
func (Nop) Debugf(string, ...any) {}
