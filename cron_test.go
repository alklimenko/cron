package cron

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alklimenko/colorlog"

	"github.com/alklimenko/cron/job"
	"github.com/alklimenko/cron/log"
)

// ColorLog is the logger used in the examples, so keep the interface
// compatible at compile time.
var _ log.Logger = (*colorlog.ColorLog)(nil)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeTimer
	created chan struct{}
}

type fakeTimer struct {
	clock   *fakeClock
	at      time.Time
	ch      chan time.Time
	stopped bool
}

func newFakeClock(now time.Time) *fakeClock {
	return &fakeClock{
		now:     now,
		created: make(chan struct{}, 64),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) timer {
	c.mu.Lock()
	t := &fakeTimer{
		clock: c,
		at:    c.now.Add(d),
		ch:    make(chan time.Time, 1),
	}
	c.timers = append(c.timers, t)
	c.mu.Unlock()

	select {
	case c.created <- struct{}{}:
	default:
	}
	return t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now

	var ready, rest []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.at.After(now) {
			ready = append(ready, t)
		} else {
			rest = append(rest, t)
		}
	}
	c.timers = rest
	c.mu.Unlock()

	for _, t := range ready {
		t.ch <- t.at
	}
}

func (c *fakeClock) waitTimerAt(t *testing.T, want time.Time) {
	t.Helper()

	deadline := time.After(2 * time.Second)
	for {
		c.mu.Lock()
		found := false
		for _, tm := range c.timers {
			if !tm.stopped && tm.at.Equal(want) {
				found = true
				break
			}
		}
		c.mu.Unlock()
		if found {
			return
		}

		select {
		case <-c.created:
		case <-deadline:
			t.Fatalf("scheduler did not create a timer at %v", want)
		}
	}
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped {
		return false
	}
	t.stopped = true
	return true
}

func waitFired(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not fire")
	}
}

func newTestCron(t *testing.T, now time.Time, cfg job.Config) (*cron, *fakeClock) {
	t.Helper()
	clk := newFakeClock(now)
	return newCron(context.Background(), cfg, log.Nop{}, clk), clk
}

