# Cryon Intelligence — итоговый отчёт

Дата: 21 декабря 2026 года
Репозиторий: `C:\Users\Alexander\Desktop\Разработка\Cryon2`
Ветка: `main`
Собранный Windows-бинарник: `C:\Users\Alexander\Desktop\Разработка\Cryon2\build\bin\Cryon2.exe`

## Что сделано

### Локальный анализ потоков

В Cryon добавлен встроенный анализ короткого PCM-фрагмента без отдельного AudioMuse-сервера.

- Windows получает фрагмент через тот же `mpv`, который используется для воспроизведения.
- Android получает PCM непосредственно из Media3 через `TeeAudioProcessor`.
- После примерно шести секунд потока анализ строит энергию, пик, zero-crossing rate, темп, спектральный центр, полосы энергии, embedding и fingerprint.
- Результат сохраняется в локальное SQLite-хранилище на устройстве сроком на год.
- Для одного трека параллельные анализы дедуплицируются.
- Локальные файлы намеренно не захватываются, потому что текущий сценарий ориентирован на потоковые источники.

Основные файлы:

- `internal/audioanalysis/analyzer.go`
- `internal/audioanalysis/analyzer_test.go`
- `internal/playback/sample_windows.go`
- `internal/playback/sample_other.go`
- `internal/core/local_audio_analysis.go`
- `android/app/src/main/java/ru/cryon/app/LocalAudioAnalyzer.kt`
- `android/app/src/main/java/ru/cryon/app/CryonPlaybackService.kt`

### API и frontend

Добавлены локальные маршруты:

- `POST /v1/intelligence/audio` принимает PCM base64 и сохраняет признаки.
- `GET /v1/intelligence/audio?service=...&id=...` возвращает сохранённый результат.
- `POST /v1/intelligence/audio/stream` ставит Windows-анализ потока в фон.

Frontend отправляет поток на локальный анализ и для mpv, и для HTML5 fallback. В fallback-цепочке добавлена безопасная обработка необязательного resolver API, чтобы отсутствие экспортированной функции в старом runtime или тестовом mock не ломало запуск трека.

### Android

Native Media3-проигрыватель теперь подключает PCM-перехват через собственный `CryonRenderersFactory`. Сэмпл отправляется обратно во встроенный локальный API приложения, а Go-анализ выполняется в отдельном worker-потоке. Воспроизведение не блокируется сетевым запросом или вычислением признаков.

Android-компиляция `app:compileDebugKotlin` проходит успешно.

### AudioMuse

Точный внешний AudioMuse-AI остался дополнительной интеграцией. Cryon может запускать bundled runtime на Windows, если нужен именно AudioMuse-AI и его акустическая модель.

Для базовой работы рекомендаций и локального анализа AudioMuse-AI больше не требуется.

- На Windows встроенный анализ работает через mpv.
- На Android встроенный анализ работает через Media3.
- На Android отдельный Python/AudioMuse-сервер не нужен.
- Внешний AudioMuse-AI продолжает настраиваться из интерфейса только при необходимости.

### Проверка системы и инструкция в приложении

В `Настройки → Диагностика → Проверка интеграций` добавлен отдельный пункт `Встроенный анализ потоков`. В нём явно указано, что анализ включается автоматически через mpv на Windows или Media3 на Android.

Инструкция в интерфейсе теперь разделяет:

- встроенный анализ, который не требует env и ручной установки
- AudioMuse-AI runtime как дополнительную интеграцию
- ListenBrainz и MusicBrainz как внешние необязательные сервисы
- музыкальные источники, которые подключаются в своих разделах

## Проверки

Успешно выполнены:

- `go test ./...`
- `npm test -- --run` — 46 файлов, 192 теста
- `npm run build`
- `android\gradlew.bat :app:compileDebugKotlin --no-daemon`
- `scripts\build-windows.ps1 -OutputName Cryon2.exe`
- локальная проверка `GET http://127.0.0.1:8899/v1/system/health` вернула HTTP 200 и `status: ok`

Запущен именно новый процесс из:

`C:\Users\Alexander\Desktop\Разработка\Cryon2\build\bin\Cryon2.exe`

## Что нужно учитывать

- Изменения не коммитились и не отправлялись в удалённый репозиторий.
- Сервер не изменялся. Принято локальное решение, чтобы не зависеть от дорогого VPS.
- Внешний AudioMuse-AI не является частью Android-сборки. На Android работает Cryon-native локальный анализ, который не требует этого runtime.
- Живые аккаунты и сетевые ограничения конкретных источников не проверялись полноценным прослушиванием каждого сервиса. Проверены сборка, API, unit/integration тесты и запуск локального приложения.
- `git diff --check` находит trailing whitespace в ранее сгенерированном `frontend/wailsjs/go/models.ts`. Это generated-файл и к текущей логике локального анализа не относится.

## Результат

Для потоковых треков базовый анализ теперь работает локально на Windows и Android из коробки, сохраняется на устройстве и отображается в системной проверке. Отдельные env-переменные и внешний AudioMuse-сервер для этого режима не нужны.
