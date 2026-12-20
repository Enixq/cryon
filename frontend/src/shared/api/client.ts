// Единая точка доступа фронтенда к backend через Wails-биндинги.
// В браузере (vite dev без Wails) биндингов нет — тогда используется
// мок-фолбэк, чтобы UI оставался рабочим при обычной веб-разработке.

import type { SourceId, Track } from "../types";
import type { ArtistPage } from "../types";
import { mapArtistInfo, mapTrack, mapTracks, splitTrackId, toBackendTrack } from "./mappers";
import { switchBrowserProfile } from "../lib/profileSession";
import { stopLocalPlayback } from "../lib/localPlayback";
import { configureNativeAndroidConnect } from "../lib/nativeAndroidPlayer";
import * as App from "../../../wailsjs/go/main/App";
import { tracks as mockTracks } from "../../mocks/data";
import {
  addHistoryV1,
  addPlaylistTrackV1,
  clearHistoryV1,
  createPlaylistV1,
  deletePlaylistV1,
  enqueueJobV1,
  favoriteTracksV1,
  hasApiV1Runtime,
  listHistoryV1,
  listPlaylistsV1,
  remotePlaylistTracksV1,
  searchRemotePlaylistsV1,
  localFoldersV1,
  localTracksV1,
  dailyMixV1,
  newReleasesV1,
  playlistTracksV1,
  recommendationsV1,
  relatedTracksV1,
  request,
  removePlaylistTrackV1,
  reorderPlaylistTracksV1,
  searchV1,
  updatePlaylistV1,
  validateSourceV1,
  weeklyDiscoveriesV1,
  listSourcesV1,
  discoverDevicesV1,
  playbackPauseV1,
  playbackPlayV1,
  playbackResumeV1,
  playbackSeekV1,
  playbackSetVolumeV1,
  playbackStatusV1,
  playbackStopV1,
  type BackgroundJob,
  type PlaylistV1,
} from "./v1";

export async function discoverDevices() {
  if (!hasApiV1Runtime()) return [];
  return discoverDevicesV1();
}

export interface LocalAccount {
  id: string;
  login: string;
  email: string;
  isGuest: boolean;
}

// Состояние web fallback нужно не только для витрины: оно позволяет проверять
// пользовательские сценарии (включая плейлисты) без запущенного Wails backend.
// В desktop-режиме единственным источником истины остаётся SQLite.
let mockUserPlaylists: UserPlaylistDto[] = [];
const mockPlaylistTracks = new Map<string, Track[]>();
let mockPlaylistSequence = 0;
let mockHistory: HistoryEntryDto[] = [];
const mockHistoryStorageKey = "cryon.mock.history";

/**
 * Фолбэк истории должен переживать смену маршрута и загрузку отдельного
 * frontend-чанка. Держим оперативную копию для скорости, а sessionStorage —
 * как общий источник состояния в браузерной версии приложения.
 */
function readMockHistory(): HistoryEntryDto[] {
  if (typeof window === "undefined") return mockHistory;
  try {
    const saved = window.sessionStorage.getItem(mockHistoryStorageKey);
    if (!saved) return mockHistory;
    const entries = JSON.parse(saved) as HistoryEntryDto[];
    return Array.isArray(entries) ? entries : mockHistory;
  } catch {
    return mockHistory;
  }
}

function saveMockHistory(entries: HistoryEntryDto[]): void {
  mockHistory = entries;
  if (typeof window === "undefined") return;
  try {
    window.sessionStorage.setItem(mockHistoryStorageKey, JSON.stringify(entries));
  } catch {
    // Недоступное storage не должно ломать воспроизведение в web fallback.
  }
}

export async function currentAccount(): Promise<LocalAccount | null> {
  if (!isWailsRuntime()) return { id: "dev", login: "Разработчик", email: "", isGuest: true };
  const result = await App.CurrentAccount();
  return result?.id
    ? { id: result.id, login: result.login, email: result.email, isGuest: result.isGuest }
    : null;
}
async function authenticateAccount(action: () => Promise<LocalAccount>): Promise<LocalAccount> {
  configureNativeAndroidConnect({ enabled: false });
  await stopLocalPlayback();
  const previous = await App.CloudActiveProfile();
  let account: LocalAccount;
  try {
    account = await action();
  } catch (error) {
    const message = String(error);
    if (message.includes("HTTP 401")) throw new Error("Неверный логин или пароль");
    if (message.includes("HTTP 409")) throw new Error("Этот логин или email уже используется");
    if (message.includes("HTTP 429"))
      throw new Error("Слишком много попыток. Повторите через минуту");
    throw new Error("Не удалось войти в Cryon. Проверьте подключение и повторите попытку");
  }
  const next = await App.CloudActiveProfile();
  switchBrowserProfile(previous.id, next.id);
  return account;
}
export async function registerAccount(
  login: string,
  email: string,
  password: string,
): Promise<LocalAccount> {
  return authenticateAccount(() => App.RegisterAccount(login, email, password));
}
export async function loginAccount(login: string, password: string): Promise<LocalAccount> {
  return authenticateAccount(() => App.LoginAccount(login, password));
}
export async function continueAsGuest(): Promise<LocalAccount> {
  configureNativeAndroidConnect({ enabled: false });
  await stopLocalPlayback();
  const previous = await App.CloudActiveProfile();
  const account = await App.ContinueAsGuest();
  const next = await App.CloudActiveProfile();
  switchBrowserProfile(previous.id, next.id);
  return account;
}
export async function logoutAccount(): Promise<void> {
  configureNativeAndroidConnect({ enabled: false });
  await stopLocalPlayback();
  if (isWailsRuntime()) {
    const previous = await App.CloudActiveProfile();
    await App.LogoutAccount();
    const next = await App.CloudActiveProfile();
    switchBrowserProfile(previous.id, next.id);
  }
}

/** Запущены ли мы внутри Wails (есть мост window.go). */
export function isWailsRuntime(): boolean {
  return (
    typeof window !== "undefined" &&
    Boolean((window as Window & { go?: { main?: { App?: unknown } } }).go?.main?.App)
  );
}

// --- Мок-фолбэк для веб-разработки ---

function mockSearch(query: string): Track[] {
  const q = query.trim().toLowerCase();
  if (!q) return [];
  return mockTracks.filter(
    (t) => t.title.toLowerCase().includes(q) || t.artist.toLowerCase().includes(q),
  );
}

// --- Публичное API ---

/** Поиск по одному источнику. */
export async function search(
  source: string,
  query: string,
  signal?: AbortSignal,
): Promise<Track[]> {
  if (!isWailsRuntime()) {
    return mockSearch(query).filter((t) => t.source === source);
  }
  if (hasApiV1Runtime()) return searchV1(query, source, signal);
  const result = await App.Search(source, query);
  return mapTracks(result);
}

