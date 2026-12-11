package schedule

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_parseField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		str      string
		expected []int
		err      bool
		min, max int
		names    map[string]int
	}{
		{name: "просто число", str: "23", expected: []int{23}, min: 0, max: 59},
		{name: "ноль", str: "0", expected: []int{0}, min: 0, max: 59},
		{name: "слишком большое число", str: "60", err: true, min: 0, max: 59},
		{name: "число выше максимума", str: "31", err: true, min: 1, max: 30},
		{name: "число ниже минимума", str: "0", err: true, min: 1, max: 30},
		{
			name:     "диапазон",
			str:      "7-15",
			expected: []int{7, 8, 9, 10, 11, 12, 13, 14, 15},
			min:      1,
			max:      30,
		},
		{name: "диапазон выходит справа", str: "7-15", err: true, min: 1, max: 10},
		{name: "диапазон выходит слева", str: "0-5", err: true, min: 1, max: 10},
		{name: "диапазон полностью справа", str: "11-15", err: true, min: 1, max: 10},
		{name: "диапазон полностью слева", str: "2-5", err: true, min: 10, max: 15},
		{name: "перевёрнутый диапазон", str: "15-7", err: true, min: 1, max: 30},
		{name: "шаг от значения", str: "7/15", expected: []int{7, 22}, min: 1, max: 30},
		{
			name:     "шаг от звёздочки",
			str:      "*/15",
			expected: []int{0, 15, 30, 45},
			min:      0,
			max:      59,
		},
		{name: "шаг с началом ниже минимума", str: "0/10", err: true, min: 1, max: 40},
		{name: "шаг с началом выше максимума", str: "25/10", err: true, min: 1, max: 20},
		{name: "нулевой шаг", str: "5/0", err: true, min: 0, max: 59},
		{name: "перечисление", str: "3,7,8", expected: []int{3, 7, 8}, min: 1, max: 20},
		{name: "перечисление вне диапазона", str: "0,3,11,18,24", err: true, min: 1, max: 20},
		{
			name:     "перечисление с диапазоном",
			str:      "1-5,10",
			expected: []int{1, 2, 3, 4, 5, 10},
			min:      0,
			max:      59,
		},
		{
			name:     "диапазон с шагом",
			str:      "1-10/2",
			expected: []int{1, 3, 5, 7, 9},
			min:      0,
			max:      59,
		},
		{name: "звёздочка", str: "*", min: 0, max: 59},
		{name: "звёздочка в списке", str: "*,5", min: 0, max: 59},
		{name: "шаг единица", str: "*/1", min: 0, max: 59},
		{
			name:     "имена дней",
			str:      "MON-FRI",
			expected: []int{1, 2, 3, 4, 5},
			min:      0,
			max:      7,
			names:    dayNames,
		},
		{
			name:     "имена дней через запятую",
			str:      "MON,WED,FRI",
			expected: []int{1, 3, 5},
			min:      0,
			max:      7,
			names:    dayNames,
		},
		{
			name:     "шаг по именам",
			str:      "MON-FRI/2",
			expected: []int{1, 3, 5},
			min:      0,
			max:      7,
			names:    dayNames,
		},
		{
			name:     "имена месяцев",
			str:      "JAN,MAR",
			expected: []int{1, 3},
			min:      1,
			max:      12,
			names:    monthNames,
		},
		{
			name:     "диапазон месяцев",
			str:      "JAN-MAR",
			expected: []int{1, 2, 3},
			min:      1,
			max:      12,
			names:    monthNames,
		},
		{name: "пустая строка", str: "", err: true, min: 0, max: 59},
		{name: "пустой элемент списка", str: "1,,2", err: true, min: 0, max: 59},
		{name: "лишний дефис", str: "1-2-3", err: true, min: 0, max: 59},
		{name: "не число", str: "a", err: true, min: 0, max: 59},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			res, err := parseField(test.str, test.min, test.max, test.names)
			if test.err {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, test.expected, res)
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
			name: "успех",
			str:  "10/15 3-5 1,3 1 *",
			expected: &schedule{
				schedule:    "10/15 3-5 1,3 1 *",
				minutes:     []int{10, 25, 40, 55},
				hours:       []int{3, 4, 5},
				daysOfMonth: []int{1, 3},
				months:      []int{1},
				daysOfWeek:  nil,
			},
		},
		{
			name: "шаг, звёздочки и имена дней",
			str:  "*/15 * * * MON-FRI",
			expected: &schedule{
				schedule:    "*/15 * * * MON-FRI",
				minutes:     []int{0, 15, 30, 45},
				hours:       nil,
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  []int{1, 2, 3, 4, 5},
			},
		},
		{
			name: "имена месяцев",
			str:  "0 0 1 JAN *",
			expected: &schedule{
				schedule:    "0 0 1 JAN *",
				minutes:     []int{0},
				hours:       []int{0},
				daysOfMonth: []int{1},
				months:      []int{1},
				daysOfWeek:  nil,
			},
		},
		{
			name: "лишние пробелы и табы",
			str:  "  */20\t*  * * *  ",
			expected: &schedule{
				schedule:    "*/20\t*  * * *",
				minutes:     []int{0, 20, 40},
				hours:       nil,
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  nil,
			},
		},
		{
			name: "воскресенье числом 7",
			str:  "0 0 * * 7",
			expected: &schedule{
				schedule:    "0 0 * * 7",
				minutes:     []int{0},
				hours:       []int{0},
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  []int{0},
			},
		},
		{
			name: "диапазон дней недели 0-7",
			str:  "0 0 * * 0-7",
			expected: &schedule{
				schedule:    "0 0 * * 0-7",
				minutes:     []int{0},
				hours:       []int{0},
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  []int{0, 1, 2, 3, 4, 5, 6},
			},
		},
		{
			name: "из шаблона @hourly",
			str:  "@hourly",
			expected: &schedule{
				schedule:    "@hourly",
				minutes:     []int{0},
				hours:       nil,
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  nil,
			},
		},
		{
			name: "шаблон с пробелами",
			str:  "  @daily\t",
			expected: &schedule{
				schedule:    "@daily",
				minutes:     []int{0},
				hours:       []int{0},
				daysOfMonth: nil,
				months:      nil,
				daysOfWeek:  nil,
			},
		},
		{
			name: "из шаблона @annually",
			str:  "@annually",
			expected: &schedule{
				schedule:    "@annually",
				minutes:     []int{0},
				hours:       []int{0},
				daysOfMonth: []int{1},
				months:      []int{1},
				daysOfWeek:  nil,
			},
		},
		{name: "лишний шаг", str: "10/15/3 30-35 1,3 1 *", err: true},
		{name: "неверный час", str: "0 30 * * *", err: true},
		{name: "мало полей", str: "3 5 2 1", err: true},
		{name: "много полей", str: "3 5 2 1 1 1", err: true},
		{name: "минуты вне диапазона", str: "60 * * * *", err: true},
		{name: "часы вне диапазона", str: "* 24 * * *", err: true},
		{name: "день месяца вне диапазона", str: "* * 32 * *", err: true},
		{name: "месяц вне диапазона", str: "* * * 13 *", err: true},
		{name: "день недели вне диапазона", str: "* * * * 8", err: true},
		{name: "нулевой шаг", str: "1-5/0 * * * *", err: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			res, err := parse(test.str)
			if test.err {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.expected, res)
		})
	}
}

