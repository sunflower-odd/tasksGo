# gateway

HTTP API для учёта транзакций и бюджетов. Gateway преобразует HTTP-запросы
в gRPC-вызовы Ledger. Ledger хранит данные в PostgreSQL и кеширует в Redis
списки бюджетов и отчёты по периодам при доступности Redis.

## Запуск через Docker Compose (на примере MacOS)

Для запуска требуется работающий Docker Desktop. Команды выполняются
из каталога `my_app`. Для применения миграций используется
[Goose](../ledger/README.md#2-применить-миграции-goose).

```bash
test -f .env || cp .env.example .env
openssl rand -hex 32
```

Сгенерированное значение записывается в `JWT_SECRET` в локальном `.env`.
Для Auth и Gateway используется один ключ. Затем запускаются сервисы.

```bash
docker compose up -d --wait db
make migrate-up
make compose-up
curl -fsS http://127.0.0.1:8080/ping
```

Compose запускает PostgreSQL, Redis, Auth, Ledger и Gateway. Ledger использует
`redis:6379` и читает из PostgreSQL при недоступности кэша. Порты Gateway и
PostgreSQL опубликованы только на `127.0.0.1`, остальные сервисы доступны внутри Compose.
Для проверки Gateway из контейнера используется команда
`docker compose exec gateway wget -qO- http://127.0.0.1:8080/ping`.
В журнале Gateway появляется `Connected to Ledger at ledger:50051`.
Для просмотра журналов используется `make logs`, для остановки — `make compose-down`.

| Переменная | Назначение | Значение по умолчанию |
|---|---|---|
| `LEDGER_ADDR` | Адрес gRPC-сервера для Gateway | `ledger:50051` в Compose, `localhost:50051` при локальном запуске |
| `AUTH_ADDR` | Адрес gRPC-сервера Auth для Gateway | `auth:50052` в Compose, `localhost:50052` при локальном запуске |
| `AUTH_PORT` | Порт Auth внутри контейнера | `50052`, наружу не публикуется |
| `JWT_SECRET` | Общий секрет подписи и проверки JWT, минимум 32 байта | Требуется задать в `.env` |
| `LEDGER_PORT` | Порт Ledger внутри контейнера | `50051`, наружу не публикуется |
| `GATEWAY_HOST_PORT` | HTTP-порт Gateway на `127.0.0.1` | `8080` |
| `PORT` | Порт HTTP-сервера при локальном запуске Gateway | `8083`, внутри контейнера задан `8080` |
| `POSTGRES_HOST_PORT` | Опубликованный порт PostgreSQL | `5432` |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Настройки PostgreSQL в Compose | `postgres`, `postgres`, `cashapp` |
| `DATABASE_URL` | DSN для Goose и для запуска Auth и Ledger вне Compose | Пример для хоста указан в `.env.example` |
| `COMPOSE_DATABASE_URL` | Общий DSN для Auth и Ledger в Compose | По умолчанию собирается из настроек PostgreSQL с хостом `db:5432` |

После изменения порта или учётных данных PostgreSQL в `.env` необходимо
обновить `DATABASE_URL` для Goose, чтобы миграции применялись к той же базе.
При изменении `LEDGER_PORT` в `.env`
адрес `LEDGER_ADDR` должен указывать на тот же порт.

Gateway передаёт в Ledger идентификатор пользователя из проверенного JWT.
Данные, созданные до Auth, остаются в PostgreSQL под прежними идентификаторами.
Миграция `00003_create_auth_users.sql` выделяет новым пользователям идентификаторы
выше уже использованных, чтобы существующие записи не стали доступны новым аккаунтам.

## Публичный доступ к API по HTTPS (тут - описание для Mac OS)

После запуска Compose публичный HTTPS-адрес связывается с Gateway через туннель
на том же ПК. Адрес назначения — `http://127.0.0.1:8080`. Если в `.env` указан
другой `GATEWAY_HOST_PORT`, используется этот порт.

Публичный URL туннеля используется как базовый адрес API. Запрос к `/ping`
по этому адресу возвращает `pong`.

```bash
BASE_URL=https://cashapp.example.com
curl -fsS "$BASE_URL/ping"
```

## Локальный запуск без Compose

С запущенным PostgreSQL и применёнными миграциями запустить Ledger из `my_app`.

```bash
set -a
source ledger/.env
set +a
go run ./ledger/cmd/ledger-server
```

В отдельных терминалах из `my_app` запустить Auth и Gateway с одним секретом.

```bash
set -a
source .env
set +a
go run ./auth
```

```bash
set -a
source .env
set +a
AUTH_ADDR=localhost:50052 LEDGER_ADDR=localhost:50051 go run ./gateway
```

Порт Gateway по умолчанию — `8083`. Для Compose в примерах API используется
`http://localhost:8080` или значение `GATEWAY_HOST_PORT`.

## gRPC-контракт и сборка

Контракт `LedgerService` расположен в [`proto/ledger/v1/ledger.proto`](../proto/ledger/v1/ledger.proto).
Контракт `AuthService` находится в [`proto/auth/v1/auth.proto`](../proto/auth/v1/auth.proto).
Код генерируется в модулях сервисов и в Gateway.
Для генерации требуются `protoc` и два Go-плагина из `PATH`.

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
make proto
make build
```

`make build` сохраняет бинарные файлы Gateway, Ledger и Auth в `bin/`. Миграции управляются командами
`make migrate-up` и `make migrate-down`.

## Эндпоинты

| Метод | Путь                  | Описание                                   |
|-------|-----------------------|---------------------------------------------|
| GET   | `/ping`                | health-check, `200 OK`, тело `pong`         |
| POST  | `/api/auth/register`   | создать пользователя                       |
| POST  | `/api/auth/login`      | получить JWT                               |
| POST  | `/api/transactions`    | создать транзакцию                          |
| POST  | `/api/transactions/bulk` | импортировать пакет транзакций           |
| GET   | `/api/transactions`    | список всех транзакций                      |
| GET   | `/api/transactions/export.csv` | выгрузить транзакции в CSV           |
| POST  | `/api/budgets`         | создать (или обновить) бюджет по категории  |
| GET   | `/api/budgets`         | список всех бюджетов                        |
| GET   | `/api/reports/summary` | расходы и использование бюджета за период `?from=&to=` |

API возвращает JSON. Успешная выгрузка возвращает `text/csv; charset=utf-8`.
Для операций с транзакциями, бюджетами и отчётами требуется `Authorization: Bearer <JWT>`.

Ошибки возвращаются в формате `{"error": "описание ошибки"}` со статусом:

- `400 Bad Request` — некорректный JSON или ошибка валидации (например,
  `amount <= 0`, пустая `category` или некорректная дата транзакции `YYYY-MM-DD`);
- `401 Unauthorized` — недействительный или отсутствующий JWT, либо неверные данные для входа;
- `409 Conflict` — превышение бюджета или занятое имя пользователя;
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

Для локального запуска используется `BASE_URL=http://localhost:8083`.
Для Compose используется `BASE_URL=http://localhost:8080`.

### Health-check

```bash
curl -i "$BASE_URL/ping"
```

Ожидается `HTTP/1.1 200 OK` и тело `pong`.

### Зарегистрироваться и получить токен

Допустимое имя включает от 3 до 32 строчных латинских букв, цифр или знаков
подчёркивания. Длина пароля составляет от 12 до 72 байт.

```bash
BASE_URL=http://localhost:8080
curl -fsS "$BASE_URL/api/auth/register" \
  -H 'Content-Type: application/json' \
  -d '{"username":"cashapp_demo","password":"example-password-42"}'

TOKEN=$(curl -fsS "$BASE_URL/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"username":"cashapp_demo","password":"example-password-42"}' | jq -er .access_token)

curl -fsS "$BASE_URL/api/transactions" -H "Authorization: Bearer $TOKEN"
```

Регистрация возвращает `201 Created` с идентификатором пользователя. Вход
возвращает `200 OK` с полями `access_token`, `token_type` и `expires_in`.
Токен действует один час. Для извлечения токена в примере используется `jq`.

### Создать транзакцию

```bash
curl -X POST "$BASE_URL/api/transactions" \
  -H "Authorization: Bearer $TOKEN" \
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
curl -i -X POST "$BASE_URL/api/transactions/bulk" \
  -H "Authorization: Bearer $TOKEN" \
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
curl -i "$BASE_URL/api/transactions" -H "Authorization: Bearer $TOKEN"
```

`200 OK`, тело — массив `TransactionResponse` (пустой список выглядит как `[]`).

### Выгрузить транзакции в CSV

Файл содержит транзакции текущего пользователя и колонки `date,category,amount,description`.

```bash
curl -fsS "$BASE_URL/api/transactions/export.csv" -H "Authorization: Bearer $TOKEN" -o transactions.csv
```

### Создать (или обновить) бюджет

```bash
curl -X POST "$BASE_URL/api/budgets" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"category":"еда","limit":5000}'
```

Успешный ответ — `201 Created`:

```json
{"category":"еда","limit":5000,"period":"2026/10"}
```

### Получить список бюджетов

```bash
curl -i "$BASE_URL/api/budgets" -H "Authorization: Bearer $TOKEN"
```

`200 OK`, тело — массив `BudgetResponse` (пустой список выглядит как `[]`).

### Отчёт по категориям

`GET /api/reports/summary` принимает обязательные `from` и `to` в формате
`YYYY-MM-DD`. Обе границы включены. `totals` содержит расходы по категориям,
`total_expenses` — общий итог, `categories` — лимиты и проценты их использования.
Процент сравнивает расходы за выбранный период с текущим лимитом категории.
Для категории без бюджета оба значения в `categories` равны `null`.

```bash
curl -i "$BASE_URL/api/reports/summary?from=2026-10-01&to=2026-10-31" -H "Authorization: Bearer $TOKEN"
```

Пример ответа `200 OK`.

```json
{"from":"2026-10-01","to":"2026-10-31","totals":{"food":3000},"total_expenses":3000,"categories":{"food":{"budget_limit":5000,"budget_used_percent":60}}}
```

При доступном Redis отчёт хранится 30 секунд. Повторный запрос даёт `cache hit`
в журнале Ledger. Добавление транзакции или изменение бюджета сбрасывает отчёты владельца.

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
curl -i -X POST "$BASE_URL/api/transactions" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"amount":1000000,"category":"еда","date":"2025-09-10"}'
```

```json
{"error":"budget exceeded"}
```

### Пример ошибки: невалидные данные

```bash
curl -i -X POST "$BASE_URL/api/transactions" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"amount":0,"category":"еда"}'
```

`400 Bad Request`:

```json
{"error":"amount must be greater than 0!"}
```

## Тесты

Из `my_app` запускаются тесты трёх Go-модулей.

```bash
make test
go test -race ./gateway/... ./ledger/... ./auth/...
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

Общий отчёт по всем модулям можно получить из `my_app`
(там `go.work`, поэтому `./...` из этой папки не работает — пути указываются явно):

```bash
go test ./ledger/... ./gateway/... ./auth/... -coverprofile=cover.out
go tool cover -html=cover.out -o cover.html
```