/** Поиск по всем источникам сразу. */
export async function searchAll(query: string): Promise<Track[]> {
  if (!isWailsRuntime()) {
    return mockSearch(query);
  }
  if (hasApiV1Runtime()) return searchV1(query);
  const result = await App.SearchAll(query);
  return mapTracks(result);
}

/** Поиск только в выбранных источниках; пустой список означает «везде». */
export async function searchInSources(query: string, sources: SourceId[]): Promise<Track[]> {
  if (!isWailsRuntime()) {
    return mockSearch(query).filter(
      (track) => sources.length === 0 || sources.includes(track.source),
    );
  }
  if (hasApiV1Runtime() && sources.length <= 1) return searchV1(query, sources[0]);
  return mapTracks(await App.SearchInSources(query, sources));
}

/**
 * Страница исполнителя: фото, популярные треки и релизы (альбомы/синглы).
 * Backend агрегирует структурированный каталог (Yandex с токеном) с
 * мультипоиском по рабочим источникам. В вебе без Wails — эвристика из моков.
 */
export async function getArtist(name: string): Promise<ArtistPage> {
  const trimmed = name.trim();
  if (!isWailsRuntime()) {
    const tracks = mockSearch(trimmed).filter((t) =>
      t.artist.toLowerCase().includes(trimmed.toLowerCase()),
    );
    return {
      name: trimmed,
      coverUrl: tracks.find((t) => t.coverUrl)?.coverUrl,
      topTracks: tracks,
      albums: [],
      singles: [],
      appearsOn: [],
    };
  }
  return mapArtistInfo(await App.GetArtist(trimmed));
}

/** Трек-лист релиза по (источник, id релиза). Пусто для источников без каталога. */
export async function getAlbumTracks(service: SourceId, albumId: string): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.GetAlbumTracks(service, albumId));
}

/**
 * Добирает полный трек-лист альбома по «исполнитель + название». Нужен для
 * альбомов, открытых со страницы поиска: там альбом собран из отдельных
 * найденных треков и не имеет id каталога. Backend спрашивает Yandex (по
 * токену) и YouTube Music (через yt-dlp) и возвращает первый непустой список.
 * Пусто — «каталог не нашёл», страница честно оставит найденные поиском треки.
 */
export async function resolveAlbum(artist: string, title: string): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  try {
    return mapTracks(await App.ResolveAlbum(artist, title));
  } catch {
    return [];
  }
}

/** Список подключённых источников. */
export async function listSources(): Promise<string[]> {
  if (!isWailsRuntime()) {
    return ["youtube", "soundcloud", "spotify", "yandex", "local"];
  }
  return App.ListSources();
}

/** Прямой аудиопоток трека. */
export async function getAudioStreamInfo(compositeId: string) {
  if (!isWailsRuntime()) return null;
  const { source, rawId } = splitTrackId(compositeId);
  return App.GetAudioStream(source, rawId);
}

export async function getAudioStreamUrl(compositeId: string): Promise<string | null> {
  const stream = await getAudioStreamInfo(compositeId);
  return stream?.url || null;
}

/**
 * Подобрать прямую версию той же композиции в доступных источниках. Backend
 * использует строгую проверку «исполнитель + название» и порядок SoundCloud →
 * Yandex → local → YouTube; исходный трек остаётся безопасным fallback.
 */
export async function resolvePlayableTrack(track: Track): Promise<Track> {
  if (!isWailsRuntime()) return track;
  try {
    return mapTrack(await App.ResolvePlayableTrack(toBackendTrack(track)));
  } catch {
    return track;
  }
}

/**
 * URL трека для HTML5 <audio> (фолбэк без mpv). Всё идёт через внутренний
 * ассет-сервер приложения: локальные файлы по /local/<id> (WebView2 не играет
 * абсолютные file://-пути), остальные источники — по /stream/<source>/<id>.
 *
 * Прямую ссылку внешнего сервиса здесь отдавать нельзя: googlevideo и часть CDN
 * отвечают вебвью 403 (тот же URL из процесса приложения даёт 206), и трек
 * просто не начинался. Плюс кросс-доменный источник ломает Web Audio-граф
 * эквалайзера — createMediaElementSource на нём выдаёт тишину. Через прокси
 * поток становится same-origin, с поддержкой Range (перемотка).
 */
export async function getPlaybackUrlForHtml5(compositeId: string): Promise<string | null> {
  if (!isWailsRuntime()) return null;
  // В Android/LAN-режиме base — абсолютный адрес сервера (http://IP:8899); на
  // десктопе он пуст → остаются относительные same-origin пути, как и раньше.
  const base = (window as unknown as { __CRYON_BASE__?: string }).__CRYON_BASE__ ?? "";
  const { source, rawId } = splitTrackId(compositeId);
  if (source === "local") {
    return base + "/local/" + encodeURIComponent(rawId);
  }
  return base + "/stream/" + encodeURIComponent(source) + "/" + encodeURIComponent(rawId);
}

/** Избранное: список. */
export async function listFavorites(): Promise<Track[]> {
  if (!isWailsRuntime()) {
    return mockTracks.filter((t) => t.liked).map((track) => ({ ...track, liked: true }));
  }
  if (hasApiV1Runtime())
    return (await favoriteTracksV1()).map((track) => ({ ...track, liked: true }));
  const result = await App.ListFavorites();
  return mapTracks(result).map((track) => ({ ...track, liked: true }));
}

export interface FavoritesImportResult {
  source: string;
  found: number;
  imported: number;
  skipped: number;
}

/** Импортировать любимые треки подключённого внешнего сервиса в Cryon. */
export async function importFavorites(source: SourceId): Promise<FavoritesImportResult> {
  if (!isWailsRuntime()) {
    throw new Error("Импорт доступен только в приложении Cryon");
  }
  return App.ImportFavorites(source);
}

/** Импорт liked songs из официальной локальной выгрузки Spotify, без OAuth. */
export async function previewSpotifyLibraryExport(): Promise<{
  path: string;
  tracks: Track[];
} | null> {
  if (!isWailsRuntime()) return null;
  const path = await App.PickSpotifyLibraryExport();
  return path ? { path, tracks: mapTracks(await App.PreviewSpotifyLibraryExport(path)) } : null;
}

export async function importSpotifyLibraryExport(selection: {
  path: string;
  trackIds: string[];
}): Promise<FavoritesImportResult> {
  return App.ImportSelectedSpotifyLibraryExport(
    selection.path,
    selection.trackIds.map((id) => splitTrackId(id).rawId),
  );
}

/** Открыть браузер и начать OAuth-вход Spotify (Authorization Code + PKCE). */
export async function startSpotifyLogin(): Promise<void> {
  if (!isWailsRuntime()) {
    throw new Error("Вход Spotify доступен только в приложении Cryon");
  }
  await App.StartSpotifyLogin();
}

