// Package cron provides a cron-like scheduler.
package cron

import (
	"context"
	"sync"
	"time"

	"github.com/alklimenko/cron/job"
	"github.com/alklimenko/cron/log"
)

// Func is a job function without a context.
type Func func()

// ContextFunc is a job function that receives the scheduler context.
type ContextFunc func(context.Context)

// Cron is a scheduler.
type Cron interface {
	Add(schedule string, name string, p Func) error
	AddContext(schedule string, name string, p ContextFunc) error
	Start()
	Stop()
	Wait()
	List() []job.Info
}

// minuteTolerance is how late the scheduler may wake up for a whole minute.
// A job is never started before its minute has actually begun.
const minuteTolerance = 100 * time.Millisecond

type timer interface {
	C() <-chan time.Time
	Stop() bool
}

type clock interface {
	Now() time.Time
	NewTimer(time.Duration) timer
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTimer(d time.Duration) timer {
	return &realTimer{t: time.NewTimer(d)}
}

type realTimer struct {
	t *time.Timer
}

func (t *realTimer) C() <-chan time.Time { return t.t.C }

func (t *realTimer) Stop() bool { return t.t.Stop() }

// New creates a scheduler. Nil ctx, cfg and logger are replaced with safe
// defaults.
func New(ctx context.Context, cfg *job.Config, logger log.Logger) Cron {
	if ctx == nil {
		ctx = context.Background()
	}
	if logger == nil {
		logger = log.Nop{}
	}
	config := job.Config{}
	if cfg != nil {
		config = *cfg
	}
	return newCron(ctx, config, logger, realClock{})
}

func newCron(parent context.Context, config job.Config, logger log.Logger, clk clock) *cron {
	return &cron{
		parent: parent,
		config: config,
		log:    logger,
		clock:  clk,
	}
}

type cron struct {
	parent context.Context
	config job.Config
	log    log.Logger
	clock  clock

	jobs []job.Job
	mu   sync.RWMutex

	stateMu sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	running bool
}

func (c *cron) Add(schedule string, name string, p Func) error {
	if p == nil {
		return job.ErrNilFunc
	}
	return c.add(schedule, name, func(context.Context) { p() })
}

func (c *cron) AddContext(schedule string, name string, p ContextFunc) error {
	if p == nil {
		return job.ErrNilFunc
	}
	return c.add(schedule, name, p)
}

func (c *cron) add(sched, name string, p func(context.Context)) error {
	j, err := job.NewContext(&c.config, c.log, sched, name, p)
	if err != nil {
		return err
	}

	c.mu.Lock()
	c.jobs = append(c.jobs, j)
	c.mu.Unlock()

	c.log.Debugf("📅 Добавлено задание \"%s\" с расписанием «%s»", name, sched)
	return nil
}

func (c *cron) List() []job.Info {
	jobs := c.snapshotJobs()
	ji := make([]job.Info, len(jobs))
	for i, j := range jobs {
		ji[i] = j.Info()
	}
	return ji
}

func (c *cron) snapshotJobs() []job.Job {
	c.mu.RLock()
	defer c.mu.RUnlock()

	jobs := make([]job.Job, len(c.jobs))
	copy(jobs, c.jobs)
	return jobs
}

// Start starts the scheduler. It is safe to call Start multiple times and
// after Stop.
func (c *cron) Start() {
	c.stateMu.Lock()
	if c.running {
		c.stateMu.Unlock()
		return
	}

	ctx, cancel := context.WithCancel(c.parent)
	done := make(chan struct{})
	c.cancel = cancel
	c.done = done
	c.running = true
	c.stateMu.Unlock()

	go c.start(ctx, done)
}

func (c *cron) start(ctx context.Context, done chan struct{}) {
	defer close(done)
	defer func() {
		c.stateMu.Lock()
		if c.done == done {
			c.running = false
		}
		c.stateMu.Unlock()
	}()

	// last is the first minute that has not been processed yet. The minute in
	// which Start was called is included, so a job scheduled for that minute
	// is not lost when Start happens slightly after its boundary.
	last := truncateToMinute(c.clock.Now())

	for {
		// Wait for the next whole minute rather than for the next scheduled
		// run. Timers stop while the computer sleeps, but this loop does not
		// rely on a timer covering the whole gap: after waking up it simply
		// sees that several minutes have passed.
		next := truncateToMinute(c.clock.Now()).Add(time.Minute)
		if !c.waitUntil(ctx, next) {
			return
		}

		// Fire every minute boundary that is already in the past, including
		// the one we just waited for. After a sleep this walks through all
		// missed minutes instead of relying on one long timer.
		limit := c.clock.Now()
		for !last.After(limit) {
			c.fire(ctx, last)
			if ctx.Err() != nil {
				return
			}
			last = last.Add(time.Minute)
		}
	}
}

// waitUntil waits for target plus a small tolerance so that the scheduler
// never fires a job before its minute has actually started. It returns false
// when the context is cancelled.
func (c *cron) waitUntil(ctx context.Context, target time.Time) bool {
	for {
		d := target.Add(minuteTolerance).Sub(c.clock.Now())
		if d <= 0 {
			return ctx.Err() == nil
		}

		t := c.clock.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return false
		case <-t.C():
			t.Stop()
		}
	}
}

// truncateToMinute removes seconds and sub-second precision from t.
func truncateToMinute(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, t.Location())
}

// Stop stops the scheduler and waits until its loop exits. The scheduler
// context is cancelled, so context-aware jobs receive the cancellation
// signal. Stop does not wait for running jobs; call Wait for that.
func (c *cron) Stop() {
	c.stateMu.Lock()
	cancel := c.cancel
	done := c.done
	c.stateMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}

// Wait blocks until all currently running jobs finish. Call it after Stop so
// that no new runs can start while Wait is blocked.
func (c *cron) Wait() {
	for _, j := range c.snapshotJobs() {
		j.Wait()
	}
}

func (c *cron) fire(ctx context.Context, fireTime time.Time) {
	for _, j := range c.snapshotJobs() {
		if ctx.Err() != nil {
			return
		}
		if !j.IsFire(fireTime) {
			continue
		}
		if err := j.RunContext(ctx); err != nil {
			c.log.Errorf("Ошибка запуска задания %s: %v", j.Name(), err)
		}
	}
}
