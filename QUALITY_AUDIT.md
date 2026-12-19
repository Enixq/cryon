# Аудит качества Cryon — 13–14 декабря 2026

## Результат и границы

Подтверждены и исправлены **17 отдельных дефектов**: 16 в приложении и один в Android-тестовой инфраструктуре. В счётчик не включены отдельные сообщения lint, каждое advisory зависимости или дополнительные защитные проверки. Подтверждённых неустранённых P0/P1 среди этих 17 нет. Это результат выполненных проверок, а не утверждение, что в приложении больше нет ошибок.

Корректность, устойчивость и производительность оцениваются отдельно. Зелёные модульные тесты не доказывают исправность приложения: например, сбой открытия настроек обнаружен в настоящем браузере после прохождения исходных тестов.

- Исходная ветка: `codex/playback-library-refinement`.
- Исходный HEAD: `a38fa4ab4d4b12d6db20a13d910f3e2868e113ee`.
- Ветка аудита: `codex/quality-audit-2026-12-13`.
- Исходные tracked-файлы были чистыми. Прежние APK, отчёты, сборки и прочие untracked-файлы сохранены.
- Коммиты только локальные. Push, релизы и развёртывание не выполнялись.
- Windows smoke запускался с отдельными APPDATA/LOCALAPPDATA/USERPROFILE; Android — с отдельным debug applicationId. SQLite и PostgreSQL проверялись на временных данных. Действующие пользовательские базы не менялись тестами.

## Карта компонентов

| Компонент | Фактический путь исполнения |
| --- | --- |
| Windows | Wails main.go → общий internal/core → mpv через internal/playback; HTML5 остаётся резервным движком |
| Frontend | Zustand → audioEngine.ts → mpv / HTML5 / Android bridge; здесь пересекаются загрузка, очередь, fallback и наблюдение за состоянием |
| Android | Gomobile mobile → HTTP на loopback → WebView; Media3 в CryonPlaybackService.kt продолжает очередь без WebView |
| Connect | JS либо Kotlin controller → Go core → отдельный Cloud; сервер координирует удалённые команды, не является условием локального звука |
| Источники | internal/services, audiofetcher, разрешение ссылок и файловый stream cache в core |
| Данные | SQLite: библиотека, настройки, миграции, outbox и durable receipts; Cloud: отдельный Go-модуль с PostgreSQL |
| Сборки | Vite/TypeScript, Wails, Gomobile, Android Gradle; основной Android-проект — android/ |

У Connect уже существовали durable receipts в SQLite: гипотеза об отсутствии дедупликации не подтвердилась. Второй механизм не добавлялся. Основная проблема связанности — несколько асинхронных владельцев состояния воспроизведения. Исправления сохраняют архитектуру, упорядочивая их взаимодействие.

## Связь с исходными симптомами

Сохранение настройки громкости проверено для смены движка и нового процесса mpv. Для пропусков после разблокировки исправлены гонки старых состояний и эхо очереди; возврат с выключенного экрана проверен на эмуляторе. Пауза при потере Cloud воспроизведена и устранена в JS и Kotlin. Нельзя утверждать, что любой случай «пауза через 10 секунд» имел эту же причину без журнала конкретного устройства: остаются аудиофокус, ограничения системы и доступность самого музыкального источника.

Отключение Cloud и полная потеря Интернета — разные условия. Уже доступный локальный звук не должен зависеть от Cloud; получить ещё не загруженный трек при недоступном CDN приложение физически не сможет. Новая офлайн-библиотека в рамках аудита не добавлялась.

## Подтверждённые дефекты

