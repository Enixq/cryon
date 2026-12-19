# Cryon Cloud

Отдельный Go-сервис первого этапа Cryon Cloud. Музыкальные источники,
воспроизведение и SQLite клиентов остаются локальными. Сервис хранит аккаунты,
устройства и журнал событий избранного в PostgreSQL.

## Локальный запуск

```powershell
$env:DATABASE_URL='postgres://cryon:change-me@localhost:5432/cryon'
go run .
```

Перед запуском примените `migrations/001_init.sql` к выделенной базе. Production
требует HTTPS reverse proxy, отдельную роль PostgreSQL и секреты вне репозитория.

API: `POST /api/v1/auth/register`, `POST /api/v1/auth/login`,
`POST /api/v1/auth/refresh`, `GET /api/v1/account`, `POST /api/v1/sync/push`,
`GET /api/v1/sync/pull?cursor=0`. Push принимает не более 100 событий и
идемпотентен по `(user_id,event_id)`.

Сервис развёрнут на VPS отдельным Compose-проектом: рабочий клиент использует
https://cryon.pro-autovolt.ru:18443. Настроены TLS, auth rate limiting и ежедневные
резервные копии. Операционные инструкции: [DEPLOYMENT_IP.md](DEPLOYMENT_IP.md).
Состояние функций и оставшиеся ограничения: [отчёт v0.2.43](../docs/releases/v0.2.43-report.md).
Полный независимый аудит безопасности и нагрузочные испытания не выполнялись.


## Проверки PostgreSQL

Задайте CRYON_TEST_DATABASE_URL на отдельную тестовую PostgreSQL и запустите
`go test -v ./...` из cloud/. Тест создаёт собственную схему и удаляет её.
Проверяются A/B, второй клиент A, доставка избранного, серверные удаления,
повтор событий, refresh/logout и отзыв устройств. Без URL тест явно пропускается.

## Подготовленный deployment

Скопируйте .env.example в .env, задайте домен, случайный пароль PostgreSQL и
DATABASE_URL с тем же URL-encoded паролем. Направьте DNS домена на сервер.
Запуск: `docker compose --env-file .env -f compose.production.yml up -d --build`.
Caddy выдаёт TLS-сертификат; PostgreSQL и API не публикуют порты наружу.
Auth rate limit использует реальный адрес TCP peer и не доверяет X-Forwarded-For;
за Caddy лимит общий для proxy, что нужно учитывать при масштабировании.
Для резервной копии используйте pg_dump и проверяйте восстановление перед
обновлением PostgreSQL. Не заменяйте major image tag для существующего volume
без pg_upgrade либо dump/restore. Именно compose.production.yml остаётся альтернативным шаблоном; на VPS
используется compose.ip.yml с отдельным nginx и PostgreSQL 16.
