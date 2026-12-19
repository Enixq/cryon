# Cryon Recommender v2 — этап 2

Дата проверки: 19 декабря 2026 года.

## Выполнено

### Наблюдаемость

- Добавлен профильный SQLite ledger recommendation_interactions с идемпотентным event_id.
- В ledger различаются generated, delivered, displayed, queued, started, completed, skipped, liked и disliked.
- События связываются через request_id, session_id, playback_id, позицию, источник, сценарий, версию движка и причину.
- displayed отправляется из TrackRow после фактической видимости строки через IntersectionObserver. Фоновая загрузка подборки сама по себе этот статус не создаёт.
- started, completed и skipped строятся из кумулятивного listening event. playback_error, interrupted и recovered не превращаются в skipped.
- Для оценки качества добавлены recommendation как отдельный origin. shuffle сохраняется отдельным origin и не используется как положительное свидетельство сходства.
- Повторная доставка одного события безопасна для SQLite. Показ из кэша получает новый delivered event ID.

### Качество и диагностика

- EvaluationMetrics теперь содержит размер исходного и уникального candidate pool, размеры ranking/resolution, catalog coverage и novelty.
- EvaluationMetrics также содержит Exact Recording Match. CollectionDiagnostic сохраняет counts и unique counts для Sources, Normalization, Eligibility, Ranking и Selection, а после resolution добавляет Identity и Playback.
- Добавлен CompareEvaluations для сопоставления baseline и текущего ranker по Recall, Precision, NDCG, MAP, Candidate Recall, Diversity, Coverage и Novelty.
- Существующие диагностические поля Sources, Excluded, StageMS, PlaybackSources и CandidateTrace сохранены.

### Производительность

Профилирование выполнено на Windows amd64, AMD Ryzen 7 5700X, benchmark BenchmarkCollectionSelect600.

| Метрика | До оптимизации | После оптимизации |
| --- | ---: | ---: |
| Время на итерацию | 37,2–47,1 ms | 20,3–22,7 ms |
| Аллокации | 263 832–263 840 | около 72 800 |
| Аллокации с финальной stage-диагностикой | — | около 95 400 |
| Память | 8,94–8,99 MB | около 7,51 MB |

Горячими местами были повторная нормализация исполнителей, сравнение исполнителей внутри MMR и построение временных наборов. В selection loop добавлены кэшированные normalized artist keys и наборы исполнителей.

## Проверки

- go test ./... — пройдено.
- go vet ./... — пройдено после финального изменения feedback-pointer.
- Frontend — 45 файлов и 184 теста пройдены.
- npm run build — пройдено.
- Windows Wails-сборка — build/bin/Cryon2-v2.exe собрана.
- Запущенный бинарник отвечает, дочерний mpv.exe имеет --title=Cryon2 --force-media-title=Cryon2.

## Ограничения текущей проверки

- go test -race не запустился, потому что в окружении отсутствует gcc для cgo.
- Android Gradle сборка не прошла из-за ошибки окружения Unable to establish loopback connection. Физическое ARM64-устройство в этой сессии недоступно, поэтому новая Android-сборка и latency/RAM на устройстве не заявляются как проверенные.
- Практический аудиоанализ BPM, тональности и тембра не добавлялся без надёжного локального анализатора и проверяемой provenance цепочки. Метаданные не подменяются выдуманными аудиопризнаками.
- Holdout на реальной истории пользователя и статистически значимое улучшение Candidate Recall/NDCG пока не доказаны. Synthetic fixture остаётся проверкой механики, а не измерением удовлетворённости.

## Файлы и совместимость

- internal/store/recommendation_impression.go, internal/store/sqlite/recommendation_impression.go и internal/store/profiled/recommendation_impression.go добавляют типы и запись/чтение ledger.
- internal/core/recommendation_interactions.go, internal/core/listening_api.go и internal/core/api_v1.go связывают API, playback и feedback.
- internal/recommendations/collection.go, internal/recommendations/flow.go и internal/recommendations/evaluation.go добавляют stage counts, exact match, comparison metrics и оптимизацию MMR.
- frontend/src/shared/api/listening.ts, frontend/src/shared/ui/TrackRow.tsx, frontend/src/store/playerStore.ts и frontend/src/store/listeningSession.ts фиксируют UI visibility, queue и playback origin.
- internal/store/sqlite/sqlite_store.go создаёт новую таблицу при открытии старой базы и очищает её при factory reset. Существующие таблицы impressions, история прослушивания и переключение v1/v2 сохранены.

## Решение по default

Recommender v2 остаётся экспериментальным. Делать его default сейчас преждевременно до race-проверки с доступным C toolchain, Android smoke на устройстве и holdout-оценки по реальным событиям ledger.
