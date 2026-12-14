# Cryon: исправления D01–D14

Дата: 14 декабря 2026 года. Работа выполнена поверх текущего рабочего дерева; предыдущая переработка сохранена. Все D01–D14 реализованы. Ниже указаны проверенные контракты и пределы проверки, а не утверждение о доказанном качестве музыкального вкуса.

## Исправления и подтверждения

| Дефект | Реализация | Постоянное подтверждение |
|---|---|---|
| D01 | Избранное, связанные sync/cloud записи, оценка и журнал поведения фиксируются одной SQLite-транзакцией. События интерфейса отправляются после commit. DJ feedback, revision сессии и журнал также объединены в транзакцию. Ошибки повреждённого журнала возвращаются; повторная доставка идемпотентна. | `TestRegressionFavoriteFailureMustNotCommitInvisibleChanges` проверяет add/remove; `TestFavoriteBehaviorAtomicFailureAndReopen` вызывает ошибку SQLite trigger после начала изменения и проверяет rollback, повторное открытие и повторную доставку. `TestRatingTransactionRollbackAndConcurrentDelivery` проверяет повреждённую оценку и восемь параллельных операций. `TestDJFeedbackAndJournalCommitTogether` проверяет rollback feedback/revision и повтор по ID. |
| D02 | Настоящий core search сохраняет треки вместе с ошибкой. Stale cache возвращает и данные, и исходную ошибку. Ошибки источников собираются независимо и передаются в Acquisition. Диагностика различает authorization, network_error, timeout, cancellation и успешный пустой ответ. | `TestRegressionActualSearchAdapterPreservesFailuresAndPartialRows`, `TestRealSearchAcquisitionDiagnosticsAndRetry`: реальная цепочка core → привязанный DJSearch → Acquire → diagnostic; частичный ответ, один retry сетевого сбоя, отсутствие retry авторизации/таймаута, успешный пустой ответ. Обновлён контракт существующего search-cache теста. |
| D03 | История, известные записи, feedback и исключения используют общую идентичность фонограммы. Новые оценки сохраняют полный Track, включая ISRC и длительность; старый JSON совместим. Индекс истории хранит время эквивалентной записи. | `TestRegressionRecordingEquivalenceMustApplyToHistoryAndBlocks`, `TestRecordingExclusionsPreserveOtherPhonograms`, `TestHistoryTimestampUsesRecordingIdentity`: альтернативные заголовки не обходят блокировку/историю; live, remix, acoustic, remaster и конфликтующий ISRC не блокируются как оригинал; undo работает через alias. |
| D04 | Группа проверяет совместимость со всеми различными накопленными ограничениями, включая известные ISRC и длительности. Запись без ISRC не связывает конфликтующие известные ISRC. Порядок обхода детерминирован. | `TestRecordingConstraintsAllPermutations`: все шесть перестановок A без ISRC, B/C с разными ISRC; равенство результата и попарная совместимость членов каждой группы. `TestRegressionMissingISRCMustNotBridgeIncompatibleRecordings`. |
| D05 | Acquisition считает канонические группы. Для коллекций условие готовности вызывает фактический отбор со стратегией, историей, исключениями, воспроизводимостью и разнообразием. При недостатке пригодных треков продолжается пагинация. Существующий бюджет сохранён; конечный page guard и timeout ограничивают расширение. | `TestRegressionCanonicalDuplicatesMustNotStopExpansion` даёт 60 сырых вариантов одной записи на первой странице и необходимые уникальные записи на следующей. Проходят существующие acquisition/collection тесты, матрица 48 сценариев и проверки отмены/параллельности. |
| D06 | Uploader-заголовок создаёт дополнительный ключ поиска, не заменяя действительного исполнителя. MatchRecording симметричен. Сортировка и проверка ограничений делают группировку независимой от порядка представлений. | `TestRegressionGroupingIndependentOfUploaderOrder`, перестановки в `TestRecordingConstraintsAllPermutations`; `TestUploaderAliasCannotReplaceKnownDifferentArtists` предотвращает ложное слияние разных артистов с заголовком `Song - Live` и сохраняет допустимый uploader alias. |
| D07 | Все локальные записи входят во множество знакомых фонограмм. Ограничение трёх записей артиста применяется только к положительному вкладу в профиль. | `TestRegressionLocalLibraryAllRecordingsAreKnown`: записи за пределами положительного cap не возвращаются как открытия. |
| D08 | После безопасной группировки отсутствующая дата выбранной версии заполняется самой ранней валидной датой эквивалентной альтернативы. Непустая дата выбранной версии сохраняется. В Candidate/сохранённом выпуске остаётся ReleaseEvidence с service, track ID и датой. | `TestRegressionRadarMergesMetadataBeforePlaybackChoice`: выбранная воспроизводимая локальная версия сохраняет подтверждённую новизну альтернативы. Несовместимые ISRC/варианты разделяются до переноса метаданных. |
| D09 | Дополнительный штраф повторных ранних skip умножается на возрастное затухание. Явное отрицание артиста обрабатывается без положительного профиля. Выученные отрицательные артисты/теги входят в IntelligenceTaste, revision и оценку DJ. Амплитуда отрицательных тегов сохраняет затухание после cosine-нормализации. | `TestRegressionRepeatedSkipsMustDecay`, `TestRegressionExplicitArtistNegativesDoNotNeedPositiveHistory`, `TestRegressionDJProfileIncludesLearnedNegativeTaste`, `TestNegativeTagStrengthDecaysAndArtistBlockUndo`. Сохраняется различие explicit dislike, повторного раннего skip, одиночного skip и отсутствия событий. |
| D10 | Даже неполный дневной выпуск фиксируется до смены дня. Cache-hit сохраняет исходную диагностику и отдельно увеличивает CacheReads/LastReadAt; счётчик сохраняется между запросами. Новое явное исключение запускает обозначенный refresh: порядок уцелевших сохраняется, новые треки добавляются в конец; диагностика ссылается на исходную генерацию даже при блокировке всего выпуска. | `TestRegressionPartialDailyEditionIsStable`, `TestRegressionCachedDailyRetainsProvenanceDiagnostic` (два последовательных cache-hit), `TestDailyEditionExplicitExclusionRefresh` (один/все заблокированы, порядок уцелевших, заполнение, согласованные Candidates, происхождение и стабильное повторное чтение). |
| D11 | HTTP context проходит в recommendations, automix и radar через внутренние context-методы, сохраняя Wails-сигнатуры. Общий timeout начинается до ожидания слота. Отменённый клиент не запускает/не сохраняет результат. Завершённый частичный результат после внутреннего deadline может сохраняться отдельным контекстом с пределом 2 секунды. | `TestRegressionCanceledHTTPRecommendationMustStop`, `TestRecommendationHTTPDisconnectCancelsActualSearch`: отменяется настоящий source, обработчик заканчивает работу менее чем за секунду, диагностический выпуск отменённого клиента не сохраняется. Race-проверка затронутых пакетов проходит. |
| D12 | Hook возвращает loading/success/empty/sources-error/error, diagnostic, сообщение и retry для каждой коллекции. SmartPlaylistPage отображает соответствующее состояние. При ошибке загрузки hook всё равно запрашивает доступную диагностику. | `useRecommendationCollections.test.tsx`: pending, пустой/успешный ответ, отказ источников, ошибка транспорта с диагностикой и повторная загрузка. Существующий RecoTrackCard тест обновлён под одну атомарную оценку. Всего frontend: 157 тестов в 37 файлах. |
| D13 | Реальный frontendTrack сохраняет genre, tags, ISRC, releaseDate и recommendationId. Обычный dislike включён в события. reportDJ использует общий behaviorRequest с полным Track и recommendation_id. | Android `RecommendationNativeContractTest`: вызывает реальные native mapper/behaviorRequest; пишет через встроенное Go-ядро во временную БД, дважды доставляет ordinary dislike, проверяет ровно одно событие с recommendation ID/ISRC через SQLite и метаданные избранного после повторного запуска ядра. Проверяется также DJ request. Все пять выбранных instrumented tests проходят. |
| D14 | Вместо обхода всех групп одного артиста используются ключи artist/title/variant и uploader aliases. Нормализация ключей/сигнатур выполняется один раз для входа; одинаковые ограничения не проверяются повторно. Безопасность ISRC и детерминизм сохранены. DJ возвращает группы в исходном музыкальном порядке после детерминированной группировки. | Четыре постоянных benchmark распределения GroupTracks; два распределения полной selectCollection; регрессии ISRC, uploader, ложного alias и перестановок; существующие тесты порядка DJ. Результаты ниже. |

