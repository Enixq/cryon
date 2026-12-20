// Package recommendations implements local taste profiles, independent bounded
// candidate acquisition, recording identity, scoring and MMR selection. Ordinary
// collections and optional DJ planning share local signals; no server, account
// or model is required. Source adapters resolve real catalogue recordings.
package recommendations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"Cryon2/internal/domain"
	"Cryon2/internal/identity"
	"Cryon2/internal/intelligence"
	"Cryon2/internal/logging"
	"Cryon2/internal/services/audiomuse"
	"Cryon2/internal/services/deezer"
	"Cryon2/internal/services/lastfm"
	"Cryon2/internal/services/listenbrainz"
	"Cryon2/internal/services/musicbrainz"
	"Cryon2/internal/store"
)

// SearchFunc — поиск трека по всем источникам (обычно App.SearchAll).
// Движок использует его, чтобы найти реальные проигрываемые треки по названиям
// от Last.fm.
type SearchFunc func(ctx context.Context, query string) ([]domain.Track, error)

// Engine — движок рекомендаций.
type Engine struct {
	discovery             *DiscoveryConfig
	collectionMu          sync.Mutex
	collectionSlots       chan struct{}
	collectionDiagnostics map[CollectionKind]CollectionDiagnostic
	djPlaybackPreferences func() identity.Preferences
	djSources             func() []string
	djSearch              func(context.Context, string, string) ([]domain.Track, error)
	trackSimilarAvailable func() bool
	trackSimilar          func(context.Context, domain.Track) ([]domain.Track, error)
	feedbackMu            sync.Mutex
	reservationMu         sync.Mutex
	reservations          []automaticReservation
	store                 store.Store
	lastfm                *lastfm.Client
	// deezer — бесключевой граф похожести (fallback к Last.fm). Даёт похожих
	// артистов, топ-треки и чарт без ключа/регистрации, поэтому рекомендации
	// работают «из коробки». Только ГРАФ: аудио из Deezer не берём — найденные
	// названия ищутся в обычных проигрываемых источниках.
	deezer                *deezer.Client
	listenbrainz          *listenbrainz.Client
	musicbrainz           *musicbrainz.Client
	musicbrainzAutoEnrich bool
	audiomuse             *audiomuse.Client
	search                SearchFunc
	streamingSearch       SearchFunc
	favFn                 func(ctx context.Context) ([]domain.Track, error)
	histFn                func(ctx context.Context, limit int) ([]store.HistoryRow, error)
	// Плейлисты — третий локальный сигнал вкуса наряду с избранным и историей:
	// добавить трек в свой плейлист это осознанный выбор, не случайное
	// прослушивание.
	plFn       func(ctx context.Context) ([]domain.UserPlaylist, error)
	plTracksFn func(ctx context.Context, playlistID string) ([]domain.Track, error)
	// localFn — локальная библиотека как сигнал вкуса. Нужна для холодного
	// старта: пользователь, который только просканировал папку (без избранного/
	// истории), всё равно получает непустой профиль и рекомендации.
	localFn func(ctx context.Context) ([]store.LocalTrackRow, error)
}

func (e *Engine) SetTrackSimilarity(provider func(context.Context, domain.Track) ([]domain.Track, error)) {
	e.trackSimilar = provider
}

func (e *Engine) SetTrackSimilarityAvailability(available func() bool) {
	e.trackSimilarAvailable = available
}

// SetListenBrainz adds an independent discovery graph. Its results are merged
// with Last.fm and Deezer before playback resolution.
func (e *Engine) SetListenBrainz(client *listenbrainz.Client) { e.listenbrainz = client }

// SetMusicBrainz enables optional identity enrichment for metadata candidates.
// It never becomes a requirement for local recommendations or playback.
func (e *Engine) SetMusicBrainz(client *musicbrainz.Client) { e.musicbrainz = client }

func (e *Engine) SetMusicBrainzAutoEnrich(enabled bool) { e.musicbrainzAutoEnrich = enabled }

// SetAudioMuse adds optional acoustic-neighbor discovery to the existing
// recommendation pipeline. The local engine remains fully usable when the
// connector is disabled or unavailable.
func (e *Engine) SetAudioMuse(client *audiomuse.Client) { e.audiomuse = client }

func (e *Engine) SetStreamingSearch(search SearchFunc) { e.streamingSearch = search }

// New собирает движок. store и search обязательны; lastfm может быть без ключа,
// а deezer — бесключевой граф-фолбэк (см. поле deezer). Даже без ключа Last.fm
// онлайн-движок остаётся доступен через Deezer.
func New(st store.Store, lf *lastfm.Client, dz *deezer.Client, search SearchFunc) *Engine {
	e := &Engine{store: st, lastfm: lf, deezer: dz, search: search}
	if st != nil {
		e.favFn = st.FavoriteList
		e.histFn = st.HistoryList
		e.plFn = st.PlaylistList
		e.plTracksFn = st.PlaylistTracks
		e.localFn = st.LocalTrackList
	}
	return e
}

// OnlineAvailable сообщает, доступен ли онлайн-движок (граф похожести). Доступен,
// если задан ключ Last.fm ЛИБО есть бесключевой граф Deezer — то есть фактически
// всегда, поэтому рекомендации работают без настройки.
func (e *Engine) OnlineAvailable() bool {
	return e != nil && ((e.lastfm != nil && e.lastfm.Available()) || (e.deezer != nil && e.deezer.Available()))
}

// LastFMAvailable сообщает именно про ключ Last.fm (для тумблера в настройках).
// Отделено от OnlineAvailable: движок теперь онлайн и без ключа (через Deezer),
// но UI должен показывать, подключён ли конкретно Last.fm.
func (e *Engine) LastFMAvailable() bool {
	return e != nil && e.lastfm != nil && e.lastfm.Available()
}

// SetLastFMKey применяет ключ Last.fm в рантайме (из настроек). Пустая строка
// возвращает движок в оффлайн-режим.
func (e *Engine) SetLastFMKey(apiKey string) {
	if e == nil || e.lastfm == nil {
		return
	}
	e.lastfm.SetAPIKey(apiKey)
}

// sourcePrefs — насколько пользователь на самом деле слушает каждый источник.
// Одна и та же песня находится сразу в нескольких сервисах, и раньше движок
// брал просто самый релевантный результат поиска. Из-за этого рекомендации
// приходили из случайного сервиса: у человека подключён Yandex с прямым
// mp3-потоком, а трек подсовывался из SoundCloud. Теперь при прочих равных
// выбирается тот источник, из которого пользователь действительно слушает.
type sourcePrefs map[domain.ServiceID]float64

// pickCandidate выбирает лучший проигрываемый трек из результатов поиска для
// рекомендаций. Внутри отобранного множества сохраняется исходный порядок
// релевантности поиска (found[0] — самый релевантный), поэтому возвращаем
// первый подходящий.
func (e *Engine) pickCandidate(found []domain.Track) (domain.Track, bool) {
	return e.pickCandidateFor(found, nil)
}

// pickCandidateFor — pickCandidate с учётом предпочитаемых источников. Порог в
// prefs намеренно грубый: если у одного из кандидатов источник заметно «ближе»
// пользователю, берём его, иначе остаёмся на самом релевантном результате
// поиска. Без prefs (nil) поведение полностью совпадает с pickCandidate.
//
// YouTube Music из рекомендаций исключён полностью (см. plan.md, §30.2): его
// музыку можно искать и слушать, но в подборки и радио она не попадает — выдача
// YT шумная (каверы, лайвы, «topic»-дубликаты) и засоряет профиль тем, что
// пользователь на самом деле не слушает.
func (e *Engine) pickCandidateFor(found []domain.Track, prefs sourcePrefs) (domain.Track, bool) {
	if len(found) == 0 {
		return domain.Track{}, false
	}
	best := domain.Track{}
	haveBest := false
	bestScore := 0.0
	for i, t := range found {
		if t.Service == domain.ServiceYouTube {
			continue
		}
		// Релевантность поиска — основа порядка: чем дальше в выдаче, тем меньше
		// базовый вес. Предпочтение источника только доворачивает выбор. Индекс i
		// берётся из исходной выдачи (с пропущенными YT), поэтому позиционный вес
		// не-YT кандидатов не смещается.
		score := 1.0/float64(i+1) + prefs[t.Service]
		if !haveBest || score > bestScore {
			best, bestScore, haveBest = t, score, true
		}
	}
	return best, haveBest
}