| ID | Приоритет | Причина и изменение | Доказательство |
| --- | --- | --- | --- |
| Q01 | P1 | Потеря Cloud heartbeat ставила локальный звук на паузу. Убрана зависимость обычного воспроизведения от lease; явные handoff и смена владельца сохранены | JS: 30 секунд offline, reconnect и другой владелец. Android Media3: 25 секунд отказов Cloud, reconnect, затем штатная пауза при подтверждённой смене владельца |
| Q02 | P1 | Старый ответ mpv с EOF мог переключить уже следующий трек. Проверяются поколение, актуальный trackId и срок жизни ticker после await | Тест до исправления перескакивал со второго на третий трек |
| Q03 | P1 | Отменённый async запуск mpv мог завершиться после перехода на HTML5 и оставить второй играющий процесс. Запуск и остановка сериализованы | Регрессионный тест задержанного playerPlay сначала воспроизвёл отсутствие Stop |
| Q04 | P1 | Начальный Android snapshot принимался, затем эффект со старой пустой очередью отправлял STOP; наблюдаемая очередь могла отправляться обратно как команда | Live store проверяется перед загрузкой; принятый native snapshot не порождает эхо. Тест сначала воспроизвёл STOP активной сессии; Android foreground/screen-return проходят |
| Q05 | P1 | Громкость backend обновлялась только после установки флага mpv; новый источник мог стартовать со старым значением | Запомненная громкость обновляется во время загрузки/HTML5 и повторно применяется после запуска. Frontend regression и реальные запросы volume к mpv |
| Q06 | P2 | Ошибка запуска замены mpv оставляла state/trackId предыдущего остановленного трека | Сброс транспорта до запуска замены; Go regression с отсутствующим executable |
| Q07 | P2 | Android foreground fixture импортировал удалённый useDeviceSync и не собирался | Убран устаревший импорт/hook, fixture использует текущий native engine и проходит instrumentation |
| Q08 | P1 | Оба HTTP-клиента аудио разрешали неограниченные redirects | До исправления цикл выполнял 19 583 и 21 284 запроса за две секунды. Теперь предел 10 redirects, ошибка наступает без ожидания deadline |
| Q09 | P1 | Embedded Android API не проверял происхождение запросов и Host | Guard проверяет точный loopback Host, Origin и Sec-Fetch-Site. Проверены native/WebView 200 и foreign/rebinding 403 на настоящем сервере |
| Q10 | P1 | Разные mpv-контроллеры использовали общий IPC endpoint | У каждого контроллера уникальный endpoint. Два реальных процесса независимо сохраняют громкость и паузу |
| Q11 | P2 | Первый восстановленный трек выбирал HTML5 раньше завершения определения доступности mpv | Загрузка ожидает результат определения backend; тест с задержанным ответом |
| Q12 | P1 | Позднее завершение HTML5 play/fade могло вернуть звук после mute | Отменяется активный fade, проверяется отмена и используется актуальная целевая громкость; regression задержанного play |
| Q13 | P2 | При minSdk 24 использовались java.time и неограниченный ресурс с атрибутом API 28 | Совместимый UTC formatter и отдельная тема values-v28; Android lint больше не выдаёт ошибок совместимости. Физический API 24 не проверен |
| Q14 | P2 | Настройки падали в браузере из-за синхронного обращения CloudProfiles к отсутствующему window.go | Проверка runtime, существующий browser account fallback и guard SavedProfiles. Сбой пойман Chromium после зелёных тестов; новый regression сначала был красным |
| Q15 | P2 | При закрытии страницы до загрузки runtime подписка подключалась уже после cleanup | Единый отменяемый механизм для шести событий. 12 проверок воспроизвели поздние подписки/вызовы до исправления |
| Q16 | P1 | При исчезновении готового файла из stream cache mutex разблокировался повторно; возможна авария всего процесса | Тест до исправления завершался fatal error: sync: unlock of unlocked mutex. Теперь восемь одновременных запросов восстанавливают файл одним скачиванием |
| Q17 | P1 | Ответ 206 с другим offset дописывался к partial-файлу и считался готовым по размеру >= total | До исправления вместо ABCDEFGHIJ кэшировалось ABCDABCDEFGHIJ. Проверяются Content-Range, offset и размер; некорректный partial удаляется, загрузка повторяется. Отдельно проверена правильная докачка после оборванного body |

Дополнительно ограничен общий размер докачиваемого файла, IPC deadline распространяется и на запись; Android состояния имеют ревизию, старые команды отбрасываются, foreground запрашивает свежий snapshot. Эти меры не считаются отдельными воспроизведёнными дефектами.

## Зависимости и безопасность

