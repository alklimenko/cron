// Package schedule parses cron expressions and computes run times.
package schedule

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Schedule is a parsed cron expression.
type Schedule interface {
	Next(time.Time) time.Time
	IsFire(t time.Time) bool
}

// New parses a cron expression.
func New(sched string) (Schedule, error) {
	return parse(sched)
}

// schedule is a five-field cron expression. A nil field means "*".
type schedule struct {
	schedule    string
	minutes     []int // 0-59
	hours       []int // 0-23
	daysOfMonth []int // 1-31
	months      []int // 1-12
	daysOfWeek  []int // 0-6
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

// ScheduleTemplate is a named schedule such as @daily.
type ScheduleTemplate string

// Supported schedule templates.
const (
	Yearly   ScheduleTemplate = "@yearly"
	Annual   ScheduleTemplate = "@annual"
	Annually ScheduleTemplate = "@annually"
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
		Annually: newSchedule(string(Annually), zero, zero, one, one, all), // 0 0 1 1 *
		Monthly:  newSchedule(string(Monthly), zero, zero, one, all, all),  // 0 0 1 * *
		Weekly:   newSchedule(string(Weekly), zero, zero, all, all, zero),  // 0 0 * * 0
		Daily:    newSchedule(string(Daily), zero, zero, all, all, all),    // 0 0 * * *
		Midnight: newSchedule(string(Midnight), zero, zero, all, all, all), // 0 0 * * *
		Hourly:   newSchedule(string(Hourly), zero, all, all, all, all),    // 0 * * * *
	}

	ErrInvalidScheduleFormat = errors.New("invalid schedule format")
	ErrNumbersOutOfRange     = errors.New("numbers out of range")

	monthNames = map[string]int{
		"JAN": 1, "FEB": 2, "MAR": 3, "APR": 4, "MAY": 5, "JUN": 6,
		"JUL": 7, "AUG": 8, "SEP": 9, "OCT": 10, "NOV": 11, "DEC": 12,
	}
	dayNames = map[string]int{
		"SUN": 0, "MON": 1, "TUE": 2, "WED": 3, "THU": 4, "FRI": 5, "SAT": 6,
	}
)

func parse(s string) (*schedule, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ErrInvalidScheduleFormat
	}

	if sched, ok := templates[ScheduleTemplate(s)]; ok {
		return sched, nil
	}

	fields := strings.Fields(s)
	if len(fields) != 5 {
		return nil, fmt.Errorf("%w: expected 5 fields, got %d", ErrInvalidScheduleFormat, len(fields))
	}

	minutes, err := parseField(fields[0], 0, 59, nil)
	if err != nil {
		return nil, fmt.Errorf("minutes: %w", err)
	}

	hours, err := parseField(fields[1], 0, 23, nil)
	if err != nil {
		return nil, fmt.Errorf("hours: %w", err)
	}

	daysOfMonth, err := parseField(fields[2], 1, 31, nil)
	if err != nil {
		return nil, fmt.Errorf("days of month: %w", err)
	}

	months, err := parseField(fields[3], 1, 12, monthNames)
	if err != nil {
		return nil, fmt.Errorf("months: %w", err)
	}

	daysOfWeek, err := parseField(fields[4], 0, 7, dayNames)
	if err != nil {
		return nil, fmt.Errorf("days of week: %w", err)
	}

	return &schedule{
		schedule:    s,
		minutes:     minutes,
		hours:       hours,
		daysOfMonth: daysOfMonth,
		months:      months,
		daysOfWeek:  normalizeWeekdays(daysOfWeek),
	}, nil
}

// parseField parses one cron field. A wildcard is represented by nil.
func parseField(s string, minN, maxN int, names map[string]int) ([]int, error) {
	if s == "*" || s == "*/1" {
		return nil, nil
	}

	set := make(map[int]struct{})
	for _, item := range strings.Split(s, ",") {
		if item == "" {
			return nil, fmt.Errorf("%w: empty list item in %q", ErrInvalidScheduleFormat, s)
		}
		if item == "*" || item == "*/1" {
			return nil, nil
		}

		values, err := parseItem(item, minN, maxN, names)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			set[v] = struct{}{}
		}
	}

	if len(set) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrInvalidScheduleFormat, s)
	}

	res := make([]int, 0, len(set))
	for v := range set {
		res = append(res, v)
	}
	sort.Ints(res)
	return res, nil
}