// orderCandidates упорядочивает список кандидатов для многоэлементных подборок
// (ещё треки того же/любимого артиста). Треки YouTube Music из рекомендаций
// исключаются полностью (см. pickCandidateFor). Порядок остальных сохраняется.
func (e *Engine) orderCandidates(found []domain.Track) []domain.Track {
	return e.orderCandidatesFor(found, nil)
}

// orderCandidatesFor — orderCandidates с приоритетом привычных источников.
// Сортировка стабильная, поэтому с пустыми prefs порядок выдачи поиска
// сохраняется полностью (за вычетом отброшенных YT-треков).
func (e *Engine) orderCandidatesFor(found []domain.Track, prefs sourcePrefs) []domain.Track {
	if len(found) == 0 {
		return found
	}
	out := make([]domain.Track, 0, len(found))
	for _, t := range found {
		if t.Service == domain.ServiceYouTube {
			continue
		}
		out = append(out, t)
	}
	if len(prefs) > 0 {
		sort.SliceStable(out, func(i, j int) bool { return prefs[out[i].Service] > prefs[out[j].Service] })
	}
	return out
}

// artistWeight — накопленный вес артиста в профиле вкусов.
type artistWeight struct {
	name       string
	weight     float64
	lastPlayed int64
	// plays — сколько РАЗ треки этого артиста реально проигрывались (по истории).
	// deliberate — артист попал во вкус осознанно: избранное, свой плейлист или
	// лайк рекомендации. Разделение нужно, чтобы единичное «проверил, играет ли»
	// прослушивание не формировало вкус и не сеяло радар (жалоба пользователя:
	// «в основном то, что я слушал когда-то»).
	plays      int
	deliberate bool
}

// taste — профиль вкусов, собранный из всех локальных сигналов сразу:
// избранное, пользовательские плейлисты, история и явные оценки рекомендаций.
type taste struct {
	// artists — любимые исполнители по убыванию веса (затравки для Last.fm).
	artists []artistWeight
	// seen — что уже слушали/лайкали: такое не рекомендуем повторно. Сюда же
	// попадают треки с дизлайком.
	seen map[string]bool
	// blockedTracks contains explicit dislikes, independently of listening history.
	blockedTracks map[string]bool
	cooldown      *identity.RecordingIndex
	recentArtists map[string]bool
	// sources — насколько пользователь пользуется каждым источником. Нужен,
	// чтобы рекомендованный трек приходил из привычного сервиса.
	sources sourcePrefs
	// blockedArtists — исполнители, набравшие достаточно дизлайков.
	blockedArtists map[string]bool
	// feedbackRev — версия оценок, входит в ключ кэша подборки: после оценки
	// подборка должна пересобраться, не дожидаясь истечения TTL.
	feedbackRev int
}

// buildTaste строит профиль вкусов из всех локальных сигналов. Избранное весит
// больше истории, треки из своих плейлистов — между ними, свежие прослушивания
// получают надбавку за свежесть. Явные оценки («нравится»/«не нравится» на
// карточке рекомендации) усиливают или ослабляют исполнителя.
func (e *Engine) buildTaste(ctx context.Context) taste { return e.buildTasteWindow(ctx, 120, 90) }

func (e *Engine) buildTasteWindow(ctx context.Context, historyLimit int, historyDays float64) taste {
	weights := map[string]*artistWeight{}
	seenTrackKeys := map[string]bool{}
	blockedTracks := map[string]bool{}
	cooldown := &identity.RecordingIndex{}
	recentArtists := map[string]bool{}
	sources := sourcePrefs{}

	add := func(name string, w float64, playedAt int64, plays int, deliberate bool) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		cur, ok := weights[key]
		if !ok {
			cur = &artistWeight{name: name}
			weights[key] = cur
		}
		cur.weight += w
		cur.plays += plays
		if deliberate {
			cur.deliberate = true
		}
		if playedAt > cur.lastPlayed {
			cur.lastPlayed = playedAt
		}
	}

	// Избранное — сильный сигнал вкуса.
	if e.favFn != nil {
		if favs, err := e.favFn(ctx); err == nil {
			for _, t := range favs {
				seenTrackKeys[trackKey(t)] = true
				sources[t.Service] += 3.0
				for _, a := range t.Artists {
					add(a, 3.0, 0, 0, true)
				}
			}
		}
	}

	// Пользовательские плейлисты — тоже осознанный выбор, но слабее избранного.
	// Треки плейлистов не помечаются как seen: собранный руками плейлист не
	// означает «уже надоело», а вот рекомендовать ровно эти треки смысла нет,
	// поэтому в seen они всё же попадают — иначе подборка повторяет плейлист.
	if e.plFn != nil && e.plTracksFn != nil {
		if lists, err := e.plFn(ctx); err == nil {
			for i, pl := range lists {
				// Плейлистов у пользователя может быть много, а каждый — отдельный
				// запрос к SQLite. Профиль строится на каждую сборку подборки,
				// поэтому ограничиваемся первыми двадцатью.
				if i >= 20 {
					break
				}
				items, tErr := e.plTracksFn(ctx, pl.ID)
				if tErr != nil {
					continue
				}
				for _, t := range items {
					seenTrackKeys[trackKey(t)] = true
					sources[t.Service] += 2.0
					for _, a := range t.Artists {
						add(a, 2.0, 0, 0, true)
					}
				}
			}
		}
	}

	// История — частота прослушивания + свежесть.
	if e.histFn != nil {
		if rows, err := e.histFn(ctx, historyLimit); err == nil {
			now := time.Now().UnixMilli()
			for i, r := range rows {
				seenTrackKeys[trackKey(r.Track)] = true
				if i < 10 && r.PlayedAtMs > 0 && now-r.PlayedAtMs >= 0 && now-r.PlayedAtMs <= int64(30*time.Minute/time.Millisecond) {
					for _, artist := range r.Track.Artists {
						recentArtists[feedbackArtistKey(artist)] = true
					}
				}
				// История ограничена свежим окном: давние прослушивания не должны
				// перебивать текущие предпочтения и тянуть в радар случайные жанры.
				if r.PlayedAtMs <= 0 {
					continue
				}
				if now-r.PlayedAtMs >= 0 && now-r.PlayedAtMs <= int64(48*time.Hour/time.Millisecond) && r.State != "displayed" && r.State != "queued" && r.State != "generated" && r.State != "delivered" {
					cooldown.Add(r.Track)
				}
				ageDays := float64(now-r.PlayedAtMs) / float64(24*3600*1000)
				if ageDays > historyDays {
					continue
				}
				recency := 1.0
				if ageDays > 0 {
					recency = 1.0 / (1.0 + ageDays/14.0)
				}
				sources[r.Track.Service] += recency
				for _, a := range r.Track.Artists {
					add(a, 1.0*recency, r.PlayedAtMs, 1, false)
				}
			}
		}
	}

	// Локальная библиотека — сигнал вкуса для холодного старта. Пользователь,
	// который только просканировал папку с музыкой (без избранного и истории),
	// всё равно получает непустой профиль → непустые рекомендации. Файл в
	// коллекции — осознанный выбор, поэтому deliberate=true (без затухания по
	// времени). Вес плоский (1.5 на артиста, не на трек) и берём только top-50
	// артистов по числу локальных треков — иначе библиотека на 10k+ треков
	// раздула бы профиль и перебила избранное/историю.
	if e.localFn != nil {
		if rows, err := e.localFn(ctx); err == nil {
			counts := map[string]int{}
			display := map[string]string{}
			for _, r := range rows {
				// Локальный трек уже в коллекции — не рекомендуем его обратно.
				seenTrackKeys[trackKey(domain.Track{Title: r.Title, Artists: r.Artists})] = true
				for _, a := range r.Artists {
					name := strings.TrimSpace(a)
					if name == "" {
						continue
					}
					lkey := strings.ToLower(name)
					counts[lkey]++
					if _, ok := display[lkey]; !ok {
						display[lkey] = name
					}
				}
			}
			type localArtist struct {
				name  string
				count int
			}
			ranked := make([]localArtist, 0, len(counts))
			for lkey, c := range counts {
				ranked = append(ranked, localArtist{name: display[lkey], count: c})
			}
			sort.Slice(ranked, func(i, j int) bool { return ranked[i].count > ranked[j].count })
			if len(ranked) > 50 {
				ranked = ranked[:50]
			}
			for _, a := range ranked {
				add(a.name, 1.5, 0, 0, true)
			}
		}
	}

	// Явные оценки рекомендаций.
	fb := e.loadFeedback(ctx)
	blocked := map[string]bool{}
	for key, score := range fb.Tracks {
		if score < 0 {
			if strings.HasSuffix(key, "|*") {
				blocked[strings.TrimSuffix(key, "|*")] = true
				continue
			}
			// Дизлайкнутый трек не должен возвращаться ни в одной подборке.
			seenTrackKeys[key] = true
			blockedTracks[key] = true
		}
	}
	for name, score := range fb.Artists {
		// Имя в оценках нормализовано (нижний регистр). Для затравки Last.fm
		// берём исходное написание, если оно сохранилось.
		display := name
		if saved := strings.TrimSpace(fb.Names[name]); saved != "" {
			display = saved
		}
		switch {
		case score < 0:
			// Неудачные треки снижают вес артиста, но не блокируют его навсегда.
			if weight := weights[name]; weight != nil {
				weight.weight /= 1 + float64(-score)
			}
		case score > 0:
			// Лайк рекомендации — самый прямой сигнал вкуса, сильнее избранного:
			// пользователь одобрил именно предложенное, а не то, что уже знал.
			add(display, 4.0*float64(score), 0, 0, true)
		}
	}

	// Даже одно свежее прослушивание остаётся слабым, но полезным сигналом:
	// профиль должен отражать все локальные действия и не терять историю. Его
	// вес (с учётом затухания) заметно ниже избранного, плейлистов и явного лайка,
	// поэтому случайное прослушивание не способно перехватить рекомендации.
	for name, delta := range e.djReactionWeights(ctx) {
		if current := weights[name]; current != nil {
			current.weight = math.Max(0, current.weight+delta)
		} else if delta > 0 {
			add(name, delta, 0, 0, true)
		}
	}
	out := make([]artistWeight, 0, len(weights))
	for _, w := range weights {
		if blocked[feedbackArtistKey(w.name)] {
			continue
		}
		out = append(out, *w)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].weight != out[j].weight {
			return out[i].weight > out[j].weight
		}
		return out[i].lastPlayed > out[j].lastPlayed
	})

	return taste{
		artists:        out,
		seen:           seenTrackKeys,
		blockedTracks:  blockedTracks,
		cooldown:       cooldown,
		recentArtists:  recentArtists,
		sources:        normalizeSources(sources),
		blockedArtists: blocked,
		feedbackRev:    fb.Rev,
	}
}

