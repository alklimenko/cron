// Package job contains a scheduled job implementation.
package job

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alklimenko/cron/log"
	"github.com/alklimenko/cron/schedule"
)

// Config controls job execution.
type Config struct {
	// RunIfAlreadyRunning allows a new run to start while a previous one is
	// still running.
	RunIfAlreadyRunning bool
	// RunMissed replays every run that was missed while the process was
	// suspended. Without it, each job that missed at least one run is still
	// started once after waking up.
	RunMissed bool
}

// Info is a snapshot of a job's state.
type Info struct {
	Name     string
	Schedule string
	Count    int32
}

// Job is a single scheduled task.
type Job interface {
	Run() error
	RunContext(context.Context) error
	Wait()
	Count() int32
	Next(from time.Time) time.Time
	Name() string
	Schedule() string
	Info() Info
	IsFire(time.Time) bool
}

var (
	// ErrNilConfig is returned when a nil Config is passed to New.
	ErrNilConfig = errors.New("job: nil config")
	// ErrNilLogger is returned when a nil logger is passed to New.
	ErrNilLogger = errors.New("job: nil logger")
	// ErrNilFunc is returned when a nil job function is passed to New.
	ErrNilFunc = errors.New("job: nil function")
)

// New creates a job whose function does not receive a context.
func New(config *Config, logger log.Logger, sched string, name string, f func()) (Job, error) {
	if f == nil {
		return nil, ErrNilFunc
	}
	return NewContext(config, logger, sched, name, func(context.Context) { f() })
}

// NewContext creates a job whose function receives the scheduler context.
func NewContext(config *Config, logger log.Logger, sched string, name string, f func(context.Context)) (Job, error) {
	if config == nil {
		return nil, ErrNilConfig
	}
	if logger == nil {
		return nil, ErrNilLogger
	}
	if f == nil {
		return nil, ErrNilFunc
	}

	s, err := schedule.New(sched)
	if err != nil {
		return nil, err
	}

	cfg := *config
	return &job{
		scheduleStr: sched,
		schedule:    s,
		f:           f,
		config:      cfg,
		name:        name,
		log:         logger,
	}, nil
}

type job struct {
	schedule    schedule.Schedule
	scheduleStr string
	name        string

	nextMu sync.Mutex
	next   time.Time
	from   time.Time

	f       func(context.Context)
	config  Config
	count   atomic.Int32
	running atomic.Bool
	wg      sync.WaitGroup
	log     log.Logger
}

// Next returns the next fire time after from. The result is cached for
// repeated calls with the same from value.
func (j *job) Next(from time.Time) time.Time {
	if j == nil {
		return time.Time{}
	}

	j.nextMu.Lock()
	defer j.nextMu.Unlock()

	if !j.from.IsZero() && j.from.Equal(from) {
		return j.next
	}

	if !j.from.IsZero() && from.After(j.from) {
		// A zero j.next means that the schedule will never fire again.
		if j.next.IsZero() {
			return time.Time{}
		}
		if from.Before(j.next) {
			return j.next
		}
	}

	j.from = from
	j.next = j.schedule.Next(from)
	return j.next
}

// Run executes the job in a new goroutine without a context.
func (j *job) Run() error {
	return j.RunContext(context.Background())
}

// RunContext executes the job in a new goroutine and passes ctx to it.
func (j *job) RunContext(ctx context.Context) error {
	if j == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return nil
	}

	if !j.config.RunIfAlreadyRunning {
		if !j.running.CompareAndSwap(false, true) {
			j.log.Info(fmt.Sprintf("⛔️ Задание \"%s\" уже запущено", j.name))
			return nil
		}
	}

	j.wg.Add(1)
	j.count.Add(1)
	j.log.Info(fmt.Sprintf("🏁 Запускаем задание \"%s\"", j.name))

	go func() {
		defer j.wg.Done()
		defer j.count.Add(-1)
		if !j.config.RunIfAlreadyRunning {
			defer j.running.Store(false)
		}
		defer func() {
			if r := recover(); r != nil {
				j.log.Errorf("Паника в задании \"%s\": %v\n%s", j.name, r, debug.Stack())
			}
		}()

		j.f(ctx)
		j.log.Info(fmt.Sprintf("✅ Задание \"%s\" отработало", j.name))
	}()

	return nil
}

// Wait blocks until all currently running invocations of the job finish. It
// must not be called concurrently with Run when no invocation is running.
func (j *job) Wait() {
	if j == nil {
		return
	}
	j.wg.Wait()
}

// Count returns the number of currently running invocations.
func (j *job) Count() int32 {
	if j == nil {
		return 0
	}
	return j.count.Load()
}

func (j *job) Schedule() string {
	if j == nil {
		return ""
	}
	return j.scheduleStr
}

func (j *job) Name() string {
	if j == nil {
		return ""
	}
	return j.name
}

func (j *job) Info() Info {
	return Info{
		Name:     j.Name(),
		Schedule: j.Schedule(),
		Count:    j.Count(),
	}
}

func (j *job) IsFire(t time.Time) bool {
	if j == nil || j.schedule == nil {
		return false
	}
	return j.schedule.IsFire(t)
}