- Основной Go scan на исходном Go 1.26.0 сообщил 35 достижимых advisories стандартной библиотеки. Обновлены Go до 1.26.12 и совместимый x/net до 0.64.0 с необходимыми зависимостями во всех трёх Go-модулях.
- Отдельный Cloud scan обнаружил GO-2026-5004 в pgx 5.7.6, с трассой до sanitize.SanitizeSQL. pgx обновлён до 5.9.2. Сканер подтверждает достижимость библиотечного кода; эксплуатация через пользовательский API не демонстрировалась.
- После обновлений основной `govulncheck ./internal/...` и отдельный Cloud `govulncheck ./...`: **No vulnerabilities found**.
- npm production audit: **2 high → 0**. Обновлён react-router-dom.
- Полный npm audit: **25 записей (3 critical) → 3 (0 critical)** после обновления Vitest и совместимых транзитивных зависимостей.
- Остаются **tar high, glob moderate, minimatch moderate** в dev-цепочке Capacitor CLI 7 → tar/rimraf. Исправленные major-версии выходят за диапазоны родителей. Принудительный override без проверки Capacitor не применён. Это открытый риск сборочных инструментов; production audit его не включает.
- Защита loopback не является аутентификацией других локальных приложений: native-запросы без Origin необходимы существующему bridge.

Сканы сохранены локально в `build/quality-govulncheck*` и `build/quality-npm-audit*`. Счётчики advisories не прибавляются к 17 дефектам.

## Корректность: выполненные проверки

| Проверка | Результат |
| --- | --- |
| Исходный baseline | Go tests/vet; frontend 129 тестов и production build проходили уже до аудита |
| Frontend после изменений | 34 файла / 150 тестов PASS; TypeScript + Vite build PASS; ESLint 0 errors, 12 warnings |
| Полный Go | Штатный набор `go test ./... -count=1 -p=2` и `go vet ./...` PASS после последних stream-изменений; tagged embedded server tests PASS. Gated live-тесты учитываются отдельно |
| Настоящий mpv на Windows | Seek на 71 секунду; фактическое IPC volume 23/0/51 после замены трека; независимый второй controller с volume 83 — PASS |
| Windows WebView2 | Production EXE собран; свежий изолированный guest profile, onboarding, переход в настройки и вкладку звука — PASS |
| Chromium production preview | Поиск и настройки/вкладка звука — PASS после исправления Q14. Ошибки CORS демонстрационных picsum-обложек остаются, fallback виден |
| Android API 35 x86_64 | 15 обнаруженных тестов: 14 PASS, 1 условный soak SKIP в обычном наборе. Soak отдельно запускался и прошёл на 60 и 300 секунд |
| Android platform checks | Kotlin main/androidTest, lintDebug, APK — PASS. Lint: 0 errors / 32 warnings |
| SQLite | 8 workers, 2 800 операций, 800 добавлений/400 удалений; reopen, 400 favourites + 400 tombstones, settings и integrity_check=ok — PASS |
| SQLite migrations | Настройка legacy schema сохраняется; будущая неподдерживаемая версия отклоняется без изменения данных — PASS |
| Cloud + PostgreSQL 18 | Все 11 тестов PASS, без skip: аккаунты, изоляция, tombstones/replay, Connect/handoff/revocation, limits, backup/restore, повторные миграции, 32 concurrent long-poll clients |
| Fuzz Content-Range | 71 392 исполнения за 15 секунд, без падений и нарушений инвариантов после исправления |

PostgreSQL создавалась отдельно в `build/quality-cloud-pgdata`, только на 127.0.0.1:55439, после тестов остановлена. Для initdb понадобился локальный процессный COMSPEC wrapper с cmd /d: обычный cmd добавляет строку о code page и ломает проверку версии initdb. Реестр и настройки оболочки пользователя не менялись. Это особенность тестового окружения, не дефект Cryon.

## Устойчивость и производительность

Android soak использует настоящие Media3-переходы между короткими тестовыми WAV при выключенном экране; аккаунты музыкальных сервисов не участвуют.

| Длительность | Уникальных треков | Неожиданных пауз | PSS start/end/peak, KiB | Потоки start/end |
| --- | --- | --- | --- | --- |
| 60 секунд | 60 | 0 | 83 330 / 82 478 / 86 286 | 35 / 35 |
| 300 секунд | 301 | 0 | 83 474 / 93 335 / 97 119 | 35 / 36 |

За пять минут PSS вырос на 9 861 KiB. Это **не доказательство отсутствия утечки**: нужны более длинный профиль, стабильное плато и разделение памяти плеера, cache и тестовой fixture. Рост числа потоков на один сам по себе также не подтверждает утечку. CPU/энергопотребление за часы не измерены.