Тесты находятся в обычных пакетах проекта. Overlay для этих исправлений не требуется. Часть воспроизведений предыдущего независимого аудита перенесена в постоянные тесты; ожидание изменения обычного положительного cosine при масштабировании весов не переносилось, поскольку это свойство cosine, а не отдельный дефект.

## Существенные изменения алгоритмов и хранения

**Атомарность.** Используется существующая SQLite v8. Опциональные интерфейсы FavoriteBehaviorStore, AtomicSettingStore и BehaviorSessionRepository передаются через profiled store с удержанием блокировки профиля на время операции. Чтение существующего журнала, его проверка и изменение входят в ту же транзакцию, что пользовательские данные. Поломанный JSON не заменяется пустым журналом. Для обычной кнопки оценки frontend выполняет один RateRecommendation вместо раздельных favorite/rating запросов; Wails binding и profile guard обновлены.

Отдельный learning outbox не нужен: избранное, rating, DJ feedback и журнал находятся в одной БД и фиксируются напрямую. Незавершённая транзакция откатывается SQLite, завершённое событие читается из сохранённого журнала после повторного открытия. Существующие sync/cloud записи избранного сохраняются в общей транзакции. Старые уже возникшие расхождения данных автоматически не реконструируются.

**Идентичность.** Индекс лишь сужает поиск совпадений; совпадение ключа не доказывает тождество. Сравнение проверяет артиста, название, вариант записи, известные ISRC и симметричный допуск длительности. Каждая группа накапливает различные ограничения всех своих членов. Детерминированная сортировка убирает зависимость от порядка входных источников. Пустые индексы используют быстрый выход. Для большого числа разных треков одного артиста исчезает обход всего его каталога; для множества несовместимых представлений одного и того же work key дополнительные сравнения всё ещё возможны.

