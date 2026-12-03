package schedule

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_parsePart(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		str      string
		expected []int
		err      bool
		min, max int
	}{
		{
			name:     "просто число",
			str:      "23",
			expected: []int{23},
			err:      false,
			min:      1,
			max:      30,
		},
		{
			name:     "просто число слишком большое",
			str:      "31",
			expected: []int{23},
			err:      true,
			min:      1,
			max:      30,
		},
		{
			name:     "просто число слишком маленькое",
			str:      "0",
			expected: []int{23},
			err:      true,
			min:      1,
			max:      30,
		},
		{
			name:     "диапазон чисел",
			str:      "7-15",
			expected: []int{7, 8, 9, 10, 11, 12, 13, 14, 15},
			err:      false,
			min:      1,
			max:      30,
		},
		{
			name:     "диапазон чисел c выходом за пределы справа",
			str:      "7-15",
			expected: []int{7, 8, 9, 10},
			err:      false,
			min:      1,
			max:      10,
		},
		{
			name:     "диапазон чисел c выходом за пределы слева",
			str:      "0-5",
			expected: []int{1, 2, 3, 4, 5},
			err:      false,
			min:      1,
			max:      10,
		},
		{
			name: "диапазон чисел всё за пределами справа",
			str:  "11-15",
			err:  true,
			min:  1,
			max:  10,
		},
		{
			name: "диапазон чисел всё за пределами слева",
			str:  "2-5",
			err:  true,
			min:  10,
			max:  15,
		},
		{
			name:     "интервальная последовательность",
			str:      "7/15",
			expected: []int{7, 22},
			err:      false,
			min:      1,
			max:      30,
		},
		{
			name:     "интервальная последовательность, начало перед диапазоном",
			str:      "0/10",
			expected: []int{10, 20, 30, 40},
			err:      false,
			min:      1,
			max:      40,
		},
		{
			name: "интервальная последовательность, начало за диапазоном",
			str:  "25/10",
			err:  true,
			min:  1,
			max:  20,
		},
		{
			name: "интервальная последовательность, нулевой шаг",
			str:  "5/0",
			err:  true,
			min:  0,
			max:  59,
		},
		{
			name:     "перечисление",
			str:      "3,7,8",
			err:      false,
			expected: []int{3, 7, 8},
			min:      1,
			max:      20,
		},
		{
			name:     "перечисление с выходом за пределы",
			str:      "0,3,11,18,24",
			err:      false,
			expected: []int{3, 11, 18},
			min:      1,
			max:      20,
		},
		{
			name: "перечисление всё за пределом",
			str:  "0,24",
			err:  true,
			min:  1,
			max:  20,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.NotPanics(t, func() {
				res, err := parsePart(test.str, test.min, test.max)
				if test.err {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
					assert.Equal(t, test.expected, res)
				}
			})
		})
	}
}

func Test_check(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		str      string
		expected bool
	}{
		{
			name:     "все *",
			str:      "* * * * *",
			expected: true,
		},
		{
			name:     "все /",
			str:      "3/7 5/7 2/3 4/7 1/2",
			expected: true,
		},
		{
			name:     "все -",
			str:      "3-7 5-7 2-3 4-7 1-2",
			expected: true,
		},
		{
			name:     "все ,",
			str:      "3,7,11,22 5,7,8 2,3,9 4,5,6 1,2,3",
			expected: true,
		},
		{
			name:     "лишний /",
			str:      "3/7 5/7/8 2/3 4/7 1/2",
			expected: false,
		},
		{
			name:     "лишний -",
			str:      "3-7-9 5-7 2-3 4-7 1-2",
			expected: false,
		},
		{
			name:     "отрицательное число",
			str:      "-3 5 2 4 1",
			expected: false,
		},
		{
			name:     "не число",
			str:      "3 5 2 a 1",
			expected: false,
		},
		{
			name:     "мало",
			str:      "3 5 2 1",
			expected: false,
		},
		{
			name:     "много",
			str:      "3 5 2 1 1 1",
			expected: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.NotPanics(t, func() {
				res := check(test.str)
				require.Equal(t, test.expected, res)
			})
		})
	}
}

