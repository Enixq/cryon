# Обновление Cryon Cloud v0.2.44

Текущее разрешение владельца: после завершения клиента можно обновить VPS. Запускать только для собственного проекта Cryon. Другие сервисы/порты не менять.

Текущая установка: `/opt/cryon-cloud`, compose project `cryon-cloud`, существующий `compose.yml`, PostgreSQL 16, API alpine, TLS nginx на **18443**. Домена/IP в пользовательской форме нет. Не заменять рабочий compose файлом `compose.production.yml`: этот шаблон использует другую схему портов. 80/443 принадлежат другим сервисам.

Миграции встроены в API и применяются при старте транзакционно/идемпотентно: 002_connect (presence/owners/commands), 003_account_access (email verification/device installation/action tokens), 004_extended_sync (generic entity projection). Existing 001 и favorite `(service,track_id)` сохранены. Клиенты protocol 1 получают только избранное.

Сначала собрать/проверить Linux amd64 API (`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build` внутри cloud). До изменения: зафиксировать IDs/StartedAt всех контейнеров и слушающие порты, проверить место и текущий readiness. Передать бинарник в staging внутри Cryon. `cloud/update-api.sh /absolute/staged/cryon-cloud --apply` проверяет root/project, делает custom pg_dump, проверяет читаемость pg_restore -l, сохраняет прежний бинарник, пересоздаёт **только api** с --no-deps, проверяет readiness. Резервная копия содержит данные пользователей, оставлять только на сервере с umask 077, не прикладывать к GitHub.

Миграция не требует пересоздания БД/TLS, удаления volume или compose down. После — проверить реальный HTTPS с доверенной CA и маршруты. При смене IP API и nginx upstream cache допустим reload **только cryon TLS nginx**; не перезапускать чужой nginx. Сравнить IDs/StartedAt других контейнеров и порты. Тестовое создание аккаунтов допускается только с явным обозначением smoke account, не трогать пользовательские записи.

Rollback: если readiness падает до расширенных событий, скрипт возвращает прежний API. После появления non-favorite событий возврат к legacy v0.2.43 небезопасен: старый pull не фильтрует protocol 2. Скрипт откажется запускать legacy и оставит API остановленным. Нужен protocol-2-совместимый rollback binary или отдельно согласованное восстановление. Автоматически заливать dump поверх live DB нельзя. Это не zero-downtime deployment.

Backup restore tested локально: pg_dump → отдельная новая БД → pg_restore → повторные миграции → сохранность сессии и tombstone. PostgreSQL локального теста версии 18, production — 16: production restore rehearsal в отдельный PG16 также passed после обновления. Использовать серверные инструменты PG16 для production backup.

SMTP не включать без отдельных реквизитов владельца и реального delivery-теста. Клиентам не требуется переустановка музыкальных API-ключей. Фактическое обновление выполнено 2026-11-28 23:52 +07:00: новый API ready, HTTPS smoke passed, остальные 10 контейнеров сохранили ID/StartedAt. Backup восстановлен в отдельную временную PG16 БД, миграции повторены дважды, counts пользователей/сессий/favorite совпали; временная БД удалена. Подробности — в release report.