**Поиск.** Каноническая уникальность и готовность результата проверяются после реальных фильтров стратегии. Счётчик сетевых операций общий и атомарный. Глобальный предел одновременно исполняемых source-fetch — 4, предел Generate на экземпляр — 2; отменяемые ожидающие запросы не накапливают новые вызовы адаптера. Source, игнорирующий context, нельзя принудительно остановить в Go: он занимает один из ограниченных слотов до возвращения. Retry ограничен одной попыткой для сетевой ошибки без частичного ответа при живом context и оставшемся бюджете. Ошибки не записывают сырые ответы/токены в diagnostics.

**Профиль и выпуски.** Знакомство с записью отделено от положительного веса в профиле. Новые полные recording-feedback и время истории индексируются теми же ключами. Explicit dislike остаётся до undo; мягкие skip-сигналы затухают. Положительная формула cosine не заменялась новым ранжировщиком. Неполная дневная подборка считается завершённым выпуском; состав меняется при смене дня либо указанном refresh из-за явного исключения. Cache-read не уничтожает происхождение.

## Проверки

| Проверка | Результат | Лог |
|---|---|---|
| `go test -count=1 ./...` | PASS, включая core, identity, recommendations, SQLite и существующие migration/crash проверки | [go-tests.txt][go-tests] |
| `go vet ./...` | PASS, exit 0, замечаний нет | [go-vet.txt][go-vet] |
| `go test -race -count=1` для recommendations, identity, store/sqlite, store/profiled, core, intelligence, services/deezer | PASS; profiled не имеет отдельных тестов и проверяется через вызывающие пакеты | [go-race.txt][go-race] |
| `npm test -- --reporter=dot` | PASS: 157 тестов, 37 файлов | [frontend-tests.txt][frontend-tests] |
| `npm run lint` | Exit 0: 0 ошибок, 12 существующих hook warnings | [frontend-lint.txt][frontend-lint] |
| Frontend production build, TypeScript + Vite | PASS; предупреждение о размере JS chunk | [frontend-build.txt][frontend-build] |
| Wails production build | PASS, Windows amd64 EXE, 30,885 с | [windows-build.txt][windows-build] |
| gomobile bind, API 24, arm64 + amd64 | PASS, AAR содержит arm64-v8a и x86_64 | [check-results.json][check-results], [android-abis.txt][abis] |
| Gradle assembleDebug + assembleDebugAndroidTest | BUILD SUCCESSFUL, 15 с | [android-gradle-build.txt][gradle] |
| Instrumentation, API 35 x86_64 emulator | `OK (5 tests)`, 18,441 с | [android-instrumentation.txt][instrumentation] |
| Benchmarks, `-benchmem -benchtime=1s -count=3` | PASS, результаты ниже | [benchmarks.txt][benchmarks], [медианы JSON][medians] |

