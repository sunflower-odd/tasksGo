# CashApp

CashApp учитывает расходы и бюджеты по категориям и формирует отчёты за выбранный период. Пользователь работает через Google Таблицу или HTTP API.

## Взаимодействие сервисов

```mermaid
flowchart LR
    Client["Google Таблица / HTTP-клиент"] -->|HTTP или HTTPS| Gateway["Gateway"]
    Gateway -->|"gRPC: регистрация и вход"| Auth["Auth"]
    Gateway -->|"gRPC: транзакции, бюджеты и отчёты"| Ledger["Ledger"]
    Auth --> DB[("PostgreSQL")]
    Ledger --> DB
    Ledger --> Redis[("Redis")]
```

Auth регистрирует пользователей, проверяет пароль и выдаёт JWT.
Gateway проверяет JWT и передаёт в Ledger идентификатор пользователя.
Ledger применяет правила бюджета, хранит данные в PostgreSQL и кэширует отчёты в Redis.

## Запуск через Docker Compose

Ниже приведены примеры команд для macOS (Bash). Команды выполняются из каталога
`my_app`. Для запуска нужны Docker Compose, `make` и Goose. При первом запуске
создаётся `.env` и генерируется ключ JWT.
[Миграции Goose](ledger/README.md#миграции)

```bash
test -f .env || cp .env.example .env
openssl rand -hex 32
```

Сгенерированный ключ указывается в `JWT_SECRET` файла `.env`. При изменении
порта или учётных данных PostgreSQL в `.env` обновляется `DATABASE_URL` для
Goose. Затем запускается приложение.

```bash
docker compose up -d --wait db
make migrate-up
make compose-up
curl -fsS http://127.0.0.1:8080/ping
```

Gateway доступен на `127.0.0.1:8080`. Внешний порт можно изменить через
`GATEWAY_HOST_PORT`. Для остановки приложения используется `make compose-down`.

## Публичный доступ по HTTPS

Для Google Таблицы нужен публичный HTTPS-адрес Gateway. Клиент ngrok
устанавливается на ПК, где запущен CashApp. После установки добавляется Authtoken
из аккаунта ngrok. [Установка ngrok](https://ngrok.com/docs/start)

```bash
ngrok config add-authtoken '<токен ngrok>'
```

После запуска Compose туннель открывается отдельной командой. Если изменён
`GATEWAY_HOST_PORT`, в команде используется этот порт.

```bash
ngrok http http://127.0.0.1:8080
```

В настройках таблицы используется HTTPS-адрес из строки `Forwarding` без пути.
Запрос `GET /ping` по публичному адресу должен вернуть `pong`. Таблица обращается
к API, пока запущены Compose и ngrok.

## Google Таблица CashApp

В меню **CashApp → Настроить подключение** вводятся публичный HTTPS-адрес
Gateway и значение `access_token` без префикса `Bearer`. JWT действует один час.
Новый токен вводится через то же меню. [Вход в CashApp](gateway/README.md#вход-в-cashapp)
Apps Script отправляет данные выбранной строки в Gateway и заполняет лист отчётом из API.

| Вкладка | Действие | Результат |
|---|---|---|
| `Budget` | Указать категорию и лимит, выбрать строку и нажать **Сохранить бюджет**. | CashApp сохранит лимит категории. |
| `Transactions` | Указать дату, категорию, сумму и при необходимости описание. Выбрать строку и нажать **Отправить транзакцию**. | CashApp проверит бюджет и запишет трату. В отправленной строке появится статус **Отправлено**. |
| `Report` | Указать даты начала и конца периода в `B1:B2` и нажать **Обновить отчёт**. | В таблице появятся общий итог, расходы по категориям, лимиты и проценты их использования. |

## Документация

- [Запросы и ответы Gateway](gateway/README.md)
- [OpenAPI](gateway/openapi.yaml)
- [Бизнес-правила и слои Ledger](ledger/README.md)
- [Отчёт покрытия](cover.out)