/**
 * Рекомендации на основе истории/избранного/локальной библиотеки. Граф похожести
 * работает без ключей (бесключевой Deezer), а при наличии ключа Last.fm граф
 * обогащается (числовая близость + жанровые теги). В вебе без Wails возвращается
 * пусто — HomePage тогда использует клиентский derive.
 */
export async function listRecommendations(limit = 20): Promise<Track[]> {
  if (hasApiV1Runtime()) return recommendationsV1(limit);
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.ListRecommendations(limit));
}

/**
 * Доступен ли онлайн-движок рекомендаций. Теперь фактически всегда true в
 * десктоп/Android-сборке: граф похожести есть и без ключей (Deezer). Отдельно от
 * lastfmConnected — тот про конкретный ключ Last.fm.
 */
export async function recommendationsAvailable(): Promise<boolean> {
  if (!isWailsRuntime()) return false;
  try {
    return await App.RecommendationsAvailable();
  } catch {
    return false;
  }
}

/** Задан ли ключ Last.fm (без раскрытия самого ключа). Только для тумблера в
 * настройках — рекомендации работают и без него (см. recommendationsAvailable). */
export async function lastfmConnected(): Promise<boolean> {
  if (!isWailsRuntime()) return false;
  try {
    return await App.LastFMConnected();
  } catch {
    return false;
  }
}

/**
 * Сохранить ключ Last.fm и сразу применить его к движку рекомендаций. Ключ
 * необязателен: пустая строка не отключает рекомендации, а лишь возвращает граф
 * к бесключевому Deezer. Бесплатный ключ: last.fm/api/account/create.
 */
export async function setLastFMKey(apiKey: string): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.SetLastFMKey(apiKey);
}

/**
 * Оценки рекомендаций: карта «исполнитель|название» → 1 (нравится) / -1 (не
 * нравится). Ключ строится ровно так же, как на backend (trim + нижний регистр),
 * иначе подсветка кнопок не совпадёт с сохранённой оценкой.
 */
export type RecoFeedbackMap = Record<string, number>;

export function recoFeedbackKey(artist: string, title: string): string {
  return `${artist.trim()}|${title.trim()}`.toLowerCase();
}

/** Ключ localStorage для веб-режима без Wails. */
const mockFeedbackKey = "cryon.reco.feedback";

function readMockFeedback(): RecoFeedbackMap {
  try {
    const raw = localStorage.getItem(mockFeedbackKey);
    return raw ? (JSON.parse(raw) as RecoFeedbackMap) : {};
  } catch {
    return {};
  }
}

/** Сохранённые оценки рекомендаций (для подсветки кнопок на карточках). */
export async function recoFeedbackState(): Promise<RecoFeedbackMap> {
  if (!isWailsRuntime()) return readMockFeedback();
  try {
    return (await App.RecoFeedbackState()) ?? {};
  } catch {
    return {};
  }
}

/**
 * Оценить рекомендацию: score = 1 («нравится»), -1 («не нравится»), 0 — снять
 * оценку. Возвращает актуальную карту оценок, поэтому UI не делает второй
 * запрос. Оценка меняет профиль вкусов: плюс усиливает исполнителя, накопленный
 * минус исключает его из подборок, оценённый трек больше не предлагается.
 */
export async function setRecoFeedback(
  artist: string,
  title: string,
  score: number,
): Promise<RecoFeedbackMap> {
  if (!isWailsRuntime()) {
    const map = readMockFeedback();
    const key = recoFeedbackKey(artist, title);
    if (score === 0) delete map[key];
    else map[key] = score;
    try {
      localStorage.setItem(mockFeedbackKey, JSON.stringify(map));
    } catch {
      /* приватный режим браузера — оценки просто не сохранятся */
    }
    return map;
  }
  return (await App.SetRecoFeedback(artist, title, score)) ?? {};
}

export async function rateRecommendation(track: Track, score: number): Promise<RecoFeedbackMap> {
  if (hasApiV1Runtime())
    return request<RecoFeedbackMap>("/v1/library/feedback", {
      method: "POST",
      body: JSON.stringify({ track: toBackendTrack(track), score }),
    });
  if (isWailsRuntime()) return (await App.RateRecommendation(toBackendTrack(track), score)) ?? {};
  return setRecoFeedback(track.primaryArtist || track.artist, track.title, score);
}

/**
 * Треки, похожие на seed — основа умной очереди (радио). Когда очередь
 * заканчивается и включён режим радио, плеер дозаполняет её этими треками.
 * В вебе без Wails возвращает пусто.
 */
export async function listRelatedTracks(
  seed: Track,
  limit = 15,
  exclude: Track[] = [],
): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  try {
    if (hasApiV1Runtime()) return await relatedTracksV1(seed, limit, exclude);
    return mapTracks(await App.ListRelatedTracks(toBackendTrack(seed), limit));
  } catch {
    return [];
  }
}

/** Автоподборка «Микс дня»: стабильна в течение суток, обновляется каждый день. */
export async function listDailyMix(limit = 20): Promise<Track[]> {
  if (hasApiV1Runtime()) return dailyMixV1(limit);
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.ListDailyMix(limit));
}

/** Автоподборка «Открытия недели»: стабильна в течение недели, обновляется раз в неделю. */
export async function listWeeklyDiscoveries(limit = 20): Promise<Track[]> {
  if (hasApiV1Runtime()) return weeklyDiscoveriesV1(limit);
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.ListWeeklyDiscoveries(limit));
}

/**
 * «Радар новинок»: свежие релизы из подключённых сервисов (Yandex с токеном,
 * Spotify с ключами). В вебе без Wails или без подключённых сервисов —
 * пустой список.
 */
export async function listNewReleases(limit = 40): Promise<Track[]> {
  if (hasApiV1Runtime()) return newReleasesV1(limit);
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.ListNewReleases(limit));
}

/** Избранное: удаление по составному id. */
export async function removeFavorite(compositeId: string): Promise<void> {
  if (!isWailsRuntime()) return;
  const { source, rawId } = splitTrackId(compositeId);
  await App.RemoveFavorite(source, rawId);
}

/** Избранное: добавление. */
export async function addFavorite(track: Track): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.AddFavorite(toBackendTrack(track));
}

/**
 * Открывает ссылку во внешнем браузере/приложении (для треков external_only,
 * например Spotify). В вебе — обычный window.open.
 */
export async function openExternal(url: string): Promise<void> {
  if (!url) return;
  if (!isWailsRuntime()) {
    window.open(url, "_blank", "noopener,noreferrer");
    return;
  }
  const { BrowserOpenURL } = await import("../../../wailsjs/runtime/runtime");
  BrowserOpenURL(url);
}

// --- Локальная библиотека ---

/** Список треков локальной библиотеки. */
export async function listLocalTracks(): Promise<Track[]> {
  if (!isWailsRuntime()) {
    return mockTracks.filter((t) => t.source === "local");
  }
  if (hasApiV1Runtime()) return localTracksV1();
  return mapTracks(await App.ListLocalTracks());
}

