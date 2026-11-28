# Cryon Connect

Статус серверного протокола: tested. UI: implemented. Реальное управление Windows ↔ Android: not verified.

Откройте Connect рядом с настройками (на телефоне — «Устройства» рядом с «Профиль»). Список выбирает устройство, а основной плеер показывает его текущее воспроизведение. Управление выключается на принимающем устройстве. Доступны play/pause/toggle/next/previous/seek/volume, очередь, «Перенести сюда/на устройство». Недоступный, offline или запрещённый приёмник не предлагается как рабочая цель.

`/api/v1/connect`: POST heartbeat; GET players; POST/GET commands; GET commands/{id}; POST commands/{id}/ack. Bearer session определяет user/device, клиент не выбирает чужой account ID. Команды имеют UUID, ограниченный тип, owner revision, expiry 20 секунд и состояния pending/delivered/executing/completed/failed/expired. Повтор того же UUID не исполняется заново; изменённое содержимое с тем же UUID — conflict. Queue ограничена 32 активными командами на устройство. Статусы не обещают физическое воспроизведение до подтверждения принимающего плеера.

SQLite хранит receipts: после перезапуска незавершённое executing становится interrupted, а не повторяет next. Отправитель повторяет тот же UUID при потере HTTP-ответа. Profile ID фиксируется на клиенте и проверяется core до heartbeat/poll/send/prepare. Смена аккаунта останавливает локальное воспроизведение и controller. Гость не регистрирует Cloud player.

Android использует существующий playback service: foreground — JS controller, background — один Kotlin worker через loopback Go RPC. Он не получает Cloud паролей или токенов. Сервис должен оставаться живым; Android может ограничивать background/Doze. После force-stop постоянный доступ не обещается. Старые ручные LAN/Wi‑Fi подключения и их automatic workers удалены в v0.2.45; локальный loopback мост Android сохранён.

Snapshot содержит только service + track ID, title/artists/duration, public HTTPS cover, очередь, index/position/shuffle/repeat/volume. Запрещены audio URL, cookies, local paths, service tokens и произвольный RPC. Музыка разрешается непосредственно на принимающем устройстве его собственным музыкальным подключением.

## Изменения интерфейса v0.2.45

Connect рядом с шестерёнкой Windows / рядом с «Профиль» на телефоне. Панель только выбирает устройство и переносит звук. Track/cover/position/play/pause/volume/seek/previous/next/shuffle/repeat работают в основном плеере через отдельное представление состояния без записи в локальный audio store. Heartbeat примерно 1 секунда плюс сеть; UI интерполирует позицию каждые 250 мс, при устаревании 6 секунд останавливается. Снимок включает только allowlisted public HTTPS cover URL. Старые ручные LAN и Wi‑Fi library UI/workers удалены. Подробные ограничения — в отчёте v0.2.45.
