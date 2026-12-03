package cron

import (
	"context"
	"sync"
	"time"

	"github.com/alklimenko/cron/job"
	"github.com/alklimenko/cron/log"
)

type Func func()

type Cron interface {
	Add(schedule string, name string, p func()) error
	Start()
	Stop()
	List() []job.Info
}

func New(ctx context.Context, cfg *job.Config, log log.Logger) Cron {
	ctx2, cancel := context.WithCancel(ctx)
	c := &cron{
		config: cfg,
		ctx:    ctx2,
		cancel: cancel,
		log:    log,
	}

	return c
}

type cron struct {
	jobs      []job.Job
	mu        sync.RWMutex
	startOnce sync.Once
	config    *job.Config
	ctx       context.Context
	cancel    context.CancelFunc
	log       log.Logger
}

func (c *cron) Add(schedule string, name string, p func()) error {
	j, err := job.New(c.config, c.log, schedule, name, p)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.jobs = append(c.jobs, j)
	c.mu.Unlock()
	c.log.Debugf("📅 Добавлено задание \"%s\" с расписанием «%s»", name, schedule)
	return nil
}

func (c *cron) List() []job.Info {
	c.mu.RLock()
	jobs := make([]job.Job, len(c.jobs))
	copy(jobs, c.jobs)
	c.mu.RUnlock()

	ji := make([]job.Info, len(jobs))
	for i, j := range jobs {
		ji[i] = j.Info()
	}
	return ji
}

func (c *cron) Start() {
	c.startOnce.Do(func() {
		go func() {
			c.start()
		}()
	})
}

func getIntervalToMinute() time.Duration {
	now := time.Now()
	dSec := 59 - now.Second()
	dNSec := 1000000000 - now.Nanosecond()
	return time.Second*time.Duration(dSec) + time.Nanosecond*time.Duration(dNSec)
}

func (c *cron) start() {
	for {
		nearest := c.getNearestFireTime(time.Now())
		fired := false
		for !fired {
			if !c.waitToWholeMinute(func() {
				// Нет ни одного будущего запуска — ждём следующую минуту.
				if nearest.IsZero() {
					fired = true
					return
				}
				if !nearest.Before(time.Now()) {
					return
				}
				c.fire(nearest)
				if c.config != nil && c.config.RunMissed {
					for !nearest.IsZero() && nearest.Before(time.Now()) {
						nearest = c.getNearestFireTime(nearest)
						if !nearest.IsZero() && nearest.Before(time.Now()) {
							c.fire(nearest)
						}
					}
				}
				fired = true
			}) {
				return
			}
		}
	}
}

func (c *cron) Stop() {
	c.cancel()
}

func (c *cron) getNearestFireTime(from time.Time) time.Time {
	c.mu.RLock()
	jobs := make([]job.Job, len(c.jobs))
	copy(jobs, c.jobs)
	c.mu.RUnlock()

	var nearest time.Time
	for _, j := range jobs {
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

func (c *cron) fire(fireTime time.Time) {
	c.mu.RLock()
	jobs := make([]job.Job, len(c.jobs))
	copy(jobs, c.jobs)
	c.mu.RUnlock()

	for _, j := range jobs {
		if j.IsFire(fireTime) {
			if err := j.Run(); err != nil {
				c.log.Errorf("Ошибка запуска задания %s", j.Name())
			}
		}
	}
}

func (c *cron) waitToWholeMinute(f func()) bool {
	duration := getIntervalToMinute()

	ctx2, cancel := context.WithCancel(c.ctx)
	defer cancel()
	select {
	case <-ctx2.Done():
		c.log.Warn("Контекст завершён")
		return false
	case <-time.After(duration):
		if f != nil {
			f()
		}
		return true
	}
}