/** Папки-источники локальной музыки. */
export async function listLocalFolders(): Promise<string[]> {
  if (!isWailsRuntime()) return [];
  if (hasApiV1Runtime()) return localFoldersV1();
  return App.ListLocalFolders();
}

/** Открыть системный диалог выбора папки. Пусто — отменено. */
export async function scanDeviceMusic(): Promise<string> {
  if (typeof window === "undefined") return "";
  const bridge = (window as Window & { CryonAndroid?: { scanDeviceMusic?: () => string } })
    .CryonAndroid;
  return bridge?.scanDeviceMusic?.() ?? "";
}

export async function pickMusicFolder(): Promise<string> {
  // Нативная Android-оболочка сама открывает SAF-диалог (Kotlin), копирует
  // выбранную папку в filesDir и возвращает путь через глобальный колбэк
  // window.__cryonFolderPickerResolve. Без этого на Android кнопка была
  // «мертва»: httpBridge глушит любые App.Pick* в "" (нет нативных диалогов у
  // встроенного сервера), поэтому App.PickMusicFolder() всегда отдавал пустую
  // строку.
  const android = (window as unknown as { CryonAndroid?: { pickMusicFolder?: () => void } })
    .CryonAndroid;
  if (android && typeof android.pickMusicFolder === "function") {
    return new Promise<string>((resolve) => {
      const w = window as unknown as { __cryonFolderPickerResolve?: (path: string) => void };
      let settled = false;
      w.__cryonFolderPickerResolve = (path: string) => {
        if (settled) return;
        settled = true;
        delete w.__cryonFolderPickerResolve;
        resolve(typeof path === "string" ? path : "");
      };
      try {
        android.pickMusicFolder!();
      } catch {
        // Мост недоступен — не держим промис висящим.
        if (!settled) {
          settled = true;
          delete w.__cryonFolderPickerResolve;
          resolve("");
        }
      }
    });
  }
  if (!isWailsRuntime()) return "";
  return App.PickMusicFolder();
}

/** Добавить папку и пересканировать. Возвращает актуальную библиотеку. */
export async function addLocalFolder(path: string): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.AddLocalFolder(path));
}

/** Убрать папку и пересканировать. */
export async function removeLocalFolder(path: string): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.RemoveLocalFolder(path));
}

/** Пересканировать все папки. */
export async function rescanLocalLibrary(): Promise<Track[]> {
  if (!isWailsRuntime()) return [];
  return mapTracks(await App.RescanLocalLibrary());
}

/** Queue a local-library scan outside the UI runtime. New clients should use
 * this rather than waiting on a potentially long RPC call. */
export async function enqueueLocalLibraryRescan(): Promise<BackgroundJob | null> {
  if (!isWailsRuntime() || !hasApiV1Runtime()) return null;
  return enqueueJobV1("library.rescan", 50);
}

/** Обложка локального трека как data-URL (пусто, если нет). */
export async function getLocalCover(compositeId: string): Promise<string> {
  const { rawId } = splitTrackId(compositeId);
  if (hasApiV1Runtime())
    return (
      await request<{ cover: string }>(`/v1/library/local/cover?id=${encodeURIComponent(rawId)}`)
    ).cover;
  if (!isWailsRuntime()) return "";
  try {
    return await App.GetLocalCover(rawId);
  } catch {
    return "";
  }
}

export interface IntegrationSettingsDto {
  listenBrainzConfigured: boolean;
  listenBrainzUser: string;
  musicBrainzAutoEnrich: boolean;
  musicBrainzUserAgent: string;
  audioMuseEnabled: boolean;
  audioMuseConfigured: boolean;
  audioMuseUrl: string;
  audioMuseFeaturesPath: string;
  audioMuseSimilarPath: string;
}

type IntegrationBridge = {
  GetIntegrationSettings: () => Promise<IntegrationSettingsDto>;
  SetListenBrainzCredentials: (user: string, token: string) => Promise<void>;
  SetMusicBrainzSettings: (autoEnrich: boolean, userAgent: string) => Promise<void>;
  SetAudioMuseSettings: (
    enabled: boolean,
    baseURL: string,
    token: string,
    featuresPath: string,
    similarPath: string,
  ) => Promise<void>;
  ResetAudioMuseSettings: () => Promise<void>;
};

const integrationBridge = App as unknown as IntegrationBridge;
const integrationSettingsKey = "cryon.integration.settings";

const defaultIntegrationSettings: IntegrationSettingsDto = {
  listenBrainzConfigured: false,
  listenBrainzUser: "",
  musicBrainzAutoEnrich: true,
  musicBrainzUserAgent: "",
  audioMuseEnabled: false,
  audioMuseConfigured: false,
  audioMuseUrl: "http://127.0.0.1:8000",
  audioMuseFeaturesPath: "/api/track",
  audioMuseSimilarPath: "/api/similar_tracks",
};

export async function getIntegrationSettings(): Promise<IntegrationSettingsDto> {
  if (hasApiV1Runtime()) return request<IntegrationSettingsDto>("/v1/integrations");
  if (!isWailsRuntime()) {
    try {
      const raw = localStorage.getItem(integrationSettingsKey);
      return raw
        ? { ...defaultIntegrationSettings, ...(JSON.parse(raw) as Partial<IntegrationSettingsDto>) }
        : defaultIntegrationSettings;
    } catch {
      return defaultIntegrationSettings;
    }
  }
  return integrationBridge.GetIntegrationSettings();
}

type IntegrationUpdate = Partial<IntegrationSettingsDto> & {
  listenBrainzToken?: string;
  audioMuseToken?: string;
};

async function updateIntegrationSettingsV1(patch: IntegrationUpdate): Promise<void> {
  const current = await getIntegrationSettings();
  await request<IntegrationSettingsDto>("/v1/integrations", {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      listenBrainzUser: current.listenBrainzUser,
      listenBrainzToken: "",
      musicBrainzAutoEnrich: current.musicBrainzAutoEnrich,
      musicBrainzUserAgent: current.musicBrainzUserAgent,
      audioMuseEnabled: current.audioMuseEnabled,
      audioMuseUrl: current.audioMuseUrl,
      audioMuseToken: "",
      audioMuseFeaturesPath: current.audioMuseFeaturesPath,
      audioMuseSimilarPath: current.audioMuseSimilarPath,
      ...patch,
    }),
  });
}
export async function setListenBrainzCredentials(user: string, token: string): Promise<void> {
  if (hasApiV1Runtime()) {
    await updateIntegrationSettingsV1({ listenBrainzUser: user, listenBrainzToken: token });
    return;
  }
  if (!isWailsRuntime()) {
    const current = await getIntegrationSettings();
    const next = {
      ...current,
      listenBrainzUser: user.trim(),
      listenBrainzConfigured: Boolean(user.trim() && token.trim()),
    };
    localStorage.setItem(integrationSettingsKey, JSON.stringify(next));
    return;
  }
  await integrationBridge.SetListenBrainzCredentials(user, token);
}

