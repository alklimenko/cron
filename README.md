# cron

[![CI](https://github.com/alklimenko/cron/actions/workflows/ci.yml/badge.svg)](https://github.com/alklimenko/cron/actions/workflows/ci.yml)

**cron** — небольшой планировщик задач для Go. Запускает функции по стандартному
cron-расписанию, поддерживает контекст, пропущенные запуски и корректную
остановку.

## Установка

```bash
go get github.com/alklimenko/cron
# необязательно: логгер из примера ниже
go get github.com/alklimenko/colorlog
```

Требуется Go 1.26.2 или новее.

## Быстрый старт

```go
package main

import (
	"context"
	"time"

	"github.com/alklimenko/colorlog"

	"github.com/alklimenko/cron"
	"github.com/alklimenko/cron/job"
)

func main() {
	logger := colorlog.New()

	c := cron.New(context.Background(), &job.Config{
		RunIfAlreadyRunning: false,
		RunMissed:           true,
	}, logger)

	if err := c.Add("*/5 * * * *", "backup", func() {
		// ...
	}); err != nil {
		panic(err)
	}

	if err := c.AddContext("0 3 * * *", "cleanup", func(ctx context.Context) {
		// ctx отменяется при Stop.
		_ = ctx
	}); err != nil {
		panic(err)
	}

	c.Start()
	defer func() {
		c.Stop()
		c.Wait()
	}()

	select {} // или ожидание сигнала завершения
}
```

## API

```go
type Cron interface {
	Add(schedule string, name string, p Func) error
	AddContext(schedule string, name string, p ContextFunc) error
	Start()
	Stop()
	Wait()
	List() []job.Info
}
```

- `Add` добавляет задание без контекста.
- `AddContext` добавляет задание, которое получает контекст планировщика.
  Контекст отменяется при `Stop`.
- `Start` запускает планировщик. Повторные вызовы безопасны, а после `Stop`
  планировщик можно запустить снова.
- `Stop` останавливает планировщик и дожидается выхода его цикла; контекст
  планировщика отменяется, поэтому задания из `AddContext` получают сигнал
  завершения. Сами запущенные задания `Stop` не дожидается.
- `Wait` дожидается завершения всех запущенных заданий. Обычно вызывается
  после `Stop`.
- `List` возвращает снимок состояния заданий (`Name`, `Schedule`, `Count`).

`New` принимает `nil` вместо контекста, конфигурации или логгера — в этом случае
используются безопасные значения по умолчанию.

## Конфигурация

```go
type Config struct {
	// Разрешить новый запуск, пока предыдущий ещё выполняется.
	RunIfAlreadyRunning bool
	// Выполнять запуски, пропущенные во время сна или приостановки процесса.
	RunMissed bool
}
```

## Синтаксис расписаний

Расписание состоит из пяти полей, разделённых пробелами:

```
минута час день-месяца месяц день-недели
```

| Поле          | Допустимые значения |
|---------------|---------------------|
| Минута        | 0–59                |
| Час           | 0–23                |
| День месяца   | 1–31                |
| Месяц         | 1–12                |
| День недели   | 0–7 (0 и 7 — воскресенье) |

В каждом поле поддерживаются:

- `*` — любое значение;
- число: `5`;
- диапазон: `1-5`;
- шаг: `*/15`, `0-30/10`, `5/10`;
- список: `1,3,5`, `MON,WED,FRI`;
- имена месяцев (`JAN`–`DEC`) и дней недели (`SUN`–`SAT`);
- смешанные списки: `1-5,15,45`.

Если ограничены **и** день месяца, **и** день недели, достаточно совпадения
одного из них — так же, как в классическом cron (Vixie cron). Если ограничено
только одно поле, применяется именно оно.

Дополнительно поддерживаются шаблоны:

| Шаблон       | Эквивалент      |
|--------------|-----------------|
| `@yearly`    | `0 0 1 1 *`     |
| `@annually`  | `0 0 1 1 *`     |
| `@annual`    | `0 0 1 1 *`     |
| `@monthly`   | `0 0 1 * *`     |
| `@weekly`    | `0 0 * * 0`     |
| `@daily`     | `0 0 * * *`     |
| `@midnight`  | `0 0 * * *`     |
| `@hourly`    | `0 * * * *`     |

Примеры:

```
*/5 * * * *        каждые 5 минут
0 9-18 * * MON-FRI каждый час с 9 до 18 по будням
0 0 1 * *          в полночь первого числа каждого месяца
0 0 * * 7          каждое воскресенье
```

Время вычисляется по системным часам в локальной временной зоне.

## Логирование

Пакет `log` описывает минимальный интерфейс:

```go
type Logger interface {
	Warn(msg string)
	Info(msg string)
	Errorf(msg string, args ...any)
	Debugf(msg string, args ...any)
}
```

Подходит `github.com/alklimenko/colorlog`, а также собственный адаптер над
`log/slog`. Для отключения логов используйте `log.Nop{}`.

## Разработка

```bash
make test        # быстрые тесты
make race        # тесты с детектором гонок
make lint        # go vet + golangci-lint
make cover       # отчёт о покрытии
make fmt         # gofmt
make tidy        # go mod tidy
```

Тесты планировщика используют подменные часы, поэтому не ждут реального
времени. CI запускает `gofmt`, `go vet`, линтер и `go test -race` на каждый
push и pull request.

## Лицензия

MIT — см. [LICENSE](LICENSE).