// normalizeSources приводит веса источников к диапазону 0..0.6. Верхняя граница
// подобрана так, чтобы предпочтение источника могло переставить кандидатов
// внутри выдачи поиска, но не перебило разницу между первым и явно нерелевантным
// результатом (базовый вес позиции — 1/(i+1)).
func normalizeSources(in sourcePrefs) sourcePrefs {
	peak := 0.0
	for _, v := range in {
		if v > peak {
			peak = v
		}
	}
	if peak <= 0 {
		return sourcePrefs{}
	}
	out := make(sourcePrefs, len(in))
	for svc, v := range in {
		out[svc] = 0.6 * v / peak
	}
	return out
}

// PersonalizeReleases превращает «Радар новинок» из редакционной витрины в
// подборку под вкус: релизы исполнителей, которых пользователь слушает
// (familiar), и артистов, ПОХОЖИХ на них по Last.fm (similar), поднимаются
// наверх, а всё остальное — editorial-мейнстрим, не имеющий отношения к вкусу, —
// отсеивается. Раньше метод только пересортировывал список, поэтому чужой
// редакционный поток (шансон/поп из ленты сервиса) оставался в радаре, просто
// внизу — ровно на это и жаловался пользователь.
//
// Деградация без потери работоспособности:
//   - нет вкусов (профиль пуст) → радар остаётся как есть, персонализировать
//     нечего;
//   - вкусы есть, но после фильтра ничего не осталось (например, ключа Last.fm
//     нет, а редакционная лента вообще не пересекается со знакомыми артистами) →
//     возвращаем пересортированный полный список, чтобы секция не была пустой.
//
// Профиль строится по локальным данным (SQLite); similar-артисты берутся из
// кэша Last.fm (TTL сутки), поэтому повторные сборки радара сетевых запросов не
// делают.
func (e *Engine) PersonalizeReleases(ctx context.Context, in []domain.Track) []domain.Track {
	if e == nil || len(in) == 0 {
		return in
	}
	profile := e.buildTaste(ctx)
	if len(profile.artists) == 0 && len(profile.blockedArtists) == 0 && len(profile.blockedTracks) == 0 {
		// Вкусы ещё не набраны — радар остаётся как есть.
		return in
	}

	// Абсолютные веса профиля зависят от объёма истории, поэтому нормируем к
	// 0..1 по максимуму: важен только относительный порядок «знакомости».
	familiar := make(map[string]float64, len(profile.artists))
	if len(profile.artists) > 0 {
		if peak := profile.artists[0].weight; peak > 0 {
			for _, a := range profile.artists {
				familiar[strings.ToLower(strings.TrimSpace(a.name))] = a.weight / peak
			}
		}
	}

	// Похожие артисты для верхних затравок профиля. Дают «широту вкуса»: новинки
	// артистов, которых пользователь ещё не слушал, но которые близки любимым.
	// Ограничиваем число затравок, чтобы при холодном кэше не сделать десятки
	// запросов к Last.fm; каждый ответ кэшируется на сутки.
	const maxSeeds = 12
	seeds := profile.artists
	if len(seeds) > maxSeeds {
		seeds = seeds[:maxSeeds]
	}
	similar := make(map[string]float64, len(seeds)*8)
	// Similar-артистов запрашиваем только когда Last.fm доступен: без ключа
	// SimilarArtists всё равно вернёт ошибку, а обращаться к кэшу store смысла
	// нет. Именно наличие similar-набора решает, фильтровать ли радар (ниже).
	if e.lastfm != nil && len(seeds) > 0 {
		perSeed := make([][]lastfm.Artist, len(seeds))
		var wg sync.WaitGroup
		for i, s := range seeds {
			wg.Add(1)
			go func(i int, name string) {
				defer wg.Done()
				perSeed[i] = e.similarArtistsCached(ctx, name, 8)
			}(i, s.name)
		}
		wg.Wait()
		for _, arts := range perSeed {
			for _, a := range arts {
				key := strings.ToLower(strings.TrimSpace(a.Name))
				if key == "" || familiar[key] > 0 {
					continue
				}
				// Близость Last.fm (0..1) масштабируем ниже знакомых артистов:
				// знакомый всегда важнее просто похожего.
				if score := 0.5 * a.Match; score > similar[key] {
					similar[key] = score
				}
			}
		}
	}

	type scored struct {
		track domain.Track
		score float64
	}
	reordered := make([]scored, 0, len(in))
	for _, t := range in {
		key := artistKey(t)
		if trackArtistBlocked(t, profile.blockedArtists) || profile.blockedTracks[trackKey(t)] {
			continue
		}
		famScore := familiar[key]
		simScore := similar[key]
		full := famScore + simScore + profile.sources[t.Service]
		reordered = append(reordered, scored{track: t, score: full})
	}

	// Радар остаётся разнообразной лентой: знакомые и похожие артисты идут
	// первыми, но остальные релизы не вырезаются. Иначе одна удачная пересечка
	// с профилем превращает раздел в короткий список уже знакомой музыки.
	// Заблокированные артисты исключаются безусловно.
	sort.SliceStable(reordered, func(i, j int) bool { return reordered[i].score > reordered[j].score })

	out := make([]domain.Track, len(reordered))
	for i, s := range reordered {
		out[i] = s.track
	}
	return out
}