export async function setMusicBrainzSettings(autoEnrich: boolean, userAgent: string): Promise<void> {
  if (hasApiV1Runtime()) {
    await updateIntegrationSettingsV1({ musicBrainzAutoEnrich: autoEnrich, musicBrainzUserAgent: userAgent });
    return;
  }
  if (!isWailsRuntime()) {
    const current = await getIntegrationSettings();
    localStorage.setItem(
      integrationSettingsKey,
      JSON.stringify({ ...current, musicBrainzAutoEnrich: autoEnrich, musicBrainzUserAgent: userAgent }),
    );
    return;
  }
  await integrationBridge.SetMusicBrainzSettings(autoEnrich, userAgent);
}

export async function setAudioMuseSettings(
  enabled: boolean,
  baseURL: string,
  token: string,
  featuresPath: string,
  similarPath: string,
): Promise<void> {
  if (hasApiV1Runtime()) {
    await updateIntegrationSettingsV1({
      audioMuseEnabled: enabled,
      audioMuseUrl: baseURL,
      audioMuseToken: token,
      audioMuseFeaturesPath: featuresPath,
      audioMuseSimilarPath: similarPath,
    });
    return;
  }
  if (!isWailsRuntime()) {
    const current = await getIntegrationSettings();
    localStorage.setItem(
      integrationSettingsKey,
      JSON.stringify({
        ...current,
        audioMuseEnabled: enabled,
        audioMuseConfigured: enabled && Boolean(baseURL.trim()),
        audioMuseUrl: baseURL.trim(),
        audioMuseFeaturesPath: featuresPath.trim(),
        audioMuseSimilarPath: similarPath.trim(),
      }),
    );
    return;
  }
  await integrationBridge.SetAudioMuseSettings(
    enabled,
    baseURL,
    token,
    featuresPath,
    similarPath,
  );
}

export async function resetAudioMuseSettings(): Promise<void> {
  if (hasApiV1Runtime()) {
    await updateIntegrationSettingsV1({
      audioMuseEnabled: false,
      audioMuseUrl: "",
      audioMuseToken: "",
      audioMuseFeaturesPath: "",
      audioMuseSimilarPath: "",
    });
    return;
  }
  if (!isWailsRuntime()) {
    const current = await getIntegrationSettings();
    localStorage.setItem(
      integrationSettingsKey,
      JSON.stringify({ ...current, audioMuseEnabled: false, audioMuseConfigured: false }),
    );
    return;
  }
  await integrationBridge.ResetAudioMuseSettings();
}
// --- Настройки (персист в SQLite) ---

/** Прочитать значение настройки. Пусто, если ключа нет или мы в вебе. */
export async function getSetting(key: string): Promise<string> {
  if (!isWailsRuntime()) {
    return localStorage.getItem(`cryon.setting.${key}`) ?? "";
  }
  try {
    return await App.GetSetting(key);
  } catch {
    return "";
  }
}

/** Сохранить значение настройки. */
export async function setSetting(key: string, value: string): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem(`cryon.setting.${key}`, value);
    if (key === "reco.engine") window.dispatchEvent(new Event("cryon:recommendation-engine-changed"));
    return;
  }
  await App.SetSetting(key, value);
  if (key === "reco.engine") window.dispatchEvent(new Event("cryon:recommendation-engine-changed"));
}

// --- Yandex Music: токен ---

/** Сохранить и применить OAuth-токен Yandex Music. */
export async function setYandexToken(token: string): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem("cryon.yandex.token", token);
    return;
  }
  await App.SetYandexToken(token);
}

/** Подключён ли Yandex Music по токену (сам токен не раскрывается). */
export async function yandexTokenConnected(): Promise<boolean> {
  if (!isWailsRuntime()) {
    return Boolean(localStorage.getItem("cryon.yandex.token"));
  }
  try {
    return await App.YandexTokenConnected();
  } catch {
    return false;
  }
}

/**
 * Запустить браузерный вход в Yandex Music. Открывает системный браузер на
 * странице авторизации; токен возвращается автоматически. Об успехе сообщает
 * событие Wails "yandex:connected" (см. onYandexConnected).
 */
export async function startYandexLogin(): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.StartYandexLogin();
}

// --- Внешние аккаунты и OAuth-приложения ---

export type OAuthService = "spotify" | "youtube" | "soundcloud";

export interface AccountConnectionDto {
  service: "yandex" | OAuthService;
  name: string;
  oauthConfigured: boolean;
  accountConnected: boolean;
  canImportLibrary: boolean;
  setupHint: string;
}

/** Статусы OAuth-конфигурации и пользовательских аккаунтов без раскрытия секретов. */
export async function listAccountConnections(): Promise<AccountConnectionDto[]> {
  if (!isWailsRuntime()) {
    return [
      {
        service: "yandex",
        name: "Yandex Music",
        oauthConfigured: true,
        accountConnected: false,
        canImportLibrary: false,
        setupHint: "Вставьте OAuth-токен в разделе Yandex Music.",
      },
      {
        service: "spotify",
        name: "Spotify",
        oauthConfigured: false,
        accountConnected: false,
        canImportLibrary: false,
        setupHint: "Укажите Client ID OAuth-приложения.",
      },
      {
        service: "youtube",
        name: "YouTube Music",
        oauthConfigured: false,
        accountConnected: false,
        canImportLibrary: false,
        setupHint: "Укажите Client ID типа Desktop app.",
      },
      {
        service: "soundcloud",
        name: "SoundCloud",
        oauthConfigured: false,
        accountConnected: false,
        canImportLibrary: false,
        setupHint: "Для личной медиатеки требуется одобренное OAuth-приложение.",
      },
    ];
  }
  return App.ListAccountConnections() as Promise<AccountConnectionDto[]>;
}

/** Сохранить реквизиты собственного OAuth-приложения. Пользовательские токены сюда не входят. */
export async function setOAuthApplicationConfig(
  service: OAuthService,
  clientID: string,
  clientSecret = "",
): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem(`cryon.oauth.${service}.clientID`, clientID);
    return;
  }
  await App.SetOAuthApplicationConfig(service, clientID, clientSecret);
}

// --- Spotify / SoundCloud / YouTube: учётные данные ---

/**
 * Сохранить и применить client_id/secret Spotify. С ними поиск идёт через
 * официальный Web API и доступен «Радар новинок»; пустые значения возвращают
 * адаптер к веб-поиску. Ключи выдаёт панель разработчика Spotify.
 */
export async function setSpotifyCredentials(clientID: string, clientSecret: string): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem("cryon.spotify.clientID", clientID);
    localStorage.setItem("cryon.spotify.clientSecret", clientSecret);
    return;
  }
  await App.SetSpotifyCredentials(clientID, clientSecret);
}