// parseItem parses a single item: a value, a name, a range or a step.
func parseItem(item string, minN, maxN int, names map[string]int) ([]int, error) {
	step := 1
	hasStep := false

	if i := strings.IndexByte(item, '/'); i >= 0 {
		if strings.IndexByte(item[i+1:], '/') >= 0 {
			return nil, fmt.Errorf("%w: %q", ErrInvalidScheduleFormat, item)
		}
		stepStr := item[i+1:]
		item = item[:i]

		n, err := strconv.Atoi(stepStr)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("%w: invalid step %q", ErrInvalidScheduleFormat, stepStr)
		}
		step = n
		hasStep = true
	}

	var lo, hi int
	switch {
	case item == "*":
		lo, hi = minN, maxN
	case strings.Contains(item, "-"):
		parts := strings.Split(item, "-")
		if len(parts) != 2 {
			return nil, fmt.Errorf("%w: invalid range %q", ErrInvalidScheduleFormat, item)
		}
		var err error
		lo, err = parseValue(parts[0], names)
		if err != nil {
			return nil, err
		}
		hi, err = parseValue(parts[1], names)
		if err != nil {
			return nil, err
		}
		if lo > hi {
			return nil, fmt.Errorf("%w: invalid range %q", ErrNumbersOutOfRange, item)
		}
	default:
		var err error
		lo, err = parseValue(item, names)
		if err != nil {
			return nil, err
		}
		hi = lo
		if hasStep {
			hi = maxN
		}
	}

	if lo < minN || lo > maxN || hi < minN || hi > maxN {
		return nil, fmt.Errorf("%w: %q is outside %d-%d", ErrNumbersOutOfRange, item, minN, maxN)
	}

	res := make([]int, 0, (hi-lo)/step+1)
	for v := lo; v <= hi; v += step {
		res = append(res, v)
	}
	if len(res) == 0 {
		return nil, fmt.Errorf("%w: %q", ErrNumbersOutOfRange, item)
	}
	return res, nil
}

func parseValue(s string, names map[string]int) (int, error) {
	if names != nil {
		if v, ok := names[strings.ToUpper(s)]; ok {
			return v, nil
		}
	}

	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%w: %q", ErrInvalidScheduleFormat, s)
	}
	return n, nil
}

func normalizeWeekdays(days []int) []int {
	if days == nil {
		return nil
	}

	set := make(map[int]struct{}, len(days))
	for _, d := range days {
		if d == 7 {
			d = 0
		}
		set[d] = struct{}{}
	}

	res := make([]int, 0, len(set))
	for d := range set {
		res = append(res, d)
	}
	sort.Ints(res)
	return res
}

func containsInt(values []int, v int) bool {
	for _, x := range values {
		if x == v {
			return true
		}
	}
	return false
}

// IsFire reports whether the given time matches the schedule.
func (s *schedule) IsFire(t time.Time) bool {
	if s == nil {
		return false
	}

	if s.minutes != nil && !containsInt(s.minutes, t.Minute()) {
		return false
	}

	if s.hours != nil && !containsInt(s.hours, t.Hour()) {
		return false
	}

	return s.matchDate(t)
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

// matchDate checks the month and matches day-of-month/day-of-week using the
// standard cron rule: when both fields are restricted, either one may match.
func (s *schedule) matchDate(t time.Time) bool {
	if s.months != nil && !containsInt(s.months, int(t.Month())) {
		return false
	}

	domMatch := s.daysOfMonth == nil || containsInt(s.daysOfMonth, t.Day())
	dowMatch := s.daysOfWeek == nil || containsInt(s.daysOfWeek, int(t.Weekday()))

	if s.daysOfMonth != nil && s.daysOfWeek != nil {
		return domMatch || dowMatch
	}
	return domMatch && dowMatch
}

// Next returns the next fire time strictly after from.
func (s *schedule) Next(from time.Time) time.Time {
	if s == nil {
		return time.Time{}
	}

	from = startOfMinute(from).Add(time.Minute)
	// The Gregorian calendar repeats every 400 years, so any feasible
	// schedule must match inside this window.
	limit := from.AddDate(400, 0, 0)

	for from.Before(limit) {
		if !s.matchDate(from) {
			from = startOfDay(from).AddDate(0, 0, 1)
			continue
		}

		if s.hours != nil && !containsInt(s.hours, from.Hour()) {
			from = startOfHour(from).Add(time.Hour)
			continue
		}

		if s.minutes != nil && !containsInt(s.minutes, from.Minute()) {
			from = from.Add(time.Minute)
			continue
		}

		return from
	}

	return time.Time{}
}
