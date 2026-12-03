package schedule

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/samber/lo"
)

type Schedule interface {
	Next(time.Time) time.Time
	IsFire(t time.Time) bool
}

func New(sched string) (Schedule, error) {
	return parse(sched)
}

// Schedule расписание формата пять позиций, разделённых пробелом
// каждая позиция может быть:
// * - все допустимые значения
// 3-11 - диапазон значений, войдут только те числа, которые входят в диапазон
// 4/11 - интервальный список, начиная с первого числа, здесь 4, 15, 26 и т.д. До конца диапазона для позиции
// 5,6,7 - перечисление возможных значений
type schedule struct {
	schedule    string
	minutes     []int // 0-59
	hours       []int // 0-23
	daysOfMonth []int // 1-31
	months      []int // 1-12
	daysOfWeek  []int // 0-6 (7) 7 можно передать, но храниться будет 0
}

func newSchedule(sched string, minutes, hours, daysOfMonth, months, daysOfWeek []int) *schedule {
	return &schedule{
		schedule:    sched,
		minutes:     minutes,
		hours:       hours,
		daysOfMonth: daysOfMonth,
		months:      months,
		daysOfWeek:  daysOfWeek,
	}
}

type ScheduleTemplate string

const (
	Yearly   ScheduleTemplate = "@yearly"
	Annual   ScheduleTemplate = "@annual"
	Monthly  ScheduleTemplate = "@monthly"
	Weekly   ScheduleTemplate = "@weekly"
	Daily    ScheduleTemplate = "@daily"
	Midnight ScheduleTemplate = "@midnight"
	Hourly   ScheduleTemplate = "@hourly"
)

var (
	one             = []int{1}
	zero            = []int{0}
	all       []int = nil
	templates       = map[ScheduleTemplate]*schedule{
		Yearly:   newSchedule(string(Yearly), zero, zero, one, one, all),   // 0 0 1 1 *
		Annual:   newSchedule(string(Annual), zero, zero, one, one, all),   // 0 0 1 1 *
		Monthly:  newSchedule(string(Monthly), zero, zero, one, all, all),  // 0 0 1 * *
		Weekly:   newSchedule(string(Weekly), zero, zero, all, all, zero),  // 0 0 * * 0
		Daily:    newSchedule(string(Daily), zero, zero, all, all, all),    // 0 0 * * *
		Midnight: newSchedule(string(Midnight), zero, zero, all, all, all), // 0 0 * * *
		Hourly:   newSchedule(string(Hourly), zero, all, all, all, all),    // 0 * * * *
	}

	re = regexp.MustCompile("^(?:\\* |\\d{1,2}(?:[\\-/]\\d{1,2})? |\\d{1,2}(?:,\\d{1,2})* ){4}(?:\\*|\\d{1,2}(?:[\\-/]\\d{1,2})?|\\d{1,2}(?:,\\d{1,2})*)$")

	ErrInvalidScheduleFormat = errors.New("invalid schedule format")
	ErrNumbersOutOfRange     = errors.New("numbers out of range")
)

func parse(s string) (*schedule, error) {
	if s == "" {
		return nil, ErrInvalidScheduleFormat
	}
	sched, ok := templates[ScheduleTemplate(s)]
	if ok {
		return sched, nil
	}

	if !check(s) {
		return nil, ErrInvalidScheduleFormat
	}

	parts := strings.Split(s, " ")

	minutes, err := parsePart(parts[0], 0, 59)
	if err != nil {
		return nil, err
	}

	hours, err := parsePart(parts[1], 0, 23)
	if err != nil {
		return nil, err
	}

	daysOfMonth, err := parsePart(parts[2], 1, 31)
	if err != nil {
		return nil, err
	}

	months, err := parsePart(parts[3], 1, 12)
	if err != nil {
		return nil, err
	}

	daysOfWeek, err := parsePart(parts[4], 0, 7)
	if err != nil {
		return nil, err
	}
	if lo.Contains(daysOfWeek, 7) {
		daysOfWeek = lo.Filter(append(daysOfWeek, 0), func(item int, _ int) bool {
			return item < 7
		})
	}

	return &schedule{
		schedule:    s,
		minutes:     minutes,
		hours:       hours,
		daysOfMonth: daysOfMonth,
		months:      months,
		daysOfWeek:  daysOfWeek,
	}, nil
}