// RadarSeeds возвращает имена исполнителей для «засева» Радара новинок по вкусу:
// верхние знакомые артисты профиля плюс похожие на них (Last.fm, из кэша). Порядок
// значимый — сначала знакомые (по убыванию веса), затем похожие; дедуп без учёта
// регистра, заблокированные (дизлайкнутые) артисты исключены. Пустой список,
// если вкусы ещё не набраны: тогда засевать нечего и радар остаётся редакционным.
//
// В отличие от PersonalizeReleases, которая лишь пересортировывает готовую ленту,
// эти имена нужны, чтобы адаптеры-источники (domain.ArtistReleaser) сходили за
// свежими релизами именно этих артистов. Похожих берём только при живом Last.fm:
// без него сеять можно лишь тем, кого пользователь уже слушает.
func (e *Engine) RadarSeeds(ctx context.Context, maxSeeds int) []string {
	if e == nil {
		return nil
	}
	profile := e.buildTaste(ctx)
	if len(profile.artists) == 0 {
		return nil
	}
	if maxSeeds <= 0 {
		maxSeeds = 12
	}

	seen := map[string]bool{}
	out := make([]string, 0, maxSeeds)
	// add возвращает false, когда список заполнен — сигнал прекратить засев.
	add := func(name string) bool {
		name = strings.TrimSpace(name)
		if name == "" {
			return len(out) < maxSeeds
		}
		key := strings.ToLower(name)
		if seen[key] || profile.blockedArtists[key] {
			return len(out) < maxSeeds
		}
		seen[key] = true
		out = append(out, name)
		return len(out) < maxSeeds
	}

	// Ядро засева — верхние знакомые артисты. Их же используем как затравки для
	// похожих, поэтому ограничиваем отдельно от общего лимита.
	const maxFamiliar = 8
	familiar := profile.artists
	if len(familiar) > maxFamiliar {
		familiar = familiar[:maxFamiliar]
	}
	for _, a := range familiar {
		if !add(a.name) {
			return out
		}
	}

	// Похожие артисты добавляют широты (новинки тех, кого пользователь ещё не
	// слушал, но кто близок любимым). Только при доступном Last.fm — иначе
	// similarArtistsCached вернёт пусто и запрос к сети смысла не имеет.
	if e.lastfm != nil {
		for _, a := range familiar {
			for _, sim := range e.similarArtistsCached(ctx, a.name, 4) {
				if !add(sim.Name) {
					return out
				}
			}
		}
	}
	return out
}

// feedbackSettingKey — ключ настройки, в которой лежат оценки рекомендаций.
// Оценки — это несколько десятков пар «ключ→оценка», поэтому отдельная таблица
// не нужна: храним JSON в существующем key-value хранилище настроек и не
// добавляем миграцию схемы.
const feedbackSettingKey = "reco.feedback"

// feedback — явные оценки рекомендаций.
type recordingFeedback struct {
	Track domain.Track `json:"track"`
	Score int          `json:"score"`
}
type feedback struct {
	recordingLookup  map[string][]recordingFeedback
	recordingCovered map[string]bool
	Records          []recordingFeedback `json:"recordings,omitempty"`
	// Tracks — оценка конкретного трека по ключу «исполнитель|название».
	Tracks map[string]int `json:"tracks"`
	// Artists — накопленная оценка исполнителя (сумма оценок его треков).
	Artists map[string]int `json:"artists"`
	// Names — исходное написание имени по нормализованному ключу. Лайкнутый
	// артист попадает в профиль только через оценки, а его имя уходит затравкой
	// в Last.fm и в логи, поэтому храним его как есть, а не в нижнем регистре.
	Names map[string]string `json:"names,omitempty"`
	// Rev — счётчик изменений: попадает в ключ кэша подборки, поэтому оценка
	// сразу пересобирает рекомендации, не дожидаясь TTL.
	Rev int `json:"rev"`
}

// feedbackArtistKey/feedbackTrackKey — та же нормализация, что и в trackKey,
// чтобы ключи из UI и из профиля совпадали.
func feedbackArtistKey(artist string) string {
	return strings.ToLower(strings.TrimSpace(artist))
}

func feedbackTrackKey(artist, title string) string {
	return strings.ToLower(strings.TrimSpace(artist) + "|" + strings.TrimSpace(title))
}

// loadFeedback читает оценки. Ошибки и битый JSON трактуются как «оценок нет»:
// рекомендации должны работать и без них.
func (e *Engine) loadFeedback(ctx context.Context) feedback {
	fb := feedback{Tracks: map[string]int{}, Artists: map[string]int{}, Names: map[string]string{}}
	if e == nil || e.store == nil {
		return fb
	}
	raw, ok, err := e.store.SettingGet(ctx, feedbackSettingKey)
	if err != nil || !ok || strings.TrimSpace(raw) == "" {
		return fb
	}
	var parsed feedback
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return fb
	}
	if parsed.Tracks == nil {
		parsed.Tracks = map[string]int{}
	}
	if parsed.Artists == nil {
		parsed.Artists = map[string]int{}
	}
	if parsed.Names == nil {
		parsed.Names = map[string]string{}
	}
	parsed.prepareRecordingLookup()
	return parsed
}

// SetFeedback сохраняет оценку рекомендации: score > 0 — «нравится», score < 0 —
// «не нравится», score == 0 — снять оценку. Возвращает актуальную карту оценок
// по трекам, чтобы UI не делал второй запрос.
//
// Оценка трека также влияет на вес исполнителя в профиле вкусов.
func (e *Engine) SetFeedback(ctx context.Context, artist, title string, score int) (map[string]int, error) {
	return e.SetTrackFeedback(ctx, domain.Track{Title: title, Artists: []string{artist}}, score)
}
func (e *Engine) SetTrackFeedback(ctx context.Context, t domain.Track, score int) (map[string]int, error) {
	if e == nil || e.store == nil {
		return map[string]int{}, nil
	}
	e.feedbackMu.Lock()
	defer e.feedbackMu.Unlock()
	if atomic, ok := e.store.(store.AtomicSettingStore); ok {
		var state map[string]int
		err := atomic.SettingUpdate(ctx, feedbackSettingKey, func(raw string) (string, error) {
			next, scores, err := UpdateFeedbackJSON(raw, t, score)
			state = scores
			return next, err
		})
		return state, err
	}
	raw, _, err := e.store.SettingGet(ctx, feedbackSettingKey)
	if err != nil {
		return nil, err
	}
	next, state, err := UpdateFeedbackJSON(raw, t, score)
	if err != nil {
		return nil, err
	}
	if err = e.store.SettingSet(ctx, feedbackSettingKey, next); err != nil {
		return nil, err
	}
	return state, nil
}

// UpdateFeedbackJSON is also used inside the favorite/journal transaction.
// A malformed persisted rating is an error, never a request to erase ratings.
func UpdateFeedbackJSON(raw string, t domain.Track, score int) (string, map[string]int, error) {
	fb := feedback{Tracks: map[string]int{}, Artists: map[string]int{}, Names: map[string]string{}}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &fb); err != nil {
			return "", nil, fmt.Errorf("повреждены оценки: %w", err)
		}
	}
	if fb.Tracks == nil {
		fb.Tracks = map[string]int{}
	}
	if fb.Artists == nil {
		fb.Artists = map[string]int{}
	}
	if fb.Names == nil {
		fb.Names = map[string]string{}
	}
	score = max(-1, min(1, score))
	artist := firstTrackArtist(t)
	key := trackKey(t)
	if key == "|" {
		return raw, fb.Tracks, nil
	}
	prev := 0
	match := -1
	covered := false
	if t.Title == "*" {
		prev = fb.Tracks[key]
	} else {
		for i, r := range fb.Records {
			if trackKey(r.Track) == key {
				covered = true
			}
			if identity.Equivalent(r.Track, t) {
				match = i
				prev = r.Score
				break
			}
		}
		if match < 0 && !covered {
			prev = fb.Tracks[key]
		}
		if match >= 0 {
			delete(fb.Tracks, trackKey(fb.Records[match].Track))
			fb.Records = append(fb.Records[:match], fb.Records[match+1:]...)
		}
		if score != 0 {
			fb.Records = append(fb.Records, recordingFeedback{t, score})
		}
	}
	if score != 0 {
		fb.Tracks[key] = score
	} else {
		delete(fb.Tracks, key)
	}
	if ak := feedbackArtistKey(artist); ak != "" {
		fb.Artists[ak] += score - prev
		fb.Names[ak] = artist
		if fb.Artists[ak] == 0 {
			delete(fb.Artists, ak)
			delete(fb.Names, ak)
		}
	}
	if score != prev {
		fb.Rev++
	}
	data, err := json.Marshal(fb)
	return string(data), fb.Tracks, err
}

