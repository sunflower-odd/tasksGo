# gateway

HTTP API для учёта транзакций и бюджетов. Gateway преобразует HTTP-запросы
в gRPC-вызовы Ledger. Ledger хранит данные в PostgreSQL и кеширует отчёты
в Redis, если кеш доступен.

## Запуск через Docker Compose

Команды выполняются из каталога `my_app`. Для применения миграций используется
[Goose](../ledger/README.md#2-применить-миграции-goose).

```bash
cp .env.example .env
# При необходимости изменить параметры в .env.
docker compose up -d --wait db
make migrate-up
make compose-up
curl -fsS http://localhost:8080/ping
curl -fsS http://localhost:8080/api/transactions
```

Compose запускает PostgreSQL, Ledger и Gateway. PostgreSQL и Gateway имеют
healthcheck. Без Redis Ledger формирует отчёты без кеширования. Для проверки
из контейнера используется команда
`docker compose exec gateway wget -qO- http://127.0.0.1:8080/ping`.
В журнале Gateway появляется `Connected to Ledger at ledger:50051`.
Для просмотра журналов используется `make logs`, для остановки — `make compose-down`.

| Переменная | Назначение | Значение по умолчанию |
|---|---|---|
| `LEDGER_ADDR` | Адрес gRPC-сервера для Gateway | `ledger:50051` в Compose, `localhost:50051` при локальном запуске |
| `OWNER_ID` | Владелец данных для локального запуска Gateway | `1` |
| `LEDGER_PORT` | Порт Ledger внутри контейнера | `50051`, наружу не публикуется |
| `GATEWAY_HOST_PORT` | Опубликованный HTTP-порт Gateway | `8080` |
| `PORT` | Порт HTTP-сервера при локальном запуске Gateway | `8083`, внутри контейнера задан `8080` |
| `POSTGRES_HOST_PORT` | Опубликованный порт PostgreSQL | `5432` |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Настройки PostgreSQL в Compose | `postgres`, `postgres`, `cashapp` |
| `DATABASE_URL` | DSN для Goose и для локального запуска Ledger | Пример для хоста указан в `.env.example` |
| `LEDGER_DATABASE_URL` | Переопределение DSN Ledger в Compose | По умолчанию собирается из настроек PostgreSQL с хостом `db:5432` |

После изменения порта или учётных данных PostgreSQL в `.env` необходимо
обновить `DATABASE_URL` для Goose. При изменении `LEDGER_PORT` в `.env`
адрес `LEDGER_ADDR` должен указывать на тот же порт.

До подключения JWT все запросы Gateway используют один `OWNER_ID` из окружения.
Миграция `00002_add_owner_id.sql` присваивает существующим бюджетам и транзакциям владельца `1`.

## Локальный запуск без Compose

С запущенным PostgreSQL и применёнными миграциями запустить Ledger из `my_app`.

```bash
set -a
source ledger/.env
set +a
go run ./ledger/cmd/ledger-server
```

В отдельном терминале из `my_app` запустить Gateway.

```bash
LEDGER_ADDR=localhost:50051 go run ./gateway
```

Порт Gateway по умолчанию — `8083`. Для проверки стенда Compose в примерах
ниже используется опубликованный порт `8080` или значение `GATEWAY_HOST_PORT`.

## gRPC-контракт и сборка

Контракт `LedgerService` расположен в [`proto/ledger/v1/ledger.proto`](../proto/ledger/v1/ledger.proto).
Код генерируется отдельно в `ledger/ledger/v1` и `gateway/ledger/v1`.
Для генерации требуются `protoc` и два Go-плагина из `PATH`.

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
make build
```

`make build` сохраняет два бинаря в `bin/`. Миграции управляются командами
`make migrate-up` и `make migrate-down`.

## Эндпоинты

| Метод | Путь                  | Описание                                   |
|-------|-----------------------|---------------------------------------------|
| GET   | `/ping`                | health-check, `200 OK`, тело `pong`         |
| POST  | `/api/transactions`    | создать транзакцию                          |
| POST  | `/api/transactions/bulk` | импортировать пакет транзакций           |
| GET   | `/api/transactions`    | список всех транзакций                      |
| POST  | `/api/budgets`         | создать (или обновить) бюджет по категории  |
| GET   | `/api/budgets`         | список всех бюджетов                        |
| GET   | `/api/reports/summary` | суммы трат по категориям за период `?from=&to=` (кеш в Redis) |

Все ответы `/api/...` отдаются с заголовком
`Content-Type: application/json; charset=utf-8`.

Ошибки возвращаются в формате `{"error": "описание ошибки"}` со статусом:

- `400 Bad Request` — некорректный JSON или ошибка валидации (например,
  `amount <= 0`, пустая `category` или некорректная дата транзакции `YYYY-MM-DD`);
- `409 Conflict` — превышение лимита бюджета по категории;
- `400 Bad Request` для отчёта — нет `from`/`to`, даты не в формате `YYYY-MM-DD` или `from` позже `to`;
- `500 Internal Server Error` — прочие непредвиденные ошибки.
- `504 Gateway Timeout` — контекст запроса отменён или истёк таймаут.

## Таймауты запросов

Gateway передаёт в gRPC контекст с таймаутом **2 секунды**. Значение задаётся константой
`defaultRequestTimeout` в `internal/api/middleware.go`; после изменения нужно
пересобрать и перезапустить gateway.

При превышении таймаута SQL-операции получают отмену через контекст, а API возвращает
`504 Gateway Timeout` и JSON:

```json
{"error":"request canceled or timed out"}
```

## Примеры cURL

### Health-check

```bash
curl -i http://localhost:8083/ping
```

Ожидается `HTTP/1.1 200 OK` и тело `pong`.

### Создать транзакцию

```bash
curl -X POST http://localhost:8083/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}'
```

Успешный ответ — `201 Created`:

```json
{"id":1,"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}
```

### Импортировать пакет транзакций

Тело запроса — массив объектов того же формата, что у одиночного POST. Число
воркеров задано в коде и равно `4`.

```bash
curl -i -X POST http://localhost:8083/api/transactions/bulk \
  -H "Content-Type: application/json" \
  -d '[{"amount":60,"category":"bulk-demo","date":"2025-09-10"},
       {"amount":-1,"category":"bulk-demo","date":"2025-09-10"}]'
```

Если у `bulk-demo` достаточно бюджета, ответ `200 OK` выглядит так:

```json
{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"amount must be greater than 0!"}]}
```

Индексы начинаются с нуля. Ошибки отдельных транзакций входят в сводку с `200 OK`.
Некорректное тело запроса даёт `400`, отмена или таймаут — `504` с полем `error`.

### Получить список транзакций

```bash
curl -i http://localhost:8083/api/transactions
```

`200 OK`, тело — массив `TransactionResponse` (пустой список выглядит как `[]`).

### Создать (или обновить) бюджет

```bash
curl -X POST http://localhost:8083/api/budgets \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":5000}'
```

Успешный ответ — `201 Created`:

```json
{"category":"еда","limit":5000,"period":"2026/10"}
```

### Получить список бюджетов

```bash
curl -i http://localhost:8083/api/budgets
```

`200 OK`, тело — массив `BudgetResponse` (пустой список выглядит как `[]`).

### Отчёт по категориям и эффект кеша

`GET /api/reports/summary` принимает обязательные `from` и `to` в формате
`YYYY-MM-DD`. Обе границы периода включены. Суммы расходов по категориям
вычисляются параллельно; результат находится в поле `totals`.
Некорректные даты или `from > to` дают `400` с описанием ошибки в JSON-поле `error`.

При запуске Ledger с Redis для проверки кеша выполняются два запроса в пределах 30 секунд.

```bash
curl -i "http://localhost:8083/api/reports/summary?from=2026-10-01&to=2026-10-31"
curl -i "http://localhost:8083/api/reports/summary?from=2026-10-01&to=2026-10-31"
```

Оба ответа — `200 OK` с одинаковым телом:

```json
{"from":"2026-10-01","to":"2026-10-31","totals":{"electronics":60000,"food":3000,"profit":50,"travel":4000}}
```

В журнале Ledger видны обращения к кешу.

```
cache miss: report:summary:owner:1:2026-10-01:2026-10-31
cache set: report:summary:owner:1:2026-10-01:2026-10-31 TTL 30s
cache hit: report:summary:owner:1:2026-10-01:2026-10-31
```

Через 30 секунд ключ истекает, и следующий запрос снова будет `cache miss`.
Посмотреть ключ и оставшееся время жизни:

```bash
docker exec -it cashcraft-redis redis-cli TTL report:summary:owner:1:2026-10-01:2026-10-31
```

### Проверка, что данные лежат в PostgreSQL

```bash
docker compose exec db psql -U postgres -d cashapp -c 'SELECT * FROM budgets;'
docker compose exec db psql -U postgres -d cashapp -c 'SELECT * FROM expenses ORDER BY id;'
```

После `docker compose restart gateway` запросы `GET /api/budgets` и
`GET /api/transactions` возвращают те же записи.

### Пример ошибки: превышение бюджета

Если сумма транзакций по категории превысит `limit` установленного бюджета,
сервис ответит `409 Conflict`:

```bash
curl -i -X POST http://localhost:8083/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":1000000,"category":"еда","date":"2025-09-10"}'
```

```json
{"error":"budget exceeded"}
```

### Пример ошибки: невалидные данные

```bash
curl -i -X POST http://localhost:8083/api/transactions \
  -H "Content-Type: application/json" \
  -d '{"amount":0,"category":"еда"}'
```

`400 Bad Request`:

```json
{"error":"amount must be greater than 0!"}
```

## Тесты

Из `my_app` запускаются тесты обоих Go-модулей.

```bash
make test
go test -race ./gateway/... ./ledger/...
```

HTTP-тесты в `internal/api/handlers_test.go` используют `httptest`.
Для сценариев с настоящим gRPC-сервером задаётся `LEDGER_TEST_ADDR`, например
`LEDGER_TEST_ADDR=localhost:50051 make test` после локального запуска Ledger.
Интеграционные сценарии записывают данные в PostgreSQL под отдельными категориями,
поэтому для них используется тестовая база.

### Покрытие

```bash
go test ./gateway/... -cover -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html   # открыть cover.html в браузере
```

Общий отчёт по обоим модулям можно получить из `my_app`
(там `go.work`, поэтому `./...` из этой папки не работает — пути указываются явно):

```bash
go test ./ledger/... ./gateway/... -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html
```
