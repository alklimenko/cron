package job_test

import (
	"testing"
	"time"

	"github.com/alklimenko/cron/job"
)

type nopLogger struct{}

func (nopLogger) Warn(string)           {}
func (nopLogger) Info(string)           {}
func (nopLogger) Errorf(string, ...any) {}
func (nopLogger) Debugf(string, ...any) {}

func TestJobPanicDoesNotCrash(t *testing.T) {
	j, err := job.New(&job.Config{}, nopLogger{}, "* * * * *", "panic", func() {
		panic("boom")
	})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	if err := j.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for j.Count() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("job did not finish after panic")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