/** Заданы ли ключи Spotify (сами ключи не раскрываются). */
export async function spotifyConnected(): Promise<boolean> {
  if (!isWailsRuntime()) {
    return Boolean(localStorage.getItem("cryon.spotify.clientID"));
  }
  try {
    return await App.SpotifyConnected();
  } catch {
    return false;
  }
}

/**
 * Сохранить и применить client_id SoundCloud. Необязателен — client_id
 * определяется автоматически, — но заданный вручную надёжнее. Пустая строка
 * возвращает адаптер к автоопределению.
 */
export async function setSoundCloudClientID(clientID: string): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem("cryon.soundcloud.clientID", clientID);
    return;
  }
  await App.SetSoundCloudClientID(clientID);
}

/** Задан ли client_id SoundCloud вручную. */
export async function soundcloudConnected(): Promise<boolean> {
  if (!isWailsRuntime()) {
    return Boolean(localStorage.getItem("cryon.soundcloud.clientID"));
  }
  try {
    return await App.SoundCloudClientIDSet();
  } catch {
    return false;
  }
}

/**
 * Сохранить и применить ключ YouTube Data API. Необязателен — поиск работает
 * через Bing и парсинг, — но с ключом выдача стабильнее. Пустая строка
 * возвращает бесключевой режим.
 */
export async function setYouTubeAPIKey(apiKey: string): Promise<void> {
  if (!isWailsRuntime()) {
    localStorage.setItem("cryon.youtube.apiKey", apiKey);
    return;
  }
  await App.SetYouTubeAPIKey(apiKey);
}

/** Задан ли ключ YouTube Data API. */
export async function youtubeConnected(): Promise<boolean> {
  if (!isWailsRuntime()) {
    return Boolean(localStorage.getItem("cryon.youtube.apiKey"));
  }
  try {
    return await App.YouTubeAPIKeySet();
  } catch {
    return false;
  }
}

function onWailsEvent(eventName: string, handler: () => void): () => void {
  if (!isWailsRuntime()) return () => {};
  let active = true;
  let off = () => {};
  void import("../../../wailsjs/runtime/runtime").then(({ EventsOn }) => {
    if (!active) return;
    off = EventsOn(eventName, () => {
      if (active) handler();
    });
    if (!active) off();
  });
  return () => {
    active = false;
    off();
  };
}

/** Подписка на успешный вход в Yandex. Возвращает функцию отписки. */
export function onIntegrationsChanged(handler: () => void): () => void {
  return onWailsEvent("integrations:changed", handler);
}
export function onYandexConnected(handler: () => void): () => void {
  return onWailsEvent("yandex:connected", handler);
}

/**
 * Подписка на смену ключа Last.fm (событие Wails "lastfm:changed"). Главная
 * использует её, чтобы перезагрузить подборки сразу после сохранения ключа,
 * а не после перезапуска. Возвращает функцию отписки.
 */
export function onLastFMChanged(handler: () => void): () => void {
  return onWailsEvent("lastfm:changed", handler);
}

/** Подписка на изменение реального статуса источников. */
export function onSourceStatusChanged(handler: () => void): () => void {
  return onWailsEvent("source:status-changed", handler);
}

/** Подписка на изменение списка избранного. */
export function onFavoritesChanged(handler: () => void): () => void {
  return onWailsEvent("favorites:changed", handler);
}

/** Подписка на изменения локальных пользовательских плейлистов. */
export function onPlaylistsChanged(handler: () => void): () => void {
  return onWailsEvent("playlists:changed", handler);
}

/** Подписка на изменение списка оповещений (backend пишет в SQLite и эмитит). */
export function onNotificationsChanged(handler: () => void): () => void {
  return onWailsEvent("notifications:changed", handler);
}

/**
 * Подписка на изменение профиля вкусов (оценка рекомендации). Экраны с
 * подборками по нему сбрасывают кэш: оценка должна отражаться сразу, а не
 * после истечения TTL готовой подборки на backend.
 */
export function onRecoChanged(handler: () => void): () => void {
  return onWailsEvent("reco:changed", handler);
}

/** Подписка на смену активного рекомендательного движка. */
export function onRecommendationEngineChanged(handler: () => void): () => void {
  return onWailsEvent("recommendations:engine-changed", handler);
}

/** Реальный статус подключения источников для боковой панели. */
/** Уровень готовности источника: полностью/частично/выключен. */
export type SourceLevel = "ok" | "limited" | "off";

export interface SourceStatusDto {
  id: SourceId;
  connected: boolean;
  level: SourceLevel;
  error?: string;
}

function normalizeLevel(level: unknown, connected: boolean): SourceLevel {
  if (level === "ok" || level === "limited" || level === "off") return level;
  // Обратная совместимость со старым бэкендом, отдававшим только connected.
  return connected ? "ok" : "off";
}

export async function listSourceStatus(): Promise<SourceStatusDto[]> {
  if (!isWailsRuntime()) {
    return [
      { id: "youtube", connected: true, level: "ok" },
      { id: "soundcloud", connected: true, level: "ok" },
      { id: "spotify", connected: true, level: "limited" },
      { id: "yandex", connected: false, level: "limited" },
      { id: "local", connected: false, level: "off" },
    ];
  }
  try {
    const rows = hasApiV1Runtime() ? await listSourcesV1() : await App.ListSourceStatus();
    if (!Array.isArray(rows)) return [];
    return rows.map((r) => {
      const connected = Boolean(r.connected);
      return {
        id: r.id as SourceId,
        connected,
        level: normalizeLevel((r as { level?: unknown }).level, connected),
        error:
          typeof (r as unknown as { error?: unknown }).error === "string"
            ? (r as unknown as { error: string }).error
            : undefined,
      };
    });
  } catch {
    return [];
  }
}

/** Проверить сохранённые учётные данные источника реальным API. */
export async function validateSource(source: SourceId): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    await validateSourceV1(source);
    return;
  }
  await App.ValidateSource(source);
}

// --- История прослушивания ---

export interface HistoryEntryDto {
  track: Track;
  playedAt: string;
}

const historyListeners = new Set<() => void>();

/** Подписка на изменения истории, в том числе в web fallback. */
export function onHistoryChanged(listener: () => void): () => void {
  historyListeners.add(listener);
  return () => historyListeners.delete(listener);
}

function emitHistoryChanged() {
  historyListeners.forEach((listener) => listener());
}

/** Записать трек в историю прослушивания. */
export async function addHistory(track: Track): Promise<void> {
  if (!isWailsRuntime()) {
    const history = readMockHistory();
    saveMockHistory([
      { track: { ...track }, playedAt: new Date().toISOString() },
      ...history.filter((entry) => entry.track.id !== track.id),
    ]);
    emitHistoryChanged();
    return;
  }
  if (hasApiV1Runtime()) {
    await addHistoryV1(track);
    emitHistoryChanged();
    return;
  }
  await App.AddHistory(toBackendTrack(track));
  emitHistoryChanged();
}

