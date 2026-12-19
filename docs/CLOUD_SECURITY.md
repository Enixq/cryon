# Безопасность Cloud / Connect

Статус: tested в автоматических сценариях; отдельный внешний аудит not verified.

HTTPS проверяет сертификат сервера, существующая production CA сохранена. Пароли используют Argon2id. Access/refresh и музыкальные секреты не попадают в реестр профилей или Connect snapshot; токены действий хранятся только хешированными. Account/device scopes проверяются сервером для presence, send/poll/status/ack и recovery/verification. Revocation проверяется и во время long-poll.

Connect принимает только типизированные команды с UUID, expiry, account, target и owner revision. Snapshot/arguments ограничены по размеру и содержимому. Нельзя отправить произвольный shell/RPC, локальный путь или готовый audio URL. Решение о музыкальном доступе принимает устройство. Ошибки ACK не переводят уже завершённую команду в другое terminal state. Незавершённый durable executing после restart не повторяется автоматически.

Расширенный Sync использует allowlist сущностей/полей и настроек, history opt-in. Локальные треки исключены из нового Outbox. Sync хранит пользовательские метаданные в PostgreSQL: это не end-to-end encryption. История, уже отправленная до выключения, остаётся на сервере. Retention/самообслуживание удаления всей серверной history — not implemented.

Auth операции с дорогим Argon сериализованы глобально, чтобы не исчерпать 192 MiB контейнера. Ограничены auth rate, размер JSON, long-poll, Connect-команды и почтовая очередь. Proxy headers не считаются достоверным client IP без отдельной конфигурации. Production performance под длительной нагрузкой not verified.

SMTP: только явное включение и полная конфигурация, STARTTLS с проверкой hostname, timeout; без токенов в логах. Не коммитить .env, SMTP secret, signing keys, пароли VPS, дампы или private certificates. Production localhost Go API не публикуется в интернет.