- Устранён измеренный шторм redirects: около 20 тысяч запросов за 2 секунды заменены ограниченной цепочкой до 10. Успешные длинные потоки не получили нового общего короткого timeout.
- Отменённые подписки больше не оставляют фоновые обработчики после ухода со страницы. Численное ускорение всего приложения этим не заявляется.
- SQLite FavoriteList для 1 000 записей: **7.34 ms/op, 1 432 271 B/op, 30 016 allocs/op**, Ryzen 7 5700X / Windows. CPU и memory pprof сохранены локально. SQL-оптимизация по этому измерению не выполнялась; значения служат baseline, подтверждённого ускорения SQLite нет.
- Cloud long-poll на 32 клиентах: максимальное время после commit запроса около **997 ms** в локальном тесте. Это не сравнение старого и нового production-сервера.

## Платформы, сборки и CI

Windows: `build/bin/Cryon2-quality-audit.exe`. Android: отдельно собраны Go AAR для x86_64 и ARM64, debug ARM64 APK `build/quality-Cryon2-android-arm64.apk`. Это локальные проверочные сборки, не опубликованный релиз; ARM64 APK имеет отдельный тестовый applicationId. Исходный `android/app/libs/cryonmobile.aar` не перезаписывался: для проверок добавлен параметр Gradle `cryonMobileAar`.

После последних Go stream-исправлений повторены сборки и полный Android-набор: 14 PASS / 1 optional soak SKIP. JUnit сохранён в `build/quality-android-junit`, вывод — в `build/quality-android-full-final.txt`. Дополнительно прошёл smoke embedded Go/SQLite. Проверены Go 1.26.12 в Windows EXE и arm64-v8a / ru.cryon.app.yandextest в APK; SHA-256 — в `build/quality-artifact-sha256.txt`.

CI дополнен frontend lint и production npm audit, Go vulnerability checks и коротким fuzz-прогоном Content-Range, Linux race для переносимых пакетов, изолированной PostgreSQL 16 с Cloud race / backup restore и Android emulator instrumentation. YAML разобран локально. **Удалённые jobs не запускались**, поскольку push не выполнялся. Локальный race не запускался: нет подходящего Windows C compiler для CGO/race.

## NOT VERIFIED и оставшиеся риски

1. **Live YouTube:** два gated audio decode/seek теста запускались и FAIL на разрешении ссылки: TLS handshake timeout и HTTP 500 upstream. Повтор с системным proxy тоже не прошёл. Модульные тесты источника проходят, но живой звук YouTube в этой сети не подтверждён.
2. Физический Android, OEM battery restrictions/Doze, реальное Wi-Fi → mobile, аудиофокус при звонках, Bluetooth и process death в течение часов.
3. Многочасовой soak, тысяча настоящих музыкальных переключений и длительные CPU/RAM/battery профили. Короткий PSS-прогон не заменяет эти измерения.
4. Субъективно одинаковая громкость разных мастерингов/источников: проверено сохранение gain/mute, не акустическая нормализация каждой записи.
5. API 24 на устройстве, Windows clean install и обновление поверх старой пользовательской версии, production-подпись Android и upgrade реальной БД.
6. Закрытые аккаунты Yandex/VK/Spotify и действующий удалённый Cloud не использовались для записи/изменения данных. Production-деплой не проверен.
7. Три npm dev advisories, предупреждения Gradle/Android lint и 12 warnings React hooks остаются. Зависимости эффектов не добавлялись автоматически: перезапуск audio load от каждого обновления metadata может сам ломать звук.
8. Vite предупреждает о chunks свыше 500 kB; HLS уже загружается отдельно. Простое дробление файлов без профиля не считается оптимизацией исполнения.

Для продолжения на телефоне: установить тестовую сборку отдельно от основной, выбрать очередь минимум из 20 треков, повторить блокировку/разблокировку, отключение только Cloud и смену сети. Сопоставлять native trackId/index, playing/autoPlay, revision и время переходов; сохранять logcat без токенов.

Для длительного воспроизводимого теста emulator runner принимает:

```text
-Pandroid.testInstrumentationRunnerArguments.class=ru.cryon.app.BackgroundPlaybackTest#screenOffRadioSoak
-Pandroid.testInstrumentationRunnerArguments.cryonSoakSeconds=3600
```