Race собирался с имеющимся LLVM MinGW. Android использовал существующие SDK/NDK/JDK и Gradle wrapper; версии зависимостей не менялись. Для существующего Windows-окружения сохранён параметр JAVA_TOOL_OPTIONS с отдельным путём unix-domain socket. Gradle сообщает предупреждения AGP/SDK XML/deprecated APIs/strip; сборка успешна.

Пять instrumented tests: `RecommendationNativeContractTest`, `RecommendationBackendTest`, `BackgroundPlaybackTest#intelligenceStatusWorksWithEmbeddedGoAndAndroidSQLite`, `#aiRadioCarriesPlanAndFeedbackWithoutWebView`, `#focusedRadioKeepsOriginalSeedDuringBackgroundRefills`. Использовался собственный headless read-only экземпляр AVD cryon-test, emulator-5562; после проверки он остановлен. APK имеет отдельный test application ID `ru.cryon.app.yandextest`.

В процессе разработки обнаруживались ошибки тестовых fixtures: неверный JSON журнала для существующего cloud SQL и ожидание result у void mobile RPC. Они исправлены в тестах. Первый запуск `go test ./...` также обнаружил `.go`-копии в каталоге резервирования; только собственные резервные копии переименованы в `.go.txt`, чтобы Go не принимал их за пакеты. Приведённые логи относятся к итоговому успешному прогону.

## Производительность

Windows amd64, AMD Ryzen 7 5700X, benchmark suffix `-16`. Ниже медиана трёх запусков по одной секунде; МБ — десятичные байты, выделенные за операцию, не RSS.

| GroupTracks, 600 входных записей | мс/операцию | МБ/операцию | allocations/операцию |
|---|---:|---:|---:|
| 100 артистов | 3,522 | 1,690 | 36 450 |
| 1 артист | 3,370 | 1,622 | 34 830 |
| Неравномерное распределение, 90% у одного артиста | 3,389 | 1,629 | 35 010 |
| Повторяющиеся и неполные метаданные | 5,570 | 1,846 | 50 118 |

Сравнение полного отбора 40 треков из 600 на одинаковом shape-fixture с [замером прежнего аудита][old-benchmark]:

| selectCollection | До, мс | После, мс | До → после, МБ | До → после, allocations |
|---|---:|---:|---:|---:|
| 100 артистов | 11,583 | 12,122 | 3,926 → 4,677 | 105 096 → 101 707 |
| 1 артист | 248,035 | 6,722 | 37,667 → 4,132 | 2 191 978 → 45 111 |

Концентрация одного артиста: примерно ×36,9 по времени, ×9,1 меньше выделенных байтов и ×48,6 меньше аллокаций. Для 100 артистов время выше примерно на 4,7%, выделенных байтов больше примерно на 19,1%, число аллокаций ниже примерно на 3,2%. Дополнительная проверка ограничений/метаданных имеет измеримую стоимость; улучшение всех распределений не заявляется.

Исходный аудит измерял только три итерации, итог — медиана трёх запусков по секунде. Это сравнение направления и масштаба, без доверительного интервала и без p95. Старый код не восстанавливался поверх рабочего дерева. Самостоятельного baseline нового GroupTracks benchmark нет. Отдельный существующий `BenchmarkCollectionSelect600` с тегами: 25,869 мс, 7,536 МБ, 257 848 allocations; его абсолютные цифры нельзя смешивать с shape-fixture. Замеры не являются Android latency или peak-memory тестом.

## Сборки, схема и сохранность

- [Windows EXE][exe]: `Cryon2-recommendation-fixes.exe`, 33 208 832 байт.
- [Android debug APK][apk]: `Cryon2-recommendation-fixes-android-debug.apk`, 178 422 003 байта; тестовая сборка, не подписанный production release.
- [Android AAR][aar]: `cryonmobile.aar`, 37 896 853 байт, arm64-v8a + x86_64.
- [SHA-256 и размеры артефактов][hashes]. Предыдущие EXE/APK/AAR сохранены и проверены по исходным SHA-256: [проверка][prior-artifacts].

