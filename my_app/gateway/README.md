# CashApp Gateway

Gateway предоставляет HTTP API для CashApp. [Запуск и работа с Google Таблицей](../README.md)

## Документация HTTP API

Спецификацию с параметрами, схемами и кодами ответов можно открыть в Swagger Editor.
[OpenAPI](openapi.yaml) · [Swagger Editor](https://swagger.io/open-source/swagger-editor/)

### Вход в CashApp

`/ping`, регистрация и вход доступны без JWT. Остальные маршруты требуют заголовок
`Authorization: Bearer <JWT>`. В примерах `BASE_URL` — адрес Gateway, а `TOKEN` —
значение `access_token`. Для получения токена через `curl` используется `jq`.
Ниже приведены примеры команд для macOS (Bash).

```bash
BASE_URL=http://127.0.0.1:8080
CREDENTIALS='{"username":"cashapp_demo","password":"<пароль пользователя>"}'

curl -fsS "$BASE_URL/api/auth/register" \
  -H 'Content-Type: application/json' \
  -d "$CREDENTIALS"

TOKEN=$(curl -fsS "$BASE_URL/api/auth/login" \
  -H 'Content-Type: application/json' \
  -d "$CREDENTIALS" | jq -er .access_token)
```

Регистрация выполняется один раз. Имя пользователя содержит от 3 до 32 строчных
латинских букв, цифр или знаков подчёркивания. Пароль содержит от 12 до 72 байт.
С полученным токеном можно запросить список транзакций.

```bash
curl -fsS "$BASE_URL/api/transactions" -H "Authorization: Bearer $TOKEN"
```

### Примеры запросов и ответов

Для запросов с JSON-телом используется `Content-Type: application/json`.

| Запрос | Назначение | Пример тела запроса | Пример ответа |
|---|---|---|---|
| `GET /ping` | Проверить доступность Gateway. | — | `200 OK` · `pong` |
| `POST /api/auth/register` | Создать аккаунт. | `{"username":"cashapp_demo","password":"<пароль пользователя>"}` | `201 Created` · `{"id":2,"username":"cashapp_demo"}` |
| `POST /api/auth/login` | Получить JWT. | `{"username":"cashapp_demo","password":"<пароль пользователя>"}` | `200 OK` · `{"access_token":"<JWT>","token_type":"Bearer","expires_in":3600}` |
| `POST /api/budgets` | Установить или заменить лимит категории. | `{"category":"food","limit":5000}` | `201 Created` · `{"category":"food","limit":5000,"period":"2026/10"}` |
| `GET /api/budgets` | Получить бюджеты пользователя. | — | `200 OK` · `[{"category":"food","limit":5000,"period":""}]` |
| `POST /api/transactions` | Записать трату. | `{"date":"2026-10-10","category":"food","amount":3000,"description":"Обед"}` | `201 Created` · `{"id":10,"date":"2026-10-10","category":"food","amount":3000,"description":"Обед"}` |
| `GET /api/transactions` | Получить транзакции пользователя. | — | `200 OK` · `[{"id":10,"date":"2026-10-10","category":"food","amount":3000,"description":"Обед"}]` |
| `POST /api/transactions/bulk` | Импортировать пакет транзакций. | `[{"date":"2026-10-10","category":"food","amount":60},{"date":"2026-10-10","category":"food","amount":-1}]` | `200 OK` · `{"accepted":1,"rejected":1,"errors":[{"index":1,"error":"amount must be greater than 0!"}]}` |
| `GET /api/transactions/export.csv` | Скачать транзакции в CSV. | — | `200 OK` · `text/csv`. Заголовок `date,category,amount,description`, строка `2026-10-10,food,3000.00,Обед`. |
| `GET /api/reports/summary?from=2026-10-01&to=2026-10-31` | Получить отчёт за период с обеими границами включительно. | — | `200 OK` · `{"from":"2026-10-01","to":"2026-10-31","totals":{"food":3000},"total_expenses":3000,"categories":{"food":{"budget_limit":5000,"budget_used_percent":60}}}` |

При превышении лимита создание транзакции возвращает `409 Conflict` и
`{"error":"budget exceeded"}`. Ошибки внутри пакета входят в сводку с `200 OK`,
а индексы начинаются с нуля. Отсутствующий или просроченный JWT даёт `401`.

Отчёт сравнивает траты с текущими лимитами. У категории без бюджета лимит и
процент равны `null`. [Хранение и кэш отчётов](../ledger/README.md#хранение-и-кэш)
