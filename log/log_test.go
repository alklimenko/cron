package log

import "testing"

func TestNop(t *testing.T) {
	var l Logger = Nop{}

	l.Warn("warn")
	l.Info("info")
	l.Errorf("error %d", 1)
	l.Debugf("debug %d", 1)
}
