package log

type Logger interface {
	Warn(msg string)
	Info(msg string)
	Errorf(msg string, args ...any)
	Debugf(msg string, args ...any)
}