func Test_isFire(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		schedule string
		t        time.Time
		exp      bool
	}{
		{
			name:     "hourly positive",
			schedule: "@hourly",
			t:        time.Date(2026, 11, 1, 1, 0, 0, 0, time.UTC),
			exp:      true,
		},
		{
			name:     "hourly negative",
			schedule: "@hourly",
			t:        time.Date(2026, 11, 1, 1, 2, 0, 0, time.UTC),
			exp:      false,
		},
		{
			name:     "неверный час",
			schedule: "3-7 5-7 2-3 4-7 1-2",
			t:        time.Date(2026, 11, 1, 4, 4, 0, 0, time.UTC),
			exp:      false,
		},
		{
			name:     "OR: совпал день месяца",
			schedule: "* 5,7 2-7 4-7 1-2",
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.UTC),
			exp:      true,
		},
		{
			name:     "OR: совпал день недели",
			schedule: "* 5,7 10-12 4-7 4",
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.UTC),
			exp:      true,
		},
		{
			name:     "OR: не совпало ни то, ни другое",
			schedule: "* 5,7 10-12 4-7 1-2",
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.UTC),
			exp:      false,
		},
		{
			name:     "OR: совпало и то, и другое",
			schedule: "* 5,7 2-7 4-7 4",
			t:        time.Date(2026, 6, 4, 7, 4, 0, 0, time.UTC),
			exp:      true,
		},
		{
			name:     "месяц не совпал",
			schedule: "0 0 * 7 *",
			t:        time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC),
			exp:      false,
		},
		{
			name:     "месяц совпал",
			schedule: "0 0 * 6 *",
			t:        time.Date(2026, 6, 4, 0, 0, 0, 0, time.UTC),
			exp:      true,
		},
		{
			name:     "все звёздочки",
			schedule: "* * * * *",
			t:        time.Date(2026, 6, 4, 12, 34, 56, 0, time.UTC),
			exp:      true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sched, err := parse(test.schedule)
			require.NoError(t, err)
			assert.Equal(t, test.exp, sched.IsFire(test.t))
		})
	}
}

func Test_Next(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		schedule string
		t        time.Time
		exp      time.Time
	}{
		{
			name:     "каждую минуту",
			schedule: "* * * * *",
			t:        time.Date(2026, 11, 1, 1, 3, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
		},
		{
			name:     "переход через час",
			schedule: "* * * * *",
			t:        time.Date(2026, 11, 1, 1, 59, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 1, 2, 0, 0, 0, time.UTC),
		},
		{
			name:     "шаг минут",
			schedule: "4/10 * * * *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 1, 1, 14, 0, 0, time.UTC),
		},
		{
			name:     "звёздочка со шагом",
			schedule: "*/5 * * * *",
			t:        time.Date(2026, 11, 1, 1, 3, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 1, 1, 5, 0, 0, time.UTC),
		},
		{
			name:     "следующий месяц",
			schedule: "* * * 2 *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "OR: день месяца или день недели",
			schedule: "0 0 1 2 4,5",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "день недели и часы",
			schedule: "0 8-14 * * 4,5",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 5, 8, 0, 0, 0, time.UTC),
		},
		{
			name:     "29 февраля",
			schedule: "0 0 29 2 *",
			t:        time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			exp:      time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "невозможная дата",
			schedule: "0 0 31 2 *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Time{},
		},
		{
			name:     "имена дней недели",
			schedule: "0 0 * * MON-FRI",
			t:        time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "имена месяцев",
			schedule: "0 0 1 JAN-MAR *",
			t:        time.Date(2026, 11, 1, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:     "перечисление чисел месяца",
			schedule: "0 0 1,15 * *",
			t:        time.Date(2026, 11, 2, 1, 4, 0, 0, time.UTC),
			exp:      time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			sched, err := parse(test.schedule)
			require.NoError(t, err)
			assert.Equal(t, test.exp, sched.Next(test.t))
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"* * * * *",
		"*/5 0-23/2 1,15 1-12 MON-FRI",
		"0 0 31 2 *",
		"",
		"bad",
	} {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		_, _ = parse(s)
	})
}
