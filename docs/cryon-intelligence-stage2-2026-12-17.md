# Cryon Intelligence — этап 2

Дата: 2026-12-17
Ветка: `codex/release-v0.2.46`

## 1. Что обнаружено при аудите

- WebView и Media3 имели разные жизненные циклы: Android должен продолжать журналирование после уничтожения Activity.
- Checkpoint очереди не имел общего durable-маршрута и защиты от запоздалой записи.
- Radio-flow был распределён между старым DJ API и UI fallback, поэтому Surprise Me требовал общего контекста.
- История должна учитывать накопленное фактическое время, а не время между UI-событиями.

## 2. Какие компоненты использованы повторно

Использованы существующие `CollectionProfile`, `collectionSources`, acquisition budget, `RecordingIndex`, canonical playback resolution, `DJSessionRepository`, `feedback/behavior` journal, SQLite settings и единый `playerStore`. Новая рекомендательная система или вторая музыкальная история не добавлялись.

## 3. Durable Outbox

Go: `internal/store/listening.go`, `internal/store/sqlite/listening_outbox.go`, миграция schema 9→10. Событие сначала попадает в `listening_outbox`, затем атомарно допускается в history; повторный event ID и sequence идемпотентны. При старте pending `playing/paused` превращается в `interrupted` без добавления не подтверждённого времени. WebView использует `frontend/src/store/listeningOutbox.ts`, Android — `android/app/src/main/java/ru/cryon/app/ListeningJournal.kt`. Retry имеет bounded exponential backoff с jitter.

## 4. Три режима Surprise Me

`internal/recommendations/flow.go` повторно вызывает существующий профиль и каталог: `safe` держит ближе к известному вкусу, `boundaries` выбирает персональные смежные направления, `experiment` повышает разнообразие и незнакомость. Контексты: profile, track, artist, album, genre, playlist, surprise. Каждый результат проходит доступность, canonical identity и дедупликацию.

## 5. Единый radio-flow

`internal/intelligence.Flow`, `internal/core/intelligence_flow.go`, `frontend/src/pages/IntelligencePage.tsx` и `frontend/src/shared/api/intelligence.ts` используют общий session ID. Следующая порция, play-next, append, автодозагрузка, исключения и сохранение плейлиста работают через этот flow; старый DJ radio остаётся совместимым fallback.

## 6. Анти-повтор

В сессии хранятся `Issued`, `Excluded`, `ExcludedArtists`; дополнительно учитывается история в окнах 6 часов, сутки или неделя. `RecordingIndex` убирает одинаковые записи между источниками, а artist block применяется до и после playback resolution. Android и WebView передают один `flowSessionId`.

## 7. Объяснения

`RecommendationReason` выставляется только по фактическому provenance: связь в каталоге, знакомый исполнитель или пересечение жанра/тегов. Неизвестная причина остаётся пустой. UI показывает эту причину в существующей строке трека и не создаёт объяснения от AI постфактум.

## 8. Сохранение и восстановление музыкальных сессий

`frontend/src/shared/lib/usePlayerPersistence.ts` сохраняет очередь, текущий индекс, позицию, paused intent, radio seed, repeat/shuffle и `flowSessionId`. Android Media3 владеет foreground/background checkpoint через `player-session-<profile>` и `/v1/playback/session`; Go отклоняет stale `savedAt`. Восстановление всегда paused и сохраняет доступность ручного продолжения. Profile switch изолирует storage keys.

## 9. SQLite-миграции

Добавлены `listening_outbox`, `history.update_seq`, `history.session_id` и индексы для идемпотентной admission. Flow сохраняется внутри существующей `dj_sessions` записи; feedback и behavior остаются в прежнем journal.

## 10. Изменённые API

- `POST/GET /v1/listening/events`, `/v1/listening/profile`, `/v1/listening/history`, `/v1/listening/stats`.
- `GET/POST /v1/intelligence/flow` с действиями `new`, `next`, `settings`, `exclude-track`, `exclude-artist`, `stop`.
- `GET/POST /v1/playback/session` с монотонным `savedAt`.
- Legacy `POST /v1/library/history` принимает durable event envelope с тем же ID для старых native fixtures без двойного учёта.

## 11. Go-тесты

`go test ./...` — PASS для всех пакетов, включая новые outbox, flow, SQLite persistence, stale checkpoint и listening API tests.

## 12. Frontend-тесты

`npm test -- --run` — 44 test files, 182 tests passed. `npm run build` — production Vite build passed.

## 13. Android-тестирование

Свежий `:app:connectedDebugAndroidTest` на Android 15 API 35 emulator `cryon-test` завершился без failures: 45 тестов завершены, 5 ожидаемо skipped по условиям окружения. Отдельно `BackgroundPlaybackTest` после legacy compatibility fix прошёл без failures. Проверены durable journal, backend idempotency, Activity/background playback и native session bridge.

## 14. Windows-сборка

`wails build -s -skipbindings -m -tags production -platform windows/amd64 -webview2 download` прошёл. Артефакт: `build/intelligence-stage2/Cryon2-intelligence.exe`, SHA-256 `2E65160185B9484682AC32708F5AECE3ED314A459A0CED938601792CA415BCDA`.

Android artifacts:

- `build/intelligence-stage2/cryon-arm64.aar` — `AAABAF82C48B3D22789ECCE872D2DBAFA93F9A453CDE2A1F682E1C01EC96A592`.
- `build/intelligence-stage2/Cryon2-intelligence-arm64-debug.apk` — `53B71369D40F45E221D635788174F44C93031905E10C5A5EE9808107167F67FF`.
- `build/intelligence-stage2/cryon-emulator.aar` — `F319AFE0C5793EF92F7EFC62B90395B10580606AAD2D9BD2699E26112D7901AC`.

## 15. Оставшиеся ограничения

Физического Android-телефона в окружении нет; Android проверен на API 35 emulator, а device-only/long soak тесты помечены skipped самим набором. Playwright проверил реальный Go API в изолированном профиле и получил честный empty state при пустых источниках; скриншоты лежат в `frontend/output/playwright/intelligence-home.png` и `frontend/output/playwright/intelligence-flow.png`. В browser preview ожидаемы 404 `/api/call` и 502 update endpoint, потому что это Wails-only bridge и отсутствующий update service. Graph/Universe/social/cloud collaboration и iOS в этот этап не входят.

## 16. Следующий этап

Подключить дополнительные реальные каталоги и device matrix, затем добавить необязательное текстовое преобразование BYOK AI DJ в существующие `PlanningInput`/`SearchPlan` параметры (mood, genres, duration, novelty, exclusions). AI должен оставаться структурированным planner boundary: подбор, identity, availability, ranking и playback остаются общими локальными механизмами. Чат и обязательный AI не нужны.
