# Ход аудита качества Cryon

13–14 декабря 2026. Текущая ветка: `codex/quality-audit-phase2`.
Ниже сохранена история этапа 1 (`codex/quality-audit-2026-12-13`, исходный
HEAD `a38fa4ab4d4b12d6db20a13d910f3e2868e113ee`); итог этапа 2 — в конце файла.

## Реализовано

- 17 подтверждённых дефектов исправлены: независимость локального звука от Cloud, гонки mpv/HTML5/Media3, громкость/mute, кэш и докачка, Android API 24, browser settings, поздние подписки и Android foreground fixture.
- Дополнительно: ревизии native states/commands, IPC deadlines и уникальные endpoints, ограниченные redirects, защита embedded API по Host/Origin.
- Go 1.26.12, x/net 0.64.0, pgx 5.9.2, обновления router/Vitest и lockfile.
- Добавлены регрессионные, Android, SQLite и fuzz-проверки; CI расширен.
- Изменения сохранены логическими локальными коммитами, без публикации.

## Подтверждённые результаты

- Frontend: 150 тестов, build/typecheck PASS; lint 0 errors / 12 warnings.
- Go: полный штатный набор и vet PASS после последних stream-исправлений; Content-Range fuzz — 71 392 исполнения / 15 секунд, PASS.
- Windows: production EXE, guest/settings smoke в изолированном WebView2, реальные mpv seek/volume/independent controllers PASS.
- Android API 35: 14 PASS; optional soak отдельно PASS на 60 и 300 секунд. 301 переход за пять минут, 0 неожиданных пауз; PSS вырос примерно на 9.6 MiB.
- Android Cloud outage: 25 секунд отказов, reconnect и явная смена владельца PASS.
- Android lint: 0 errors / 32 warnings; x86_64/ARM64 AAR и ARM64 APK собраны.
- SQLite: 2 800 concurrent operations, reopen, integrity и migration/future-schema PASS.
- Cloud: все 11 тестов на отдельной PostgreSQL 18, включая backup/restore, PASS. Кластер остановлен.
- govulncheck основного и Cloud модулей: No vulnerabilities found.
- npm production audit: 0; полный dev audit: 3 оставшихся advisories.

## Финальная сверка артефактов

После последних Go stream-исправлений повторно собраны Windows EXE, обе Android AAR и ARM64 APK. Повторный полный Android-набор: 14 PASS / 1 optional soak SKIP; JUnit сохранён в build/quality-android-junit. Дополнительный smoke embedded Go/SQLite тоже PASS. Windows EXE подтверждён как Go 1.26.12; APK содержит arm64-v8a и отдельный applicationId. SHA-256 артефактов сохранены в build/quality-artifact-sha256.txt.

## Оставшееся после этапа 1 (история)

- NOT VERIFIED: физический телефон/OEM Doze, многократная смена реальных сетей, многочасовые CPU/RAM/battery профили, clean install/upgrade пользовательских версий.
- Live YouTube audio/seek запущены, но FAIL на TLS/upstream HTTP 500; это не засчитано как успешная интеграция. Системный proxy не изменил результат.
- Локальный race недоступен без Windows C compiler; удалённые CI jobs не запущены.
- Три dev advisories в цепочке Capacitor, 12 frontend и 32 Android lint warnings.

Причины, измерения, список файлов, коммитов и инструкции:
[QUALITY_AUDIT.md](QUALITY_AUDIT.md).

## Этап 2 — завершён доступный объём испытаний

Исходный HEAD aa6d5c7, отдельная ветка codex/quality-audit-phase2.
Коммиты этапа 1 проверены; сохранённые результаты не перезаписываются.
План испытаний и новые результаты: [QUALITY_PHASE2.md](QUALITY_PHASE2.md).
Подтверждены и исправлены ещё 13 production-дефектов (Q18–Q30).
Go normal / vet / полный race PASS; frontend 153 PASS; Android итоговый набор
34 tests PASS (30 функциональных, 3 explicit optional skip и remux без входного файла).
После неожиданного завершения Windows восстановлены прежняя тестовая библиотека
и 3 записи истории. Прерванные хостом многочасовые запуски не засчитаны как 6 h.
Повторные Windows controller/mpv и Chromium UI завершили по 6 h: 2077 замен
источника и 2137 UI-переходов соответственно, 0 page errors. Android окончательного
APK завершил 6 h, 3961 history/resolve requests, 71 возврат WebView; queue ≤111,
после STOP/GC queue=0, Go heap 1.39 MiB / 4 goroutines.
Контрольные точки 1 / 3 / 6 h, график и очищенные CSV сохранены в docs/quality-phase2.
Собраны Windows EXE и ARM64 APK; сборки и SHA256 перечислены в отдельном отчёте.
Открытые риски: одиночный не объяснённый Cloud Previous, небольшой JS heap drift,
live YouTube FAIL, отсутствие физических Android/OEM/Bluetooth/смены сетей.
12 h и многочасовой полностью интегрированный Wails UI/backend не проверены.
Исходные журналы и неудачные попытки сохранены; полной стабильности не заявляется.