/** История прослушивания: список записей (свежие сверху). */
export async function listHistory(): Promise<HistoryEntryDto[]> {
  if (!isWailsRuntime())
    return readMockHistory().map((entry) => ({ ...entry, track: { ...entry.track } }));
  if (hasApiV1Runtime()) {
    const rows = await listHistoryV1();
    return rows.map((row) => ({
      track: row.track,
      playedAt: new Date(row.playedAtMs).toISOString(),
    }));
  }
  const rows = await App.ListHistory();
  if (!Array.isArray(rows)) return [];
  return rows.map((r) => ({
    track: mapTrack(r.track),
    playedAt: new Date(r.playedAtMs).toISOString(),
  }));
}

/** Очистить историю прослушивания. */
export async function clearHistory(): Promise<void> {
  if (!isWailsRuntime()) {
    saveMockHistory([]);
    emitHistoryChanged();
    return;
  }
  if (hasApiV1Runtime()) {
    await clearHistoryV1();
    emitHistoryChanged();
    return;
  }
  await App.ClearHistory();
  emitHistoryChanged();
}

// --- Оповещения (колокольчик) ---

export interface NotificationDto {
  id: string;
  kind: "info" | "success" | "warning" | "error";
  title: string;
  message?: string;
  createdAt: string;
  read: boolean;
}

/** Список оповещений из SQLite (свежие сверху), не более 50. */
export async function listNotifications(): Promise<NotificationDto[]> {
  if (!isWailsRuntime()) return [];
  const rows = await App.ListNotifications();
  if (!Array.isArray(rows)) return [];
  return rows.map((r) => ({
    id: r.id,
    kind: (r.kind as NotificationDto["kind"]) || "info",
    title: r.title,
    message: r.message || undefined,
    createdAt: new Date(r.createdAtMs).toISOString(),
    read: Boolean(r.read),
  }));
}

/** Добавить оповещение (например, об ошибке воспроизведения с фронтенда). */
export async function addNotification(
  kind: NotificationDto["kind"],
  title: string,
  message?: string,
): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.AddNotification(kind, title, message ?? "");
}

/** Пометить все оповещения прочитанными. */
export async function markAllNotificationsRead(): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.MarkAllNotificationsRead();
}

/** Удалить одно оповещение по id. */
export async function removeNotification(id: string): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.RemoveNotification(id);
}

/** Удалить все оповещения. */
export async function clearNotifications(): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.ClearNotifications();
}

/**
 * Полный сброс всех пользовательских данных (история, избранное, плейлисты,
 * локальная библиотека, настройки, токены, кэш рекомендаций). Возвращает к
 * «чистому аккаунту». NOTE: добавлено koda.
 */
export async function resetAllData(): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.ResetAllData();
}

// --- Пользовательские плейлисты ---

export interface UserPlaylistDto {
  id: string;
  title: string;
  description: string;
  trackCount: number;
  /** Обложки первых треков (до 4) для коллажа на карточке плейлиста. */
  coverUrls: string[];
}

export interface RemotePlaylistDto {
  id: string;
  source: Track["source"];
  title: string;
  description: string;
  trackCount: number;
  coverUrl?: string;
  externalUrl?: string;
}

export async function searchRemotePlaylists(
  query: string,
  source: Track["source"],
): Promise<RemotePlaylistDto[]> {
  if (!isWailsRuntime() || !hasApiV1Runtime()) return [];
  const rows = await searchRemotePlaylistsV1(query, source);
  return rows.map((row) => ({
    id: row.id,
    source,
    title: row.name,
    description: "Публичный плейлист",
    trackCount: row.tracksTotal ?? 0,
    coverUrl: row.artworkUrl,
    externalUrl: row.externalUrl,
  }));
}

export async function remotePlaylistTracks(source: Track["source"], id: string): Promise<Track[]> {
  if (!isWailsRuntime() || !hasApiV1Runtime()) return [];
  return remotePlaylistTracksV1(source, id);
}

function mapPlaylist(p: {
  id: string;
  title: string;
  description: string;
  trackCount: number;
  coverUrls?: string[];
}): UserPlaylistDto {
  return {
    id: p.id,
    title: p.title,
    description: p.description ?? "",
    trackCount: p.trackCount ?? 0,
    coverUrls: Array.isArray(p.coverUrls) ? p.coverUrls : [],
  };
}

function mapPlaylistV1(p: PlaylistV1): UserPlaylistDto {
  return mapPlaylist(p);
}

/** Список пользовательских плейлистов. */
export async function listPlaylists(): Promise<UserPlaylistDto[]> {
  if (!isWailsRuntime())
    return mockUserPlaylists.map((playlist) => ({
      ...playlist,
      coverUrls: [...playlist.coverUrls],
    }));
  if (hasApiV1Runtime()) return (await listPlaylistsV1()).map(mapPlaylistV1);
  const rows = await App.ListPlaylists();
  if (!Array.isArray(rows)) return [];
  return rows.map(mapPlaylist);
}

/** Создать плейлист. */
export async function createPlaylist(
  title: string,
  description = "",
): Promise<UserPlaylistDto | null> {
  if (!isWailsRuntime()) {
    const playlist: UserPlaylistDto = {
      id: `pl_mock_${++mockPlaylistSequence}`,
      title: title.trim(),
      description,
      trackCount: 0,
      coverUrls: [],
    };
    mockUserPlaylists = [playlist, ...mockUserPlaylists];
    mockPlaylistTracks.set(playlist.id, []);
    return { ...playlist, coverUrls: [] };
  }
  if (hasApiV1Runtime()) return mapPlaylistV1(await createPlaylistV1(title, description));
  const p = await App.CreatePlaylist(title, description);
  return mapPlaylist(p);
}

/** Обновить название и описание плейлиста. */
export async function updatePlaylist(
  id: string,
  title: string,
  description: string,
): Promise<void> {
  if (!isWailsRuntime()) {
    mockUserPlaylists = mockUserPlaylists.map((playlist) =>
      playlist.id === id ? { ...playlist, title: title.trim(), description } : playlist,
    );
    return;
  }
  if (hasApiV1Runtime()) {
    await updatePlaylistV1(id, title, description);
    return;
  }
  await App.UpdatePlaylist(id, title, description);
}

/** Удалить плейлист. */
export async function deletePlaylist(id: string): Promise<void> {
  if (!isWailsRuntime()) {
    mockUserPlaylists = mockUserPlaylists.filter((playlist) => playlist.id !== id);
    mockPlaylistTracks.delete(id);
    return;
  }
  if (hasApiV1Runtime()) {
    await deletePlaylistV1(id);
    return;
  }
  await App.DeletePlaylist(id);
}