func mustParse(s string) *schedule {
	sched, err := parse(s)
	if err != nil {
		panic(err)
	}
	return sched
}

func check(s string) bool {
	return re.Match([]byte(s))
}

func parsePart(s string, minN, maxN int) ([]int, error) {
	if s == "*" {
		return all, nil
	}

	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")

		minNum, _ := strconv.Atoi(parts[0])
		maxNum, _ := strconv.Atoi(parts[1])

		if minNum > maxNum {
			return nil, ErrNumbersOutOfRange
		}

		if minNum < minN && maxNum < minN || minNum > maxN && maxNum > maxN {
			return nil, ErrNumbersOutOfRange
		}

		minNum = max(minNum, minN)
		maxNum = min(maxNum, maxN)

		count := maxNum - minNum + 1
		res := make([]int, count)
		for i := range count {
			res[i] = minNum + i
		}
		return res, nil
	}

	if strings.Contains(s, "/") {
		parts := strings.Split(s, "/")

		minNum, _ := strconv.Atoi(parts[0])
		period, _ := strconv.Atoi(parts[1])

		if period <= 0 {
			return nil, ErrNumbersOutOfRange
		}

		if minNum > maxN {
			return nil, ErrNumbersOutOfRange
		}

		res := make([]int, 0)
		for i := minNum; i <= maxN; i += period {
			if i >= minN {
				res = append(res, i)
			}
		}
		return res, nil
	}

	if strings.Contains(s, ",") {
		res := make([]int, 0)
		parts := strings.Split(s, ",")
		for _, part := range parts {
			num, _ := strconv.Atoi(part)
			if num >= minN && num <= maxN {
				res = append(res, num)
			}
		}
		if len(res) == 0 {
			return nil, ErrNumbersOutOfRange
		}
		return res, nil
	}

	num, _ := strconv.Atoi(s)
	if num < minN || num > maxN {
		return nil, ErrNumbersOutOfRange
	}
	return []int{num}, nil
}

// IsFire проверяем, подходит ли время под расписание
func (s *schedule) IsFire(t time.Time) bool {
	if s == nil {
		return false
	}

	if s.minutes != nil {
		if !lo.Contains(s.minutes, t.Minute()) {
			return false
		}
	}

	if s.hours != nil {
		if !lo.Contains(s.hours, t.Hour()) {
			return false
		}
	}

	if s.daysOfMonth != nil {
		if !lo.Contains(s.daysOfMonth, t.Day()) {
			return false
		}
	}

	if s.months != nil {
		if !lo.Contains(s.months, int(t.Month())) {
			return false
		}
	}

	if s.daysOfWeek == nil {
		return true
	}

	return lo.Contains(s.daysOfWeek, int(t.Weekday()))
}

func startOfMinute(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), 0, 0, t.Location())
}

func startOfHour(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, t.Location())
}

func startOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// matchDate проверяет только дату (месяц, день месяца, день недели)
func (s *schedule) matchDate(t time.Time) bool {
	if s.daysOfMonth != nil && !lo.Contains(s.daysOfMonth, t.Day()) {
		return false
	}

	if s.months != nil && !lo.Contains(s.months, int(t.Month())) {
		return false
	}

	if s.daysOfWeek != nil && !lo.Contains(s.daysOfWeek, int(t.Weekday())) {
		return false
	}

	return true
}

// Next находим время следующего запуска по расписанию
func (s *schedule) Next(from time.Time) time.Time {
	if s == nil {
		return time.Time{}
	}

	from = startOfMinute(from).Add(time.Minute)
	// Григорианский календарь повторяется каждые 400 лет, поэтому любое
	// выполнимое расписание обязано совпасть внутри этого окна.
	limit := from.AddDate(400, 0, 0)

	for from.Before(limit) {
		if !s.matchDate(from) {
			from = startOfDay(from).AddDate(0, 0, 1)
			continue
		}

		if s.hours != nil && !lo.Contains(s.hours, from.Hour()) {
			from = startOfHour(from).Add(time.Hour)
			continue
		}

		if s.minutes != nil && !lo.Contains(s.minutes, from.Minute()) {
			from = from.Add(time.Minute)
			continue
		}

		return from
	}

	return time.Time{}
}