func TestAddAfterStart(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	if err := c.Add("@yearly", "yearly", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	fired := make(chan struct{}, 1)
	if err := c.Add("* * * * *", "every-minute", func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(time.Minute)
	waitFired(t, fired)
}

func TestRunMissed(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{
		RunMissed:           true,
		RunIfAlreadyRunning: true,
	})
	t.Cleanup(c.Stop)

	fired := make(chan struct{}, 10)
	if err := c.Add("* * * * *", "job", func() {
		fired <- struct{}{}
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(3 * time.Minute)

	for i := 0; i < 3; i++ {
		waitFired(t, fired)
	}
}

func TestRunMissedDisabled(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("* * * * *", "job", func() {
		runs.Add(1)
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(3 * time.Minute)

	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want exactly 1 (missed runs are disabled)", got)
	}
	time.Sleep(50 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d after catch-up window, want 1", got)
	}
}

func TestAllMissedJobsRun(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var everyMinute, everyFiveMinutes, nightly atomic.Int32
	add := func(sched string, runs *atomic.Int32) {
		t.Helper()
		if err := c.Add(sched, sched, func() { runs.Add(1) }); err != nil {
			t.Fatalf("Add: %v", err)
		}
	}
	add("* * * * *", &everyMinute)
	add("*/5 * * * *", &everyFiveMinutes)
	add("0 3 * * *", &nightly)

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(7 * time.Minute)

	deadline := time.Now().Add(2 * time.Second)
	for (everyMinute.Load() != 1 || everyFiveMinutes.Load() != 1) && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}

	if got := everyMinute.Load(); got != 1 {
		t.Fatalf("every-minute job runs = %d, want 1", got)
	}
	if got := everyFiveMinutes.Load(); got != 1 {
		t.Fatalf("every-five-minutes job runs = %d, want 1", got)
	}
	if got := nightly.Load(); got != 0 {
		t.Fatalf("nightly job runs = %d, want 0", got)
	}
}

func TestStopPreventsFiring(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	fired := make(chan struct{}, 1)
	if err := c.Add("* * * * *", "job", func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	c.Stop()

	clk.Advance(3 * time.Minute)
	select {
	case <-fired:
		t.Fatal("job fired after Stop")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestRestart(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	fired := make(chan struct{}, 1)
	if err := c.Add("* * * * *", "job", func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	c.Stop()

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(time.Minute)
	waitFired(t, fired)
}

func TestAddContextCancellation(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(func() {
		c.Stop()
		c.Wait()
	})

	started := make(chan struct{})
	done := make(chan struct{})
	if err := c.AddContext("* * * * *", "job", func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(done)
	}); err != nil {
		t.Fatalf("AddContext: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(time.Minute)
	waitFired(t, started)

	c.Stop()
	waitFired(t, done)
}

func TestNewNilDefaults(t *testing.T) {
	// Passing nil explicitly is the behavior under test.
	c := New(nil, nil, nil) //nolint:staticcheck // nil must be accepted
	if err := c.Add("* * * * *", "job", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if got := len(c.List()); got != 1 {
		t.Fatalf("List length = %d, want 1", got)
	}
	c.Start()
	c.Stop()
}

func TestParentContextCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	clk := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	c := newCron(parent, job.Config{}, log.Nop{}, clk)

	if err := c.Add("* * * * *", "job", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))

	cancel()
	c.Stop() // must return once the scheduler observes the parent cancellation
}

func TestStopBeforeStart(t *testing.T) {
	c, _ := newTestCron(t, time.Now(), job.Config{})

	c.Stop() // no-op
	c.Stop() // idempotent

	if err := c.Add("* * * * *", "job", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	c.Stop()
}

func TestStartIdempotent(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("* * * * *", "job", func() {
		runs.Add(1)
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(time.Minute)

	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}

func TestAddInvalidSchedule(t *testing.T) {
	c, _ := newTestCron(t, time.Now(), job.Config{})

	if err := c.Add("not a schedule", "job", func() {}); err == nil {
		t.Fatal("Add with invalid schedule: expected an error")
	}
}

func TestAddNilFunc(t *testing.T) {
	c, _ := newTestCron(t, time.Now(), job.Config{})

	if err := c.Add("* * * * *", "job", nil); !errors.Is(err, job.ErrNilFunc) {
		t.Fatalf("Add nil func: got %v, want %v", err, job.ErrNilFunc)
	}
	if err := c.AddContext("* * * * *", "job", nil); !errors.Is(err, job.ErrNilFunc) {
		t.Fatalf("AddContext nil func: got %v, want %v", err, job.ErrNilFunc)
	}
}

func TestList(t *testing.T) {
	c, _ := newTestCron(t, time.Now(), job.Config{})
	if err := c.Add("* * * * *", "one", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := c.Add("@daily", "two", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	list := c.List()
	if len(list) != 2 {
		t.Fatalf("List length = %d, want 2", len(list))
	}
	if list[0].Name != "one" || list[0].Schedule != "* * * * *" {
		t.Fatalf("unexpected first job: %+v", list[0])
	}
	if list[1].Name != "two" || list[1].Schedule != "@daily" {
		t.Fatalf("unexpected second job: %+v", list[1])
	}
}

func TestWaitBlocksForRunningJob(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{RunIfAlreadyRunning: true})
	t.Cleanup(c.Stop)

	release := make(chan struct{})
	var runs atomic.Int32
	if err := c.Add("* * * * *", "job", func() {
		runs.Add(1)
		<-release
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimerAt(t, time.Date(2026, 1, 1, 12, 1, 0, 0, time.UTC))
	clk.Advance(time.Minute)

	deadline := time.Now().Add(2 * time.Second)
	for runs.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if runs.Load() == 0 {
		t.Fatal("job did not start")
	}

	c.Stop()
	close(release)
	c.Wait()

	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}
