# Cryon Cloud / Connect — v0.2.45

Состояние реализации на 2026-11-29. Это отчёт о коде и проверках, а не заявление о полной приёмке на физических устройствах. Предыдущая точка: [v0.2.43](releases/v0.2.43-report.md). Полный новый [отчёт](releases/v0.2.45-report.md).

| Возможность | Состояние | Доказательство / граница |
|---|---|---|
| Изоляция локальных профилей, гостевой режим, серверное избранное | tested | Go-регресс; существующий механизм сохранён |
| Автосинхронизация после локального commit, входа, reconnect и foreground | tested | Два core/SQLite клиента и HTTP-уведомления, offline/retry/replay |
| Обновление открытого интерфейса | tested | React Query invalidation и lifecycle-тест |
| Durable Outbox / UUID / cursor / tombstones | tested | Перезапуск SQLite, повторный ответ, удаление, подавление echo |
| Presence и команды Connect одного аккаунта | tested | PostgreSQL: isolation, expiry, revoke, повтор UUID, concurrent handoff |
| UI устройств и управление плеером | partially implemented | Основной плеер отображает и контролирует удалённое устройство, volume/cover/live position covered; реальный звук Windows ↔ Android not verified |
| Перенос очереди и позиции Windows ↔ Android | partially implemented | Код обеих платформ, тест наблюдаемого старта; реальная пара устройств not verified |
| Android background controller | implemented | Собран Kotlin + Go AAR; Doze, force-stop и долгий фон not verified |
| Плейлисты, порядок, удаление, allowlist настроек | tested | SQLite projection + PostgreSQL protocol-2 совместимость |
| История по opt-in | tested | По умолчанию выключена; старую локальную историю не выгружает |
| Taste Profile | partially implemented | Слияние explicit feedback и новых behavioral events; прежний behavior не импортируется |
| Сохранённые сессии / switch / logout / forget | tested | Core account round-trip и разделение БД |
| Email verification / recovery / password change | partially implemented | Хешированные одноразовые коды, expiry, revoke протестированы; реальный SMTP not verified и выключен |
| Production API и миграции | tested | v0.2.45 HTTPS cover/controls/ACK/revoke smoke; v0.2.44 backup/restore PG16; остальные 10 контейнеров без изменений |
| Разные сети / физический Windows ↔ Android | not verified | Не заменять симуляцией |

Нет демонстрационного Premium и ручного ввода адреса сервера. Музыкальные ключи, URL потоков и локальные пути остаются на устройствах. Connect требует запущенного экземпляра/Android playback service и доступного сервера. Выпуск нельзя считать прошедшим физическую приёмку только из-за успешной сборки.

В v0.2.45 старые ручные LAN/Wi‑Fi блоки и sync workers удалены; Connect находится рядом с настройками и управляет обычным плеером. Активные сессии сворачиваются, revoked скрыты.
