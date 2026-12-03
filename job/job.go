package job

import (
	"fmt"
	"sync/atomic"
	"time"

	"github.com/alklimenko/cron/log"
	"github.com/alklimenko/cron/schedule"
)

type Config struct {
	RunIfAlreadyRunning bool
	RunMissed           bool
}

type Info struct {
	Name     string
	Schedule string
	Count    int32
}

type Job interface {
	Run() error
	Count() int32
	Next(from time.Time) time.Time
	Name() string
	Schedule() string
	Info() Info
	IsFire(time.Time) bool
}

func New(config *Config, log log.Logger, sched string, name string, f func()) (Job, error) {
	s, err := schedule.New(sched)
	if err != nil {
		return nil, err
	}

	return &job{
		scheduleStr: sched,
		schedule:    s,
		f:           f,
		config:      config,
		name:        name,
		log:         log,
	}, nil
}

type job struct {
	schedule    schedule.Schedule
	scheduleStr string
	name        string
	next        time.Time
	from        time.Time
	f           func()
	config      *Config
	count       atomic.Int32
	log         log.Logger
}

func (j *job) Next(from time.Time) time.Time {
	if j == nil {
		return time.Time{}
	}

	if j.from == from {
		return j.next
	}

	if !j.from.IsZero() && from.After(j.from) {
		// Нулевое j.next означает, что расписание больше никогда не сработает.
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

func (j *job) Run() error {
	if j == nil {
		return nil
	}

	if !j.config.RunIfAlreadyRunning && j.Count() > 0 {
		j.log.Info(fmt.Sprintf("⛔️ Задание \"%s\" уже запущено", j.name))
		return nil
	}

	j.log.Info(fmt.Sprintf("🏁 Запускаем задание \"%s\"", j.name))
	j.inc()
	go func() {
		defer j.dec()
		defer func() {
			if r := recover(); r != nil {
				j.log.Errorf("Паника в задании \"%s\": %v", j.name, r)
			}
		}()
		j.f()
		j.log.Info(fmt.Sprintf("✅ Задание \"%s\" отработало", j.name))
	}()
	return nil
}

func (j *job) inc() {
	if j == nil {
		return
	}
	j.count.Add(1)
}

func (j *job) dec() {
	if j == nil {
		return
	}
	j.count.Add(-1)
}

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
	return j.schedule.IsFire(t)
}
