import { Section, Toggle } from "./settings/SettingsControls";
import { UpdateSection, ResetDataSection, relativeTime } from "./settings/AppSettings";
import { AccountConnectionsSection } from "./settings/AccountConnectionsSection";
import { ImportFavoritesSection } from "./settings/ImportFavoritesSection";
import { YandexTokenSection, LastFMSection, SpotifySection, SoundCloudSection, YouTubeSection } from "./settings/SourceConnections";
import { MusicSourcesSettings } from "../shared/ui/MusicSourcesSettings";
import { MusicDiscoveryDiagnostics } from "../shared/ui/MusicDiscoveryDiagnostics";
import {
  FolderOpen,
  Check,
  CircleHelp,
  Download,
  RefreshCw,
  Music2,
  Link2,
  SlidersHorizontal,
  Settings2,
  Activity,
  Trash2,
  ChevronDown,
  ChevronUp,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQuery, useQueryClient, useMutation } from "@tanstack/react-query";
import { SOURCES, sourceName } from "../shared/sources";
import { cn } from "../shared/lib/cn";
import { formatDuration } from "../shared/lib/format";
import type { SourceId, Track } from "../shared/types";
import { ServiceIcon } from "../shared/ui/ServiceIcon";
import { PageHeader } from "../shared/ui/PageHeader";
import { VKWebConnection } from "../shared/ui/VKWebConnection";
import { ReceiveTrackButton } from "../shared/ui/ReceiveTrackButton";
import { RecommendationSettings } from "../shared/ui/RecommendationSettings";
import { CloudProfiles } from "../shared/ui/CloudProfiles";
import { TabBar, type TabItem } from "../shared/ui/TabBar";
import { useUiStore } from "../store/uiStore";
import { usePlaybackSettingsStore } from "../store/playbackSettingsStore";
import { usePlaybackDiagnosticsStore } from "../store/playbackDiagnosticsStore";
import { useFavoriteIds } from "../shared/lib/useFavorites";
import {
  addLocalFolder,
  getSetting,
  listLocalFolders,
  listSourceStatus,
  onSourceStatusChanged,
  pickMusicFolder,
  scanDeviceMusic,
  removeLocalFolder,
  setSetting,
  setYandexToken,
  yandexTokenConnected,
  startYandexLogin,
  onYandexConnected,
  setLastFMKey,
  lastfmConnected,
  resetAllData,
  setSpotifyCredentials,
  spotifyConnected,
  setSoundCloudClientID,
  soundcloudConnected,
  setYouTubeAPIKey,
  youtubeConnected,
  importFavorites,
  importSpotifyLibraryExport,
  previewSpotifyLibraryExport,
  startSpotifyLogin,
  listAccountConnections,
  setOAuthApplicationConfig,
  validateSource,
  type FavoritesImportResult,
} from "../shared/api/client";
import {
  apiV1BaseUrl,
  hasApiV1Runtime,
  playbackPreferencesV1,
  setPlaybackPreferencesV1,
  spotifyFileImportV1,
  type PlaybackPreferencesV1,
} from "../shared/api/v1";
import { mapTracks, splitTrackId } from "../shared/api/mappers";
import { hasNativeAndroidPlayer } from "../shared/lib/nativeAndroidPlayer";
import type { domain } from "../../wailsjs/go/models";

// Ключи персистентных настроек в хранилище. Плавный переход и нормализация
// хранятся под ключами playback.crossfade / playback.normalizeVolume внутри
// playbackSettingsStore; здесь остаётся только «высокое качество».
const KEY_HIGH_QUALITY = "playback.highQuality";
const DEFAULT_PLAYBACK_PREFERENCES: PlaybackPreferencesV1 = {
  preferLocal: false,
  preferExplicit: false,
  officialOnly: false,
  sourcePriority: {},
};
const PLAYBACK_SOURCE_ORDER: SourceId[] = ["soundcloud", "youtube", "local", "yandex", "vk"];
const VALIDATABLE_SOURCE_IDS: SourceId[] = ["yandex", "spotify", "youtube"];