Это инструкция для отдельного запуска; часовой прогон здесь не заявляется.

## Контрольные точки Git

Все следующие коммиты локальные, от исходного HEAD:

```text
652db91 fix(connect): preserve local playback during cloud outages
2a8c32f fix(playback): isolate mpv transports and clear failed replacements
09a0db7 fix(player): prevent stale transitions and preserve source volume
b5bf678 fix(android): reject foreign browser requests to local APIs
60a5b2b fix(android): order playback observations and validate screen resume
c2a30c6 fix(stream): stop redirect storms and test embedded API isolation
7d13b66 test(storage): exercise concurrent persistence and schema recovery
e669d06 fix(settings): open browser settings without a native bridge
974bc2f fix(events): cancel subscriptions before the runtime loads
1863980 test(playback): validate live mpv and Android cloud outages
2a9b732 chore(deps): patch Go runtime and frontend security advisories
cb6f9d3 ci: check frontend lint and Android playback alongside Go races
8ece5b8 fix(cloud): patch pgx sanitizer and check isolated PostgreSQL in CI
d757001 fix(stream): recover cache misses and validate resumed audio bytes
350210f ci: fuzz stream range validation on every change
```

Отчёт и журнал прогресса сохраняются отдельным docs-коммитом. Точный полный список: `git log a38fa4a..HEAD`.

## Изменённые файлы

```text
.github/workflows/ci.yml
android/app/build.gradle.kts
android/app/src/androidTest/java/ru/cryon/app/BackgroundPlaybackTest.kt
android/app/src/debug/java/ru/cryon/app/PlaybackTestActivity.kt
android/app/src/main/java/ru/cryon/app/CloudConnectController.kt
android/app/src/main/java/ru/cryon/app/CryonPlaybackService.kt
android/app/src/main/res/values-v28/themes.xml
android/app/src/main/res/values/themes.xml
android/fixtures/foreground.tsx
cloud/go.mod
frontend/eslint.config.js
frontend/package-lock.json
frontend/package.json
frontend/src/pages/SettingsPage.browser.test.tsx
frontend/src/pages/SettingsPage.tsx
frontend/src/shared/api/client.events.test.ts
frontend/src/shared/api/client.ts
frontend/src/shared/lib/cloudConnect.test.ts
frontend/src/shared/lib/cloudConnect.ts
frontend/src/shared/lib/nativeAndroidPlayer.ts
frontend/src/shared/ui/AccountAccess.tsx
frontend/src/shared/ui/CloudProfiles.test.tsx
frontend/src/shared/ui/CloudProfiles.tsx
frontend/src/store/audioEngine.fallback.test.tsx
frontend/src/store/audioEngine.lifecycle.test.tsx
frontend/src/store/audioEngine.ts
frontend/src/widgets/AppLayout.tsx
frontend/src/widgets/NowPlayingPanel.tsx
go.mod
internal/core/localserver.go
internal/core/localserver_retry_test.go
internal/core/loopback_security.go
internal/core/loopback_security_test.go
internal/core/mobileserver.go
internal/core/mobileserver_security_test.go
internal/core/stream_redirect_test.go
internal/playback/controller.go
internal/playback/controller_integration_windows_test.go
internal/playback/controller_test.go
internal/playback/ipc.go
internal/store/sqlite/reliability_test.go
mobile/go.mod
mobile/go.sum
QUALITY_AUDIT.md
QUALITY_PROGRESS.md
```
## Продолжение: этап 2

Продолжение аудита ведётся в ветке `codex/quality-audit-phase2` от `aa6d5c7`.
Дополнительно подтверждены и исправлены Q18–Q30; воспроизведения, ограничения
проверок и измерения описаны отдельно в [QUALITY_PHASE2.md](QUALITY_PHASE2.md).
Полные Go normal/vet/race прошли; Android итоговый набор 34 tests PASS включает
30 функциональных проверок, с отдельно указанными пропусками. Windows controller,
Chromium UI и Android завершили три независимых прогона по 6 h; в них 2077 замен
источника, 2137 UI-переходов и 3961 Android history/resolve requests соответственно.
Контрольные точки, память, CPU, исходные неудачи и ограничения — в отчёте этапа 2.
Небольшой дрейф UI heap и одиночный Cloud Previous остаются открытыми вопросами;
итоговая стабильность всего приложения не заявляется.
