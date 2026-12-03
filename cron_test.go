package cron_test

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/alklimenko/colorlog"
	"github.com/alklimenko/cron"
	"github.com/alklimenko/cron/job"
)

func Test_cron(t *testing.T) {
	c := job.Config{
		RunIfAlreadyRunning: true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute*11)
	defer cancel()

	cr := cron.New(ctx, &c, colorlog.New())
	_ = cr.Add("* * * * *", "Тест 1", func() {
		n := rand.Int31n(10) + 1
		time.Sleep(time.Duration(n) * time.Second)
		println("1")
	})

	_ = cr.Add("0/3 * * * *", "Тест 2", func() {
		n := rand.Int31n(15) + 1
		time.Sleep(time.Duration(n) * time.Second)
		println("2")
	})

	_ = cr.Add("7/7 * * * *", "Тест 3", func() {
		n := rand.Int31n(20) + 1
		time.Sleep(time.Duration(n) * time.Second)
		println("3")
	})

	cr.Start()

	select {
	case <-ctx.Done():
		cancel()
	}
}
