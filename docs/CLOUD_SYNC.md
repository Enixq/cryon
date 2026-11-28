# Cloud Sync

Статус: tested на уровне core/SQLite/HTTP и PostgreSQL. Физическая задержка между устройствами: not verified.

В v0.2.43 Outbox уже был durable, но периодический цикл и ручная кнопка не обеспечивали уведомление другого открытого приложения и обновление его React Query cache. Теперь локальный commit будит одну очередь ёмкостью 1; отдельный единственный REST worker отправляет Outbox и применяет pull. Вход, импорт, online и foreground также будят worker. Повторные сигналы объединяются, параллельных sync нет. Резервный опрос — 30 секунд; pending повторяется быстрее, ошибки используют exponential backoff с jitter.

`GET /api/v1/sync/wait` — авторизованный long poll до 15 секунд с проверкой PostgreSQL раз в секунду. Это подсказка перечитать REST log, а не источник данных. Не более одного ожидания на устройство и 128 глобально. Reconnect отменяет старое ожидание. Событие `cloud:data-changed` обновляет запросы библиотеки и настройки воспроизведения. Отображаются pending count, last success, syncing/synced/pending/offline/auth_required/guest.

Изменение и запись Outbox совершаются атомарно. UUID неизменен при retry; серверная последовательность — общий порядок LWW по сущности. ACK нормализует UUID SQLite и canonical UUID. Cursor хранится отдельно в каждом профиле. Pull не перезаписывает ещё не отправленное локальное изменение. Inbox UUID исключает повторное применение после cursor reset. Удаления имеют tombstones; удалённый родитель плейлиста не воскресает от старого item event. Порядок элементов передаётся по item; конкурентное переупорядочивание целого плейлиста не является одной распределённой транзакцией.

Протокол 2 расширяет существующие push/pull, не создаёт второй сервер синхронизации. Старые клиенты получают только favorite. Новые: playlist, playlist_item, history, preference, taste_signal, taste_behavior. Новые playlist ID — UUID; прежние `pl_<digits>` сохраняются. Очередь воспроизведения Connect не является сохранённым Cloud-плейлистом.

History выключена по умолчанию: opt-in локален для устройства, сервер не выдаёт history отключённому клиенту. Включение не загружает прежнюю локальную историю, но перечитывает ранее сохранённую серверную. Выключение удаляет неотправленный history Outbox, а не уже отправленную историю на сервере.

Cloud-настройки: `playback.crossfade`, `playback.normalizeVolume`, `playback.selectionPreferences`, `recommendations.adventure`, `intelligence.ranking.weights`, `intelligence.behavior.weights`. Остальное локально: ключи сервисов/AI, сессии, папки, эквалайзер, remote-control consent. Taste переносит отдельные likes/dislikes/removals и новые reaction events; это не замена карты вкусами последнего устройства. Старые behavioral events не импортируются.

Тест: 32 HTTP wait-клиента и настоящий PostgreSQL — максимальная задержка после push около 999 мс. Два core клиента с имитацией TLS Cloud: около 80–120 мс. Это разные тесты, ни один не является измерением реального Windows ↔ Android через мобильную сеть.