/** Треки плейлиста. */
export async function listPlaylistTracks(playlistId: string): Promise<Track[]> {
  if (!isWailsRuntime()) return mockPlaylistTracks.get(playlistId) ?? [];
  if (hasApiV1Runtime()) return playlistTracksV1(playlistId);
  return mapTracks(await App.ListPlaylistTracks(playlistId));
}

/** Добавить трек в плейлист. */
export async function addTrackToPlaylist(playlistId: string, track: Track): Promise<void> {
  if (!isWailsRuntime()) {
    const tracks = mockPlaylistTracks.get(playlistId) ?? [];
    if (!tracks.some((item) => item.id === track.id)) {
      mockPlaylistTracks.set(playlistId, [...tracks, track]);
      mockUserPlaylists = mockUserPlaylists.map((playlist) =>
        playlist.id === playlistId
          ? {
              ...playlist,
              trackCount: tracks.length + 1,
              coverUrls: track.coverUrl
                ? [track.coverUrl, ...playlist.coverUrls].slice(0, 4)
                : playlist.coverUrls,
            }
          : playlist,
      );
    }
    return;
  }
  if (hasApiV1Runtime()) {
    await addPlaylistTrackV1(playlistId, track);
    return;
  }
  await App.AddTrackToPlaylist(playlistId, toBackendTrack(track));
}

/** Убрать трек из плейлиста. */
export async function removeTrackFromPlaylist(
  playlistId: string,
  compositeId: string,
): Promise<void> {
  if (!isWailsRuntime()) return;
  const { source, rawId } = splitTrackId(compositeId);
  if (hasApiV1Runtime()) {
    await removePlaylistTrackV1(playlistId, source, rawId);
    return;
  }
  await App.RemoveTrackFromPlaylist(playlistId, source, rawId);
}

/**
 * Задать новый порядок треков плейлиста (drag-and-drop).
 * orderedIds — составные id треков (`source:rawId`) в желаемом порядке.
 */
export async function reorderPlaylistTracks(
  playlistId: string,
  orderedIds: string[],
): Promise<void> {
  if (!isWailsRuntime()) return;
  const keys = orderedIds.map((compositeId) => {
    const { source, rawId } = splitTrackId(compositeId);
    return { service: source, trackId: rawId };
  });
  if (hasApiV1Runtime()) {
    await reorderPlaylistTracksV1(playlistId, keys);
    return;
  }
  await App.ReorderPlaylistTracks(playlistId, keys);
}

// --- Воспроизведение через backend (mpv) ---

/** Доступно ли воспроизведение через mpv. Если нет — играем в <audio>. */
export async function playerBackendAvailable(): Promise<boolean> {
  if (!isWailsRuntime()) return false;
  if (hasApiV1Runtime()) {
    try {
      return (await playbackStatusV1()).available;
    } catch {
      // Старый binding остаётся совместимым fallback, пока desktop-маршрут
      // проходит постепенную проверку на установках пользователей.
    }
  }
  try {
    return await App.PlayerBackendAvailable();
  } catch {
    return false;
  }
}

export async function playerPlay(
  compositeId: string,
  streamUrl: string,
  positionS = 0,
): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackPlayV1(compositeId, streamUrl, positionS);
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  if (positionS > 0) await App.PlayerPlayAt(compositeId, streamUrl, positionS);
  else await App.PlayerPlay(compositeId, streamUrl);
}

export async function playerPause(): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackPauseV1();
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  await App.PlayerPause();
}

export async function playerResume(): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackResumeV1();
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  await App.PlayerResume();
}

export async function playerStop(): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackStopV1();
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  await App.PlayerStop();
}

export async function playerSeek(positionS: number): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackSeekV1(positionS);
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  await App.PlayerSeek(positionS);
}

export async function playerSetVolume(volume: number): Promise<void> {
  if (!isWailsRuntime()) return;
  if (hasApiV1Runtime()) {
    try {
      await playbackSetVolumeV1(volume);
      return;
    } catch {
      // Compatibility fallback below.
    }
  }
  await App.PlayerSetVolume(volume);
}

/**
 * Задаёт усиления полос эквалайзера (дБ) для mpv-движка. Частоты фиксированы
 * на стороне backend (см. eqFreqs в internal/playback). Пустой массив/все нули
 * снимают фильтр. Вне Wails — no-op (эквалайзер применяется через Web Audio).
 */
export async function playerSetEqualizer(gains: number[]): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.PlayerSetEqualizer(gains);
}

/**
 * Включает/выключает нормализацию громкости (dynaudnorm) для mpv-движка.
 * Вне Wails — no-op (нормализация встроенного плеера идёт через Web Audio).
 */
export async function playerSetNormalize(enabled: boolean): Promise<void> {
  if (!isWailsRuntime()) return;
  await App.PlayerSetNormalize(enabled);
}

/**
 * Полный статус плеера из mpv. Возвращает null, если статус получить
 * не удалось (например, mpv завершился по достижении конца трека).
 */
export async function playerStatus(): Promise<{
  trackId?: string;
  state: string;
  positionS: number;
  durationS: number;
  eof: boolean;
  message?: string;
} | null> {
  if (!isWailsRuntime()) return null;
  if (hasApiV1Runtime()) {
    try {
      const status = await playbackStatusV1();
      return {
        trackId: status.trackId,
        state: status.state,
        positionS: status.positionS,
        durationS: status.durationS,
        eof: status.eof,
        message: status.message,
      };
    } catch {
      // Compatibility fallback below.
    }
  }
  try {
    const status = await App.PlayerStatus();
    return {
      trackId: status?.trackId,
      state: status?.state ?? "idle",
      positionS: status?.positionS ?? 0,
      durationS: status?.durationS ?? 0,
      eof: status?.eof ?? false,
      message: status?.message,
    };
  } catch {
    return null;
  }
}

/** Текст песни из lrclib.net. */
export interface LyricsResult {
  /** Синхронизированный текст (LRC с таймкодами) или "". */
  synced: string;
  /** Обычный текст без таймкодов или "". */
  plain: string;
  /** Песня инструментальная (текста нет намеренно). */
  instrumental: boolean;
  /** Нашёлся ли текст (не путать с инструментальным). */
  found: boolean;
}

const EMPTY_LYRICS: LyricsResult = { synced: "", plain: "", instrumental: false, found: false };

/**
 * Загружает текст песни (по возможности синхронизированный) из lrclib.net.
 * Вне Wails и при сбое — пустой результат (found:false), не бросает.
 */
export async function getLyrics(
  artist: string,
  title: string,
  album: string,
  durationS: number,
): Promise<LyricsResult> {
  if (!isWailsRuntime()) return EMPTY_LYRICS;
  try {
    const r = await App.GetLyrics(artist, title, album, Math.round(durationS) || 0);
    return {
      synced: r?.synced ?? "",
      plain: r?.plain ?? "",
      instrumental: Boolean(r?.instrumental),
      found: Boolean(r?.found),
    };
  } catch {
    return EMPTY_LYRICS;
  }
}
