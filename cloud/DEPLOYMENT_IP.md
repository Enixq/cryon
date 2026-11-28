# Работающий Cloud: домен и совместимый IP endpoint

Основной endpoint: https://cryon.pro-autovolt.ru:18443 (DNS работает).
Совместимый IP endpoint: https://144.31.243.201:18443.
Адрес встроен в клиент и не вводится пользователем.

Используйте обновлённый Cryon: его Cloud-клиент содержит публичный CA для
этого endpoint. Самоподписанный CA не добавляется в общесистемное доверие.

На VPS: /opt/cryon-cloud, compose.yml, .env (0600), tls/, backups/.
Compose project: cryon-cloud. Не используйте команды down/prune над другими
проектами. Обслуживание выполняет отдельный cron /etc/cron.d/cryon-cloud.

Проверка: docker compose -f /opt/cryon-cloud/compose.yml ps
Логи: docker compose -f /opt/cryon-cloud/compose.yml logs --tail 50 api
Резервная копия: /opt/cryon-cloud/maintain.sh

Обновление API: собрать cloud/ для linux/amd64 с CGO_ENABLED=0 на машине
разработки, загрузить новый файл во временное имя, сохранить предыдущий
бинарник, переименовать и пересоздать только api через --no-deps. После
пересоздания api перезагрузить только cryon TLS nginx для обновления upstream
IP. Выполнить /health/ready и авторизационный smoke test.

Существующие сервисы на 80/443 и их конфигурация не затронуты. Для обычного
публично доверенного сертификата на стандартном 443 потребуется отдельно
согласованная интеграция с текущим reverse proxy.
