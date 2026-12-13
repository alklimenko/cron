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
		wake:   make(chan struct{}, 1),
	}
}

type cron struct {
	parent context.Context
	config job.Config
	log    log.Logger
	clock  clock
	wake   chan struct{}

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

	c.stateMu.Lock()
	running := c.running
	c.stateMu.Unlock()
	if running {
		c.notify()
	}
	return nil
}

func (c *cron) notify() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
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

	for {
		if ctx.Err() != nil {
			return
		}

		now := c.clock.Now()
		nearest := c.getNearestFireTime(now)
		if nearest.IsZero() {
			// There is no future run at all. Add wakes the scheduler up.
			if !c.wait(ctx, time.Time{}) {
				return
			}
			continue
		}

		if !nearest.After(now) {
			if !c.fireDue(ctx, nearest) {
				return
			}
			continue
		}

		if !c.wait(ctx, nearest) {
			return
		}
		if ctx.Err() != nil {
			return
		}

		// The timer fired: the precomputed run is due. A wake from Add,
		// on the other hand, requires recomputing the nearest run.
		if !c.clock.Now().Before(nearest) {
			if !c.fireDue(ctx, nearest) {
				return
			}
		}
	}
}

func (c *cron) fireDue(ctx context.Context, due time.Time) bool {
	c.fire(ctx, due)
	if ctx.Err() != nil {
		return false
	}

	if c.config.RunMissed {
		return c.fireAllMissed(ctx, due)
	}

	return c.fireMissedJobs(ctx, due)
}

// fireAllMissed replays every run that was skipped while the process was
// suspended. A job scheduled every minute can therefore produce many runs.
func (c *cron) fireAllMissed(ctx context.Context, since time.Time) bool {
	cur := since
	for {
		next := c.getNearestFireTime(cur)
		if next.IsZero() || next.After(c.clock.Now()) {
			return true
		}
		c.fire(ctx, next)
		if ctx.Err() != nil {
			return false
		}
		cur = next
	}
}

// fireMissedJobs starts every job that missed at least one run, but only once
// per job. Jobs that fired at since have already been handled by fire.
func (c *cron) fireMissedJobs(ctx context.Context, since time.Time) bool {
	now := c.clock.Now()

	for _, j := range c.snapshotJobs() {
		if ctx.Err() != nil {
			return false
		}
		if j.IsFire(since) {
			continue
		}

		next := j.Next(since)
		if next.IsZero() || next.After(now) {
			continue
		}

		if err := j.RunContext(ctx); err != nil {
			c.log.Errorf("Ошибка запуска задания %s: %v", j.Name(), err)
		}
	}

	return true
}

func (c *cron) wait(ctx context.Context, until time.Time) bool {
	var (
		ch <-chan time.Time
		t  timer
	)
	if !until.IsZero() {
		d := until.Sub(c.clock.Now())
		if d <= 0 {
			return true
		}
		t = c.clock.NewTimer(d)
		ch = t.C()
		defer t.Stop()
	}

	select {
	case <-ctx.Done():
		return false
	case <-c.wake:
		return true
	case <-ch:
		return true
	}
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

func (c *cron) getNearestFireTime(from time.Time) time.Time {
	var nearest time.Time
	for _, j := range c.snapshotJobs() {
		t := j.Next(from)
		if t.IsZero() {
			continue
		}
		if nearest.IsZero() || t.Before(nearest) {
			nearest = t
		}
	}
	return nearest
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