func Test_parse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		str      string
		expected *schedule
		err      bool
	}{
		{
			name: "Успех",
			str:  "10/15 3-5 1,3 1 *",
			expected: &schedule{
				schedule:    "10/15 3-5 1,3 1 *",
				minutes:     []int{10, 25, 40, 55},
				hours:       []int{3, 4, 5},
				daysOfMonth: []int{1, 3},
				months:      []int{1},
				daysOfWeek:  all,
			},
		},
		{
			name: "Неуспех",
			str:  "10/15/3 30-35 1,3 1 *",
			err:  true,
		},
		{
			name: "Неверный час",
			str:  "0 30 * * *",
			err:  true,
		},
		{
			name: "Из шаблона",
			str:  "@hourly",
			expected: &schedule{
				schedule:    "@hourly",
				minutes:     []int{0},
				hours:       nil,
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  all,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			res, err := parse(test.str)
			if test.err {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, test.expected, res)
			}
		})
	}
}

func Test_isFire(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		schedule *schedule
		t        time.Time
		exp      bool
	}{
		{
			name:     "hourly positive",
			schedule: mustParse("@hourly"),
			t:        time.Date(2026, 11, 1, 1, 0, 0, 0, time.Local),
			exp:      true,
		},
		{
			name:     "hourly negative",
			schedule: mustParse("@hourly"),
			t:        time.Date(2026, 11, 1, 1, 2, 0, 0, time.Local),
			exp:      false,
		},
		{
			name:     "test 1",
			schedule: mustParse("3-7 5-7 2-3 4-7 1-2"),
			t:        time.Date(2026, 11, 1, 4, 4, 0, 0, time.Local),
			exp:      false,
		},
		{
			name:     "неверный день недели",
			schedule: mustParse("* 5,7 2-7 4-7 1-2"),
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.Local),
			exp:      false,
		},
		{
			name:     "верный день недели",
			schedule: mustParse("* 5,7 2-7 4-7 4"),
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.Local),
			exp:      true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.NotPanics(t, func() {
				act := test.schedule.IsFire(test.t)
				require.Equal(t, test.exp, act)
			})
		})
	}
}

func Test_Next(t *testing.T) {
	tests := []struct {
		name     string
		schedule string
		t        time.Time
		exp      time.Time
	}{
		{
			name:     "test 1",
			schedule: "* * * * *",
			t:        time.Date(2026, 11, 1, 1, 3, 0, 0, time.Local),
			exp:      time.Date(2026, 11, 1, 1, 4, 0, 0, time.Local),
		},
		{
			name:     "test 2",
			schedule: "* * * * *",
			t:        time.Date(2026, 11, 1, 1, 59, 0, 0, time.Local),
			exp:      time.Date(2026, 11, 1, 2, 0, 0, 0, time.Local),
		},
		{
			name:     "test 3",
			schedule: "4/10 * * * *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.Local),
			exp:      time.Date(2026, 11, 1, 1, 14, 0, 0, time.Local),
		},
		{
			name:     "test 4",
			schedule: "* * * 2 *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.Local),
			exp:      time.Date(2027, 2, 1, 0, 0, 0, 0, time.Local),
		},
		{
			name:     "test 5",
			schedule: "0 0 1 2 4,5",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.Local),
			exp:      time.Date(2029, 2, 1, 0, 0, 0, 0, time.Local),
		},
		{
			name:     "test 6",
			schedule: "0 8-14 * * 4,5",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.Local),
			exp:      time.Date(2026, 11, 5, 8, 0, 0, 0, time.Local),
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.NotPanics(t, func() {
				sched, err := parse(test.schedule)
				require.NoError(t, err)
				res := sched.Next(test.t)
				require.Equal(t, test.exp, res)
			})
		})
	}
}
