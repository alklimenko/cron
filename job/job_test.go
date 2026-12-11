package job_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alklimenko/cron/job"
	"github.com/alklimenko/cron/log"
)

func TestJobPanicDoesNotCrash(t *testing.T) {
	j, err := job.New(&job.Config{}, log.Nop{}, "* * * * *", "panic", func() {
		panic("boom")
	})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	if err := j.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	j.Wait()

	if got := j.Count(); got != 0 {
		t.Fatalf("Count after panic = %d, want 0", got)
	}
}

func TestJobNilValidation(t *testing.T) {
	cfg := &job.Config{}

	if _, err := job.New(nil, log.Nop{}, "* * * * *", "x", func() {}); !errors.Is(err, job.ErrNilConfig) {
		t.Fatalf("nil config: got %v, want %v", err, job.ErrNilConfig)
	}
	if _, err := job.New(cfg, nil, "* * * * *", "x", func() {}); !errors.Is(err, job.ErrNilLogger) {
		t.Fatalf("nil logger: got %v, want %v", err, job.ErrNilLogger)
	}
	if _, err := job.New(cfg, log.Nop{}, "* * * * *", "x", nil); !errors.Is(err, job.ErrNilFunc) {
		t.Fatalf("nil func: got %v, want %v", err, job.ErrNilFunc)
	}
	if _, err := job.NewContext(cfg, log.Nop{}, "* * * * *", "x", nil); !errors.Is(err, job.ErrNilFunc) {
		t.Fatalf("nil context func: got %v, want %v", err, job.ErrNilFunc)
	}
	if _, err := job.New(cfg, log.Nop{}, "bad", "x", func() {}); err == nil {
		t.Fatal("invalid schedule: expected an error")
	}
}

func TestJobNextFromZero(t *testing.T) {
	j, err := job.New(&job.Config{}, log.Nop{}, "* * * * *", "x", func() {})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	if got := j.Next(time.Time{}); got.IsZero() {
		t.Fatal("Next(zero) returned zero time")
	}
}

func TestJobNextConcurrent(t *testing.T) {
	j, err := job.New(&job.Config{}, log.Nop{}, "* * * * *", "x", func() {})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for k := 0; k < 1000; k++ {
				if j.Next(time.Unix(int64(1700000000+k+i), 0)).IsZero() {
					t.Errorf("Next returned zero")
					return
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestJobRunIfAlreadyRunning(t *testing.T) {
	var started atomic.Int32
	startedCh := make(chan struct{}, 64)
	release := make(chan struct{})

	j, err := job.New(&job.Config{RunIfAlreadyRunning: false}, log.Nop{}, "* * * * *", "x", func() {
		started.Add(1)
		startedCh <- struct{}{}
		<-release
	})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	var ready, done sync.WaitGroup
	ready.Add(64)
	done.Add(64)
	for i := 0; i < 64; i++ {
		go func() {
			ready.Done()
			ready.Wait()
			_ = j.Run()
			done.Done()
		}()
	}
	done.Wait()

	select {
	case <-startedCh:
	case <-time.After(time.Second):
		t.Fatal("job did not start")
	}
	select {
	case <-startedCh:
		t.Fatal("more than one run started")
	case <-time.After(50 * time.Millisecond):
	}

	if got := started.Load(); got != 1 {
		t.Fatalf("started %d runs, want 1", got)
	}

	close(release)
	j.Wait()

	if got := j.Count(); got != 0 {
		t.Fatalf("Count after Wait = %d, want 0", got)
	}
}

func TestJobRunContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})

	j, err := job.NewContext(&job.Config{}, log.Nop{}, "* * * * *", "x", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
	})
	if err != nil {
		t.Fatalf("job.NewContext: %v", err)
	}

	if err := j.RunContext(ctx); err != nil {
		t.Fatalf("RunContext: %v", err)
	}

	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("job did not start")
	}

	cancel()
	j.Wait()
}

func TestJobConfigCopied(t *testing.T) {
	cfg := &job.Config{}
	started := make(chan struct{}, 2)
	release := make(chan struct{})

	j, err := job.New(cfg, log.Nop{}, "* * * * *", "x", func() {
		started <- struct{}{}
		<-release
	})
	if err != nil {
		t.Fatalf("job.New: %v", err)
	}

	cfg.RunIfAlreadyRunning = true

	if err := j.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("job did not start")
	}

	if err := j.Run(); err != nil {
		t.Fatalf("Run: %v", err)
	}
	select {
	case <-started:
		t.Fatal("second run started: config was not copied")
	case <-time.After(50 * time.Millisecond):
	}

	close(release)
	j.Wait()
}
