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

// waitTimer waits until the scheduler creates a timer for the next minute.
func (c *fakeClock) waitTimer(t *testing.T) {
	t.Helper()
	select {
	case <-c.created:
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not create a timer")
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

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func newTestCron(t *testing.T, now time.Time, cfg job.Config) (*cron, *fakeClock) {
	t.Helper()
	clk := newFakeClock(now)
	return newCron(context.Background(), cfg, log.Nop{}, clk), clk
}

func TestFiresAtNextMinute(t *testing.T) {
	// Start mid-minute: the job scheduled for 12:01 must run at 12:01.
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("1 * * * *", "job", func() { runs.Add(1) }); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(30*time.Second + minuteTolerance)

	waitFor(t, "the 12:01 run", func() bool { return runs.Load() == 1 })
}

func TestFiresCurrentMinuteAfterLateStart(t *testing.T) {
	// Start at 12:00:30: the run scheduled for 12:00 is already due, so it is
	// replayed on the next tick instead of being lost.
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("0 * * * *", "job", func() { runs.Add(1) }); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(30*time.Second + minuteTolerance)

	waitFor(t, "the 12:00 catch-up run", func() bool { return runs.Load() == 1 })
}

func TestNoFireBeforeMinuteBoundary(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("1 * * * *", "job", func() { runs.Add(1) }); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)

	clk.Advance(29 * time.Second) // 12:00:59
	time.Sleep(20 * time.Millisecond)
	if got := runs.Load(); got != 0 {
		t.Fatalf("runs = %d before the minute boundary, want 0", got)
	}

	clk.Advance(time.Second + minuteTolerance) // 12:01:00.1
	waitFor(t, "the 12:01 run", func() bool { return runs.Load() == 1 })
}

func TestCatchUpAfterSleep(t *testing.T) {
	// 12:00:30 -> 12:05:30 replays 12:00, 12:01, 12:02, 12:03, 12:04 and 12:05.
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{
		RunIfAlreadyRunning: true,
	})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("* * * * *", "job", func() { runs.Add(1) }); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(5*time.Minute + minuteTolerance)

	waitFor(t, "all six missed runs", func() bool { return runs.Load() == 6 })

	time.Sleep(50 * time.Millisecond)
	if got := runs.Load(); got != 6 {
		t.Fatalf("runs = %d, want exactly 6", got)
	}

	// After catching up, the loop returns to one run per minute.
	clk.waitTimer(t)
	clk.Advance(30*time.Second + minuteTolerance)
	waitFor(t, "the 12:06 run", func() bool { return runs.Load() == 7 })
}

func TestCatchUpDoesNotOverlapByDefault(t *testing.T) {
	// The catch-up loop offers every missed minute to the job, but the job
	// itself refuses a second run while the first one is still going.
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var runs atomic.Int32
	if err := c.Add("* * * * *", "job", func() {
		runs.Add(1)
		started <- struct{}{}
		<-release
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(5*time.Minute + minuteTolerance)
	waitFired(t, started)

	time.Sleep(20 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}

	close(release)
	c.Stop()
	c.Wait()
}

func TestAllScheduledJobsCatchUp(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{
		RunIfAlreadyRunning: true,
	})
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
	clk.waitTimer(t)
	clk.Advance(7*time.Minute + minuteTolerance)

	// 12:00..12:07 for the minutely job; */5 matches 12:00 and 12:05.
	waitFor(t, "the catch-up runs", func() bool {
		return everyMinute.Load() == 8 && everyFiveMinutes.Load() == 2
	})

	if got := nightly.Load(); got != 0 {
		t.Fatalf("nightly job runs = %d, want 0", got)
	}
}

func TestFiresOnlyOnMatchingMinutes(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("5 * * * *", "job", func() { runs.Add(1) }); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(10*time.Minute + minuteTolerance) // 12:00..12:10, only 12:05 matches

	waitFor(t, "the 12:05 run", func() bool { return runs.Load() == 1 })
	time.Sleep(50 * time.Millisecond)
	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}

func TestAddAfterStart(t *testing.T) {
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	if err := c.Add("@yearly", "yearly", func() {}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)

	fired := make(chan struct{}, 1)
	if err := c.Add("* * * * *", "every-minute", func() {
		select {
		case fired <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	clk.Advance(time.Minute + minuteTolerance)
	waitFired(t, fired)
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
	clk.waitTimer(t)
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
	clk.waitTimer(t)
	c.Stop()

	c.Start()
	clk.waitTimer(t)
	clk.Advance(time.Minute + minuteTolerance)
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
	clk.waitTimer(t)
	clk.Advance(time.Minute + minuteTolerance)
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
	clk.waitTimer(t)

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
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{})
	t.Cleanup(c.Stop)

	var runs atomic.Int32
	if err := c.Add("1 * * * *", "job", func() {
		runs.Add(1)
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	c.Start()
	clk.waitTimer(t)
	clk.Advance(30*time.Second + minuteTolerance)

	waitFor(t, "the single run", func() bool { return runs.Load() == 1 })
	time.Sleep(50 * time.Millisecond)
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
	c, clk := newTestCron(t, time.Date(2026, 1, 1, 12, 0, 30, 0, time.UTC), job.Config{RunIfAlreadyRunning: true})
	t.Cleanup(c.Stop)

	release := make(chan struct{})
	var runs atomic.Int32
	if err := c.Add("1 * * * *", "job", func() {
		runs.Add(1)
		<-release
	}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	c.Start()
	clk.waitTimer(t)
	clk.Advance(30*time.Second + minuteTolerance)

	waitFor(t, "the job to start", func() bool { return runs.Load() == 1 })

	c.Stop()
	close(release)
	c.Wait()

	if got := runs.Load(); got != 1 {
		t.Fatalf("runs = %d, want 1", got)
	}
}