// FeedbackState отдаёт оценки по трекам для подсветки кнопок в UI.
func (e *Engine) FeedbackState(ctx context.Context) (map[string]int, error) {
	if e == nil {
		return map[string]int{}, nil
	}
	return e.loadFeedback(ctx).Tracks, nil
}

// recoTTL — срок жизни готовой подборки в reco_cache. Пересборка подборки —
// это десятки поисков по всем источникам, поэтому результат кэшируется целиком,
// а не только ответы Last.fm. Компромисс: треки, прослушанные за последние
// recoTTL, могут ещё попадать в выдачу (обычно их и так отфильтрует профиль на
// следующей пересборке).
const recoTTL = 3 * time.Hour

// searchConcurrency — сколько кандидатов Last.fm ищется в источниках
// одновременно. Каждый поиск сам веером идёт по ~6 сервисам, поэтому держим
// число небольшим: иначе внешние API отвечают 429.
const searchConcurrency = 4

// Recommendations возвращает до limit рекомендованных треков: похожие артисты
// (Last.fm) к любимым, найденные в реальных источниках, с исключением уже
// прослушанного. При отсутствии ключа Last.fm — оффлайн-фолбэк по своим
// артистам. Готовая подборка кэшируется на recoTTL: главный экран запрашивает
// рекомендации и обе авто-подборки сразу, а каждая пересборка — это десятки
// сетевых поисков.
func (e *Engine) Recommendations(ctx context.Context, limit int) ([]domain.Track, error) {
	if limit <= 0 {
		limit = 20
	}
	result, err := e.Generate(ctx, CollectionPersonal, limit)
	return result.Tracks, err
}

// RelatedTracks возвращает до limit треков, похожих на конкретный seed —
// основа «радио»/умной очереди. Похожесть берётся из Last.fm similar tracks
// (по паре артист+название seed'а), а найденные названия ищутся в источниках.
// Без ключа Last.fm — фолбэк: ещё треки того же артиста.
func (e *Engine) RelatedTracks(ctx context.Context, seed domain.Track, limit int, exclude ...domain.Track) (result []domain.Track, resultErr error) {
	if limit <= 0 {
		limit = 15
	}
	if e.v2Enabled(ctx) {
		audioMuse := e.radioAudioMuse(ctx, seed, limit)
		if len(audioMuse) >= limit {
			return e.finalizeRadioResult(ctx, seed, limit, exclude, audioMuse), nil
		}
		flow, err := e.GenerateFlow(ctx, intelligence.Flow{Mode: "safe", Kind: "radio", Seed: seed, Excluded: append(append([]domain.Track{}, exclude...), seed), AntiRepeat: "gentle"}, limit)
		merged := mergeStreamingRadioTracks(seed, exclude, [][]domain.Track{audioMuse, flow}, limit)
		if len(merged) > 0 {
			return e.finalizeRadioResult(ctx, seed, limit, exclude, merged), nil
		}
		return flow, err
	}
	key := "radio:v1:" + string(seed.Service) + ":" + seed.ID + ":ad" + strconv.Itoa(int(e.Adventure(ctx)*100))
	defer func() { result = e.finalizeRelatedResult(ctx, seed, limit, exclude, result, key) }()
	// A warmed radio must not repeat the source search on every refill.
	if e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
			var cached []domain.Track
			if json.Unmarshal([]byte(raw), &cached) == nil {
				fresh := e.FinalizeDJ(ctx, cached, append(append([]domain.Track{}, exclude...), seed), limit)
				if len(fresh) >= min(6, max(1, limit)) {
					for i := range cached {
						cached[i].FromCache = true
					}
					return cached, nil
				}
			}
		}
	}
	searchCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	ctx = searchCtx

	if limit <= 0 {
		limit = 15
	}
	artist := ""
	if len(seed.Artists) > 0 {
		artist = seed.Artists[0]
	}
	if strings.TrimSpace(artist) == "" && strings.TrimSpace(seed.Title) == "" {
		return []domain.Track{}, nil
	}

	seen := map[string]bool{trackKey(seed): true}
	for _, track := range exclude {
		seen[trackKey(track)] = true
	}
	out := make([]domain.Track, 0, limit)
	audioMuse := e.radioAudioMuse(ctx, seed, limit)
	if len(audioMuse) >= limit {
		return audioMuse, nil
	}
	for _, candidate := range audioMuse {
		key := trackKey(candidate)
		if !seen[key] {
			seen[key] = true
			out = append(out, candidate)
		}
	}

	// Радио тоже подчиняется профилю: трек берём из привычного пользователю
	// источника, а заблокированных исполнителей не подставляем. Уже
	// прослушанное здесь, в отличие от подборок, не исключаем — «похожее на
	// этот трек» вполне может быть знакомым.
	profile := e.buildTaste(ctx)

	if e.trackSimilar != nil {
		similarCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
		similar, err := e.trackSimilar(similarCtx, seed)
		cancel()
		if err == nil {
			for _, candidate := range similar {
				key := trackKey(candidate)
				if seen[key] || profile.cooldown.Contains(candidate) || profile.blockedTracks[key] || profile.blockedArtists[artistKey(candidate)] {
					continue
				}
				seen[key] = true
				out = append(out, candidate)
			}
			if diverse := diversifyTracks(out, nil, limit, artistCap); len(diverse) >= limit {
				return diverse, nil
			}
		}
	}

	if e.lastfm.Available() {
		similar := e.similarTracksCached(ctx, artist, seed.Title, min(300, limit*3+len(exclude)))
		// Поиск волнами: радио дозаполняет очередь в момент, когда трек
		// закончился, поэтому последовательные limit*2 поисков давали слышимую
		// паузу. Порядок похожести сохраняется — волна разбирается по индексам.
		for start := 0; start < len(similar) && len(out) < limit*3; start += searchConcurrency {
			end := start + searchConcurrency
			if end > len(similar) {
				end = len(similar)
			}
			batch := similar[start:end]
			results := make([][]domain.Track, len(batch))
			var wg sync.WaitGroup
			for i, sim := range batch {
				query := strings.TrimSpace(sim.Artist + " " + sim.Name)
				if query == "" {
					continue
				}
				wg.Add(1)
				go func(i int, query string) {
					defer wg.Done()
					found, err := e.radioSearch(ctx, query)
					if err != nil {
						return
					}
					results[i] = found
				}(i, query)
			}
			wg.Wait()

			for batchIndex, found := range results {
				if len(out) >= limit*3 {
					break
				}
				if len(found) == 0 {
					continue
				}
				matching := []domain.Track{}
				for _, candidate := range found {
					if domain.SameRecording(candidate, batch[batchIndex].Artist, batch[batchIndex].Name) && !seen[trackKey(candidate)] {
						matching = append(matching, candidate)
					}
				}
				best, ok := e.pickCandidateFor(matching, profile.sources)
				if !ok {
					continue
				}
				if profile.blockedArtists[artistKey(best)] {
					continue
				}
				key := trackKey(best)
				if seen[key] || profile.cooldown.Contains(best) || profile.blockedTracks[key] {
					continue
				}
				seen[key] = true
				out = append(out, best)
			}
		}
	}

	// Without track-level similarity, use the available artist graph before
	// falling back to more tracks by the same performer.
	if e.OnlineAvailable() && strings.TrimSpace(artist) != "" {
		radioProfile := profile
		radioProfile.seen = map[string]bool{trackKey(seed): true}
		for key := range seen {
			radioProfile.seen[key] = true
		}
		for key := range profile.blockedTracks {
			radioProfile.seen[key] = true
		}
		if related := e.onlineRecommendations(ctx, radioProfile, []artistWeight{{name: artist, weight: 1}}, limit); len(related) > 0 {
			out = append(out, related...)
		}
	}
	if len(out) > 0 {
		return diversifyTracks(out, profile.recentArtists, limit, artistCap), nil
	}

	// Фолбэк: ещё треки того же артиста.
	if strings.TrimSpace(artist) != "" {
		found, err := e.radioSearch(ctx, artist)
		if err == nil {
			for _, t := range e.orderCandidatesFor(found, profile.sources) {
				if len(out) >= limit {
					break
				}
				if profile.blockedArtists[artistKey(t)] {
					continue
				}
				key := trackKey(t)
				if seen[key] || profile.cooldown.Contains(t) || profile.blockedTracks[key] {
					continue
				}
				seen[key] = true
				out = append(out, t)
			}
		}
	}
	return diversifyTracks(out, profile.recentArtists, limit, artistCap), nil
}