Новых миграций нет, schema v8 сохраняется. Проверки SQLite выполнялись во временных базах, Android-тесты — в отдельных тестовых каталогах. Рабочая пользовательская БД не использовалась для экспериментов. `go.mod`, `frontend/package.json` и `frontend/package-lock.json` побайтно совпадают с началом работы. Staging был пуст и остался пуст; коммитов/публикаций/переключения веток не выполнялось.

До изменений сохранены [Git status][status-before], [binary diff существовавших правок][diff-before], [SHA-256 manifest 513 исходных файлов][manifest-before] и копии существовавших untracked source в `build/recommendation-fixes/untracked-before`. Ни один из 513 исходных файлов не удалён. Существовавший `mobile/dist` сохранён в `build/recommendation-fixes/mobile-dist-before`; текущий mobile/dist содержит новый production frontend. Сводка проверок сохранности — [preservation.json][preservation].

## Ограничения и непроверенное

- Нет сравнительной пользовательской разметки музыкальной релевантности, долгого прослушивания или продуктового A/B-теста. Исправление контрактов не доказывает качество рекомендаций для всех вкусов.
- Windows EXE собран; полный интерактивный сценарий UI/аудио со всеми реальными авторизованными источниками в этой работе не проходился. Внешние HTTP-сбои проверяются через управляемые ответы настоящей core/adapter цепочки.
- На Android выполнены пять указанных тестов x86_64 эмулятора. arm64 собран, но физическое устройство, полный Activity/Media3 process-death, low-RAM/LMK/OOM, Doze, батарея, продолжительное воспроизведение и production-update не проверены. Повторное открытие Go-ядра в native contract test не заменяет эти проверки.
- Неоднозначные неполные записи могут консервативно оставаться раздельными. Аудиофингерпринтов нет. Старый feedback без ISRC/длительности не может восстановить отсутствовавшие метаданные. Для совместимости он продолжает работать по имеющимся сведениям.
- Ограничены параллелизм, бюджет, страницы и длительность запросов; общий peak RSS на огромной пользовательской библиотеке не доказан. Адаптер, игнорирующий context, удерживает ограниченный слот до завершения.
- Для дневной подборки не добавлялась отдельная кнопка принудительного обновления. Частичный выпуск стабилен в пределах дня, кроме явно описанного refresh при блокировке.

## Файлы этой работы

Ниже перечислены именно изменения относительно начала исправлений, а не весь накопленный diff к HEAD. Существовавшие правки предыдущей переработки в других файлах не приписываются этой работе. Полные SHA-256 до/после — [source-changes.json][changes]; созданные исходники — [source-created.json][created]. Перегенерированные binding/guard и build output перечислены отдельно.

Изменены существовавшие исходники (32):

- [android/app/src/main/java/ru/cryon/app/CryonPlaybackService.kt](<C:/Users/Alexander/Desktop/Разработка/Cryon2/android/app/src/main/java/ru/cryon/app/CryonPlaybackService.kt>)
- [frontend/src/pages/SmartPlaylistPage.tsx](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/pages/SmartPlaylistPage.tsx>)
- [frontend/src/shared/api/client.ts](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/shared/api/client.ts>)
- [frontend/src/shared/lib/useRecoFeedback.ts](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/shared/lib/useRecoFeedback.ts>)
- [frontend/src/shared/lib/useRecommendationCollections.ts](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/shared/lib/useRecommendationCollections.ts>)
- [frontend/src/shared/ui/RecoTrackCard.test.tsx](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/shared/ui/RecoTrackCard.test.tsx>)
- [internal/core/api_feedback_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/api_feedback_test.go>)
- [internal/core/api_v1.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/api_v1.go>)
- [internal/core/app.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/app.go>)
- [internal/core/dj_behavior.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/dj_behavior.go>)
- [internal/core/intelligence_diagnostic.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/intelligence_diagnostic.go>)
- [internal/core/intelligence.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/intelligence.go>)
- [internal/core/recommendation_cache.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/recommendation_cache.go>)
- [internal/core/recommendation_sources.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/recommendation_sources.go>)
- [internal/core/search_cache_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/search_cache_test.go>)
- [internal/core/search_cache.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/search_cache.go>)
- [internal/identity/identity.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/identity/identity.go>)
- [internal/identity/recording.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/identity/recording.go>)
- [internal/intelligence/sessions.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/intelligence/sessions.go>)
- [internal/intelligence/types.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/intelligence/types.go>)
- [internal/recommendations/acquisition.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/acquisition.go>)
- [internal/recommendations/collection.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/collection.go>)
- [internal/recommendations/dj_pool.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/dj_pool.go>)
- [internal/recommendations/dj_rank.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/dj_rank.go>)
- [internal/recommendations/engine.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/engine.go>)
- [internal/recommendations/explain.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/explain.go>)
- [internal/recommendations/intelligence.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/intelligence.go>)
- [internal/recommendations/profile.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/profile.go>)
- [internal/recommendations/rotation.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/rotation.go>)
- [internal/store/profiled/optional.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/profiled/optional.go>)
- [internal/store/sqlite/intelligence.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/sqlite/intelligence.go>)
- [internal/store/sqlite/sqlite_store.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/sqlite/sqlite_store.go>)