type SettingsTab = "sources" | "library" | "playback" | "recommendations" | "diagnostics" | "app";

const SETTINGS_TABS: TabItem<SettingsTab>[] = [
  { id: "sources", label: "Источники музыки", icon: Link2 },
  { id: "library", label: "Библиотека", icon: Music2 },
  { id: "playback", label: "Звук и воспроизведение", icon: SlidersHorizontal },
  { id: "recommendations", label: "Рекомендации и Intelligence", icon: SlidersHorizontal },
  { id: "app", label: "Приложение", icon: Settings2 },
];

export function SettingsPage() {
  const [params, setParams] = useSearchParams();
  const requestedTab = params.get("section") || "sources";
  const tab: SettingsTab = (["sources", "library", "playback", "recommendations", "diagnostics", "app"] as string[]).includes(requestedTab) ? requestedTab as SettingsTab : "sources";
  const setTab = (next: SettingsTab) => setParams({ section: next });
  // Плавный переход и нормализация живут в сторе: их переключение должно сразу
  // влиять на живой движок (audioEngine подписан на стор), а не только писать
  // ключ в базу. Стор сам персистит значения теми же ключами playback.*.
  const crossfade = usePlaybackSettingsStore((s) => s.crossfade);
  const setCrossfade = usePlaybackSettingsStore((s) => s.setCrossfade);
  const normalizeVolume = usePlaybackSettingsStore((s) => s.normalizeVolume);
  const setNormalizeVolume = usePlaybackSettingsStore((s) => s.setNormalizeVolume);
  const [highQuality, setHighQuality] = useState(true);
  // Пока настройки не загружены из хранилища, не пишем их обратно (чтобы не
  // затереть сохранённые значения дефолтами при первом рендере).
  const [loaded, setLoaded] = useState(false);
  const yandexConfigRef = useRef<HTMLDivElement | null>(null);
  const localConfigRef = useRef<HTMLDivElement | null>(null);
  const lastfmConfigRef = useRef<HTMLDivElement | null>(null);
  const spotifyConfigRef = useRef<HTMLDivElement | null>(null);
  const soundcloudConfigRef = useRef<HTMLDivElement | null>(null);
  const youtubeConfigRef = useRef<HTMLDivElement | null>(null);
  const vkConfigRef = useRef<HTMLDivElement | null>(null);
  const queryClient = useQueryClient();
  const setEqualizerOpen = useUiStore((s) => s.setEqualizerOpen);
  const playbackDiagnostics = usePlaybackDiagnosticsStore((s) => s.items);
  const clearPlaybackDiagnostics = usePlaybackDiagnosticsStore((s) => s.clear);
  const exportPlaybackDiagnostics = () => {
    const report = {
      exportedAt: new Date().toISOString(),
      events: playbackDiagnostics.map(
        ({
          kind,
          title,
          artist,
          fromSource,
          toSource,
          positionSeconds,
          createdAt,
          fallbackSearchMs,
          startupMs,
        }) => ({
          kind,
          title,
          artist,
          fromSource,
          toSource,
          positionSeconds,
          createdAt,
          fallbackSearchMs,
          startupMs,
        }),
      ),
    };
    const reportJson = JSON.stringify(report, null, 2);
    if (window.CryonAndroid?.savePlaybackReport) {
      window.CryonAndroid.savePlaybackReport(reportJson);
      return;
    }
    const url = URL.createObjectURL(new Blob([reportJson], { type: "application/json" }));
    const link = document.createElement("a");
    link.href = url;
    link.download = "cryon-playback-report.json";
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  };
  const { data: playbackPreferences = DEFAULT_PLAYBACK_PREFERENCES } = useQuery({
    queryKey: ["playbackPreferences"],
    queryFn: () =>
      hasApiV1Runtime() ? playbackPreferencesV1() : Promise.resolve(DEFAULT_PLAYBACK_PREFERENCES),
  });
  const playbackPreferencesMutation = useMutation({
    mutationFn: setPlaybackPreferencesV1,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["playbackPreferences"] }),
  });
  const orderedPlaybackSources = [...PLAYBACK_SOURCE_ORDER].sort(
    (left, right) =>
      (playbackPreferences.sourcePriority[right] ?? 0) -
      (playbackPreferences.sourcePriority[left] ?? 0),
  );
  const movePlaybackSource = (source: SourceId, direction: -1 | 1) => {
    const index = orderedPlaybackSources.indexOf(source);
    const nextIndex = index + direction;
    if (index < 0 || nextIndex < 0 || nextIndex >= orderedPlaybackSources.length) return;
    const next = [...orderedPlaybackSources];
    [next[index], next[nextIndex]] = [next[nextIndex], next[index]];
    playbackPreferencesMutation.mutate({
      ...playbackPreferences,
      sourcePriority: Object.fromEntries(
        next.map((id, position) => [id, (next.length - position) * 10]),
      ),
    });
  };

  // Каждый источник ведёт к своей секции настройки. Раньше все варианты
  // прокручивали к Yandex — теперь у каждого сервиса собственный якорь.
  const configRefs: Partial<Record<SourceId, RefObject<HTMLDivElement | null>>> = {
    vk: vkConfigRef,
    yandex: yandexConfigRef,
    local: localConfigRef,
    spotify: spotifyConfigRef,
    soundcloud: soundcloudConfigRef,
    youtube: youtubeConfigRef,
  };

  // На какой вкладке живёт секция настройки источника. Кнопка «Подключить» в
  // обзоре источников (вкладка «Музыка») переключает на нужную вкладку и уже
  // там прокручивает к секции.
  const configTab: Partial<Record<SourceId, SettingsTab>> = {
    vk: "sources",
    yandex: "sources",
    spotify: "sources",
    soundcloud: "sources",
    youtube: "sources",
    local: "library",
  };

  // Отложенная прокрутка: секция может находиться на другой вкладке, которая
  // ещё не смонтирована. Сначала переключаем вкладку, затем в эффекте (когда
  // ref уже заполнен) прокручиваем к секции.
  const [pendingScroll, setPendingScroll] = useState<SourceId | null>(null);

  const focusConfigSection = (id: SourceId) => {
    const targetTab = configTab[id];
    if (targetTab && targetTab !== tab) {
      setTab(targetTab);
      setPendingScroll(id);
      return;
    }
    configRefs[id]?.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  useEffect(() => {
    if (!pendingScroll) return;
    const ref = configRefs[pendingScroll];
    if (ref?.current) {
      ref.current.scrollIntoView({ behavior: "smooth", block: "start" });
      setPendingScroll(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tab, pendingScroll]);

  const { data: folders = [] } = useQuery({
    queryKey: ["localFolders"],
    queryFn: listLocalFolders,
  });

  const {
    data: services = [],
    isLoading: servicesLoading = false,
    refetch: refetchSourceStatus,
  } = useQuery({
    queryKey: ["sourceStatus"],
    queryFn: listSourceStatus,
    staleTime: 5 * 60 * 1000,
  });

  useEffect(() => {
    const off = onSourceStatusChanged(() => {
      queryClient.invalidateQueries({ queryKey: ["sourceStatus"] });
      refetchSourceStatus();
    });
    return off;
  }, [queryClient, refetchSourceStatus]);

  // Загрузка сохранённых настроек при монтировании. Плавный переход и
  // нормализация гидратируются в сторе (при старте приложения), здесь грузим
  // только «высокое качество» — оно остаётся локальным состоянием экрана.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      const hq = await getSetting(KEY_HIGH_QUALITY);
      if (cancelled) return;
      if (hq) setHighQuality(hq === "1");
      setLoaded(true);
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // Персист «высокого качества» при изменении (после первичной загрузки).
  // Плавный переход и нормализация персистятся самим стором в его сеттерах.
  useEffect(() => {
    if (!loaded) return;
    void setSetting(KEY_HIGH_QUALITY, highQuality ? "1" : "0");
  }, [highQuality, loaded]);

  const refreshLocal = () => {
    queryClient.invalidateQueries({ queryKey: ["localFolders"] });
    queryClient.invalidateQueries({ queryKey: ["localTracks"] });
  };

  const scanDeviceMutation = useMutation({
    mutationFn: async () => {
      const path = await scanDeviceMusic();
      if (!path) return null;
      return addLocalFolder(path);
    },
    onSuccess: refreshLocal,
  });

  const addFolderMutation = useMutation({
    mutationFn: async () => {
      const path = await pickMusicFolder();
      if (!path) return null;
      return addLocalFolder(path);
    },
    onSuccess: refreshLocal,
  });

  const removeFolderMutation = useMutation({
    mutationFn: (path: string) => removeLocalFolder(path),
    onSuccess: refreshLocal,
  });

  const validateSourceMutation = useMutation({
    mutationFn: validateSource,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["sourceStatus"] }),
  });

  return (
    <div className="flex max-w-5xl flex-col gap-6 py-2">
      <PageHeader title="Настройки" icon={Settings2} />
      <Link to="/profile" className="self-start text-sm text-violet-300 hover:text-white">Профиль и синхронизация</Link>

      {/* Тематические группы настроек. Диагностика открывается ниже как расширенный раздел. */}
      <TabBar tabs={SETTINGS_TABS} active={tab} onChange={setTab} />
      <details className="rounded-xl border border-white/10 bg-white/[.02] px-4 py-3">
        <summary className="cursor-pointer text-sm font-medium text-slate-300">Дополнительно</summary>
        <div className="mt-3 flex flex-wrap items-center justify-between gap-3 text-sm text-slate-400">
          <span>Диагностика источников, поиск проблем и технические журналы.</span>
          <button type="button" onClick={() => setTab("diagnostics")} className="rounded-lg bg-white/10 px-3 py-1.5 text-slate-200 hover:bg-white/15">Открыть диагностику</button>
        </div>
      </details>

      {/* ── Библиотека ─────────────────────────────────────────────────── */}
      {tab === "library" && (
        <div className="columns-1 gap-5 lg:columns-2">
          {/* Локальная библиотека — самый простой путь «работает из коробки». */}
          <Section
            title="Локальная библиотека"
            description="Укажите папку с музыкой — Cryon найдёт файлы, метаданные и обложки. Этого достаточно, чтобы начать слушать."
            anchorRef={localConfigRef}
          >
            <div className="flex flex-col gap-2">
              {folders.map((f) => (
                <div key={f} className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3">
                  <FolderOpen size={18} className="text-slate-400" />
                  <span className="flex-1 truncate font-mono text-sm text-slate-300">{f}</span>
                  <button
                    onClick={() => removeFolderMutation.mutate(f)}
                    className="text-sm text-slate-400 transition-colors hover:text-white"
                  >
                    Удалить
                  </button>
                </div>
              ))}
              <button
                onClick={() => scanDeviceMutation.mutate()}
                disabled={scanDeviceMutation.isPending}
                className="flex items-center justify-center gap-2 rounded-xl border border-[#a855f7]/40 bg-[#a855f7]/10 py-3 text-sm text-[#d8b4fe] transition-colors hover:bg-[#a855f7]/20 disabled:opacity-50"
              >
                <RefreshCw size={16} />
                {scanDeviceMutation.isPending
                  ? "\u0421\u043a\u0430\u043d\u0438\u0440\u043e\u0432\u0430\u043d\u0438\u0435\u2026"
                  : "\u0421\u043a\u0430\u043d\u0438\u0440\u043e\u0432\u0430\u0442\u044c \u043c\u0443\u0437\u044b\u043a\u0443 \u043d\u0430 \u0442\u0435\u043b\u0435\u0444\u043e\u043d\u0435"}
              </button>
              <button
                onClick={() => addFolderMutation.mutate()}
                disabled={addFolderMutation.isPending}
                className="flex items-center justify-center gap-2 rounded-xl border border-dashed border-white/15 py-3 text-sm text-slate-400 transition-colors hover:border-white/30 hover:text-white disabled:opacity-50"
              >
                <FolderOpen size={16} />
                {addFolderMutation.isPending ? "Сканирование…" : "Добавить папку"}
              </button>
            </div>
          </Section>

          <ImportFavoritesSection />
        </div>
      )}

      {/* ── Источники музыки ───────────────────────────────────────────── */}
      {tab === "sources" && (
        <div className="columns-1 gap-5 lg:columns-2">
          <Section
            title="Источники музыки"
            description="Все сервисы управляются здесь: подключение, статус и доступность поиска и воспроизведения."
          >
            <div className="flex flex-col gap-2">
              {servicesLoading ? (
                <div className="rounded-xl bg-white/[0.05] p-4 text-sm text-slate-400">Загрузка статуса сервисов…</div>
              ) : services.map((s) => {
                const meta = SOURCES[s.id];
                const canValidate = VALIDATABLE_SOURCE_IDS.includes(s.id);
                return (
                  <div key={s.id} className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3">
                    <ServiceIcon id={s.id} size={32} badge />
                    <div className="min-w-0 flex-1">
                      <div className="font-medium text-white">{meta.name}</div>
                      <div className="text-xs text-slate-400">
                        {s.error || (s.connected ? "Готово к поиску и воспроизведению" : "Требует настройки")}
                      </div>
                    </div>
                    {canValidate && (
                      <button
                        type="button"
                        onClick={() => validateSourceMutation.mutate(s.id)}
                        disabled={validateSourceMutation.isPending}
                        aria-label={`Проверить ${meta.name}`}
                        title="Проверить подключение"
                        className="grid h-9 w-9 place-items-center rounded-lg bg-white/10 text-slate-300 hover:bg-white/15 disabled:opacity-50"
                      >
                        <RefreshCw size={16} className={validateSourceMutation.isPending ? "animate-spin" : undefined} />
                      </button>
                    )}
                    <button type="button" onClick={() => focusConfigSection(s.id)} className="rounded-lg bg-white/10 px-3 py-1.5 text-sm text-slate-200 hover:bg-white/15">
                      {s.connected ? "Настроить" : "Подключить"}
                    </button>
                  </div>
                );
              })}
            </div>
          </Section>
          <YandexTokenSection anchorRef={yandexConfigRef} />
          <LastFMSection anchorRef={lastfmConfigRef} />
          <SpotifySection anchorRef={spotifyConfigRef} />
          <SoundCloudSection anchorRef={soundcloudConfigRef} />
          <YouTubeSection anchorRef={youtubeConfigRef} />
          <div ref={vkConfigRef}>
            <VKWebConnection />
          </div>
          <AccountConnectionsSection />
          <Section title="Приоритет и правила выбора источника" description="Если композиция доступна в нескольких местах, Cryon использует этот порядок и предпочтения.">
            <MusicSourcesSettings />
            <div className="flex flex-col gap-1">
              <Toggle label="Предпочитать локальную копию" checked={playbackPreferences.preferLocal} onChange={(preferLocal) => playbackPreferencesMutation.mutate({ ...playbackPreferences, preferLocal })} />
            </div>
            <div className="mt-3 border-t border-white/8 pt-3"><div className="mb-2 text-sm text-slate-300">Приоритет сервисов</div><div className="flex flex-col gap-1">{orderedPlaybackSources.map((source, index) => <div key={source} className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-2"><ServiceIcon id={source} size={28} badge /><span className="flex-1 text-sm text-white">{SOURCES[source].name}</span><button type="button" onClick={() => movePlaybackSource(source, -1)} disabled={index === 0 || playbackPreferencesMutation.isPending} className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 hover:bg-white/10 disabled:opacity-30" title="Поднять приоритет"><ChevronUp size={16} /></button><button type="button" onClick={() => movePlaybackSource(source, 1)} disabled={index === orderedPlaybackSources.length - 1 || playbackPreferencesMutation.isPending} className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 hover:bg-white/10 disabled:opacity-30" title="Понизить приоритет"><ChevronDown size={16} /></button></div>)}</div></div>
          </Section>
        </div>
      )}

      {tab === "recommendations" && (
        <div className="max-w-3xl"><RecommendationSettings /></div>
      )}

      {/* ── Звук ───────────────────────────────────────────────────────── */}
      {tab === "playback" && (
        <div className="columns-1 gap-5 lg:columns-2">
          <Section title="Воспроизведение" description="Поведение плеера при проигрывании музыки.">
            <div className="flex flex-col gap-1">
              <Toggle
                label="Плавный переход между треками"
                checked={crossfade}
                onChange={setCrossfade}
              />
              <Toggle
                label="Нормализация громкости"
                checked={normalizeVolume}
                onChange={setNormalizeVolume}
              />
              <Toggle
                label="Высокое качество звука"
                checked={highQuality}
                onChange={setHighQuality}
              />
            </div>
          </Section>

          <Section
            title="Эквалайзер"
            description="Тонкая настройка звучания: 5 полос и готовые пресеты. Работает и для mpv, и для встроенного плеера."
          >
            <button
              type="button"
              onClick={() => setEqualizerOpen(true)}
              className="flex w-full items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/5 py-3 text-sm text-slate-200 transition-colors hover:border-[var(--app-accent)] hover:text-white"
            >
              <SlidersHorizontal size={17} /> Открыть эквалайзер
            </button>
          </Section>

        </div>
      )}

      {/* ── Диагностика ───────────────────────────────────────────────── */}
      {tab === "diagnostics" && (
        <div className="columns-1 gap-5 lg:columns-2">
          <MusicDiscoveryDiagnostics />
          <Section
            title="Переключения и ошибки"
            description="Последние события воспроизведения на этом устройстве."
          >
            {playbackDiagnostics.length === 0 ? (
              <p className="rounded-xl bg-white/[0.05] p-3 text-sm text-slate-400">
                За последнее время проблем с воспроизведением не было.
              </p>
            ) : (
              <div className="flex flex-col gap-2">
                <div className="flex items-center justify-end gap-2">
                  <button
                    type="button"
                    onClick={exportPlaybackDiagnostics}
                    className="inline-flex items-center gap-2 rounded-lg px-3 py-2 text-xs text-slate-300 transition-colors hover:bg-white/10 hover:text-white"
                  >
                    <Download size={16} /> Сохранить отчёт
                  </button>
                  <button
                    type="button"
                    onClick={clearPlaybackDiagnostics}
                    className="grid h-8 w-8 place-items-center rounded-lg text-slate-400 transition-colors hover:bg-white/10 hover:text-white"
                    title="Очистить историю"
                    aria-label="Очистить историю диагностики"
                  >
                    <Trash2 size={16} />
                  </button>
                </div>
                {playbackDiagnostics.map((event) => {
                  const switched = event.kind === "fallback" && event.toSource;
                  return (
                    <div key={event.id} className="rounded-xl bg-white/[0.05] p-3">
                      <div className="flex items-start justify-between gap-3">
                        <div className="min-w-0">
                          <div
                            className={
                              switched || event.kind === "started"
                                ? "text-sm font-medium text-emerald-300"
                                : "text-sm font-medium text-amber-300"
                            }
                          >
                            {event.kind === "started"
                              ? "Воспроизведение началось"
                              : switched
                                ? "Источник переключён"
                                : "Воспроизведение остановлено"}
                          </div>
                          <div className="truncate text-sm text-white">
                            {event.artist} — {event.title}
                          </div>
                        </div>
                        <span className="shrink-0 text-[11px] text-slate-500">
                          {relativeTime(event.createdAt)}
                        </span>
                      </div>
                      <p className="mt-1 text-xs leading-relaxed text-slate-400">
                        {switched
                          ? "С " +
                            sourceName(event.fromSource) +
                            " на " +
                            sourceName(event.toSource!) +
                            " · продолжено с " +
                            formatDuration(event.positionSeconds) +
                            ". " +
                            event.message
                          : event.message}
                      </p>
                      {event.fallbackSearchMs !== undefined && (
                        <p className="mt-1 text-xs text-slate-500">
                          Поиск запасного источника: {(event.fallbackSearchMs / 1000).toFixed(1)} с
                        </p>
                      )}
                      {event.startupMs !== undefined && (
                        <p className="mt-1 text-xs text-slate-500">
                          Время до запуска: {(event.startupMs / 1000).toFixed(1)} с
                        </p>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </Section>

          <Section
            title="Состояние источников"
            description="Текущая готовность сервисов, из которых Cryon ищет и воспроизводит музыку."
          >
            <div className="flex flex-col gap-2">
              {services.map((service) => (
                <div
                  key={service.id}
                  className="flex items-center gap-3 rounded-xl bg-white/[0.05] p-3"
                >
                  <ServiceIcon id={service.id} size={30} badge />
                  <div className="min-w-0 flex-1">
                    <div className="text-sm font-medium text-white">{SOURCES[service.id].name}</div>
                    <div
                      className={
                        service.error ? "truncate text-xs text-amber-300" : "text-xs text-slate-400"
                      }
                    >
                      {service.error ||
                        (service.connected ? "Готов к работе" : "Требует настройки")}
                    </div>
                  </div>
                  <span
                    className={cn(
                      "h-2.5 w-2.5 shrink-0 rounded-full",
                      service.connected ? "bg-emerald-400" : "bg-slate-500",
                    )}
                  />
                </div>
              ))}
            </div>
          </Section>
        </div>
      )}

      {/* ── Общее ──────────────────────────────────────────────────────── */}
      {tab === "app" && (
        <>
          <div className="columns-1 gap-5 lg:columns-2">
            <UpdateSection />
            <Section title="Интерфейс" description="Оформление приложения.">
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between rounded-xl bg-white/[0.05] p-3">
                  <span className="text-white">Язык интерфейса</span>
                  <span className="rounded-lg bg-white/10 px-3 py-1 text-sm text-slate-300">
                    Русский
                  </span>
                </div>
                <div className="flex items-center justify-between rounded-xl bg-white/[0.05] p-3">
                  <span className="text-white">Тема</span>
                  <span className="rounded-lg bg-white/10 px-3 py-1 text-sm text-slate-300">
                    По обложке (неон)
                  </span>
                </div>
              </div>
            </Section>

            <Section
              title="Помощь и обучение"
              description="Краткая инструкция по основным возможностям Cryon."
            >
              <button
                type="button"
                onClick={() => window.dispatchEvent(new Event("cryon:show-onboarding"))}
                className="flex w-full items-center justify-center gap-2 rounded-xl border border-white/10 bg-white/5 py-3 text-sm text-slate-200 transition-colors hover:border-[var(--app-accent)] hover:text-white"
              >
                <CircleHelp size={17} /> Открыть обучение заново
              </button>
            </Section>

            <ResetDataSection />
          </div>
        </>
      )}
    </div>
  );
}