// similarTracksCached — SimilarTracks с кэшем в SQLite (TTL сутки).
func (e *Engine) similarTracksCached(ctx context.Context, artist, title string, limit int) []lastfm.Track {
	key := fmt.Sprintf("lastfm:similartracks:%d:%s", limit, strings.ToLower(artist+"|"+title))
	if e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
			var cached []lastfm.Track
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached
			}
		}
	}
	res, err := e.lastfm.SimilarTracks(ctx, artist, title, limit)
	if err != nil {
		logging.L().Debug("recommendations: similar tracks не удалось", "artist", artist, "title", title, "err", err)
		return nil
	}
	if e.store != nil {
		if data, mErr := json.Marshal(res); mErr == nil {
			_ = e.store.RecoCacheSet(ctx, key, string(data), 24*time.Hour)
		}
	}
	return res
}

// onlineRecommendations: Last.fm similar artists → их топ-треки → поиск в
// источниках. Кэш ответов Last.fm живёт в SQLite (сутки), готовая подборка —
// в reco_cache на recoTTL (см. Recommendations). Профиль t здесь нужен трижды:
// исключить уже слышанное (t.seen), выбрать источник кандидата по привычкам
// пользователя (t.sources) и отбросить заблокированных исполнителей.
func (e *Engine) onlineRecommendations(ctx context.Context, t taste, seeds []artistWeight, limit int) []domain.Track {
	// Собираем кандидатов-названий (artist + track) из похожих артистов.
	var cands []scoredCand
	seedSet := map[string]bool{}
	for _, s := range seeds {
		seedSet[strings.ToLower(s.name)] = true
	}

	// Фаза 1: похожие артисты для всех затравок сразу. Один запрос на затравку,
	// поэтому параллелим целиком.
	similarBySeed := make([][]lastfm.Artist, len(seeds))
	var wgSimilar sync.WaitGroup
	for i, seed := range seeds {
		wgSimilar.Add(1)
		go func(i int, name string) {
			defer wgSimilar.Done()
			similarBySeed[i] = e.similarArtistsCached(ctx, name, 8)
		}(i, seed.name)
	}
	wgSimilar.Wait()

	// A small second hop widens sparse graphs while keeping network work bounded.
	// Neighbours already in the first hop remain ranked ahead of distant artists.
	type graphBridge struct {
		seed   int
		artist lastfm.Artist
	}
	var bridges []graphBridge
	bridgeSeen := map[string]bool{}
	firstHop := map[string]bool{}
	for _, group := range similarBySeed {
		for _, candidate := range group {
			firstHop[feedbackArtistKey(candidate.Name)] = true
		}
	}
	for i, group := range similarBySeed {
		for _, candidate := range group {
			key := feedbackArtistKey(candidate.Name)
			if key == "" || seedSet[key] || bridgeSeen[key] {
				continue
			}
			bridgeSeen[key] = true
			bridges = append(bridges, graphBridge{seed: i, artist: candidate})
			if len(bridges) == 4 {
				break
			}
		}
		if len(bridges) == 4 {
			break
		}
	}
	if len(firstHop) < 12 {
		next := make([][]lastfm.Artist, len(bridges))
		var wg sync.WaitGroup
		for i, bridge := range bridges {
			wg.Add(1)
			go func(i int, name string) { defer wg.Done(); next[i] = e.similarArtistsCached(ctx, name, 6) }(i, bridge.artist.Name)
		}
		wg.Wait()
		for i, bridge := range bridges {
			for _, candidate := range next[i] {
				key := feedbackArtistKey(candidate.Name)
				if key == "" || seedSet[key] || bridgeSeen[key] || t.blockedArtists[key] {
					continue
				}
				bridgeSeen[key] = true
				candidate.Match *= 0.4 * (bridge.artist.Match + 0.1)
				similarBySeed[bridge.seed] = append(similarBySeed[bridge.seed], candidate)
			}
		}
	}

	// Фаза 2: топ-треки похожих артистов. Разные затравки часто дают одних и тех
	// же похожих — дедуплицируем имена, чтобы не запрашивать один артист дважды.
	// Раньше обе фазы шли строго последовательно: ~45 запросов к Last.fm подряд.
	uniqueArtists := make([]string, 0, len(seeds)*8)
	indexByArtist := map[string]int{}
	for _, similar := range similarBySeed {
		for _, sim := range similar {
			key := strings.ToLower(sim.Name)
			if seedSet[key] {
				continue
			}
			// Заблокированному исполнителю даже топ-треки не запрашиваем: это
			// экономит обращения к Last.fm, а не только фильтрует выдачу.
			if t.blockedArtists[strings.TrimSpace(key)] {
				continue
			}
			if _, ok := indexByArtist[key]; ok {
				continue
			}
			indexByArtist[key] = len(uniqueArtists)
			uniqueArtists = append(uniqueArtists, sim.Name)
		}
	}
	topByArtist := make([][]lastfm.Track, len(uniqueArtists))
	for start := 0; start < len(uniqueArtists); start += searchConcurrency {
		end := start + searchConcurrency
		if end > len(uniqueArtists) {
			end = len(uniqueArtists)
		}
		var wgTop sync.WaitGroup
		for i := start; i < end; i++ {
			wgTop.Add(1)
			go func(i int) {
				defer wgTop.Done()
				topByArtist[i] = e.topTracksCached(ctx, uniqueArtists[i], 3)
			}(i)
		}
		wgTop.Wait()
	}

	// Контентный слой (задача 39): теговый портрет вкуса и близость к нему
	// каждого артиста-кандидата. Строится по тем же уникальным именам, для
	// которых уже тянулись топ-треки, плюс затравки. При отсутствии ключа/тегов
	// все близости нулевые и ранжирование остаётся прежним.
	tagProf := e.buildTagProfile(ctx, seeds, uniqueArtists)

	// Фаза 3: веса. Порядок обхода — как раньше (по затравкам, затем по похожим),
	// поэтому при равных score выдача остаётся стабильной.
	for si, seed := range seeds {
		for _, sim := range similarBySeed[si] {
			// Не рекомендуем самих затравочных артистов.
			if seedSet[strings.ToLower(sim.Name)] {
				continue
			}
			// Исполнитель с накопленными дизлайками отбрасывается ещё до поиска:
			// это экономит запросы к источникам, а не только фильтрует выдачу.
			if t.blockedArtists[strings.ToLower(strings.TrimSpace(sim.Name))] {
				continue
			}
			idx, ok := indexByArtist[strings.ToLower(sim.Name)]
			if !ok {
				continue
			}
			// Теговая близость артиста-кандидата к профилю вкуса домешивается
			// множителем: жанрово «свой» кандидат поднимается, чуждый — остаётся
			// на базовой близости Last.fm.
			tagBoost := 1.0 + tagWeight*tagProf.affinity(sim.Name)
			for i, tr := range topByArtist[idx] {
				if t.blockedArtists[strings.ToLower(strings.TrimSpace(tr.Artist))] {
					continue
				}
				// Чем выше близость артиста и позиция трека — тем больше вес.
				score := seed.weight * (sim.Match + 0.1) * (1.0 / float64(i+1)) * tagBoost
				cands = append(cands, scoredCand{artist: tr.Artist, title: tr.Name, score: score, reason: "Похож на " + seed.name})
			}
		}
	}

	return e.resolveCandidates(ctx, mergeGraphCandidates(cands), t, limit)
}

// scoredCand — кандидат-название (артист + трек) с весом релевантности, ещё не
// найденный в источниках. Общий тип для всех генераторов кандидатов
// (рекомендации, 2-хоповые «Открытия недели»).
type scoredCand struct {
	artist string
	title  string
	score  float64
	reason string
}