Созданы исходники и отчёт (15):

- [android/app/src/androidTest/java/ru/cryon/app/RecommendationNativeContractTest.kt](<C:/Users/Alexander/Desktop/Разработка/Cryon2/android/app/src/androidTest/java/ru/cryon/app/RecommendationNativeContractTest.kt>)
- [docs/recommendation-fixes-report.md](<C:/Users/Alexander/Desktop/Разработка/Cryon2/docs/recommendation-fixes-report.md>)
- [frontend/src/shared/lib/useRecommendationCollections.test.tsx](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/src/shared/lib/useRecommendationCollections.test.tsx>)
- [internal/core/recommendation_regressions_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/core/recommendation_regressions_test.go>)
- [internal/identity/recommendation_regressions_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/identity/recommendation_regressions_test.go>)
- [internal/identity/recording_index.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/identity/recording_index.go>)
- [internal/recommendations/musical_groups.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/musical_groups.go>)
- [internal/recommendations/recording_profile.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/recording_profile.go>)
- [internal/recommendations/regressions_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/regressions_test.go>)
- [internal/recommendations/release_metadata.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/recommendations/release_metadata.go>)
- [internal/store/favorite_behavior.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/favorite_behavior.go>)
- [internal/store/profiled/favorite_behavior.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/profiled/favorite_behavior.go>)
- [internal/store/sqlite/favorite_behavior_test.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/sqlite/favorite_behavior_test.go>)
- [internal/store/sqlite/favorite_behavior.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/sqlite/favorite_behavior.go>)
- [internal/store/sqlite/setting_update.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/internal/store/sqlite/setting_update.go>)

Перегенерированы:

- [profile_guards.go](<C:/Users/Alexander/Desktop/Разработка/Cryon2/profile_guards.go>)
- [frontend/wailsjs/go/main/App.js](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/wailsjs/go/main/App.js>)
- [frontend/wailsjs/go/main/App.d.ts](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/wailsjs/go/main/App.d.ts>)
- [frontend/wailsjs/go/models.ts](<C:/Users/Alexander/Desktop/Разработка/Cryon2/frontend/wailsjs/go/models.ts>)

Сборка также обновила frontend/tsconfig.tsbuildinfo, frontend/dist и mobile/dist. Новые бинарные артефакты, логи и резервные копии находятся в build/recommendation-fixes; Windows EXE — в build/bin. Эти каталоги не являются дополнительными изменениями алгоритма.

[go-tests]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/go-tests.txt>
[go-vet]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/go-vet.txt>
[go-race]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/go-race.txt>
[frontend-tests]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/frontend-tests.txt>
[frontend-lint]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/frontend-lint.txt>
[frontend-build]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/frontend-build.txt>
[windows-build]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/windows-build.txt>
[check-results]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/check-results.json>
[abis]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/android-abis.txt>
[gradle]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/android-gradle-build.txt>
[instrumentation]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/android-instrumentation.txt>
[benchmarks]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/benchmarks.txt>
[medians]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/benchmark-medians.json>
[old-benchmark]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendations-audit/benchmark-shape.txt>
[exe]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/bin/Cryon2-recommendation-fixes.exe>
[apk]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/Cryon2-recommendation-fixes-android-debug.apk>
[aar]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/cryonmobile.aar>
[hashes]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/artifact-sha256.json>
[prior-artifacts]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/prior-artifact-verification.json>
[status-before]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/git-status-before.txt>
[diff-before]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/working-tree-before.patch>
[manifest-before]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/source-manifest-before.json>
[preservation]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/preservation.json>
[changes]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/source-changes.json>
[created]: <C:/Users/Alexander/Desktop/Разработка/Cryon2/build/recommendation-fixes/source-created.json>