// Multiple seed artists may independently point to the same candidate.
// Combine their evidence before lookup instead of searching for it repeatedly.
func mergeGraphCandidates(candidates []scoredCand) []scoredCand {
	out := make([]scoredCand, 0, len(candidates))
	positions := map[string]int{}
	for _, candidate := range candidates {
		key := feedbackTrackKey(candidate.artist, candidate.title)
		if i, ok := positions[key]; ok {
			out[i].score += candidate.score
			continue
		}
		positions[key] = len(out)
		out = append(out, candidate)
	}
	return out
}

// resolveCandidates превращает взвешенные названия в реальные проигрываемые
// треки: сортирует по весу, волнами ищет в источниках (searchConcurrency),
// выбирает лучший играбельный результат с учётом привычных источников,
// исключает уже слышанное/заблокированное и ограничивает число треков на
// исполнителя. Выделено из onlineRecommendations, чтобы тем же конвейером
// пользовался 2-хоповый обход «Открытий недели» (см. discovery.go).
func (e *Engine) resolveCandidates(ctx context.Context, cands []scoredCand, t taste, limit int) []domain.Track {
	if limit <= 0 || len(cands) == 0 {
		return []domain.Track{}
	}
	seen := t.seen

	known := familiar(t)
	adventure := e.Adventure(ctx)
	cands = append([]scoredCand(nil), cands...)
	for i := range cands {
		if !known[feedbackArtistKey(cands[i].artist)] {
			cands[i].score *= .2 + 1.6*adventure
		} else {
			cands[i].score *= 1.8 - 1.6*adventure
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].score > cands[j].score })

	// Собираем кандидатов-треки, затем прогоняем через кап по артистам, чтобы
	// подборка не зацикливалась на одном исполнителе (см. plan.md, п.30).
	//
	// Поиск идёт волнами по searchConcurrency кандидатов: раньше это был строго
	// последовательный цикл — до 120 поисков подряд, каждый веером по всем
	// источникам, из-за чего первая сборка подборки занимала минуты. Порядок
	// результатов по-прежнему строго по score: волна разбирается по индексам.
	//
	// Запас по кандидатам нужен для разнообразия (часть отсеет кап по артистам),
	// но не двукратный: capPerArtist добавляет «лишние» треки обратно, если
	// слотов не хватило, поэтому сверх limit+половины смысла набирать нет.
	target := limit + limit/2
	if target < limit+4 {
		target = limit + 4
	}
	found := make([]domain.Track, 0, target)
	usedKeys := map[string]bool{}
	foundByArtist := map[string]int{}
	for start := 0; start < len(cands) && len(found) < target; start += searchConcurrency {
		end := start + searchConcurrency
		if end > len(cands) {
			end = len(cands)
		}
		batch := cands[start:end]
		results := make([][]domain.Track, len(batch))
		var wg sync.WaitGroup
		for i, c := range batch {
			query := strings.TrimSpace(c.artist + " " + c.title)
			if query == "" {
				continue
			}
			wg.Add(1)
			go func(i int, query string) {
				defer wg.Done()
				res, err := e.search(ctx, query)
				if err != nil {
					return
				}
				results[i] = res
			}(i, query)
		}
		wg.Wait()

		for ri, res := range results {
			if len(found) >= target {
				break
			}
			if len(res) == 0 {
				continue
			}
			matching := []domain.Track{}
			for _, candidate := range res {
				if domain.SameRecording(candidate, batch[ri].artist, batch[ri].title) {
					matching = append(matching, candidate)
				}
			}
			best, ok := e.pickCandidateFor(matching, t.sources)
			if !ok {
				continue
			}
			// Поиск по «артист + название» может вернуть кавер или сборник другого
			// исполнителя — проверяем блок ещё и по фактическому результату.
			if t.blockedArtists[artistKey(best)] {
				continue
			}
			key := trackKey(best)
			if seen[key] || usedKeys[key] {
				continue
			}
			artist := artistKey(best)
			if artist != "" && foundByArtist[artist] >= artistCap {
				continue
			}
			foundByArtist[artist]++
			usedKeys[key] = true
			best.RecommendationReason = batch[ri].reason
			found = append(found, best)
		}
	}
	return diversifyTracks(found, t.recentArtists, limit, artistCap)
}

// artistCap — верхний предел треков одного исполнителя в подборке.
const artistCap = 2

// capPerArtist сначала расставляет разных исполнителей и соблюдает жёсткий предел.
func capPerArtist(in []domain.Track, limit, maxPerArtist int) []domain.Track {
	return diversifyTracks(in, nil, limit, maxPerArtist)
}

// Keep the list short if the candidate pool is narrow. Give every artist one
// slot before allowing a second, and postpone recently played artists.
func diversifyTracks(in []domain.Track, recent map[string]bool, limit, maxPerArtist int) []domain.Track {
	if limit <= 0 || maxPerArtist <= 0 {
		return []domain.Track{}
	}
	counts := map[string]int{}
	out := make([]domain.Track, 0, limit)
	used := make([]bool, len(in))
	for round := 0; round < maxPerArtist && len(out) < limit; round++ {
		for _, recentlyPlayed := range []bool{false, true} {
			for i, track := range in {
				if used[i] || len(out) >= limit {
					continue
				}
				key := artistKey(track)
				if (key != "" && counts[key] != round) || (recent[key] != recentlyPlayed) {
					continue
				}
				used[i] = true
				if key != "" {
					counts[key]++
				}
				out = append(out, track)
			}
		}
	}
	return out
}

func filterRecommended(in []domain.Track, profile taste) []domain.Track {
	out := make([]domain.Track, 0, len(in))
	known := map[string]bool{}
	for _, track := range in {
		if !known[trackKey(track)] && !profile.blockedTracks[trackKey(track)] && !trackArtistBlocked(track, profile.blockedArtists) {
			known[trackKey(track)] = true
			out = append(out, track)
		}
	}
	return out
}

func artistKey(t domain.Track) string {
	if len(t.Artists) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(t.Artists[0]))
}

// similarArtistsCached merges independent graph evidence before ranking. A
// failed provider does not discard successful partial results.
func (e *Engine) similarArtistsCached(ctx context.Context, artist string, limit int) []lastfm.Artist {
	key := "graph:similar:v1:" + strings.ToLower(artist)
	if e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
			var cached []lastfm.Artist
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached
			}
		}
	}

	var parts [][]lastfm.Artist
	errored := false
	if e.lastfm.Available() {
		got, err := e.lastfm.SimilarArtists(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: similar artists (lastfm) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, got)
		}
	}
	if e.deezer != nil && e.deezer.Available() {
		got, err := e.deezer.SimilarArtists(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: similar artists (deezer) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, deezerArtistsToLastfm(got))
		}
	}
	if e.listenbrainz != nil && e.listenbrainz.DiscoveryAvailable() {
		got, err := e.listenbrainz.SimilarArtistsByName(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: similar artists (listenbrainz) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, listenBrainzArtistsToLastfm(got))
		}
	}
	res := mergeGraphArtists(parts...)

	// Кэшируем и пустой результат (артист неизвестен обоим графам), но не после
	// сетевой ошибки — иначе транзиентный сбой заблокировал бы повтор на сутки.
	if e.store != nil && (len(res) > 0 || !errored) {
		if data, mErr := json.Marshal(res); mErr == nil {
			_ = e.store.RecoCacheSet(ctx, key, string(data), 24*time.Hour)
		}
	}
	if len(res) == 0 && errored {
		if raw, ok := store.PeekCache(ctx, e.store, key); ok {
			var cached []lastfm.Artist
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached
			}
		}
	}

	return res
}

// topTracksCached merges Last.fm, Deezer and ListenBrainz track evidence.
func (e *Engine) topTracksCached(ctx context.Context, artist string, limit int) []lastfm.Track {
	key := "graph:toptracks:v1:" + strings.ToLower(artist)
	if e.store != nil {
		if raw, ok, _ := e.store.RecoCacheGet(ctx, key); ok {
			var cached []lastfm.Track
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached
			}
		}
	}

	var parts [][]lastfm.Track
	errored := false
	if e.lastfm.Available() {
		got, err := e.lastfm.TopArtistTracks(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: top tracks (lastfm) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, got)
		}
	}
	if e.deezer != nil && e.deezer.Available() {
		got, err := e.deezer.TopArtistTracks(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: top tracks (deezer) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, deezerTracksToLastfm(got))
		}
	}
	if e.listenbrainz != nil && e.listenbrainz.DiscoveryAvailable() {
		got, err := e.listenbrainz.SearchRecordings(ctx, artist, limit)
		if err != nil {
			errored = true
			logging.L().Debug("recommendations: recordings (listenbrainz) не удалось", "artist", artist, "err", err)
		} else if len(got) > 0 {
			parts = append(parts, listenBrainzRecordingsToLastfm(got))
		}
	}
	res := mergeGraphTracks(parts...)

	if e.store != nil && (len(res) > 0 || !errored) {
		if data, mErr := json.Marshal(res); mErr == nil {
			_ = e.store.RecoCacheSet(ctx, key, string(data), 24*time.Hour)
		}
	}
	if len(res) == 0 && errored {
		if raw, ok := store.PeekCache(ctx, e.store, key); ok {
			var cached []lastfm.Track
			if json.Unmarshal([]byte(raw), &cached) == nil {
				return cached
			}
		}
	}

	return res
}

// deezerArtistsToLastfm мапит артистов графа Deezer в тип lastfm.Artist, чтобы
// весь онлайн-путь (onlineRecommendations/resolveCandidates/discovery.go) работал
// с одним типом независимо от источника графа. Match у Deezer синтезирован из
// ранга (см. deezer.rankMatch).
func deezerArtistsToLastfm(in []deezer.Artist) []lastfm.Artist {
	out := make([]lastfm.Artist, 0, len(in))
	for _, a := range in {
		out = append(out, lastfm.Artist{Name: a.Name, Match: a.Match})
	}
	return out
}

// deezerTracksToLastfm мапит топ-треки Deezer в тип lastfm.Track (Title→Name).
func deezerTracksToLastfm(in []deezer.Track) []lastfm.Track {
	out := make([]lastfm.Track, 0, len(in))
	for _, t := range in {
		out = append(out, lastfm.Track{Name: t.Title, Artist: t.Artist, Match: t.Match})
	}
	return out
}

func listenBrainzArtistsToLastfm(in []listenbrainz.Artist) []lastfm.Artist {
	out := make([]lastfm.Artist, 0, len(in))
	for _, artist := range in {
		out = append(out, lastfm.Artist{Name: artist.Name, Match: artist.Score})
	}
	return out
}

func listenBrainzRecordingsToLastfm(in []listenbrainz.Recording) []lastfm.Track {
	out := make([]lastfm.Track, 0, len(in))
	for _, recording := range in {
		out = append(out, lastfm.Track{Name: recording.Title, Artist: recording.Artist, Match: recording.Score})
	}
	return out
}

func mergeGraphArtists(parts ...[]lastfm.Artist) []lastfm.Artist {
	type merged struct {
		artist  lastfm.Artist
		sources int
	}
	byKey := map[string]merged{}
	for _, part := range parts {
		for _, artist := range part {
			key := identity.Normalize(artist.Name)
			if key == "" {
				continue
			}
			current, ok := byKey[key]
			if !ok {
				current.artist = artist
			}
			if artist.Match > current.artist.Match {
				current.artist.Match = artist.Match
			}
			current.sources++
			byKey[key] = current
		}
	}
	out := make([]lastfm.Artist, 0, len(byKey))
	for _, item := range byKey {
		item.artist.Match = minFloat(1, item.artist.Match+float64(item.sources-1)*0.08)
		out = append(out, item.artist)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Match > out[j].Match })
	if len(out) > 0 {
		return out[:min(len(out), 100)]
	}
	return out
}

func mergeGraphTracks(parts ...[]lastfm.Track) []lastfm.Track {
	type merged struct {
		track   lastfm.Track
		sources int
	}
	byKey := map[string]merged{}
	for _, part := range parts {
		for _, track := range part {
			key := identity.Normalize(track.Artist) + "|" + identity.Normalize(track.Name)
			if key == "|" {
				continue
			}
			current, ok := byKey[key]
			if !ok {
				current.track = track
			}
			if track.Match > current.track.Match {
				current.track.Match = track.Match
			}
			current.sources++
			byKey[key] = current
		}
	}
	out := make([]lastfm.Track, 0, len(byKey))
	for _, item := range byKey {
		item.track.Match = minFloat(1, item.track.Match+float64(item.sources-1)*0.08)
		out = append(out, item.track)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Match > out[j].Match })
	if len(out) > 0 {
		return out[:min(len(out), 200)]
	}
	return out
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// MixKind — тип авто-подборки.
type MixKind string

const (
	// MixDaily — «Микс дня»: любимое и близкое к вкусу, стабильно в течение суток.
	MixDaily MixKind = "daily"
	// MixWeekly — «Открытия недели»: уклон в новых артистов (похожие, но не из
	// топа профиля), стабильно в течение недели.
	MixWeekly MixKind = "weekly"
)

// AutoMix delegates to the shared collection pipeline. Daily editions remain
// stable; weekly discoveries respond to feedback and recent exposure.
func (e *Engine) AutoMix(ctx context.Context, kind MixKind, limit int) ([]domain.Track, error) {
	if limit <= 0 {
		limit = 20
	}
	result, err := e.Generate(ctx, CollectionKind(kind), limit)
	return result.Tracks, err
}

// trackKey — ключ дедупликации трека между источниками: по названию+артисту
// (нижний регистр), а не по service-id, чтобы одна песня из разных сервисов
// не дублировалась.
func trackKey(t domain.Track) string {
	artist := ""
	if len(t.Artists) > 0 {
		artist = t.Artists[0]
	}
	return strings.ToLower(strings.TrimSpace(artist) + "|" + strings.TrimSpace(t.Title))
}

func (e *Engine) finalizeRelatedResult(ctx context.Context, seed domain.Track, limit int, exclude []domain.Track, result []domain.Track, key string) []domain.Track {
	if len(result) == 0 {
		result = e.staleTracks(ctx, key)
	}
	persistCtx, stop := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer stop()
	blocked := e.CollectionProfile(ctx, time.Now())
	seen := map[string]bool{trackKey(seed): true}
	for _, t := range exclude {
		seen[trackKey(t)] = true
	}
	filtered := []domain.Track{}
	for _, t := range result {
		if !seen[trackKey(t)] && !blocked.automaticCooldown(t) && !blocked.recordingBlocked(t) && !trackArtistBlocked(t, blocked.blockedArtists) {
			seen[trackKey(t)] = true
			filtered = append(filtered, t)
		}
	}
	// Cache the whole resolved pool, rather than shrinking it after every refill.
	if len(filtered) > 0 && e.store != nil && !filtered[0].FromCache {
		raw, _ := json.Marshal(filtered)
		_ = e.store.RecoCacheSet(persistCtx, key, string(raw), recoTTL)
	}
	result = e.Rotate(persistCtx, filtered, limit)
	result = e.Explain(persistCtx, result)
	return result
}

func (e *Engine) radioAudioMuse(ctx context.Context, seed domain.Track, limit int) []domain.Track {
	if !e.audioMuseAvailable() {
		return nil
	}
	if limit <= 0 {
		limit = 12
	}
	audioCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tracks, _ := e.audioMuseTracks(audioCtx, seed, max(12, limit*2))
	return tracks
}

func mergeStreamingRadioTracks(seed domain.Track, exclude []domain.Track, groups [][]domain.Track, limit int) []domain.Track {
	seen := map[string]bool{trackKey(seed): true}
	for _, track := range exclude {
		seen[trackKey(track)] = true
	}
	out := make([]domain.Track, 0, limit)
	for _, group := range groups {
		for _, track := range group {
			if len(out) >= limit || track.Service == domain.ServiceLocal || track.PlayableKind == domain.PlayableExternal {
				continue
			}
			key := trackKey(track)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, track)
		}
	}
	return out
}

func (e *Engine) finalizeRadioResult(ctx context.Context, seed domain.Track, limit int, exclude []domain.Track, result []domain.Track) []domain.Track {
	filtered := mergeStreamingRadioTracks(seed, exclude, [][]domain.Track{result}, limit)
	return e.finalizeRelatedResult(ctx, seed, limit, exclude, filtered, "radio:v2:"+string(seed.Service)+":"+seed.ID)
}
